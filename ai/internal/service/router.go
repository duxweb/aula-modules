package service

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/duxweb/aula"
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

type modelRouterState struct {
	mu            sync.Mutex
	health        map[uint64]*modelHealth
	rrCursor      map[uint64]int
	smoothWeights map[uint64]map[uint64]int
	usageCache    *aula.Cache[string, map[uint64]int64]
}

func newModelRouterState() *modelRouterState {
	return &modelRouterState{
		health:        map[uint64]*modelHealth{},
		rrCursor:      map[uint64]int{},
		smoothWeights: map[uint64]map[uint64]int{},
		usageCache:    aula.NewCache[string, map[uint64]int64](4, 5*time.Second),
	}
}

const routerHealthSweepThreshold = 256

// ResetAssistantRouter removes per-assistant routing state (round-robin cursor
// and smooth weighted counters) when an assistant is updated or deleted.
func (state *Service) ResetAssistantRouter(assistantID uint64) {
	if state.router == nil || assistantID == 0 {
		return
	}
	state.router.mu.Lock()
	delete(state.router.rrCursor, assistantID)
	delete(state.router.smoothWeights, assistantID)
	state.router.mu.Unlock()
}

// ResetModelRouter removes per-model health and smooth weight entries when a
// model is deleted.
func (state *Service) ResetModelRouter(modelID uint64) {
	if state.router == nil || modelID == 0 {
		return
	}
	state.router.mu.Lock()
	delete(state.router.health, modelID)
	for assistantID, weights := range state.router.smoothWeights {
		delete(weights, modelID)
		if len(weights) == 0 {
			delete(state.router.smoothWeights, assistantID)
		}
	}
	state.router.mu.Unlock()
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
	if len(state.router.health) > routerHealthSweepThreshold {
		for id, existing := range state.router.health {
			if existing == nil || !now.Before(existing.cooldownUntil) {
				delete(state.router.health, id)
			}
		}
	}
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
	if entry == nil {
		return false
	}
	if !now.Before(entry.cooldownUntil) {
		delete(state.router.health, modelID)
		return false
	}
	return true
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
	counts, _ := state.router.usageCache.GetOrLoad(ctx, "recent_global_usage", func(ctx context.Context) (map[uint64]int64, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()

		cutoff := time.Now().Add(-15 * time.Minute)
		counts := map[uint64]int64{}
		rows, err := state.Kit.DB().Table("ai_usage").
			Select(
				"model_id",
				oro.Raw("SUM(CASE WHEN total_tokens > 0 THEN total_tokens WHEN prompt_tokens + completion_tokens > 0 THEN prompt_tokens + completion_tokens ELSE 1 END) AS score"),
			).
			Where(oro.Field("created_at").Gte(cutoff)).
			Where(oro.Field("model_id").Gt(0)).
			GroupBy("model_id").
			Get(fetchCtx)
		if err == nil {
			for _, row := range rows {
				modelID := parseUint64Any(row["model_id"])
				if modelID == 0 {
					continue
				}
				score := parseInt64Any(row["score"])
				if score > 0 {
					counts[modelID] = score
				}
			}
		}
		return counts, nil
	})
	if counts != nil {
		return cloneUsageCounts(counts)
	}
	return map[uint64]int64{}
}

func cloneUsageCounts(src map[uint64]int64) map[uint64]int64 {
	copied := make(map[uint64]int64, len(src))
	for k, v := range src {
		copied[k] = v
	}
	return copied
}

func parseUint64Any(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		if n > 0 {
			return uint64(n)
		}
	case int:
		if n > 0 {
			return uint64(n)
		}
	case float64:
		if n > 0 {
			return uint64(n)
		}
	case []byte:
		if parsed, err := strconv.ParseUint(string(n), 10, 64); err == nil {
			return parsed
		}
	case string:
		if parsed, err := strconv.ParseUint(n, 10, 64); err == nil {
			return parsed
		}
	}
	return 0
}

func parseInt64Any(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case uint64:
		return int64(n)
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case []byte:
		if parsed, err := strconv.ParseInt(string(n), 10, 64); err == nil {
			return parsed
		}
		if parsed, err := strconv.ParseFloat(string(n), 64); err == nil {
			return int64(parsed)
		}
	case string:
		if parsed, err := strconv.ParseInt(n, 10, 64); err == nil {
			return parsed
		}
		if parsed, err := strconv.ParseFloat(n, 64); err == nil {
			return int64(parsed)
		}
	}
	return 0
}

