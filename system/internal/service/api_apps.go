package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

const (
	apiAppCacheTTL         = 60 * time.Second
	apiAppNegativeCacheTTL = 10 * time.Second
	apiAppCacheMaxEntries  = 1024
)

type cachedAPIApp struct {
	app       *aula.APIApp
	expiresAt time.Time
}

type apiAppCacheKey struct {
	partition string
	appKey    string
}

// APIAppService manages system_api_apps and resolves apps for kit.API() with optional local caching.
type APIAppService struct {
	kit       *aula.Kit
	partition aula.PartitionFunc

	mu         sync.RWMutex
	cache      map[apiAppCacheKey]cachedAPIApp
	generation uint64
}

func NewAPIApps(kit *aula.Kit) (*APIAppService, error) {
	svc := &APIAppService{kit: kit, partition: kitPartition(kit)}
	if localAuthCache(kit) {
		svc.cache = make(map[apiAppCacheKey]cachedAPIApp)
	}
	return svc, nil
}

func (s *APIAppService) partitionKey(ctx context.Context) string {
	if s == nil || s.partition == nil {
		return ""
	}
	return s.partition(ctx)
}

// Invalidate evicts appKey across all database partitions (or clears the cache when empty).
func (s *APIAppService) Invalidate(appKey string) {
	if s.cache == nil {
		return
	}
	s.mu.Lock()
	s.generation++
	if appKey == "" {
		clear(s.cache)
	} else {
		for k := range s.cache {
			if k.appKey == appKey {
				delete(s.cache, k)
			}
		}
	}
	s.mu.Unlock()
}

// InvalidatePartition evicts appKey only within partition (or all entries in partition when appKey is empty).
func (s *APIAppService) InvalidatePartition(partition, appKey string) {
	if s.cache == nil {
		return
	}
	s.mu.Lock()
	s.generation++
	if appKey == "" {
		for k := range s.cache {
			if k.partition == partition {
				delete(s.cache, k)
			}
		}
	} else {
		delete(s.cache, apiAppCacheKey{partition: partition, appKey: appKey})
	}
	s.mu.Unlock()
}

func (s *APIAppService) invalidateAfterWrite(ctx context.Context, key string) error {
	if s.cache == nil {
		return nil
	}
	part := s.partitionKey(ctx)
	if tx := oro.TxFromContext(ctx, s.kit.DB()); tx != nil {
		return tx.OnCommit(func() { s.InvalidatePartition(part, key) })
	}
	s.InvalidatePartition(part, key)
	return nil
}

func (s *APIAppService) putCache(key apiAppCacheKey, entry cachedAPIApp, now time.Time, generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A read started before a revocation must never repopulate invalidated credentials.
	if s.cache == nil || s.generation != generation {
		return
	}
	if _, exists := s.cache[key]; exists {
		s.cache[key] = entry
		return
	}
	if len(s.cache) >= apiAppCacheMaxEntries {
		for k, v := range s.cache {
			if !now.Before(v.expiresAt) {
				delete(s.cache, k)
			}
		}
	}
	if len(s.cache) >= apiAppCacheMaxEntries {
		var victimKey apiAppCacheKey
		var victimSet bool
		var victimExp time.Time
		victimNegative := false
		for k, v := range s.cache {
			isNeg := v.app == nil
			if !victimSet || (isNeg && !victimNegative) || (isNeg == victimNegative && v.expiresAt.Before(victimExp)) {
				victimKey = k
				victimSet = true
				victimExp = v.expiresAt
				victimNegative = isNeg
			}
		}
		if victimSet {
			delete(s.cache, victimKey)
		}
	}
	s.cache[key] = entry
}

func cloneAPIApp(value *aula.APIApp) *aula.APIApp {
	if value == nil {
		return nil
	}
	copied := *value
	copied.AllowedOrigins = slices.Clone(value.AllowedOrigins)
	copied.AllowedIPs = slices.Clone(value.AllowedIPs)
	copied.Scopes = slices.Clone(value.Scopes)
	if value.ExpiresAt != nil {
		expiry := *value.ExpiresAt
		copied.ExpiresAt = &expiry
	}
	return &copied
}

