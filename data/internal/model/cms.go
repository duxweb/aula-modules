package model

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/duxweb/oro"
)

type Fields []FieldSchema
type Document map[string]any
type Option struct {
	Label string `json:"label,omitempty"`
	Value any    `json:"value,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

type Validation struct {
	Format  string   `json:"format,omitempty"`
	Pattern string   `json:"pattern,omitempty"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
}

type Relation struct {
	Collection string `json:"collection,omitempty"`
	Resource   string `json:"resource,omitempty"`
	LabelField string `json:"label_field,omitempty"`
	ValueField string `json:"value_field,omitempty"`
}

type Condition struct {
	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
}

type FieldSchema struct {
	// Public option sources are derived from the related collection at request time.
	PublicOptionsResource string        `json:"-"`
	PublicOptionsLabel    string        `json:"-"`
	Key                   string        `json:"key"`
	Label                 string        `json:"label"`
	Type                  string        `json:"type"`
	Group                 string        `json:"group,omitempty"`
	Width                 string        `json:"width,omitempty"`
	Placeholder           string        `json:"placeholder,omitempty"`
	Help                  string        `json:"help,omitempty"`
	Dictionary            string        `json:"dictionary,omitempty"`
	Prefix                string        `json:"prefix,omitempty"`
	Suffix                string        `json:"suffix,omitempty"`
	Accept                string        `json:"accept,omitempty"`
	Required              bool          `json:"required,omitempty"`
	Indexed               bool          `json:"indexed,omitempty"`
	Unique                bool          `json:"unique,omitempty"`
	ListVisible           bool          `json:"list_visible,omitempty"`
	Filterable            bool          `json:"filterable,omitempty"`
	Public                bool          `json:"public,omitempty"`
	Multiple              bool          `json:"multiple,omitempty"`
	Rows                  int           `json:"rows,omitempty"`
	Max                   int           `json:"max,omitempty"`
	Precision             int           `json:"precision,omitempty"`
	Validation            Validation    `json:"validation,omitempty"`
	Options               []Option      `json:"options,omitempty"`
	Relation              *Relation     `json:"relation,omitempty"`
	VisibleWhen           *Condition    `json:"visible_when,omitempty"`
	Subfields             []FieldSchema `json:"subfields,omitempty"`
	Default               any           `json:"default,omitempty"`
	// Roles narrows what a role may do with this field; roles not listed may edit it.
	Roles []FieldRole `json:"roles,omitempty"`
}

// Field modes for FieldRole.
const (
	FieldReadonly = "readonly"
	FieldHidden   = "hidden"
)

type FieldRole struct {
	RoleID uint64 `json:"role_id"`
	Mode   string `json:"mode"`
}

type ListColumn struct {
	Key      string `json:"key,omitempty"`
	Label    string `json:"label,omitempty"`
	Align    string `json:"align,omitempty"`
	Fixed    string `json:"fixed,omitempty"`
	Width    int    `json:"width,omitempty"`
	Visible  *bool  `json:"visible,omitempty"`
	Sortable bool   `json:"sortable,omitempty"`
}

type View struct {
	Key     string         `json:"key,omitempty"`
	Label   string         `json:"label,omitempty"`
	Filters map[string]any `json:"filters,omitempty"`
}

type ListConfig struct {
	Columns      []ListColumn `json:"columns,omitempty"`
	FilterFields []string     `json:"filter_fields,omitempty"`
	SearchFields []string     `json:"search_fields,omitempty"`
	Views        []View       `json:"views,omitempty"`
	DefaultSort  string       `json:"default_sort,omitempty"`
	PageSize     int          `json:"page_size,omitempty"`
	ShowExport   bool         `json:"show_export,omitempty"`
	// RowActions are edit, copy and delete; nil keeps edit and delete.
	RowActions []string `json:"row_actions,omitempty"`
	// BulkActions are delete or a status to set on the selected entries.
	BulkActions []string `json:"bulk_actions,omitempty"`
}

type AccessConfig struct {
	DataScopeEnabled     bool   `json:"data_scope_enabled,omitempty"`
	PublicRead           bool   `json:"public_read,omitempty"`
	PublicSubmit         bool   `json:"public_submit,omitempty"`
	RateLimitPerMin      int    `json:"rate_limit_per_min,omitempty"`
	SubmitSuccessMessage string `json:"submit_success_message,omitempty"`
	// Roles, when present, lists every role that may use the model's entries.
	Roles []RoleAccess `json:"roles,omitempty"`
}

// Entry actions a model grants per role.
const (
	ActionList    = "list"
	ActionCreate  = "create"
	ActionEdit    = "edit"
	ActionDelete  = "delete"
	ActionPublish = "publish"
	ActionExport  = "export"
)

var EntryActions = []string{ActionList, ActionCreate, ActionEdit, ActionDelete, ActionPublish, ActionExport}

// Entry scopes for RoleAccess. Empty keeps the role's own data scope.
const (
	ScopeAll        = "all"
	ScopeDepartment = "department"
	ScopeSelf       = "self"
	ScopePublished  = "published"
)

type RoleAccess struct {
	RoleID  uint64   `json:"role_id"`
	Actions []string `json:"actions,omitempty"`
	Scope   string   `json:"scope,omitempty"`
}

type PublishConfig struct {
	Enabled    bool   `json:"enabled,omitempty"`
	MenuParent string `json:"menu_parent,omitempty"`
	MenuSort   int    `json:"menu_sort,omitempty"`
}

