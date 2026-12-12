package model

import (
	"time"

	"github.com/duxweb/oro"
)

// APIApp stores an authorized client/external application for universal /api access.
type APIApp struct {
	oro.Model
	Name             string     `json:"name"`
	AppKey           string     `json:"app_key"`
	SecretCiphertext string     `json:"-" oro:"hidden"`
	Enabled          bool       `json:"enabled"`
	RateLimitRPM     int        `json:"rate_limit_rpm"`
	AllowedOrigins   string     `json:"allowed_origins"`
	AllowedIPs       string     `json:"allowed_ips"`
	Scopes           string     `json:"scopes"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	Remark           string     `json:"remark"`
}

func (APIApp) Define(s *oro.SchemaBuilder) {
	s.Table("system_api_apps")
	s.Field("Name").String().Size(128)
	s.Field("AppKey").String().Size(64).Unique()
	s.Field("SecretCiphertext").Text().Hidden()
	s.Field("Enabled").Bool().Default(true)
	s.Field("RateLimitRPM").Int().Default(0)
	s.Field("AllowedOrigins").Text()
	s.Field("AllowedIPs").Text()
	s.Field("Scopes").Text()
	s.Field("ExpiresAt").Nullable()
	s.Field("Remark").String().Size(255)
}

// StatBucket stores aggregated multi-domain, multi-dimensional statistics (day/hour buckets).
type StatBucket struct {
	oro.Model
	Domain       string `json:"domain"`
	Metric       string `json:"metric"`
	Dim          string `json:"dim"`
	DimValue     string `json:"dim_value"`
	Granularity  string `json:"granularity"`
	Bucket       string `json:"bucket"`
	PV           int64  `json:"pv"`
	UV           int64  `json:"uv"`
	SumValue     int64  `json:"sum_value"`
	MinValue     int64  `json:"min_value"`
	MaxValue     int64  `json:"max_value"`
	ValuePresent bool   `json:"-"`
}

func (StatBucket) Define(s *oro.SchemaBuilder) {
	s.Table("system_stats")
	s.Field("Domain").String().Size(64)
	s.Field("Metric").String().Size(64)
	s.Field("Dim").String().Size(64)
	s.Field("DimValue").String().Size(191)
	s.Field("Granularity").String().Size(16)
	s.Field("Bucket").String().Size(32)
	s.Field("PV").BigInt().Default(0)
	s.Field("UV").BigInt().Default(0)
	s.Field("SumValue").BigInt().Default(0)
	s.Field("MinValue").BigInt().Default(0)
	s.Field("MaxValue").BigInt().Default(0)
	s.Field("ValuePresent").Bool().Default(false)
	s.Unique("system_stats_unique", "Domain", "Metric", "Dim", "DimValue", "Granularity", "Bucket")
	s.Index("system_stats_query", "Domain", "Metric", "Dim", "Granularity", "Bucket")
}
