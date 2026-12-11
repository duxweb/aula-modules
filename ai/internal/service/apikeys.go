package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

const apiKeyPrefix = "aula_sk_"

// GenerateAPIKey creates a new external API key with its prefix, SHA-256 hash, and stored secret value.
func (state *Service) GenerateAPIKey() (plain, prefix, hash, ciphertext string, err error) {
	var raw [24]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return "", "", "", "", err
	}
	plain = apiKeyPrefix + hex.EncodeToString(raw[:])
	prefix = plain[:14] + "..." + plain[len(plain)-4:]
	sum := sha256.Sum256([]byte(plain))
	hash = hex.EncodeToString(sum[:])
	return plain, prefix, hash, plain, nil
}

// DecryptAPIKey reveals a stored API key for authorized editors.
func (state *Service) DecryptAPIKey(ciphertext string) string {
	return strings.TrimSpace(ciphertext)
}

// ExternalAuth holds the resolved external caller and optional API key record.
type ExternalAuth struct {
	Caller aula.Caller
	APIKey *model.APIKey
}

// ResolveExternalAuth authenticates an external API request either via an aula_sk_ API key
// (with optional X-Aula-User-Id / X-Aula-User-Meta) or via the pluggable ai.caller.resolve contract.
func (state *Service) ResolveExternalAuth(ctx context.Context, req *http.Request, requiredScope string) (*ExternalAuth, error) {
	if !state.ExternalAPIEnabled(ctx) {
		return nil, &InputError{Status: http.StatusForbidden, Code: "external_api_disabled", Message: "External AI API is disabled"}
	}
	authHeader := strings.TrimSpace(req.Header.Get("Authorization"))
	token := ""
	if len(authHeader) >= 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		token = strings.TrimSpace(authHeader[7:])
	}

	if strings.HasPrefix(token, apiKeyPrefix) {
		return state.resolveAPIKeyAuth(ctx, req, token, requiredScope)
	}

	// Delegate non-API-key credentials to a user-center module if one handles ai.caller.resolve.
	headers := map[string]string{}
	for k, vals := range req.Header {
		if len(vals) > 0 {
			headers[strings.ToLower(k)] = vals[0]
		}
	}
	resolved, err := aula.Request(ctx, state.Kit, aiContract.ResolveCaller, aiContract.ResolveCallerInput{
		Authorization: authHeader,
		Headers:       headers,
		Scope:         requiredScope,
	})
	if err == nil && resolved.Matched {
		caller := resolved.Caller
		if caller.Kind == "" {
			caller.Kind = aula.CallerUser
		}
		if caller.UID == "" {
			return nil, &InputError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Resolved user caller has no UID"}
		}
		return &ExternalAuth{Caller: caller}, nil
	}
	if err != nil && !errors.Is(err, aula.ErrNoHandler) {
		return nil, &InputError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: err.Error()}
	}
	return nil, &InputError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Valid API key or user credentials required"}
}

func (state *Service) resolveAPIKeyAuth(ctx context.Context, req *http.Request, token, requiredScope string) (*ExternalAuth, error) {
	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])
	key, err := state.Kit.DB().Use[model.APIKey]().UsePrimary().Where("KeyHash", hash).First(ctx)
	if err != nil {
		return nil, err
	}
	if key == nil || !key.Enabled {
		return nil, &InputError{Status: http.StatusUnauthorized, Code: "invalid_api_key", Message: "API key is invalid or disabled"}
	}
	now := time.Now().UTC()
	if key.ExpiresAt != nil && key.ExpiresAt.Before(now) {
		return nil, &InputError{Status: http.StatusUnauthorized, Code: "expired_api_key", Message: "API key has expired"}
	}
	scopes := decodeStringList(key.Scopes)
	if requiredScope != "" && len(scopes) > 0 && !slices.Contains(scopes, requiredScope) {
		return nil, &InputError{Status: http.StatusForbidden, Code: "scope_denied", Message: "API key does not allow this protocol scope"}
	}
	rpm := key.RPMLimit
	if rpm <= 0 {
		rpm = state.DefaultRPMLimit(ctx)
	}
	if rpm > 0 && state.rpm != nil && !state.rpm.allow(key.ID, rpm, now) {
		return nil, &InputError{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "API key rate limit exceeded"}
	}
	if key.TotalTokenLimit > 0 && key.UsedTokens >= key.TotalTokenLimit {
		return nil, &InputError{Status: http.StatusTooManyRequests, Code: "quota_exceeded", Message: "API key total token quota exceeded"}
	}
	if key.DailyTokenLimit > 0 {
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		ownerKey := apiKeyOwnerID(key.ID)
		var today int64
		if state.rpm != nil {
			today = state.rpm.dailyUsed(key.ID, now)
		}
		sumDec, err := state.Kit.DB().Use[model.Usage]().
			Where(oro.Or(oro.Field("APIKeyID").Eq(key.ID), oro.Field("OwnerID").Eq(ownerKey))).
			Where(oro.Field("CreatedAt").Gte(dayStart)).
			Sum(ctx, "TotalTokens")
		if err == nil {
			raw := strings.SplitN(string(sumDec), ".", 2)[0]
			if dbToday, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && dbToday > today {
				today = dbToday
			}
		}
		if today >= key.DailyTokenLimit {
			return nil, &InputError{Status: http.StatusTooManyRequests, Code: "daily_quota_exceeded", Message: "API key daily token quota exceeded"}
		}
	}

	caller := aula.Caller{
		Kind:  aula.CallerAPIKey,
		UID:   apiKeyOwnerID(key.ID),
		Extra: map[string]any{"api_key_id": key.ID, "api_key_name": key.Name},
	}
	if uid := strings.TrimSpace(req.Header.Get("X-Aula-User-Id")); uid != "" {
		caller.Kind = aula.CallerUser
		caller.UID = uid
	}
	if rawMeta := strings.TrimSpace(req.Header.Get("X-Aula-User-Meta")); rawMeta != "" {
		var meta map[string]any
		if json.Unmarshal([]byte(rawMeta), &meta) == nil {
			for k, v := range meta {
				caller.Extra[k] = v
			}
		}
	}
	return &ExternalAuth{Caller: caller, APIKey: key}, nil
}

