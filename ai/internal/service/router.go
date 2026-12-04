package service

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

const (
	StrategyFailover   = "failover"
	StrategyRoundRobin = "round_robin"
	StrategyLeastUsed  = "least_used"
	StrategyWeighted   = "weighted"
)

// RouteCandidate is one resolved, executable chat model in priority order.
type RouteCandidate struct {
	ModelID         uint64
	Model           *model.Model
	Provider        *model.Provider
	ChatModel       einomodel.ToolCallingChatModel
	Weight          int
	ReasoningEffort string
}

type modelHealth struct {
	failures      int
	cooldownUntil time.Time
}

type usageWindowCache struct {
	fetchedAt time.Time
	counts    map[uint64]int64
}

type modelRouterState struct {
	mu            sync.Mutex
	health        map[uint64]*modelHealth
	rrCursor      map[uint64]int
	smoothWeights map[uint64]map[uint64]int
	usageCache    usageWindowCache
}

func newModelRouterState() *modelRouterState {
	return &modelRouterState{
		health:        map[uint64]*modelHealth{},
		rrCursor:      map[uint64]int{},
		smoothWeights: map[uint64]map[uint64]int{},
	}
}

// RecordModelSuccess clears failure backoff for a model.
func (state *Service) RecordModelSuccess(modelID uint64) {
	if state.router == nil || modelID == 0 {
		return
	}
	state.router.mu.Lock()
	delete(state.router.health, modelID)
	state.router.mu.Unlock()
}

// RecordModelFailure increments failure count and enters cooldown on failure.
func (state *Service) RecordModelFailure(ctx context.Context, modelID uint64) {
	if state.router == nil || modelID == 0 {
		return
	}
	cooldown := time.Duration(state.FailoverCooldownSeconds(ctx)) * time.Second
	now := time.Now()
	state.router.mu.Lock()
	entry := state.router.health[modelID]
	if entry == nil {
		entry = &modelHealth{}
		state.router.health[modelID] = entry
	}
	entry.failures++
	if entry.failures >= 1 {
		entry.cooldownUntil = now.Add(cooldown)
	}
	state.router.mu.Unlock()
}

func (state *Service) isModelCooling(modelID uint64, now time.Time) bool {
	if state.router == nil {
		return false
	}
	state.router.mu.Lock()
	defer state.router.mu.Unlock()
	entry := state.router.health[modelID]
	return entry != nil && now.Before(entry.cooldownUntil)
}

// AssistantModels returns an assistant's configured model routes ordered by sort.
// Falls back to ModelID when no ai_assistant_models rows exist yet.
func (state *Service) AssistantModels(ctx context.Context, assistant *model.Assistant) ([]model.AssistantModel, error) {
	rows, err := state.Kit.DB().Use[model.AssistantModel]().Where("AssistantID", assistant.ID).OrderBy("Sort").OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		out := make([]model.AssistantModel, 0, len(rows))
		for _, row := range rows {
			out = append(out, *row)
		}
		return out, nil
	}
	var legacy []model.AssistantModel
	if assistant.ModelID != 0 {
		legacy = append(legacy, model.AssistantModel{AssistantID: assistant.ID, ModelID: assistant.ModelID, Sort: 0, Weight: 1, Enabled: true})
	}
	return legacy, nil
}

func (state *Service) recentGlobalUsage(ctx context.Context) map[uint64]int64 {
	now := time.Now()
	state.router.mu.Lock()
	if now.Sub(state.router.usageCache.fetchedAt) < 5*time.Second && state.router.usageCache.counts != nil {
		copied := make(map[uint64]int64, len(state.router.usageCache.counts))
		for k, v := range state.router.usageCache.counts {
			copied[k] = v
		}
		state.router.mu.Unlock()
		return copied
	}
	state.router.mu.Unlock()

	cutoff := now.Add(-15 * time.Minute)
	rows, err := state.Kit.DB().Use[model.Usage]().Where(oro.Field("CreatedAt").Gte(cutoff)).Get(ctx)
	counts := map[uint64]int64{}
	if err == nil {
		for _, row := range rows {
			if row.ModelID == 0 {
				continue
			}
			score := row.TotalTokens
			if score <= 0 {
				score = row.PromptTokens + row.CompletionTokens
			}
			if score <= 0 {
				score = 1
			}
			counts[row.ModelID] += score
		}
	}
	state.router.mu.Lock()
	state.router.usageCache = usageWindowCache{fetchedAt: now, counts: counts}
	state.router.mu.Unlock()
	return counts
}

