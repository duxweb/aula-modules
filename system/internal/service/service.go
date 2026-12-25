package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	DB           *oro.DB
	DisableCache bool

	partition aula.PartitionFunc
	cacheOnce sync.Once
	cache     *authCache
}

func kitPartition(kit *aula.Kit) aula.PartitionFunc {
	if kit == nil {
		return nil
	}
	return kit.Partition
}

// NewAuth uses the same per-application cache policy as NewAPIApps.
func NewAuth(kit *aula.Kit) *Service {
	svc := &Service{
		DB:           kit.DB(),
		DisableCache: !localAuthCache(kit),
		partition:    kitPartition(kit),
	}
	// Subscribe before the first write. Otherwise a cold reader can cache
	// pre-commit state after a write already emitted its model event.
	svc.getCache()
	return svc
}

func localAuthCache(kit *aula.Kit) bool {
	return kit != nil && kit.Config() != nil && kit.Config().Get[bool]("app.system.local_auth_cache")
}

var dummyPasswordHash = func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("aula-dummy-password-check"), bcrypt.DefaultCost)
	return hash
}()

func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < 6 {
		return "", fmt.Errorf("%w: must be at least 6 characters", contract.ErrPassword)
	}
	if len(password) > 72 {
		return "", fmt.Errorf("%w: must be at most 72 bytes", contract.ErrPassword)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (svc *Service) CreateFirstAdmin(ctx context.Context, input contract.CreateAdminInput) (contract.Admin, error) {
	if strings.TrimSpace(input.Username) == "" {
		return contract.Admin{}, errors.New("username is required")
	}
	count, err := svc.DB.Use[model.Administrator]().UsePrimary().Count(ctx)
	if err != nil {
		return contract.Admin{}, err
	}
	if count != 0 {
		// Recover the gap between committing the account and finalizing the installer.
		if count == 1 && len(input.Password) <= 72 {
			admin, err := svc.DB.Use[model.Administrator]().UsePrimary().SelectHidden("PasswordHash").Where("Username", input.Username).First(ctx)
			if err != nil {
				return contract.Admin{}, err
			}
			if admin != nil && admin.Enabled && admin.Superuser && admin.Username == input.Username && bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(input.Password)) == nil {
				return contract.Admin{ID: admin.ID, Username: admin.Username, Name: admin.Name}, nil
			}
		}
		return contract.Admin{}, errors.New("the first administrator already exists")
	}
	hash, err := HashPassword(input.Password)
	if err != nil {
		return contract.Admin{}, err
	}
	admin, err := svc.DB.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: input.Username, Name: input.Name, PasswordHash: hash, Enabled: true, Superuser: true})
	if err != nil {
		return contract.Admin{}, err
	}
	svc.InvalidateAdminContext(ctx, admin.ID)
	return contract.Admin{ID: admin.ID, Username: admin.Username, Name: admin.Name}, nil
}

type LoginResult struct {
	Token       string         `json:"token"`
	ExpiresAt   time.Time      `json:"expires_at"`
	User        contract.Admin `json:"user"`
	Permissions []string       `json:"permissions"`
}

func (svc *Service) Login(ctx context.Context, username, password string, remember bool) (LoginResult, error) {
	return svc.LoginWithDevice(ctx, username, password, remember, "")
}

