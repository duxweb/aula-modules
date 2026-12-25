package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"golang.org/x/crypto/bcrypt"
)

const (
	defaultOwnerRoleName = "Superuser"
	allPermissionsJSON   = `["*"]`
	maxIssueSessionTTL   = 12 * time.Hour
	maxDeviceRunes       = 64
	defaultAdminListMax  = 200
)

var bcryptHashPattern = regexp.MustCompile(`^\$2[abxy]\$(0[4-9]|[12][0-9]|3[01])\$[./A-Za-z0-9]{53}$`)

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, oro.ErrConstraint) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

func resolveTargetDB(fallback *oro.DB, target contract.Target) (db *oro.DB, explicit bool) {
	if target.DB != nil {
		return target.DB, true
	}
	return fallback, false
}

func requireTx(ctx context.Context, db *oro.DB) (*oro.DB, error) {
	if db == nil {
		return nil, errors.New("system: database is not configured")
	}
	if tx := oro.TxFromContext(ctx, db); tx != nil {
		return tx, nil
	}
	if db.OnCommit(func() {}) == nil {
		return db, nil
	}
	return nil, oro.ErrTransactionRequired
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

func roleHasAllPermissions(raw string) bool {
	if raw == "" {
		return false
	}
	var perms []string
	if err := json.Unmarshal([]byte(raw), &perms); err != nil {
		return false
	}
	return slices.Contains(perms, "*")
}

// EnsureOwner idempotently creates an administrator with superuser privileges
// and an all-permissions role. It does not emit EventAdminCreating.
func (svc *Service) EnsureOwner(ctx context.Context, input contract.EnsureOwnerInput) (contract.Owner, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return contract.Owner{}, errors.New("system: database is not configured")
	}
	username := strings.TrimSpace(input.Username)
	if username == "" {
		return contract.Owner{}, errors.New("username is required")
	}
	if input.Password != "" && input.PasswordHash != "" {
		return contract.Owner{}, fmt.Errorf("%w: supply either Password or PasswordHash, not both", contract.ErrPassword)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = username
	}
	roleName := strings.TrimSpace(input.RoleName)
	if roleName == "" {
		roleName = defaultOwnerRoleName
	}

	var out contract.Owner
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		if input.OnlyIfEmpty {
			count, err := db.Use[model.Administrator]().UsePrimary().Count(txCtx)
			if err != nil {
				return err
			}
			if count > 0 {
				return nil
			}
		}

		existing, err := db.Use[model.Administrator]().UsePrimary().Where("Username", username).First(txCtx)
		if err != nil {
			return err
		}
		if existing != nil {
			out = contract.Owner{
				Admin: contract.Admin{
					Avatar:   existing.Avatar,
					ID:       existing.ID,
					Username: existing.Username,
					Name:     existing.Name,
				},
				RoleID:  existing.RoleID,
				Created: false,
			}
			return nil
		}

		var hash string
		switch {
		case input.Password != "":
			hash, err = HashPassword(input.Password)
			if err != nil {
				return err
			}
		case input.PasswordHash != "":
			cost, err := bcrypt.Cost([]byte(input.PasswordHash))
			if !bcryptHashPattern.MatchString(input.PasswordHash) || err != nil || cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
				return fmt.Errorf("%w: invalid bcrypt hash", contract.ErrPassword)
			}
			hash = input.PasswordHash
		default:
			return fmt.Errorf("%w: password or password hash is required", contract.ErrPassword)
		}

		roles, err := db.Use[model.Role]().UsePrimary().OrderBy("ID").Get(txCtx)
		if err != nil {
			return err
		}
		var roleID uint64
		for _, role := range roles {
			if roleHasAllPermissions(role.Permissions) {
				roleID = role.ID
				break
			}
		}
		if roleID == 0 {
			createdRole, err := db.Use[model.Role]().Create(txCtx, &model.Role{
				Name:        roleName,
				Permissions: allPermissionsJSON,
			})
			if err != nil {
				return err
			}
			roleID = createdRole.ID
		}

		admin, err := db.Use[model.Administrator]().Create(txCtx, &model.Administrator{
			Username:     username,
			Name:         name,
			Avatar:       "",
			PasswordHash: hash,
			RoleID:       roleID,
			DepartmentID: 0,
			Enabled:      true,
			Superuser:    true,
		})
		if err != nil {
			return err
		}
		out = contract.Owner{
			Admin: contract.Admin{
				Avatar:   admin.Avatar,
				ID:       admin.ID,
				Username: admin.Username,
				Name:     admin.Name,
			},
			RoleID:  roleID,
			Created: true,
		}
		invalidate := svc.invalidateOwnerAfterWrite(ctx, input.Target, admin.ID, roleID)
		_ = db.OnCommitContext(txCtx, func(context.Context) {
			invalidate()
		})
		return nil
	})
	if err != nil {
		if isUniqueConstraintError(err) {
			if input.OnlyIfEmpty {
				return contract.Owner{}, nil
			}
			if existing, lookupErr := db.Use[model.Administrator]().UsePrimary().Where("Username", username).First(ctx); lookupErr == nil && existing != nil {
				return contract.Owner{
					Admin: contract.Admin{
						Avatar:   existing.Avatar,
						ID:       existing.ID,
						Username: existing.Username,
						Name:     existing.Name,
					},
					RoleID:  existing.RoleID,
					Created: false,
				}, nil
			}
		}
		return contract.Owner{}, err
	}
	return out, nil
}