// ResolveModelRoutes returns ordered executable chat models for an assistant according to its strategy.
// If overrideModelID > 0, that model is placed first (used for session model pin/resume).
func (state *Service) ResolveModelRoutes(ctx context.Context, assistant *model.Assistant, overrideModelID uint64) ([]RouteCandidate, error) {
	if overrideModelID != 0 {
		cm, rec, prov, err := state.ChatModel(ctx, overrideModelID)
		if err != nil {
			return nil, err
		}
		return []RouteCandidate{{ModelID: rec.ID, Model: rec, Provider: prov, ChatModel: cm, Weight: 1}}, nil
	}

	routes, err := state.AssistantModels(ctx, assistant)
	if err != nil {
		return nil, err
	}
	enabled := make([]model.AssistantModel, 0, len(routes))
	for _, r := range routes {
		if r.Enabled && r.ModelID != 0 {
			if r.Weight <= 0 {
				r.Weight = 1
			}
			enabled = append(enabled, r)
		}
	}
	if len(enabled) == 0 {
		return nil, &InputError{Status: http.StatusConflict, Code: "no_model", Message: "The agent has no enabled chat models configured"}
	}

	ordered := state.orderRoutes(ctx, assistant.ID, assistant.ModelStrategy, enabled)
	candidates := make([]RouteCandidate, 0, len(ordered))
	var lastErr error
	for _, route := range ordered {
		cm, rec, prov, err := state.ChatModel(ctx, route.ModelID)
		if err != nil {
			lastErr = err
			continue
		}
		candidates = append(candidates, RouteCandidate{
			ModelID:         rec.ID,
			Model:           rec,
			Provider:        prov,
			ChatModel:       cm,
			Weight:          route.Weight,
			ReasoningEffort: route.ReasoningEffort,
		})
	}
	if len(candidates) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, &InputError{Status: http.StatusConflict, Code: "no_model", Message: "The agent's chat models are unavailable or disabled"}
	}
	return candidates, nil
}

func (state *Service) orderRoutes(ctx context.Context, assistantID uint64, strategy string, routes []model.AssistantModel) []model.AssistantModel {
	if len(routes) <= 1 {
		return routes
	}
	now := time.Now()
	healthy := make([]model.AssistantModel, 0, len(routes))
	cooling := make([]model.AssistantModel, 0, len(routes))
	for _, r := range routes {
		if state.isModelCooling(r.ModelID, now) {
			cooling = append(cooling, r)
		} else {
			healthy = append(healthy, r)
		}
	}
	pool := healthy
	if len(pool) == 0 {
		// All models are cooling down; fall back to full list so calls can still recover.
		pool = cooling
		cooling = nil
	}

	switch strategy {
	case StrategyRoundRobin:
		state.router.mu.Lock()
		offset := state.router.rrCursor[assistantID] % len(pool)
		state.router.rrCursor[assistantID] = (offset + 1) % len(pool)
		state.router.mu.Unlock()
		rotated := make([]model.AssistantModel, 0, len(pool)+len(cooling))
		rotated = append(rotated, pool[offset:]...)
		rotated = append(rotated, pool[:offset]...)
		return append(rotated, cooling...)

	case StrategyLeastUsed:
		usage := state.recentGlobalUsage(ctx)
		sorted := append([]model.AssistantModel(nil), pool...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return usage[sorted[i].ModelID] < usage[sorted[j].ModelID]
		})
		return append(sorted, cooling...)

	case StrategyWeighted:
		chosenIdx := state.pickSmoothWeighted(assistantID, pool)
		ordered := make([]model.AssistantModel, 0, len(pool)+len(cooling))
		ordered = append(ordered, pool[chosenIdx])
		for i, item := range pool {
			if i != chosenIdx {
				ordered = append(ordered, item)
			}
		}
		return append(ordered, cooling...)

	default: // StrategyFailover
		return append(pool, cooling...)
	}
}

func (state *Service) pickSmoothWeighted(assistantID uint64, pool []model.AssistantModel) int {
	state.router.mu.Lock()
	defer state.router.mu.Unlock()
	weights := state.router.smoothWeights[assistantID]
	if weights == nil {
		weights = map[uint64]int{}
		state.router.smoothWeights[assistantID] = weights
	}
	total := 0
	bestIdx := 0
	bestVal := -1 << 30
	for i, item := range pool {
		w := item.Weight
		if w <= 0 {
			w = 1
		}
		total += w
		weights[item.ModelID] += w
		if weights[item.ModelID] > bestVal {
			bestVal = weights[item.ModelID]
			bestIdx = i
		}
	}
	weights[pool[bestIdx].ModelID] -= total
	return bestIdx
}

// ValidModelStrategy reports whether strategy is one of the 4 supported routing modes.
func ValidModelStrategy(strategy string) bool {
	switch strategy {
	case StrategyFailover, StrategyRoundRobin, StrategyLeastUsed, StrategyWeighted:
		return true
	default:
		return false
	}
}
