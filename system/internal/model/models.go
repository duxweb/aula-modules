package model

import (
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/extensions/translation"
)

type Administrator struct {
	oro.Model
	Username string `json:"username"`
	Name     string `json:"name"`
	// Avatar is an image URL or the JSON of a drawn face; empty draws one from the name.
	Avatar       string `json:"avatar"`
	PasswordHash string `json:"-"`
	RoleID       uint64 `json:"role_id,omitzero"`
	DepartmentID uint64 `json:"department_id,omitzero"`
	Enabled      bool   `json:"enabled"`
	Superuser    bool   `json:"superuser"`
}

func (Administrator) Define(s *oro.SchemaBuilder) {
	s.Table("system_administrators")
	s.Field("Username").String().Size(128).Unique()
	s.Field("Name").String().Size(128)
	s.Field("Avatar").String().Size(2048).Default("")
	s.Field("PasswordHash").String().Size(128).Hidden()
	s.Field("RoleID").UnsignedBigInt().Default(0).Index()
	s.Field("DepartmentID").UnsignedBigInt().Default(0).Index()
	s.Field("Enabled").Bool().Default(true)
	s.Field("Superuser").Bool().Default(false)
}

type Role struct {
	oro.Model
	Name        string      `json:"name"`
	Permissions string      `json:"permissions"`
	DataScopes  oro.JSONRaw `json:"-"`
}

func (Role) Define(s *oro.SchemaBuilder) {
	s.Table("system_roles")
	s.Field("Name").String().Size(128)
	s.Field("Permissions").Text()
	s.Field("DataScopes").JSON().Nullable()
}

type Department struct {
	oro.Model
	Name     string `json:"name"`
	ParentID uint64 `json:"parent_id,omitzero"`
	Sort     int    `json:"sort"`
}

func (Department) Define(s *oro.SchemaBuilder) {
	s.Table("system_departments")
	s.Field("Name").String().Size(128)
	s.Field("ParentID").UnsignedBigInt().Default(0).Index()
	s.Field("Sort").Int().Default(0)
}

