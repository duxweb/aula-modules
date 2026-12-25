package contract

import (
	"errors"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/oro"
)

var (
	// ErrAdminNotFound reports that no matching enabled or existing administrator was found.
	ErrAdminNotFound = errors.New("system: administrator not found")
	// ErrPassword reports that a password or password hash did not satisfy validation rules.
	ErrPassword = errors.New("system: password is not acceptable")
)

// Target selects the database a request operates on.
// The zero value uses kit.DB() for the current context.
// When DB is non-nil, Partition optionally names the cache partition belonging
// to DB; leaving Partition empty invalidates matching entries across all
// partitions rather than using the caller context's partition.
type Target struct {
	DB        *oro.DB `json:"-"`
	Partition string  `json:"-"`
}

// CreateAdmin is used by the installer to create the first administrator.
var CreateAdmin = aula.RequestOf[CreateAdminInput, Admin]("system.admin.create")
var AdminPermissions = aula.RequestOf[AdminPermissionsInput, AdminPermissionsOutput]("system.admin.permissions")
var AdminNames = aula.RequestOf[AdminNamesInput, map[string]string]("system.admin.names")

// EnsureOwner idempotently creates the initial superuser and an all-permissions role.
var EnsureOwner = aula.RequestOf[EnsureOwnerInput, Owner]("system.owner.ensure")

// ResetAdminPassword replaces an administrator password and revokes all active sessions.
var ResetAdminPassword = aula.RequestOf[ResetAdminPasswordInput, Admin]("system.admin.password.reset")

// IssueSession creates a backend login session without verifying a password.
// Callers are responsible for authorization and audit logging.
var IssueSession = aula.RequestOf[IssueSessionInput, IssuedSession]("system.session.issue")

// RevokeSessions deletes sessions for one administrator, or all sessions when AdminID is 0.
var RevokeSessions = aula.RequestOf[RevokeSessionsInput, int64]("system.session.revoke")

// ListAdmins returns administrator display records without credentials.
var ListAdmins = aula.RequestOf[ListAdminsInput, []AdminDetail]("system.admin.list")

// AdminStats counts administrators and roles.
var AdminStats = aula.RequestOf[AdminStatsInput, AdminCounts]("system.admin.stats")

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

type EnsureOwnerInput struct {
	Target
	Username string
	Name     string
	// Exactly one of Password or PasswordHash must be supplied when creating a new administrator.
	Password     string `json:"-"`
	PasswordHash string `json:"-"`
	// RoleName is used when no existing role grants "*". Defaults to "Superuser".
	RoleName string
	// OnlyIfEmpty skips creation when any administrator already exists.
	OnlyIfEmpty bool
}

type Owner struct {
	Admin
	RoleID  uint64
	Created bool
}

type ResetAdminPasswordInput struct {
	Target
	Username string
	Password string `json:"-"`
}

type IssueSessionInput struct {
	Target
	// AdminID picks a specific enabled administrator, or 0 for an enabled administrator (superusers first).
	AdminID uint64
	// Device is stored as the session label and truncated to the column limit (64 runes).
	Device string
	// TTL must be at least 1 second and at most 12 hours.
	TTL time.Duration
}

type IssuedSession struct {
	Token     string `json:"-"`
	Admin     Admin
	ExpiresAt time.Time
}

type RevokeSessionsInput struct {
	Target
	// AdminID revokes sessions for one administrator; 0 revokes every session in the target database.
	AdminID uint64
}

type ListAdminsInput struct {
	Target
	// Limit bounds the number of returned rows ordered by ID (at most 200).
	Limit int
}

type AdminDetail struct {
	Admin
	RoleID    uint64
	Enabled   bool
	Superuser bool
	CreatedAt time.Time
}

type AdminStatsInput struct {
	Target
	// Lock performs a locking read and requires an active transaction
	// created via db.TransactionContext, oro.WithTx, or an explicit transaction-bound Target.DB.
	Lock bool
}

type AdminCounts struct {
	Admins int64
	Roles  int64
}

// RoleOptions lists role identifiers and labels for role selectors.
var RoleOptions = aula.RequestOf[struct{}, []RoleOption]("system.role.options")

type RoleOption struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}