func (svc *Service) invalidateOwnerAfterWrite(ctx context.Context, target contract.Target, adminID, roleID uint64) func() {
	part := svc.targetPartition(ctx, target)
	explicitAll := target.DB != nil && target.Partition == ""
	return func() {
		if explicitAll {
			svc.InvalidateAdmin(adminID)
			svc.InvalidateRole(roleID)
			return
		}
		svc.InvalidateAdminPartition(part, adminID)
		svc.InvalidateRolePartition(part, roleID)
	}
}

func (svc *Service) targetPartition(ctx context.Context, target contract.Target) string {
	if target.DB != nil {
		return target.Partition
	}
	return svc.partitionKey(ctx)
}

func (svc *Service) invalidateAdminAndSessionsAfterWrite(ctx context.Context, target contract.Target, adminID uint64, includeAdmin bool) func() {
	part := svc.targetPartition(ctx, target)
	explicitAll := target.DB != nil && target.Partition == ""
	return func() {
		if explicitAll {
			if includeAdmin {
				svc.InvalidateAdmin(adminID)
			}
			svc.InvalidateAdminSessions(adminID)
			return
		}
		if includeAdmin {
			svc.InvalidateAdminPartition(part, adminID)
		}
		svc.InvalidateAdminSessionsPartition(part, adminID)
	}
}

func parseRawInt64(row oro.Map, key string) (int64, error) {
	if row == nil {
		return 0, nil
	}
	v, ok := row[key]
	if !ok {
		v = row[strings.ToUpper(key)]
	}
	switch n := v.(type) {
	case nil:
		return 0, nil
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case uint64:
		return int64(n), nil
	case []byte:
		return strconv.ParseInt(strings.TrimSpace(string(n)), 10, 64)
	case string:
		return strconv.ParseInt(strings.TrimSpace(n), 10, 64)
	default:
		return strconv.ParseInt(strings.TrimSpace(fmt.Sprint(n)), 10, 64)
	}
}

// ResetAdminPassword updates an administrator's password and deletes all of
// their active sessions within the same transaction.
func (svc *Service) ResetAdminPassword(ctx context.Context, input contract.ResetAdminPasswordInput) (contract.Admin, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return contract.Admin{}, errors.New("system: database is not configured")
	}
	username := strings.TrimSpace(input.Username)
	if username == "" {
		return contract.Admin{}, contract.ErrAdminNotFound
	}
	hash, err := HashPassword(input.Password)
	if err != nil {
		return contract.Admin{}, err
	}

	var out contract.Admin
	err = db.TransactionContext(ctx, func(txCtx context.Context) error {
		admin, err := db.Use[model.Administrator]().UsePrimary().Where("Username", username).First(txCtx)
		if err != nil {
			return err
		}
		if admin == nil {
			return contract.ErrAdminNotFound
		}
		if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(txCtx, oro.Map{"PasswordHash": hash}); err != nil {
			return err
		}
		if _, err := db.Use[model.Session]().Where("AdminID", admin.ID).Delete(txCtx); err != nil {
			return err
		}
		out = contract.Admin{
			Avatar:   admin.Avatar,
			ID:       admin.ID,
			Username: admin.Username,
			Name:     admin.Name,
		}
		invalidate := svc.invalidateAdminAndSessionsAfterWrite(ctx, input.Target, admin.ID, true)
		_ = db.OnCommitContext(txCtx, func(context.Context) {
			invalidate()
		})
		return nil
	})
	if err != nil {
		return contract.Admin{}, err
	}
	return out, nil
}

