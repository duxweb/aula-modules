package cmsservice

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/lock"
)

// AllowSubmission uses the application cache and distributed locker so simultaneous requests share a sliding window.
func (s *Service) AllowSubmission(ctx context.Context, col *model.Collection, ip string) error {
	limit := col.Access.RateLimitPerMin
	if limit <= 0 {
		limit = 10
	}
	return s.allowRate(ctx, col, ip, "submissions", limit, "Too many submissions. Try again in one minute.")
}

// AllowUpload rate-limits public attachment uploads independently from form submissions.
func (s *Service) AllowUpload(ctx context.Context, col *model.Collection, ip string) error {
	base := col.Access.RateLimitPerMin
	if base <= 0 {
		base = 10
	}
	limit := max(base*5, 30)
	return s.allowRate(ctx, col, ip, "uploads", limit, "Too many uploads. Try again in one minute.")
}

func (s *Service) allowRate(ctx context.Context, col *model.Collection, ip, bucket string, limit int, message string) error {
	key := fmt.Sprintf("cms:%s:%d:%x", bucket, col.ID, sha256.Sum256([]byte(ip)))
	store, err := s.Kit.Cache().Of[[]int64]("")
	if err != nil {
		return err
	}
	return s.Kit.Locker().With(ctx, key, func(ctx context.Context) error {
		now := time.Now()
		prior, _, err := store.Get(ctx, key)
		if err != nil {
			return err
		}
		prior = slices.DeleteFunc(prior, func(ms int64) bool { return ms <= now.Add(-time.Minute).UnixMilli() })
		if len(prior) >= limit {
			return &aula.HTTPError{Status: 429, Code: "rate_limited", Message: message}
		}
		return store.Set(ctx, key, append(prior, now.UnixMilli()), time.Minute)
	}, lock.Wait(3*time.Second))
}