// CanAccessAssistant checks whether an external auth context is allowed to invoke assistant.
func (auth *ExternalAuth) CanAccessAssistant(assistant *model.Assistant) bool {
	if assistant == nil || !assistant.Enabled {
		return false
	}
	if auth.APIKey == nil {
		// Direct user-center callers can only invoke user-type assistants.
		return assistant.Type == "user"
	}
	if assistant.Type != "user" && !auth.APIKey.AllowAdminAssistants {
		return false
	}
	allowed := decodeUint64List(auth.APIKey.AssistantIDs)
	if len(allowed) == 0 {
		return true
	}
	return slices.Contains(allowed, assistant.ID)
}

// RecordAPIKeyUsage updates UsedTokens, daily in-memory quota counter, and LastUsedAt for an API key.
func (state *Service) RecordAPIKeyUsage(ctx context.Context, key *model.APIKey, tokens int64) {
	if key == nil {
		return
	}
	now := time.Now().UTC()
	if state.rpm != nil {
		state.rpm.mu.Lock()
		state.rpm.addDailyLocked(key.ID, tokens, now)
		state.rpm.mu.Unlock()
	}
	db := state.Kit.DB()
	table := db.TableName("ai_api_keys")
	_, _ = db.Raw("UPDATE "+table+" SET used_tokens = used_tokens + ?, last_used_at = ? WHERE id = ?", tokens, now, key.ID).Exec(ctx)
}

func apiKeyOwnerID(id uint64) string {
	return "apikey:" + strconv.FormatUint(id, 10)
}

type dailyBucket struct {
	day    string
	tokens int64
}

const rpmSweepThreshold = 256

type rpmLimiter struct {
	mu      sync.Mutex
	buckets map[uint64][]time.Time
	daily   map[uint64]dailyBucket
}

func newRPMLimiter() *rpmLimiter {
	return &rpmLimiter{
		buckets: map[uint64][]time.Time{},
		daily:   map[uint64]dailyBucket{},
	}
}

func (l *rpmLimiter) sweepLocked(now time.Time) {
	if len(l.buckets) > rpmSweepThreshold {
		cutoff := now.Add(-time.Minute)
		for id, entries := range l.buckets {
			if len(entries) == 0 || !entries[len(entries)-1].After(cutoff) {
				delete(l.buckets, id)
			}
		}
	}
	if len(l.daily) > rpmSweepThreshold {
		day := now.UTC().Format("2006-01-02")
		for id, bucket := range l.daily {
			if bucket.day != day {
				delete(l.daily, id)
			}
		}
	}
}

func (l *rpmLimiter) dailyUsed(keyID uint64, now time.Time) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	day := now.UTC().Format("2006-01-02")
	bucket, ok := l.daily[keyID]
	if !ok {
		return 0
	}
	if bucket.day != day {
		delete(l.daily, keyID)
		return 0
	}
	return bucket.tokens
}

func (l *rpmLimiter) addDailyLocked(keyID uint64, tokens int64, now time.Time) {
	if tokens <= 0 {
		return
	}
	l.sweepLocked(now)
	day := now.UTC().Format("2006-01-02")
	bucket := l.daily[keyID]
	if bucket.day != day {
		bucket = dailyBucket{day: day}
	}
	bucket.tokens += tokens
	l.daily[keyID] = bucket
}

func (l *rpmLimiter) allow(keyID uint64, limit int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweepLocked(now)
	cutoff := now.Add(-time.Minute)
	entries := l.buckets[keyID]
	kept := entries[:0]
	for _, ts := range entries {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) > 0 && cap(kept) > 64 && cap(kept) > len(kept)*2 {
		shrunk := make([]time.Time, len(kept))
		copy(shrunk, kept)
		kept = shrunk
	}
	if len(kept) >= limit {
		if len(kept) == 0 {
			delete(l.buckets, keyID)
		} else {
			l.buckets[keyID] = kept
		}
		return false
	}
	l.buckets[keyID] = append(kept, now)
	return true
}