// IssueSession creates a backend session for an enabled administrator without
// checking a password. The plaintext token is never logged.
func (svc *Service) IssueSession(ctx context.Context, input contract.IssueSessionInput) (contract.IssuedSession, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return contract.IssuedSession{}, errors.New("system: database is not configured")
	}
	if input.TTL < time.Second || input.TTL > maxIssueSessionTTL {
		return contract.IssuedSession{}, fmt.Errorf("system: session TTL must be between 1s and %s", maxIssueSessionTTL)
	}

	query := db.Use[model.Administrator]().UsePrimary().Where("Enabled", true)
	if input.AdminID != 0 {
		query = query.Where("ID", input.AdminID)
	} else {
		query = query.OrderByDesc("Superuser").OrderBy("ID")
	}
	admin, err := query.First(ctx)
	if err != nil {
		return contract.IssuedSession{}, err
	}
	if admin == nil {
		return contract.IssuedSession{}, contract.ErrAdminNotFound
	}

	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return contract.IssuedSession{}, err
	}
	token := hex.EncodeToString(raw[:])
	now := time.Now().UTC()
	expiresAt := now.Add(input.TTL)
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{
		Device:     truncateRunes(input.Device, maxDeviceRunes),
		SignedInAt: now.Unix(),
		TokenHash:  TokenHash(token),
		AdminID:    admin.ID,
		Expires:    expiresAt.Unix(),
	}); err != nil {
		return contract.IssuedSession{}, err
	}
	return contract.IssuedSession{
		Token: token,
		Admin: contract.Admin{
			Avatar:   admin.Avatar,
			ID:       admin.ID,
			Username: admin.Username,
			Name:     admin.Name,
		},
		ExpiresAt: expiresAt,
	}, nil
}

// RevokeTargetSessions deletes sessions for one administrator, or all sessions
// in the target database when input.AdminID is 0.
func (svc *Service) RevokeTargetSessions(ctx context.Context, input contract.RevokeSessionsInput) (int64, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return 0, errors.New("system: database is not configured")
	}
	query := db.Use[model.Session]()
	if input.AdminID != 0 {
		query = query.Where("AdminID", input.AdminID)
	} else {
		query = query.Where(oro.Field("TokenHash").NotEq(""))
	}
	removed, err := query.Delete(ctx)
	if err != nil {
		return 0, err
	}
	invalidate := svc.invalidateAdminAndSessionsAfterWrite(ctx, input.Target, input.AdminID, false)
	if err := db.OnCommitContext(ctx, func(context.Context) { invalidate() }); errors.Is(err, oro.ErrTransactionRequired) {
		invalidate()
	}
	return removed, nil
}

