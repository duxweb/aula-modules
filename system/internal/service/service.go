package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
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

type Service struct{ DB *oro.DB }

var dummyPasswordHash = func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("aula-dummy-password-check"), bcrypt.DefaultCost)
	return hash
}()

func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < 6 {
		return "", fmt.Errorf("password must be at least 6 characters")
	}
	if len(password) > 72 {
		return "", fmt.Errorf("password must be at most 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (svc *Service) CreateFirstAdmin(ctx context.Context, input contract.CreateAdminInput) (contract.Admin, error) {
	if strings.TrimSpace(input.Username) == "" {
		return contract.Admin{}, errors.New("username is required")
	}
	count, err := svc.DB.Use[model.Administrator]().Count(ctx)
	if err != nil {
		return contract.Admin{}, err
	}
	if count != 0 {
		// Recover the gap between committing the account and finalizing the installer.
		if count == 1 && len(input.Password) <= 72 {
			admin, err := svc.DB.Use[model.Administrator]().SelectHidden("PasswordHash").Where("Username", input.Username).First(ctx)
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
	return contract.Admin{ID: admin.ID, Username: admin.Username, Name: admin.Name}, nil
}

type LoginResult struct {
	Token       string         `json:"token"`
	User        contract.Admin `json:"user"`
	Permissions []string       `json:"permissions"`
}

func (svc *Service) Login(ctx context.Context, username, password string, remember bool) (LoginResult, error) {
	admin, err := svc.DB.Use[model.Administrator]().SelectHidden("PasswordHash").Where("Username", username).First(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	hashBytes := dummyPasswordHash
	validAdmin := admin != nil && admin.Enabled
	if validAdmin && admin.PasswordHash != "" {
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
	if _, err := svc.DB.Use[model.Session]().Create(ctx, &model.Session{TokenHash: TokenHash(token), AdminID: admin.ID, Expires: time.Now().Add(lifetime).Unix()}); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, User: contract.Admin{ID: admin.ID, Username: admin.Username, Name: admin.Name}, Permissions: permissions}, nil
}

func TokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (svc *Service) Permissions(ctx context.Context, admin *model.Administrator) ([]string, error) {
	if admin.Superuser {
		return []string{"*"}, nil
	}
	role, err := svc.DB.Use[model.Role]().UsePrimary().Where("ID", admin.RoleID).First(ctx)
	if err != nil || role == nil {
		return []string{}, err
	}
	var permissions []string
	if err := json.Unmarshal([]byte(role.Permissions), &permissions); err != nil {
		return nil, fmt.Errorf("role %d has invalid permissions: %w", role.ID, err)
	}
	return permissions, nil
}

func (svc *Service) PermissionsFor(ctx context.Context, adminID uint64) ([]string, error) {
	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().Where("ID", adminID).First(ctx)
	if err != nil {
		return nil, err
	}
	if admin == nil || !admin.Enabled {
		return nil, errors.New("administrator is disabled or missing")
	}
	return svc.Permissions(ctx, admin)
}

func (svc *Service) ReportAdministrator(ctx context.Context, id uint64) (*aula.ReportAdministrator, error) {
	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().Where("ID", id).Where("Enabled", true).First(ctx)
	if err != nil || admin == nil {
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
	admin, err := svc.DB.Use[model.Administrator]().UsePrimary().Where("ID", session.AdminID).First(ctx)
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
	admin, err := svc.DB.Use[model.Administrator]().Select("Enabled").Where("ID", session.AdminID).UsePrimary().First(ctx)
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
	session, err := svc.DB.Use[model.Session]().UsePrimary().Where("TokenHash", TokenHash(token)).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	if session == nil || session.Expires <= time.Now().Unix() {
		return nil, nil, errors.New("session is expired or revoked")
	}
	return ctx, session, nil
}
