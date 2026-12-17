package contract

import "github.com/duxweb/aula"

// CreateAdmin is used by the installer to create the first administrator.
var CreateAdmin = aula.RequestOf[CreateAdminInput, Admin]("system.admin.create")
var AdminPermissions = aula.RequestOf[AdminPermissionsInput, AdminPermissionsOutput]("system.admin.permissions")
var AdminNames = aula.RequestOf[AdminNamesInput, map[string]string]("system.admin.names")

type CreateAdminInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

type Admin struct {
	Avatar   string `json:"avatar,omitempty"`
	ID       uint64 `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

type AdminPermissionsInput struct {
	AdminID uint64 `json:"admin_id"`
}

type AdminPermissionsOutput struct {
	Permissions []string `json:"permissions"`
}

type AdminNamesInput struct {
	IDs []uint64 `json:"ids"`
}

// RoleOptions lists role identifiers and labels for role selectors.
var RoleOptions = aula.RequestOf[struct{}, []RoleOption]("system.role.options")

type RoleOption struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}