func (svc *Service) LoginWithDevice(ctx context.Context, username, password string, remember bool, device string) (LoginResult, error) {
	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().SelectHidden("PasswordHash").Where("Username", username).First(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	hashBytes := dummyPasswordHash
	validAdmin := admin != nil && admin.Enabled && admin.PasswordHash != ""
	if validAdmin {
		hashBytes = []byte(admin.PasswordHash)
	}
	passwordMatch := bcrypt.CompareHashAndPassword(hashBytes, []byte(password)) == nil
	if !validAdmin || !passwordMatch {
		return LoginResult{}, errors.New("invalid username or password")
	}
	permissions, err := svc.Permissions(ctx, admin)
	if err != nil {
		return LoginResult{}, err
	}
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return LoginResult{}, err
	}
	token := hex.EncodeToString(value[:])
	lifetime := 12 * time.Hour
	if remember {
		lifetime = 30 * 24 * time.Hour
	}
	now := time.Now().UTC()
	expiresAt := now.Add(lifetime)
	if _, err := svc.DB.Use[model.Session]().Create(ctx, &model.Session{Device: device, SignedInAt: now.Unix(), TokenHash: TokenHash(token), AdminID: admin.ID, Expires: expiresAt.Unix()}); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, ExpiresAt: expiresAt, User: contract.Admin{Avatar: admin.Avatar, ID: admin.ID, Username: admin.Username, Name: admin.Name}, Permissions: permissions}, nil
}

func TokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (svc *Service) Permissions(ctx context.Context, admin *model.Administrator) ([]string, error) {
	if admin.Superuser {
		return []string{"*"}, nil
	}
	role, err := svc.loadRole(ctx, admin.RoleID)
	if err != nil || role == nil {
		return []string{}, err
	}
	if role.permErr != nil {
		return nil, role.permErr
	}
	return slices.Clone(role.permissions), nil
}

func (svc *Service) PermissionsFor(ctx context.Context, adminID uint64) ([]string, error) {
	admin, err := svc.loadAdmin(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if admin == nil || !admin.Enabled {
		return nil, errors.New("administrator is disabled or missing")
	}
	return svc.Permissions(ctx, admin)
}

func (svc *Service) ReportAdministrator(ctx context.Context, id uint64) (*aula.ReportAdministrator, error) {
	admin, err := svc.loadAdmin(ctx, id)
	if err != nil || admin == nil || !admin.Enabled {
		return nil, err
	}
	permissions, err := svc.Permissions(ctx, admin)
	if err != nil {
		return nil, err
	}
	return &aula.ReportAdministrator{ID: admin.ID, RoleID: admin.RoleID, DepartmentID: admin.DepartmentID, Super: admin.Superuser, Permissions: permissions}, nil
}

func (svc *Service) Authenticate(value any) (*auth.Info, error) {
	ctx, session, err := svc.authenticatedSession(value)
	if err != nil {
		return nil, err
	}
	admin, err := svc.loadAdmin(ctx, session.AdminID)
	if err != nil {
		return nil, err
	}
	if admin == nil || !admin.Enabled {
		return nil, errors.New("administrator is disabled")
	}
	permissions, err := svc.Permissions(ctx, admin)
	if err != nil {
		return nil, err
	}
	return &auth.Info{Method: "bearer", Data: core.Map{
		"id": admin.ID, "username": admin.Username, "name": admin.Name, "avatar": admin.Avatar,
		"superuser": admin.Superuser, "role_id": admin.RoleID, "department_id": admin.DepartmentID, "permissions": permissions,
	}}, nil
}

func (svc *Service) ValidateSession(value any) error {
	ctx, session, err := svc.authenticatedSession(value)
	if err != nil {
		return err
	}
	admin, err := svc.loadAdmin(ctx, session.AdminID)
	if err != nil {
		return err
	}
	if admin == nil || !admin.Enabled {
		return errors.New("administrator is disabled")
	}
	return nil
}

func (svc *Service) authenticatedSession(value any) (context.Context, *model.Session, error) {
	request, ok := value.(interface {
		Request() *http.Request
		Context() context.Context
	})
	if !ok {
		return nil, nil, auth.ErrNoCredentials{}
	}
	token := auth.Header("Authorization").Token(request)
	if token == "" {
		return nil, nil, auth.ErrNoCredentials{}
	}
	ctx := request.Context()
	session, err := svc.loadSession(ctx, TokenHash(token))
	if err != nil {
		return nil, nil, err
	}
	if session == nil || session.Expires <= time.Now().Unix() {
		return nil, nil, errors.New("session is expired or revoked")
	}
	return ctx, session, nil
}
