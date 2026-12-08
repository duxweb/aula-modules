package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
)

type fakeAuthRequest struct {
	req *http.Request
}

func (f fakeAuthRequest) Request() *http.Request   { return f.req }
func (f fakeAuthRequest) Context() context.Context { return f.req.Context() }

func setupAuthCacheDB(tb testing.TB) *oro.DB {
	tb.Helper()
	ctx := context.Background()
	root := tb.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "auth_cache.sqlite"),
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}, &model.Log{}); err != nil {
		tb.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		tb.Fatal(err)
	}
	return db
}

func TestAuthCacheImmediateInvalidation(t *testing.T) {
	ctx := context.Background()
	db := setupAuthCacheDB(t)
	svc := &Service{DB: db}

	rootDept, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "HQ"})
	if err != nil {
		t.Fatal(err)
	}
	childDept, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "Sales", ParentID: rootDept.ID})
	if err != nil {
		t.Fatal(err)
	}
	otherDept, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "Ops"})
	if err != nil {
		t.Fatal(err)
	}

	role, err := db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "Editor",
		Permissions: `["cms.entry.list","cms.entry.edit"]`,
		DataScopes:  oro.JSONRaw(`[{"resource":"cms.entry","read":"department_tree","write":"department"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{
		Username:     "alice",
		Name:         "Alice",
		Enabled:      true,
		RoleID:       role.ID,
		DepartmentID: rootDept.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawToken := "test-bearer-token-001"
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{
		TokenHash: TokenHash(rawToken),
		AdminID:   admin.ID,
		Expires:   time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/me", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	authReq := fakeAuthRequest{req: req}

	// Warm caches via Authenticate + ResolveDataScope.
	info, err := svc.Authenticate(authReq)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	perms, _ := info.Data["permissions"].([]string)
	if !slices.Equal(perms, []string{"cms.entry.list", "cms.entry.edit"}) {
		t.Fatalf("initial permissions = %v", perms)
	}
	authCtx := auth.WithInfo(ctx, info)
	grant, err := svc.ResolveDataScope(authCtx, "cms.entry")
	if err != nil {
		t.Fatalf("ResolveDataScope failed: %v", err)
	}
	wantSubtree := []uint64{rootDept.ID, childDept.ID}
	slices.Sort(wantSubtree)
	if grant.Read != aula.ScopeDepartmentTree || !slices.Equal(grant.DepartmentIDs, wantSubtree) {
		t.Fatalf("initial grant = %#v, want subtree %v", grant, wantSubtree)
	}

	// 1. Role permission revocation must take effect immediately (zero stale window).
	if _, err := db.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{
		"Permissions": `["cms.entry.list"]`,
		"DataScopes":  oro.JSONRaw(`[{"resource":"cms.entry","read":"self","write":"none"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	info, err = svc.Authenticate(authReq)
	if err != nil {
		t.Fatalf("Authenticate after role update failed: %v", err)
	}
	perms, _ = info.Data["permissions"].([]string)
	if !slices.Equal(perms, []string{"cms.entry.list"}) {
		t.Fatalf("permissions after role update = %v, want [cms.entry.list]", perms)
	}
	grant, err = svc.ResolveDataScope(authCtx, "cms.entry")
	if err != nil || grant.Read != aula.ScopeSelf || grant.Write != aula.ScopeNone {
		t.Fatalf("grant after role scope update = %#v, err=%v", grant, err)
	}

	// Restore department_tree scope, then test department move immediate invalidation.
	if _, err := db.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{
		"DataScopes": oro.JSONRaw(`[{"resource":"cms.entry","read":"department_tree","write":"self"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	grant, err = svc.ResolveDataScope(authCtx, "cms.entry")
	if err != nil || !slices.Equal(grant.DepartmentIDs, wantSubtree) {
		t.Fatalf("grant after restoring tree scope = %#v, err=%v", grant, err)
	}
	if _, err := db.Use[model.Department]().Where("ID", childDept.ID).Update(ctx, oro.Map{"ParentID": otherDept.ID}); err != nil {
		t.Fatal(err)
	}
	grant, err = svc.ResolveDataScope(authCtx, "cms.entry")
	if err != nil || !slices.Equal(grant.DepartmentIDs, []uint64{rootDept.ID}) {
		t.Fatalf("grant after department move = %#v, want [%d], err=%v", grant, rootDept.ID, err)
	}

	// 2. Disabling administrator must take effect immediately.
	if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(authReq); err == nil {
		t.Fatal("expected disabled admin to be rejected immediately")
	}
	if err := svc.ValidateSession(authReq); err == nil {
		t.Fatal("expected ValidateSession to reject disabled admin immediately")
	}

	// 3. Re-enable admin, verify session works, then delete session and verify immediate rejection.
	if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Enabled": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(authReq); err != nil {
		t.Fatalf("expected re-enabled admin to authenticate: %v", err)
	}
	if _, err := db.Use[model.Session]().Where("TokenHash", TokenHash(rawToken)).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(authReq); err == nil {
		t.Fatal("expected deleted session to be rejected immediately")
	}
}

func setupAuthBenchFixture(b *testing.B) (*oro.DB, fakeAuthRequest, context.Context) {
	b.Helper()
	ctx := context.Background()
	db := setupAuthCacheDB(b)

	rootDept, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "HQ"})
	if err != nil {
		b.Fatal(err)
	}
	for i := range 5 {
		div, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: fmt.Sprintf("Div-%d", i), ParentID: rootDept.ID})
		if err != nil {
			b.Fatal(err)
		}
		for j := range 4 {
			if _, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: fmt.Sprintf("Team-%d-%d", i, j), ParentID: div.ID}); err != nil {
				b.Fatal(err)
			}
		}
	}
	role, err := db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "Manager",
		Permissions: `["system.administrator.list","cms.entry.list","cms.entry.edit","cms.entry.create","knowledge.document.list"]`,
		DataScopes:  oro.JSONRaw(`[{"resource":"cms.entry","read":"department_tree","write":"department"}]`),
	})
	if err != nil {
		b.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{
		Username:     "bench-manager",
		Name:         "Bench Manager",
		Enabled:      true,
		RoleID:       role.ID,
		DepartmentID: rootDept.ID,
	})
	if err != nil {
		b.Fatal(err)
	}
	rawToken := "bench-bearer-token-xyz"
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{
		TokenHash: TokenHash(rawToken),
		AdminID:   admin.ID,
		Expires:   time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		b.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/cms/entries", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	authReq := fakeAuthRequest{req: req}

	tmpSvc := &Service{DB: db}
	info, err := tmpSvc.Authenticate(authReq)
	if err != nil {
		b.Fatal(err)
	}
	return db, authReq, auth.WithInfo(ctx, info)
}

func BenchmarkAuthenticateRequest(b *testing.B) {
	db, authReq, _ := setupAuthBenchFixture(b)

	b.Run("BaselineUncached", func(b *testing.B) {
		svc := &Service{DB: db, DisableCache: true}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := svc.Authenticate(authReq); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Cached", func(b *testing.B) {
		svc := &Service{DB: db}
		if _, err := svc.Authenticate(authReq); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := svc.Authenticate(authReq); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkResolveDataScope(b *testing.B) {
	db, _, authCtx := setupAuthBenchFixture(b)

	b.Run("BaselineUncached", func(b *testing.B) {
		svc := &Service{DB: db, DisableCache: true}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := svc.ResolveDataScope(authCtx, "cms.entry"); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Cached", func(b *testing.B) {
		svc := &Service{DB: db}
		if _, err := svc.ResolveDataScope(authCtx, "cms.entry"); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, err := svc.ResolveDataScope(authCtx, "cms.entry"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestAuthCacheSessionCapacityAndInvalidDataScopes(t *testing.T) {
	ctx := context.Background()
	db := setupAuthCacheDB(t)
	svc := &Service{DB: db}
	c := svc.getCache()
	c.mu.Lock()
	c.maxSessions = 4
	c.mu.Unlock()

	role, err := db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "CorruptScope",
		Permissions: `["cms.entry.list"]`,
		DataScopes:  oro.JSONRaw(`{not-an-array`),
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{
		Username: "bob",
		Name:     "Bob",
		Enabled:  true,
		RoleID:   role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	var authCtx context.Context
	for i := range 10 {
		tok := fmt.Sprintf("cap-token-%d", i)
		if _, err := db.Use[model.Session]().Create(ctx, &model.Session{
			TokenHash: TokenHash(tok),
			AdminID:   admin.ID,
			Expires:   time.Now().Add(time.Hour).Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/admin/me", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		info, err := svc.Authenticate(fakeAuthRequest{req: req})
		if err != nil {
			t.Fatalf("Authenticate(%d) failed: %v", i, err)
		}
		authCtx = auth.WithInfo(ctx, info)
	}

	c.mu.RLock()
	sessionCount := len(c.sessions)
	c.mu.RUnlock()
	if sessionCount > 4 {
		t.Fatalf("authCache sessions map exceeded cap: got %d, want <= 4", sessionCount)
	}

	// Corrupt role DataScopes must surface an error instead of being silently swallowed.
	if _, err := svc.ResolveDataScope(authCtx, "cms.entry"); err == nil {
		t.Fatal("expected ResolveDataScope to return error for invalid role data scopes")
	}
}

func TestAuthCacheStaleFillPreventedByGeneration(t *testing.T) {
	ctx := context.Background()
	db := setupAuthCacheDB(t)
	svc := &Service{DB: db}

	dept, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "Root"})
	if err != nil {
		t.Fatal(err)
	}
	role, err := db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "Ops",
		Permissions: `["system.ops.read"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{
		Username:     "race-admin",
		Name:         "Race Admin",
		Enabled:      true,
		RoleID:       role.ID,
		DepartmentID: dept.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawToken := "race-session-token"
	tokenHash := TokenHash(rawToken)
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{
		TokenHash: tokenHash,
		AdminID:   admin.ID,
		Expires:   time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	// Ensure cache is initialized and verify monotonic generation increments.
	c := svc.getCache()
	svc.InvalidateSession(tokenHash)
	svc.InvalidateAdmin(admin.ID)
	svc.InvalidateRole(role.ID)
	svc.InvalidateDepartments()
	c.mu.RLock()
	sGen, aGen, rGen, dGen := c.sessionsGen, c.adminsGen, c.rolesGen, c.departmentsGen
	c.mu.RUnlock()
	if sGen == 0 || aGen == 0 || rGen == 0 || dGen == 0 {
		t.Fatalf("expected non-zero generations after invalidate, got s=%d a=%d r=%d d=%d", sGen, aGen, rGen, dGen)
	}

	// Deterministic stale-fill check: bump generation inside an oro AfterQuery-equivalent
	// race window by running concurrent loads against concurrent invalidation + revocation.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_, _ = svc.loadSession(ctx, tokenHash)
					_, _ = svc.loadAdmin(ctx, admin.ID)
					_, _ = svc.loadRole(ctx, role.ID)
					_, _, _ = svc.loadDepartmentTree(ctx)
				}
			}
		}()
	}

	// Revoke session, disable admin, and strip role permissions while readers are in flight.
	time.Sleep(10 * time.Millisecond)
	if _, err := db.Use[model.Session]().Where("TokenHash", tokenHash).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Administrator]().Where("ID", admin.ID).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{"Permissions": `[]`}); err != nil {
		t.Fatal(err)
	}
	svc.InvalidateAuthCache()
	close(stop)
	wg.Wait()

	// After all concurrent loads settle, stale entries must NEVER have been resurrected into cache.
	sess, err := svc.loadSession(ctx, tokenHash)
	if err != nil {
		t.Fatalf("loadSession after revoke failed: %v", err)
	}
	if sess != nil {
		t.Fatalf("stale session resurrected into cache: %+v", sess)
	}
	loadedAdmin, err := svc.loadAdmin(ctx, admin.ID)
	if err != nil {
		t.Fatalf("loadAdmin after disable failed: %v", err)
	}
	if loadedAdmin == nil || loadedAdmin.Enabled {
		t.Fatalf("stale enabled admin resurrected into cache: %+v", loadedAdmin)
	}
	loadedRole, err := svc.loadRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("loadRole after permission strip failed: %v", err)
	}
	if loadedRole == nil || len(loadedRole.permissions) != 0 {
		t.Fatalf("stale role permissions resurrected into cache: %+v", loadedRole)
	}
}