// ResolveApp always uses the primary for cache misses. Transactional reads
// must neither consume nor populate the process-local cache.
func (s *APIAppService) ResolveApp(ctx context.Context, appKey string) (*aula.APIApp, error) {
	appKey = strings.TrimSpace(appKey)
	if appKey == "" || s.kit == nil || s.kit.DB() == nil {
		return nil, nil
	}
	cacheable := s.cache != nil && oro.TxFromContext(ctx, s.kit.DB()) == nil
	key := apiAppCacheKey{partition: s.partitionKey(ctx), appKey: appKey}
	var generation uint64
	var now time.Time
	if cacheable {
		now = time.Now()
		s.mu.RLock()
		hit, ok := s.cache[key]
		generation = s.generation
		s.mu.RUnlock()
		if ok && now.Before(hit.expiresAt) {
			return cloneAPIApp(hit.app), nil
		}
	}

	row, err := s.kit.DB().Use[model.APIApp]().UsePrimary().SelectHidden("SecretCiphertext").Where("AppKey", appKey).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		if cacheable {
			s.putCache(key, cachedAPIApp{expiresAt: now.Add(apiAppNegativeCacheTTL)}, now, generation)
		}
		return nil, nil
	}
	plainSecret := strings.TrimSpace(row.SecretCiphertext)
	resolved := &aula.APIApp{
		ID:             row.ID,
		Name:           row.Name,
		AppKey:         row.AppKey,
		Secret:         plainSecret,
		Enabled:        row.Enabled,
		RateLimitRPM:   row.RateLimitRPM,
		AllowedOrigins: parseStringList(row.AllowedOrigins),
		AllowedIPs:     parseStringList(row.AllowedIPs),
		Scopes:         parseStringList(row.Scopes),
		ExpiresAt:      row.ExpiresAt,
	}
	if !cacheable {
		return resolved, nil
	}
	s.putCache(key, cachedAPIApp{app: resolved, expiresAt: now.Add(apiAppCacheTTL)}, now, generation)
	return cloneAPIApp(resolved), nil
}

type APIAppInput struct {
	Name           string  `json:"name"`
	Enabled        *bool   `json:"enabled"`
	RateLimitRPM   *int    `json:"rate_limit_rpm"`
	AllowedOrigins any     `json:"allowed_origins"`
	AllowedIPs     any     `json:"allowed_ips"`
	Scopes         any     `json:"scopes"`
	ExpiresAt      *string `json:"expires_at"`
	Remark         *string `json:"remark"`
}