type Setting struct {
	oro.Model
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (Setting) Define(s *oro.SchemaBuilder) {
	s.Table("system_settings")
	s.Field("Key").String().Size(191).Unique()
	s.Field("Value").Text()
}

// Dictionary is a dictionary an administrator added. The dictionaries
// modules declare stay in code; only changes to their entries are stored.
type Dictionary struct {
	oro.Model
	// Code names it, such as crm.customer_source; pages and records refer to it.
	Code string `json:"code"`
	// Names holds the entered name by locale: {"zh-CN": "客户来源"}.
	Names  oro.JSONRaw `json:"-"`
	Remark string      `json:"remark"`
}

func (Dictionary) Define(s *oro.SchemaBuilder) {
	s.Table("system_dicts")
	s.Field("Code").String().Size(64).Unique()
	s.Field("Names").JSON().Nullable()
	s.Field("Remark").String().Size(255)
}

// DictionaryItem is an entry of a dictionary: one an administrator added,
// or the changes made to an entry a module declared, matched by value.
type DictionaryItem struct {
	oro.Model
	// Dict is the code of the dictionary it belongs to.
	Dict  string `json:"dict"`
	Value string `json:"value"`
	// Labels holds the entered label by locale; empty keeps a declared entry's label.
	Labels oro.JSONRaw `json:"-"`
	// Tone is the badge colour; empty keeps a declared entry's tone.
	Tone    string `json:"tone"`
	Sort    int    `json:"sort"`
	Enabled bool   `json:"enabled"`
}

func (DictionaryItem) Define(s *oro.SchemaBuilder) {
	s.Table("system_dict_items")
	s.Field("Dict").String().Size(64).Index()
	s.Field("Value").String().Size(64)
	s.Field("Labels").JSON().Nullable()
	s.Field("Tone").String().Size(16)
	s.Field("Sort").Int().Default(0)
	s.Field("Enabled").Bool().Default(true)
}

// Menu is one node of the navigation tree administrators manage. A route
// node names a registered page route; Title and Icon stay empty while they
// are inherited from that route or, for a preset group, from its declaration.
type Menu struct {
	oro.Model
	// Translations holds the titles an administrator entered, by locale, in
	// Oro's translation format: {"zh-CN": {"Title": "…"}}.
	translation.Fields
	ParentID uint64 `json:"parent_id"`
	// Kind is group, route, link or iframe.
	Kind string `json:"kind"`
	// Route is the page route name of a route node; it is used at most once.
	Route string `json:"route"`
	// PresetKey is the directory alias of a group seeded from a declaration.
	PresetKey string `json:"preset_key"`
	// Source is the module that declared the node, or "custom".
	Source string `json:"source"`
	// Title is the entered title Oro falls back to when the requested locale
	// has none; it is empty while the title is inherited.
	Title  string `json:"title"`
	Icon   string `json:"icon"`
	URL    string `json:"url"`
	Sort   int    `json:"sort"`
	Hidden bool   `json:"hidden"`
}

func (Menu) Define(s *oro.SchemaBuilder) {
	s.Table("system_menus")
	s.Field("ParentID").UnsignedBigInt().Default(0).Index()
	s.Field("Kind").String().Size(16)
	s.Field("Route").String().Size(191).Index()
	s.Field("PresetKey").String().Size(191).Index()
	s.Field("Source").String().Size(128).Index()
	s.Field("Title").String().Size(255)
	s.Field("Icon").String().Size(128)
	s.Field("URL").String().Size(2048)
	s.Field("Sort").Int().Default(0)
	s.Field("Hidden").Bool().Default(false)
}

// InstalledModule records that a module's preset menus were seeded, and which
// presets it declared, as a JSON array of their keys. A start adds only the
// presets not seen before and removes those the module dropped; menus an
// administrator deletes stay deleted until a manual sync.
type InstalledModule struct {
	oro.Model
	Name    string `json:"name"`
	Presets string `json:"-"`
}

func (InstalledModule) Define(s *oro.SchemaBuilder) {
	s.Table("system_installed_modules")
	s.Field("Name").String().Size(128).Unique()
	s.Field("Presets").Text()
}

type Session struct {
	Device     string
	SignedInAt int64
	TokenHash  string
	AdminID    uint64
	Expires    int64
}

func (Session) Define(s *oro.SchemaBuilder) {
	s.Table("system_sessions")
	s.Field("Device").String().Size(64).Default("")
	s.Field("SignedInAt").BigInt().Default(0)
	s.Field("TokenHash").String().Size(64).Primary()
	s.Field("AdminID").UnsignedBigInt().Index()
	s.Field("Expires").BigInt().Index()
}

type Log struct {
	oro.Model
	Kind    string `json:"kind"`
	AdminID uint64 `json:"admin_id"`
	Action  string `json:"action"`
	IP      string `json:"ip"`
	Success bool   `json:"success"`
}

func (Log) Define(s *oro.SchemaBuilder) {
	s.Table("system_logs")
	s.Field("Kind").String().Size(32).Index()
	s.Field("AdminID").UnsignedBigInt().Index()
	s.Field("Action").String().Size(255)
	s.Field("IP").String().Size(128)
	s.Field("Success").Bool()
	s.Index("system_logs_created_at", "CreatedAt")
}

// Language is what an administrator changed about a language, or a language
// added in the admin. A language modules ship has a row only once it was
// renamed or disabled.
type Language struct {
	oro.Model
	// Code is the locale name, such as fr-FR.
	Code string `json:"code"`
	// Name is the entered display name; empty keeps a built-in language's
	// default name.
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
}

func (Language) Define(s *oro.SchemaBuilder) {
	s.Table("system_languages")
	s.Field("Code").String().Size(35).Unique()
	s.Field("Name").String().Size(128)
	s.Field("Enabled").Bool().Default(true)
	s.Field("Sort").Int().Default(0)
}

// Translation is one text that replaces, or adds to, what module locale
// files say for a locale.
type Translation struct {
	oro.Model
	Locale string `json:"locale"`
	Key    string `json:"key"`
	Value  string `json:"value"`
}

func (Translation) Define(s *oro.SchemaBuilder) {
	s.Table("system_translations")
	s.Field("Locale").String().Size(35)
	s.Field("Key").String().Size(191)
	s.Field("Value").Text()
	s.Unique("system_translations_locale_key", "Locale", "Key")
}
