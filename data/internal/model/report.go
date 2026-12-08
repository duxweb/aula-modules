package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/oro"
)

type ColumnConfig struct {
	Key            string `json:"key"`
	Kind           string `json:"kind,omitempty"`
	Field          string `json:"field,omitempty"`
	Label          string `json:"label,omitempty"`
	Formula        string `json:"formula,omitempty"`
	Format         string `json:"format,omitempty"`
	Align          string `json:"align,omitempty"`
	Visible        *bool  `json:"visible,omitempty"`
	Sortable       bool   `json:"sortable,omitempty"`
	SummaryOp      string `json:"summary_op,omitempty"`
	SummaryFormula string `json:"summary_formula,omitempty"`
	DrillLink      string `json:"drill_link,omitempty"`
}

type ViewTabConfig struct {
	Key     string              `json:"key"`
	Label   string              `json:"label"`
	Filters []aula.ReportFilter `json:"filters,omitempty"`
}

type SummaryConfig struct {
	GroupBy         []string                `json:"group_by,omitempty"`
	TimeBucket      string                  `json:"time_bucket,omitempty"`
	Metrics         []aula.ReportMetricSpec `json:"metrics,omitempty"`
	SummaryFormulas []ColumnConfig          `json:"summary_formulas,omitempty"`
}

type ChartConfig struct {
	Enabled   bool     `json:"enabled,omitempty"`
	Type      string   `json:"type,omitempty"`
	XField    string   `json:"x_field,omitempty"`
	YFields   []string `json:"y_fields,omitempty"`
	ShowTable *bool    `json:"show_table,omitempty"`
}

