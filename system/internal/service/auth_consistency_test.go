package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
)

func TestDefaultAuthReadsCommittedPrimaryAcrossInstances(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "primary.sqlite")
	// Separate runtimes share only the primary database. The empty read
	// replica has no schema, so any accidental replica lookup fails.
	open := func(sync bool) *aula.Kit {
		t.Helper()
		conn := oro.ConnectionConfig{Driver: sqlite.Open(path)}
		if !sync {
			conn.Reads = []oro.Driver{sqlite.Open(":memory:")}
		}
		db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": conn}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close(context.Background()) })
		if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}, &model.APIApp{}); err != nil {
			t.Fatal(err)
		}
		if sync {
			if err := db.Sync(ctx); err != nil {
				t.Fatal(err)
			}
		}
		return aula.New().Database(db).Kit()
	}
	first, second := open(true), open(false)
	writer := first.DB()
	role, err := writer.Use[model.Role]().Create(ctx, &model.Role{Name: "Editor", Permissions: `["post.read"]`})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("test-account")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := writer.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "editor", Name: "Editor", PasswordHash: hash, Enabled: true, RoleID: role.ID})
	if err != nil {
		t.Fatal(err)
	}
	reader := NewAuth(second)
	dept, err := writer.Use[model.Department]().Create(ctx, &model.Department{Name: "Editorial"})
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := reader.scopeDepartments(ctx, dept.ID, false); err != nil || !slices.Equal(ids, []uint64{dept.ID}) {
		t.Fatalf("department lookup: %v, %v", ids, err)
	}
	if _, err := writer.Use[model.Department]().Where("ID", dept.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if ids, err := reader.scopeDepartments(ctx, dept.ID, false); err != nil || len(ids) != 0 {
		t.Fatalf("department deletion: %v, %v", ids, err)
	}
	login, err := reader.Login(ctx, admin.Username, "test-account", false)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/admin/me", nil)
	req.Header.Set("Authorization", "Bearer "+login.Token)
	request := fakeAuthRequest{req: req}
	check := func(name, permission string) {
		t.Helper()
		info, err := reader.Authenticate(request)
		if err != nil {
			t.Fatal(err)
		}
		permissions, _ := info.Data["permissions"].([]string)
		if info.Data["name"] != name || !slices.Equal(permissions, []string{permission}) {
			t.Fatal("unexpected administrator snapshot")
		}
	}
	check("Editor", "post.read")
	if _, err := writer.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Name": "Reviewer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{"Permissions": `["post.review"]`}); err != nil {
		t.Fatal(err)
	}
	check("Reviewer", "post.review")
	if _, err := writer.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := reader.ValidateSession(request); err == nil {
		t.Fatal("disabled administrator still had a valid session")
	}
	if _, err := writer.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Enabled": true}); err != nil {
		t.Fatal(err)
	}
	check("Reviewer", "post.review")
	if _, err := writer.Use[model.Session]().Where("TokenHash", TokenHash(login.Token)).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reader.ValidateSession(request); err == nil {
		t.Fatal("the other instance signed out but the session remained active")
	}
	if reader.cache != nil {
		t.Fatal("process-local authentication cache enabled by default")
	}

	appWriter, err := NewAPIApps(first)
	if err != nil {
		t.Fatal(err)
	}
	apps, err := NewAPIApps(second)
	if err != nil {
		t.Fatal(err)
	}
	const key = "test-application"
	if app, err := apps.ResolveApp(ctx, key); err != nil || app != nil {
		t.Fatalf("expected no application: %v", err)
	}
	created, err := writer.Use[model.APIApp]().Create(ctx, &model.APIApp{AppKey: key, Name: "Reports", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if app, err := apps.ResolveApp(ctx, key); err != nil || app == nil || app.Name != "Reports" {
		t.Fatalf("creation not visible: %v", err)
	}
	rpm, enabled := 120, false
	if _, err := appWriter.Update(ctx, created.ID, APIAppInput{RateLimitRPM: &rpm, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if app, err := apps.ResolveApp(ctx, key); err != nil || app == nil || app.RateLimitRPM != rpm || app.Enabled {
		t.Fatalf("update not visible: %v", err)
	}
	rotated, err := appWriter.ResetSecret(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app, err := apps.ResolveApp(ctx, key); err != nil || app == nil || app.Secret == "" || app.Secret != rotated.SecretKey {
		t.Fatalf("secret rotation not visible: %v", err)
	}
	if _, err := apps.Update(ctx, created.ID, APIAppInput{Name: "Updated"}); err != nil {
		t.Fatal(err)
	}
	if err := appWriter.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if app, err := apps.ResolveApp(ctx, key); err != nil || app != nil {
		t.Fatalf("deletion not visible: %v", err)
	}
	if apps.cache != nil {
		t.Fatal("process-local application cache enabled by default")
	}
}

func TestSingleProcessAuthCacheTransactionBoundaries(t *testing.T) {
	ctx := t.Context()
	db := setupAuthCacheDB(t)
	if err := db.Register(&model.APIApp{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	kit := aula.New().Database(db).Kit()
	if err := kit.Config().Set("app.system.local_auth_cache", true); err != nil {
		t.Fatal(err)
	}
	svc := NewAuth(kit)
	apps, err := NewAPIApps(kit)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "editor", Name: "Before", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	created, err := apps.Create(ctx, APIAppInput{Name: "Before"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context, name string) error {
		row, err := svc.loadAdmin(ctx, admin.ID)
		if err != nil {
			return err
		}
		app, err := apps.ResolveApp(ctx, created.AppKey)
		if err != nil {
			return err
		}
		if row == nil || app == nil || row.Name != name || app.Name != name {
			return fmt.Errorf("expected both names to be %q", name)
		}
		return nil
	}
	if err := check(ctx, "Before"); err != nil {
		t.Fatal(err)
	}
	if svc.cache == nil || len(svc.cache.admins) != 1 || len(apps.cache) != 1 {
		t.Fatal("local caching was not enabled")
	}
	rollback := errors.New("test rollback")
	for _, outcome := range []error{rollback, nil} {
		err := db.TransactionContext(ctx, func(tx context.Context) error {
			if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(tx, oro.Map{"Name": "After"}); err != nil {
				return err
			}
			if _, err := apps.Update(tx, created.ID, APIAppInput{Name: "After"}); err != nil {
				return err
			}
			if err := check(tx, "After"); err != nil {
				return err
			}
			if len(svc.cache.admins) != 1 || len(apps.cache) != 1 {
				return errors.New("invalidated shared entries before commit")
			}
			if err := check(ctx, "Before"); err != nil {
				return err
			}
			return outcome
		})
		if !errors.Is(err, outcome) {
			t.Fatalf("transaction result: %v", err)
		}
		if outcome != nil {
			if err := check(ctx, "Before"); err != nil {
				t.Fatal(err)
			}
		} else if err := check(ctx, "After"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoginRejectsMissingPasswordHash(t *testing.T) {
	ctx := t.Context()
	db := setupAuthCacheDB(t)
	svc := NewAuth(aula.New().Database(db).Kit())
	if _, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "unconfigured", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(ctx, "unconfigured", "aula-dummy-password-check", false); err == nil {
		t.Fatal("a timing-only password hash must never grant a session")
	}
	if exists, err := db.Use[model.Session]().Exists(ctx); err != nil || exists {
		t.Fatalf("unexpected session after login rejection: exists=%v, err=%v", exists, err)
	}
}

func TestLocalAuthCacheFirstReadBetweenWriteAndCommit(t *testing.T) {
	ctx := t.Context()
	db := setupAuthCacheDB(t)
	kit := aula.New().Database(db).Kit()
	if err := kit.Config().Set("app.system.local_auth_cache", true); err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "editor", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewAuth(kit)
	// No authentication request has warmed the cache before the write.
	err = db.TransactionContext(ctx, func(tx context.Context) error {
		if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(tx, oro.Map{"Enabled": false}); err != nil {
			return err
		}
		before, err := svc.loadAdmin(ctx, admin.ID)
		if err != nil {
			return err
		}
		if before == nil || !before.Enabled {
			return errors.New("a reader outside the transaction saw an uncommitted change")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if after, err := svc.loadAdmin(ctx, admin.ID); err != nil || after == nil || after.Enabled {
		t.Fatalf("stale state survived commit: %v", err)
	}
}

func TestRevokeSessionsJoinsOuterTransaction(t *testing.T) {
	ctx := t.Context()
	db := setupAuthCacheDB(t)
	kit := aula.New().Database(db).Kit()
	if err := kit.Config().Set("app.system.local_auth_cache", true); err != nil {
		t.Fatal(err)
	}
	svc := NewAuth(kit)
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "editor", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	hash := TokenHash("other")
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{AdminID: admin.ID, TokenHash: hash, Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	if row, err := svc.loadSession(ctx, hash); err != nil || row == nil {
		t.Fatalf("missing session: %v", err)
	}
	rollback := errors.New("test rollback")
	for _, outcome := range []error{rollback, nil} {
		err := db.TransactionContext(ctx, func(tx context.Context) error {
			n, err := svc.RevokeSessions(tx, admin.ID, admin.ID, "current", "127.0.0.1")
			if err != nil || n != 1 {
				return fmt.Errorf("revoked %d sessions: %v", n, err)
			}
			if row, err := svc.loadSession(tx, hash); err != nil || row != nil {
				return fmt.Errorf("session visible inside transaction: %v", err)
			}
			if len(svc.cache.sessions) == 0 {
				return errors.New("session evicted before outer commit")
			}
			return outcome
		})
		if !errors.Is(err, outcome) {
			t.Fatalf("transaction result: %v", err)
		}
		if row, err := svc.loadSession(ctx, hash); err != nil || (row != nil) != (outcome != nil) {
			t.Fatalf("unexpected session after transaction: %v", err)
		}
		if count, err := db.Use[model.Log]().Count(ctx); err != nil || (outcome != nil && count != 0) || (outcome == nil && count != 1) {
			t.Fatalf("unexpected revocation audit count %d: %v", count, err)
		}
	}
}
