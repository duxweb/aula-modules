package model

import "github.com/duxweb/oro"

type Administrator struct {
	oro.Model
	Username     string `json:"username"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
	RoleID       uint64 `json:"role_id"`
	DepartmentID uint64 `json:"department_id"`
	Enabled      bool   `json:"enabled"`
	Superuser    bool   `json:"superuser"`
}

func (Administrator) Define(s *oro.SchemaBuilder) {
	s.Table("system_administrators")
	s.Field("Username").String().Size(128).Unique()
	s.Field("Name").String().Size(128)
	s.Field("PasswordHash").String().Size(128).Hidden()
	s.Field("RoleID").UnsignedBigInt().Default(0).Index()
	s.Field("DepartmentID").UnsignedBigInt().Default(0).Index()
	s.Field("Enabled").Bool().Default(true)
	s.Field("Superuser").Bool().Default(false)
}

type Role struct {
	oro.Model
	Name        string `json:"name"`
	Permissions string `json:"permissions"`
}

func (Role) Define(s *oro.SchemaBuilder) {
	s.Table("system_roles")
	s.Field("Name").String().Size(128)
	s.Field("Permissions").Text()
}

type Department struct {
	oro.Model
	Name     string `json:"name"`
	ParentID uint64 `json:"parent_id"`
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

type Dictionary struct {
	oro.Model
	Category string `json:"category"`
	Key      string `json:"key"`
	Label    string `json:"label"`
	Value    string `json:"value"`
	Sort     int    `json:"sort"`
}

func (Dictionary) Define(s *oro.SchemaBuilder) {
	s.Table("system_dictionaries")
	s.Field("Category").String().Size(128).Index()
	s.Field("Key").String().Size(128).Index()
	s.Field("Label").String().Size(255)
	s.Field("Value").String().Size(255)
	s.Field("Sort").Int().Default(0)
}

type MenuOverride struct {
	oro.Model
	Alias      string `json:"alias"`
	Title      string `json:"title"`
	Icon       string `json:"icon"`
	Sort       int    `json:"sort"`
	Hidden     bool   `json:"hidden"`
	BaseTitle  string `json:"-"`
	BaseIcon   string `json:"-"`
	BaseSort   int    `json:"-"`
	BaseHidden bool   `json:"-"`
}

func (MenuOverride) Define(s *oro.SchemaBuilder) {
	s.Table("system_menu_overrides")
	s.Field("Alias").String().Size(191).Unique()
	s.Field("Title").String().Size(255)
	s.Field("BaseTitle").String().Size(255)
	s.Field("Icon").String().Size(128)
	s.Field("Sort").Int().Default(0)
	s.Field("Hidden").Bool().Default(false)
	s.Field("BaseTitle").String().Size(255).Hidden()
	s.Field("BaseIcon").String().Size(128).Hidden()
	s.Field("BaseSort").Int().Default(0).Hidden()
	s.Field("BaseHidden").Bool().Default(false).Hidden()
}

type Session struct {
	TokenHash string
	AdminID   uint64
	Expires   int64
}

func (Session) Define(s *oro.SchemaBuilder) {
	s.Table("system_sessions")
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
}