// ListAdmins lists administrator display fields without credentials.
func (svc *Service) ListAdmins(ctx context.Context, input contract.ListAdminsInput) ([]contract.AdminDetail, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return nil, errors.New("system: database is not configured")
	}
	limit := input.Limit
	if limit <= 0 || limit > defaultAdminListMax {
		limit = defaultAdminListMax
	}
	rows, err := db.Use[model.Administrator]().UsePrimary().
		Select("ID", "Username", "Name", "Avatar", "RoleID", "Enabled", "Superuser", "CreatedAt").
		OrderBy("ID").Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.AdminDetail, 0, len(rows))
	for _, row := range rows {
		out = append(out, contract.AdminDetail{
			Admin: contract.Admin{
				Avatar:   row.Avatar,
				ID:       row.ID,
				Username: row.Username,
				Name:     row.Name,
			},
			RoleID:    row.RoleID,
			Enabled:   row.Enabled,
			Superuser: row.Superuser,
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

// AdminStats counts administrators and roles. When input.Lock is true, it must be
// called inside an active transaction on the target database.
func (svc *Service) AdminStats(ctx context.Context, input contract.AdminStatsInput) (contract.AdminCounts, error) {
	db, _ := resolveTargetDB(svc.DB, input.Target)
	if db == nil {
		return contract.AdminCounts{}, errors.New("system: database is not configured")
	}
	if input.Lock {
		tx, err := requireTx(ctx, db)
		if err != nil {
			return contract.AdminCounts{}, err
		}
		dialect, err := tx.Dialect()
		if err != nil {
			return contract.AdminCounts{}, err
		}
		if oro.NormalizeDialectName(dialect.Name()) == oro.DialectMySQL {
			// MySQL REPEATABLE READ snapshots ordinary COUNTs before guard locks;
			// use locking reads there. PostgreSQL READ COMMITTED and SQLite
			// safely use the SQL COUNT path below without locking every row.
			adminRows, err := db.Use[model.Administrator]().UsePrimary().Select("ID").LockForUpdate().Get(ctx)
			if err != nil {
				return contract.AdminCounts{}, err
			}
			roleRows, err := db.Use[model.Role]().UsePrimary().Select("ID").LockForUpdate().Get(ctx)
			if err != nil {
				return contract.AdminCounts{}, err
			}
			return contract.AdminCounts{Admins: int64(len(adminRows)), Roles: int64(len(roleRows))}, nil
		}
	}
	admins, err := db.Use[model.Administrator]().UsePrimary().Count(ctx)
	if err != nil {
		return contract.AdminCounts{}, err
	}
	roles, err := db.Use[model.Role]().UsePrimary().Count(ctx)
	if err != nil {
		return contract.AdminCounts{}, err
	}
	return contract.AdminCounts{Admins: admins, Roles: roles}, nil
}

// StorageUsage computes stored bytes and unexpired pending upload bytes,
// excluding retired files and expired tickets. When input.Lock is true, it must
// be called inside an active transaction on the target database.
func StorageUsage(ctx context.Context, fallback *oro.DB, input contract.StorageUsageInput) (contract.StorageBytes, error) {
	db, _ := resolveTargetDB(fallback, input.Target)
	if db == nil {
		return contract.StorageBytes{}, errors.New("system: database is not configured")
	}
	now := time.Now().Unix()
	if input.Lock {
		tx, err := requireTx(ctx, db)
		if err != nil {
			return contract.StorageBytes{}, err
		}
		dialect, err := tx.Dialect()
		if err != nil {
			return contract.StorageBytes{}, err
		}
		if oro.NormalizeDialectName(dialect.Name()) == oro.DialectMySQL {
			// MySQL REPEATABLE READ snapshots ordinary SUMs before guard locks;
			// use a locking aggregate query there. PostgreSQL READ COMMITTED
			// and SQLite safely use the SQL SUM path below without locking every row.
			row, err := db.Raw(
				"SELECT CAST(COALESCE(SUM(CASE WHEN completed THEN size ELSE 0 END), 0) AS CHAR) AS stored, "+
					"CAST(COALESCE(SUM(CASE WHEN completed THEN 0 ELSE size END), 0) AS CHAR) AS pending FROM "+
					tx.TableName("system_uploaded_files")+
					" WHERE retired = ? AND (completed = ? OR expires_at >= ?) FOR UPDATE",
				false, true, now,
			).First(ctx)
			if err != nil {
				return contract.StorageBytes{}, err
			}
			stored, err := parseRawInt64(row, "stored")
			if err != nil {
				return contract.StorageBytes{}, err
			}
			pending, err := parseRawInt64(row, "pending")
			if err != nil {
				return contract.StorageBytes{}, err
			}
			return contract.StorageBytes{Stored: stored, Pending: pending}, nil
		}
	}
	sum := func(query *oro.ModelQuery[model.UploadedFile]) (int64, error) {
		total, err := query.Sum(ctx, "Size")
		if err != nil {
			return 0, err
		}
		return strconv.ParseInt(string(total), 10, 64)
	}
	stored, err := sum(db.Use[model.UploadedFile]().UsePrimary().Where("Retired", false).Where("Completed", true))
	if err != nil {
		return contract.StorageBytes{}, err
	}
	pending, err := sum(db.Use[model.UploadedFile]().UsePrimary().Where("Retired", false).Where("Completed", false).Where("ExpiresAt", ">=", now))
	if err != nil {
		return contract.StorageBytes{}, err
	}
	return contract.StorageBytes{Stored: stored, Pending: pending}, nil
}

// FileExists reports whether a file record with input.ID exists in the target
// database, including incomplete and retired records.
func FileExists(ctx context.Context, fallback *oro.DB, input contract.FileExistsInput) (bool, error) {
	db, _ := resolveTargetDB(fallback, input.Target)
	if db == nil {
		return false, errors.New("system: database is not configured")
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return false, nil
	}
	count, err := db.Use[model.UploadedFile]().UsePrimary().Where("ID", id).Count(ctx)
	return count > 0, err
}

// RunningJobs lists job IDs, payloads, and metadata of queue jobs currently marked running.
func RunningJobs(ctx context.Context, fallback *oro.DB, input contract.RunningJobsInput) ([]contract.RunningJob, error) {
	db, _ := resolveTargetDB(fallback, input.Target)
	if db == nil {
		return nil, errors.New("system: database is not configured")
	}
	rows, err := db.Use[model.QueueJobRecord]().UsePrimary().
		Select("JobID", "Payload", "Meta").Where("Status", "running").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]contract.RunningJob, 0, len(rows))
	for _, row := range rows {
		out = append(out, contract.RunningJob{
			JobID:   row.JobID,
			Payload: row.Payload,
			Meta:    row.Meta,
		})
	}
	return out, nil
}