type APIAppView struct {
	ID             uint64   `json:"id"`
	Name           string   `json:"name"`
	AppKey         string   `json:"app_key"`
	SecretPreview  string   `json:"secret_preview"`
	SecretKey      string   `json:"secret_key,omitempty"`
	Enabled        bool     `json:"enabled"`
	RateLimitRPM   int      `json:"rate_limit_rpm"`
	AllowedOrigins []string `json:"allowed_origins"`
	AllowedIPs     []string `json:"allowed_ips"`
	Scopes         []string `json:"scopes"`
	ExpiresAt      string   `json:"expires_at"`
	Remark         string   `json:"remark"`
	Requests7d     int64    `json:"requests_7d"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

func (s *APIAppService) ToView(row *model.APIApp, reveal bool, requests7d int64) APIAppView {
	plain := strings.TrimSpace(row.SecretCiphertext)
	origins := parseStringList(row.AllowedOrigins)
	if origins == nil {
		origins = []string{}
	}
	ips := parseStringList(row.AllowedIPs)
	if ips == nil {
		ips = []string{}
	}
	scopes := parseStringList(row.Scopes)
	if scopes == nil {
		scopes = []string{}
	}
	view := APIAppView{
		ID:             row.ID,
		Name:           row.Name,
		AppKey:         row.AppKey,
		SecretPreview:  MaskSecret(plain),
		Enabled:        row.Enabled,
		RateLimitRPM:   row.RateLimitRPM,
		AllowedOrigins: origins,
		AllowedIPs:     ips,
		Scopes:         scopes,
		Remark:         row.Remark,
		Requests7d:     requests7d,
		CreatedAt:      row.CreatedAt.Format(time.RFC3339),
		UpdatedAt:      row.UpdatedAt.Format(time.RFC3339),
	}
	if row.ExpiresAt != nil {
		view.ExpiresAt = row.ExpiresAt.Format("2006-01-02")
	}
	if reveal {
		view.SecretKey = plain
	}
	return view
}

type APIAppError struct {
	Status  int
	Message string
}

func (e *APIAppError) Error() string { return e.Message }

func (s *APIAppService) Create(ctx context.Context, input APIAppInput) (APIAppView, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return APIAppView{}, &APIAppError{Status: http.StatusUnprocessableEntity, Message: "Application name is required"}
	}
	appKey, plainSecret, err := GenerateAPIAppCredentials()
	if err != nil {
		return APIAppView{}, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	rpm := 0
	if input.RateLimitRPM != nil && *input.RateLimitRPM > 0 {
		rpm = *input.RateLimitRPM
	}
	expiresAt, err := parseOptionalDate(input.ExpiresAt)
	if err != nil {
		return APIAppView{}, &APIAppError{Status: http.StatusUnprocessableEntity, Message: "Invalid expires_at format (expected YYYY-MM-DD or RFC3339)"}
	}
	remark := ""
	if input.Remark != nil {
		remark = strings.TrimSpace(*input.Remark)
	}
	row := &model.APIApp{
		Name:             name,
		AppKey:           appKey,
		SecretCiphertext: plainSecret,
		Enabled:          enabled,
		RateLimitRPM:     rpm,
		AllowedOrigins:   encodeStringList(normalizeListInput(input.AllowedOrigins)),
		AllowedIPs:       encodeStringList(normalizeListInput(input.AllowedIPs)),
		Scopes:           encodeStringList(normalizeListInput(input.Scopes)),
		ExpiresAt:        expiresAt,
		Remark:           remark,
	}
	if _, err := s.kit.DB().Use[model.APIApp]().Create(ctx, row); err != nil {
		return APIAppView{}, err
	}
	if err := s.invalidateAfterWrite(ctx, appKey); err != nil {
		return APIAppView{}, err
	}
	view := s.ToView(row, true, 0)
	view.SecretKey = plainSecret
	return view, nil
}

func (s *APIAppService) Update(ctx context.Context, id uint64, input APIAppInput) (APIAppView, error) {
	existing, err := s.kit.DB().Use[model.APIApp]().UsePrimary().SelectHidden("SecretCiphertext").Where("ID", id).First(ctx)
	if err != nil {
		return APIAppView{}, err
	}
	if existing == nil {
		return APIAppView{}, &APIAppError{Status: http.StatusNotFound, Message: "API application not found"}
	}
	updates := oro.Map{}
	if name := strings.TrimSpace(input.Name); name != "" {
		updates["Name"] = name
		existing.Name = name
	}
	if input.Enabled != nil {
		updates["Enabled"] = *input.Enabled
		existing.Enabled = *input.Enabled
	}
	if input.RateLimitRPM != nil {
		rpm := max(0, *input.RateLimitRPM)
		updates["RateLimitRPM"] = rpm
		existing.RateLimitRPM = rpm
	}
	if input.AllowedOrigins != nil {
		encoded := encodeStringList(normalizeListInput(input.AllowedOrigins))
		updates["AllowedOrigins"] = encoded
		existing.AllowedOrigins = encoded
	}
	if input.AllowedIPs != nil {
		encoded := encodeStringList(normalizeListInput(input.AllowedIPs))
		updates["AllowedIPs"] = encoded
		existing.AllowedIPs = encoded
	}
	if input.Scopes != nil {
		encoded := encodeStringList(normalizeListInput(input.Scopes))
		updates["Scopes"] = encoded
		existing.Scopes = encoded
	}
	if input.ExpiresAt != nil {
		expiresAt, err := parseOptionalDate(input.ExpiresAt)
		if err != nil {
			return APIAppView{}, &APIAppError{Status: http.StatusUnprocessableEntity, Message: "Invalid expires_at format"}
		}
		updates["ExpiresAt"] = expiresAt
		existing.ExpiresAt = expiresAt
	}
	if input.Remark != nil {
		remark := strings.TrimSpace(*input.Remark)
		updates["Remark"] = remark
		existing.Remark = remark
	}
	if len(updates) > 0 {
		if _, err := s.kit.DB().Use[model.APIApp]().Where("ID", id).Update(ctx, updates); err != nil {
			return APIAppView{}, err
		}
	}
	if err := s.invalidateAfterWrite(ctx, existing.AppKey); err != nil {
		return APIAppView{}, err
	}
	return s.ToView(existing, true, 0), nil
}

func (s *APIAppService) ResetSecret(ctx context.Context, id uint64) (APIAppView, error) {
	existing, err := s.kit.DB().Use[model.APIApp]().UsePrimary().SelectHidden("SecretCiphertext").Where("ID", id).First(ctx)
	if err != nil {
		return APIAppView{}, err
	}
	if existing == nil {
		return APIAppView{}, &APIAppError{Status: http.StatusNotFound, Message: "API application not found"}
	}
	plain, err := GenerateAPISecret()
	if err != nil {
		return APIAppView{}, err
	}
	if _, err := s.kit.DB().Use[model.APIApp]().Where("ID", id).Update(ctx, oro.Map{
		"SecretCiphertext": plain,
	}); err != nil {
		return APIAppView{}, err
	}
	existing.SecretCiphertext = plain
	if err := s.invalidateAfterWrite(ctx, existing.AppKey); err != nil {
		return APIAppView{}, err
	}
	view := s.ToView(existing, true, 0)
	view.SecretKey = plain
	return view, nil
}

func (s *APIAppService) Delete(ctx context.Context, id uint64) error {
	existing, err := s.kit.DB().Use[model.APIApp]().UsePrimary().Where("ID", id).First(ctx)
	if err != nil {
		return err
	}
	if existing == nil {
		return &APIAppError{Status: http.StatusNotFound, Message: "API application not found"}
	}
	if _, err := s.kit.DB().Use[model.APIApp]().Where("ID", id).Delete(ctx); err != nil {
		return err
	}
	return s.invalidateAfterWrite(ctx, existing.AppKey)
}

func (s *APIAppService) Requests7dByApp(ctx context.Context, keys ...string) map[string]int64 {
	counts := make(map[string]int64)
	if len(keys) == 0 || s.kit == nil || s.kit.Stats() == nil {
		return counts
	}
	from := time.Now().AddDate(0, 0, -6).Format("2006-01-02")
	pts, err := s.kit.Stats().QueryDimensions(ctx, aula.StatQuery{
		Domain:      "api",
		Metric:      "request",
		Dim:         "app",
		Granularity: aula.StatDay,
		From:        from,
	}, keys)
	if err != nil {
		return counts
	}
	for _, pt := range pts {
		counts[pt.DimValue] += pt.PV
	}
	return counts
}

type APIStatsSummary struct {
	Days         int              `json:"days"`
	TotalPV      int64            `json:"total_pv"`
	TotalUV      int64            `json:"total_uv"`
	Errors       int64            `json:"errors"`
	RateLimited  int64            `json:"rate_limited"`
	AvgLatencyMs int64            `json:"avg_latency_ms"`
	Daily        []aula.StatPoint `json:"daily"`
	Hourly       []aula.StatPoint `json:"hourly"`
	TopApps      []StatRankItem   `json:"top_apps"`
	TopRoutes    []StatRankItem   `json:"top_routes"`
}

type StatRankItem struct {
	Key          string `json:"key"`
	PV           int64  `json:"pv"`
	UV           int64  `json:"uv"`
	AvgLatencyMs int64  `json:"avg_latency_ms"`
	MaxLatencyMs int64  `json:"max_latency_ms"`
}

func (s *APIAppService) Summary(ctx context.Context, days int) (APIStatsSummary, error) {
	if days <= 0 || days > 90 {
		days = 7
	}
	now := time.Now()
	fromDay := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	fromHour := now.Add(-24 * time.Hour).Format("2006-01-02 15")

	stats := s.kit.Stats()
	daily, err := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "request", Dim: "total", Granularity: aula.StatDay, From: fromDay})
	if err != nil {
		return APIStatsSummary{}, err
	}
	hourly, err := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "request", Dim: "total", Granularity: aula.StatHour, From: fromHour})
	if err != nil {
		return APIStatsSummary{}, err
	}
	errPts, _ := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "error", Dim: "total", Granularity: aula.StatDay, From: fromDay})
	rlPts, _ := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "rate_limited", Dim: "total", Granularity: aula.StatDay, From: fromDay})
	appPts, _ := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "request", Dim: "app", Granularity: aula.StatDay, From: fromDay})
	routePts, _ := stats.Query(ctx, aula.StatQuery{Domain: "api", Metric: "request", Dim: "route", Granularity: aula.StatDay, From: fromDay})

	summary := APIStatsSummary{
		Days:      days,
		Daily:     daily,
		Hourly:    hourly,
		TopApps:   aggregateRank(appPts, 10),
		TopRoutes: aggregateRank(routePts, 10),
	}
	var sumLatency int64
	for _, pt := range daily {
		summary.TotalPV += pt.PV
		summary.TotalUV += pt.UV
		sumLatency += pt.SumValue
	}
	if summary.TotalPV > 0 {
		summary.AvgLatencyMs = sumLatency / summary.TotalPV
	}
	for _, pt := range errPts {
		summary.Errors += pt.PV
	}
	for _, pt := range rlPts {
		summary.RateLimited += pt.PV
	}
	return summary, nil
}

func aggregateRank(points []aula.StatPoint, limit int) []StatRankItem {
	type acc struct {
		pv, uv, sum, max int64
	}
	byKey := make(map[string]*acc)
	for _, pt := range points {
		item, ok := byKey[pt.DimValue]
		if !ok {
			item = &acc{}
			byKey[pt.DimValue] = item
		}
		item.pv += pt.PV
		item.uv += pt.UV
		item.sum += pt.SumValue
		if pt.MaxValue > item.max {
			item.max = pt.MaxValue
		}
	}
	out := make([]StatRankItem, 0, len(byKey))
	for k, v := range byKey {
		avg := int64(0)
		if v.pv > 0 {
			avg = v.sum / v.pv
		}
		out = append(out, StatRankItem{Key: k, PV: v.pv, UV: v.uv, AvgLatencyMs: avg, MaxLatencyMs: v.max})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PV != out[j].PV {
			return out[i].PV > out[j].PV
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func parseStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err == nil {
		return cleanStringSlice(items)
	}
	return cleanStringSlice(strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' }))
}

func normalizeListInput(v any) []string {
	switch val := v.(type) {
	case nil:
		return nil
	case string:
		return parseStringList(val)
	case []string:
		return cleanStringSlice(val)
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return cleanStringSlice(out)
	default:
		return nil
	}
}

func cleanStringSlice(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func encodeStringList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(items)
	return string(data)
}

func parseOptionalDate(raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	text := strings.TrimSpace(*raw)
	if text == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", text); err == nil {
		endOfDay := t.Add(24*time.Hour - time.Second)
		return &endOfDay, nil
	}
	return nil, errors.New("invalid date")
}