type HooksConfig struct {
	NotifyRoleIDs  []uint64 `json:"notify_role_ids,omitempty"`
	NotifyAdminIDs []uint64 `json:"notify_admin_ids,omitempty"`
	WebhookURL     string   `json:"webhook_url,omitempty"`
}

type CollectionInput struct {
	Name           string        `json:"name"`
	Slug           string        `json:"slug"`
	Kind           string        `json:"kind,omitempty"`
	Icon           string        `json:"icon,omitempty"`
	Description    string        `json:"description,omitempty"`
	TitleField     string        `json:"title_field,omitempty"`
	Fields         Fields        `json:"fields"`
	ListConfig     ListConfig    `json:"list_config,omitempty"`
	Access         AccessConfig  `json:"access,omitempty"`
	Publish        PublishConfig `json:"publish,omitempty"`
	Hooks          HooksConfig   `json:"hooks,omitempty"`
	ReportEnabled  *bool         `json:"report_enabled,omitempty"`
	MentionEnabled *bool         `json:"mention_enabled,omitempty"`
	Enabled        *bool         `json:"enabled,omitempty"`
}

func (CollectionInput) OroEmbeddedFields()      {}
func (c CollectionInput) IsEnabled() bool       { return c.Enabled == nil || *c.Enabled }
func (c CollectionInput) ReportsEnabled() bool  { return c.ReportEnabled == nil || *c.ReportEnabled }
func (c CollectionInput) MentionsEnabled() bool { return c.MentionEnabled != nil && *c.MentionEnabled }

// EntryStatuses returns a fresh list with the default editor status first.
func EntryStatuses(kind string) []string {
	if kind == "form" {
		return []string{"pending", "processed", "ignored"}
	}
	return []string{"published", "draft", "archived"}
}

type Collection struct {
	oro.Model
	CollectionInput
	IndexPending bool `json:"index_pending,omitempty"`
}

func (Collection) Define(s *oro.SchemaBuilder) {
	s.Table("data_collections")
	s.Field("IndexPending").Bool()
	s.Field("Slug").String().Size(96).Unique()
	s.Field("Name").String().Size(128)
	s.Field("Kind").String().Size(16).Default("collection").Index()
	s.Field("Icon").String().Size(64).Default("database")
	s.Field("Description").String().Size(255)
	s.Field("TitleField").String().Size(64)
	for _, n := range []string{"Fields", "ListConfig", "Access", "Publish", "Hooks"} {
		s.Field(n).Text()
	}
	s.Field("Enabled").Bool().Default(true).Index()
	s.Field("ReportEnabled").Bool().Default(true).Index()
	s.Field("MentionEnabled").Bool().Default(false).Index()
}

type Entry struct {
	oro.Model
	CollectionID   uint64     `json:"collection_id"`
	CollectionSlug string     `json:"collection_slug"`
	Status         string     `json:"status"`
	Title          string     `json:"title"`
	Data           Document   `json:"data"`
	OwnerID        uint64     `json:"owner_id,omitempty"`
	DepartmentID   uint64     `json:"department_id,omitempty"`
	Sort           int        `json:"sort"`
	PublishedAt    *time.Time `json:"published_at,omitempty"`
	SubmittedIP    string     `json:"submitted_ip,omitempty"`
	SingletonKey   *uint64    `json:"-"`
}

func (Entry) Define(s *oro.SchemaBuilder) {
	s.Table("data_entries")
	s.Field("CollectionID").UnsignedBigInt().Index()
	s.Field("CollectionSlug").String().Size(96).Index()
	s.Field("Status").String().Size(24).Index()
	s.Field("Title").String().Size(255).Index()
	s.Field("Data").Text()
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("DepartmentID").UnsignedBigInt().Index()
	s.Field("Sort").Int()
	s.Field("PublishedAt").Timestamp().Nullable()
	s.Field("SubmittedIP").String().Size(64)
	s.Field("SingletonKey").UnsignedBigInt().Nullable().Unique()
}

type EntryIndex struct {
	oro.Model
	CollectionID, EntryID uint64
	FieldKey              string
	ValStr                string
	ValNum                *float64
	ValTime               *time.Time
	ValBool               *bool
	// A nullable hash enforces uniqueness only for fields that declare it.
	UniqueValue *string
}

func (EntryIndex) Define(s *oro.SchemaBuilder) {
	s.Table("data_entry_indexes")
	s.Field("CollectionID").UnsignedBigInt().Index()
	s.Field("EntryID").UnsignedBigInt().Index()
	s.Field("FieldKey").String().Size(64)
	s.Field("ValStr").String().Size(255)
	s.Field("ValNum").Double().Nullable()
	s.Field("ValTime").Timestamp().Nullable()
	s.Field("ValBool").Bool().Nullable()
	s.Field("UniqueValue").String().Size(64).Nullable().Unique()
	for _, field := range []string{"ValStr", "ValNum", "ValTime", "ValBool"} {
		s.Index("data_idx_"+field, "CollectionID", "FieldKey", field)
	}
}
func encoded(v any) (driver.Value, error)            { raw, err := json.Marshal(v); return string(raw), err }
func (v Fields) Value() (driver.Value, error)        { return encoded(v) }
func (v ListConfig) Value() (driver.Value, error)    { return encoded(v) }
func (v AccessConfig) Value() (driver.Value, error)  { return encoded(v) }
func (v PublishConfig) Value() (driver.Value, error) { return encoded(v) }
func (v HooksConfig) Value() (driver.Value, error)   { return encoded(v) }
func (v Document) Value() (driver.Value, error)      { return encoded(v) }