// EnsureCandidateChatModel lazily initializes a failover candidate's ChatModel client on demand.
func (state *Service) EnsureCandidateChatModel(ctx context.Context, candidate *RouteCandidate) (einomodel.ToolCallingChatModel, error) {
	if candidate == nil || candidate.ModelID == 0 {
		return nil, &InputError{Status: http.StatusConflict, Code: "no_model", Message: "The agent's chat model is missing or disabled"}
	}
	if candidate.ChatModel != nil {
		return candidate.ChatModel, nil
	}
	cm, rec, prov, err := state.ChatModel(ctx, candidate.ModelID)
	if err != nil {
		return nil, err
	}
	candidate.ChatModel = cm
	candidate.Model = rec
	candidate.Provider = prov
	return cm, nil
}

// ResolveModelRoutes returns ordered chat model candidates for an assistant according to its strategy.
// Only the primary candidate's ChatModel client is initialized upfront; failover backups retain
// resolved Model/Provider metadata and lazily initialize their ChatModel client via EnsureCandidateChatModel
// only if primary execution fails.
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

	// Batch-load model and provider metadata upfront without instantiating backup ChatModel clients.
	modelIDs := make([]any, 0, len(ordered))
	seenModel := make(map[uint64]bool, len(ordered))
	for _, r := range ordered {
		if !seenModel[r.ModelID] {
			seenModel[r.ModelID] = true
			modelIDs = append(modelIDs, r.ModelID)
		}
	}
	modelRows, err := state.Kit.DB().Use[model.Model]().Where(oro.Field("ID").In(modelIDs...)).Get(ctx)
	if err != nil {
		return nil, err
	}
	modelsByID := make(map[uint64]*model.Model, len(modelRows))
	providerIDs := make([]any, 0, len(modelRows))
	seenProv := make(map[uint64]bool, len(modelRows))
	for _, rec := range modelRows {
		if rec == nil || !rec.Enabled || rec.Kind != "chat" {
			continue
		}
		modelsByID[rec.ID] = rec
		if rec.ProviderID != 0 && !seenProv[rec.ProviderID] {
			seenProv[rec.ProviderID] = true
			providerIDs = append(providerIDs, rec.ProviderID)
		}
	}
	providersByID := make(map[uint64]*model.Provider, len(providerIDs))
	if len(providerIDs) > 0 {
		provRows, err := state.Kit.DB().Use[model.Provider]().Where(oro.Field("ID").In(providerIDs...)).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, prov := range provRows {
			if prov != nil && prov.Enabled {
				providersByID[prov.ID] = prov
			}
		}
	}

	candidates := make([]RouteCandidate, 0, len(ordered))
	var lastErr error
	for _, route := range ordered {
		rec := modelsByID[route.ModelID]
		if rec == nil {
			lastErr = &InputError{Status: http.StatusConflict, Code: "no_model", Message: "The agent's chat model is missing or disabled"}
			continue
		}
		prov := providersByID[rec.ProviderID]
		if prov == nil {
			lastErr = &InputError{Status: http.StatusConflict, Code: "provider_disabled", Message: "The model provider is disabled"}
			continue
		}
		if len(candidates) == 0 {
			cm, loadedModel, loadedProv, err := state.ChatModel(ctx, route.ModelID)
			if err != nil {
				lastErr = err
				continue
			}
			candidates = append(candidates, RouteCandidate{
				ModelID:         loadedModel.ID,
				Model:           loadedModel,
				Provider:        loadedProv,
				ChatModel:       cm,
				Weight:          route.Weight,
				ReasoningEffort: route.ReasoningEffort,
			})
			continue
		}
		candidates = append(candidates, RouteCandidate{
			ModelID:         rec.ID,
			Model:           rec,
			Provider:        prov,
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
	if len(weights) > len(pool) {
		active := make(map[uint64]struct{}, len(pool))
		for _, item := range pool {
			active[item.ModelID] = struct{}{}
		}
		for id := range weights {
			if _, ok := active[id]; !ok {
				delete(weights, id)
			}
		}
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