type RefreshConfig struct {
	Mode            string `json:"mode,omitempty"`
	CacheTTLSec     int    `json:"cache_ttl_sec,omitempty"`
	CronExpr        string `json:"cron_expr,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	RetainSnapshots int    `json:"retain_snapshots,omitempty"`
}

type ReportPublishConfig struct {
	Enabled    bool   `json:"enabled,omitempty"`
	MenuParent string `json:"menu_parent,omitempty"`
	MenuSort   int    `json:"menu_sort,omitempty"`
}

type Columns []ColumnConfig
type Filters []aula.ReportFilter
type Names []string
type Views []ViewTabConfig
type IDs []uint64

type Definition struct {
	Name           string              `json:"name"`
	Slug           string              `json:"slug"`
	Category       string              `json:"category,omitempty"`
	DatasetKey     string              `json:"dataset_key"`
	Joins          Names               `json:"joins,omitempty"`
	Mode           string              `json:"mode,omitempty"`
	Description    string              `json:"description,omitempty"`
	Icon           string              `json:"icon,omitempty"`
	Columns        Columns             `json:"columns,omitempty"`
	Filters        Filters             `json:"filters,omitempty"`
	FilterMode     string              `json:"filter_mode,omitempty"`
	RuntimeFilters Names               `json:"runtime_filters,omitempty"`
	Views          Views               `json:"views,omitempty"`
	Summary        SummaryConfig       `json:"summary,omitempty"`
	Chart          ChartConfig         `json:"chart,omitempty"`
	Refresh        RefreshConfig       `json:"refresh,omitempty"`
	Visibility     string              `json:"visibility,omitempty"`
	RoleIDs        IDs                 `json:"role_ids,omitempty"`
	Publish        ReportPublishConfig `json:"publish,omitempty"`
	Enabled        *bool               `json:"enabled,omitempty"`
}

func (Definition) OroEmbeddedFields() {}

func (d Definition) IsEnabled() bool { return d.Enabled == nil || *d.Enabled }

type Report struct {
	LastScheduledAt *time.Time `json:"-"`
	oro.Model
	Definition
	OwnerID uint64 `json:"owner_id"`
}

func (Report) Define(s *oro.SchemaBuilder) {
	s.Table("data_reports")
	s.Field("LastScheduledAt").Timestamp().Nullable()
	s.Field("Name").String().Size(128)
	s.Field("Slug").String().Size(96).Unique()
	s.Field("Category").String().Size(64).Index()
	s.Field("DatasetKey").String().Size(128).Index()
	s.Field("Mode").String().Size(16)
	s.Field("Description").String().Size(255)
	s.Field("Icon").String().Size(64)
	for _, name := range []string{"Columns", "Joins", "Filters", "RuntimeFilters", "Views", "Summary", "Chart", "Refresh", "RoleIDs", "Publish"} {
		s.Field(name).Text()
	}
	s.Field("FilterMode").String().Size(8)
	s.Field("Visibility").String().Size(16)
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("Enabled").Bool().Index()
}

type ReportSnapshot struct {
	ActorID uint64 `json:"-"`
	oro.Model
	ReportID    uint64          `json:"report_id"`
	ScopeKey    string          `json:"-"`
	Revision    string          `json:"-"`
	Trigger     string          `json:"trigger"`
	Status      string          `json:"status"`
	RowCount    int64           `json:"row_count"`
	Payload     json.RawMessage `json:"-"`
	Error       string          `json:"error,omitempty"`
	DurationMs  int64           `json:"duration_ms"`
	GeneratedAt time.Time       `json:"generated_at"`
}

func (ReportSnapshot) Define(s *oro.SchemaBuilder) {
	s.Table("data_report_snapshots")
	s.Field("ActorID").UnsignedBigInt().Index()
	s.Field("ReportID").UnsignedBigInt().Index()
	s.Field("ScopeKey").String().Size(64).Index()
	s.Field("Revision").String().Size(64)
	s.Field("Trigger").String().Size(16)
	s.Field("Status").String().Size(16).Index()
	s.Field("RowCount").BigInt()
	s.Field("Payload").JSON().Nullable()
	s.Field("Error").Text()
	s.Field("DurationMs").BigInt()
	s.Field("GeneratedAt").Timestamp().Index()
}

type ReportExport struct {
	oro.Model
	ReportID      uint64    `json:"report_id"`
	ReportName    string    `json:"report_name"`
	DatasetKey    string    `json:"dataset_key"`
	Format        string    `json:"format"`
	QuerySnapshot string    `json:"-"`
	ScopeKey      string    `json:"-"`
	Status        string    `json:"status"`
	RowCount      int64     `json:"row_count"`
	FilePath      string    `json:"-"`
	FileSize      int64     `json:"file_size"`
	Error         string    `json:"error,omitempty"`
	DurationMs    int64     `json:"duration_ms"`
	QueueJobID    string    `json:"queue_job_id,omitempty"`
	OwnerID       uint64    `json:"owner_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func (ReportExport) Define(s *oro.SchemaBuilder) {
	s.Table("data_report_exports")
	s.Field("ReportID").UnsignedBigInt().Index()
	s.Field("ReportName").String().Size(128)
	s.Field("DatasetKey").String().Size(128).Index()
	s.Field("Format").String().Size(16)
	s.Field("ScopeKey").String().Size(64)
	s.Field("QuerySnapshot").Text()
	s.Field("Status").String().Size(16).Index()
	s.Field("RowCount").BigInt()
	s.Field("FilePath").String().Size(512)
	s.Field("FileSize").BigInt()
	s.Field("Error").Text()
	s.Field("DurationMs").BigInt()
	s.Field("QueueJobID").String().Size(128)
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("ExpiresAt").Timestamp().Index()
}

func (v Columns) Value() (driver.Value, error) { return encoded(v) }

func (v Filters) Value() (driver.Value, error) { return encoded(v) }

func (v Names) Value() (driver.Value, error) { return encoded(v) }

func (v Views) Value() (driver.Value, error) { return encoded(v) }

func (v IDs) Value() (driver.Value, error) { return encoded(v) }

func (v SummaryConfig) Value() (driver.Value, error) { return encoded(v) }

func (v ChartConfig) Value() (driver.Value, error) { return encoded(v) }

func (v RefreshConfig) Value() (driver.Value, error) { return encoded(v) }

func (v ReportPublishConfig) Value() (driver.Value, error) { return encoded(v) }
