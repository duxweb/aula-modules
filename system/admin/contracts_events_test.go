package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
	"golang.org/x/crypto/bcrypt"
)

type realAuthTest struct {
	t    *testing.T
	app  *aula.App
	kit  *aula.Kit
	db   *oro.DB
	root string
}

func newRealAuthTest(t *testing.T) *realAuthTest {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "primary.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	app := aula.New().Setup(aula.SetupConfig{Root: root}).Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{})
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	manager := app.Kit().Setup()
	if err := manager.Configure(ctx, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "primary.sqlite")}, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
		_ = db.Close(ctx)
		t.Fatal(err)
	}
	if err := manager.Complete(ctx, func(context.Context) error { return nil }); err != nil {
		_ = db.Close(ctx)
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		_ = db.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	return &realAuthTest{t: t, app: app, kit: app.Kit(), db: db, root: root}
}

func (f *realAuthTest) openSecondaryDB() *oro.DB {
	f.t.Helper()
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, f.root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(f.root, "secondary.sqlite"),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}, &model.UploadedFile{}, &model.QueueJobRecord{}, &model.Log{}); err != nil {
		_ = db.Close(ctx)
		f.t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		_ = db.Close(ctx)
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = db.Close(ctx) })
	return db
}

func (f *realAuthTest) do(method, target string, body io.Reader, contentType, token string) *httptest.ResponseRecorder {
	f.t.Helper()
	if !strings.HasPrefix(target, "/api/") && !strings.HasPrefix(target, "/admin/") {
		target = "/api/admin" + target
	}
	req := httptest.NewRequest(method, target, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.kit.RouteRegistry().Handler().ServeHTTP(w, req)
	return w
}

func (f *realAuthTest) doJSON(method, target string, body any, token string) *httptest.ResponseRecorder {
	f.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.do(method, target, bytes.NewReader(data), "application/json", token)
}

func TestContractsTargetDBIsolationAndLifecycle(t *testing.T) {
	f := newRealAuthTest(t)
	ctx := context.Background()
	secondary := f.openSecondaryDB()

	var adminEvents atomic.Int32
	f.kit.Events().On(contract.EventAdminCreating, func(context.Context, *event.EventOf[contract.AdminCreatingEvent]) error {
		adminEvents.Add(1)
		return nil
	}, event.Isolate(false))

	// 1. EnsureOwner must reject dual password inputs and bad hashes.
	if _, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Target:       contract.Target{DB: secondary},
		Username:     "owner",
		Password:     "secret123",
		PasswordHash: "ignored",
	}); !errors.Is(err, contract.ErrPassword) {
		t.Fatalf("dual password err = %v, want ErrPassword", err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Target:       contract.Target{DB: secondary},
		Username:     "owner",
		PasswordHash: "not-a-bcrypt-hash",
	}); !errors.Is(err, contract.ErrPassword) {
		t.Fatalf("bad hash err = %v, want ErrPassword", err)
	}

	// 2. EnsureOwner with pre-computed bcrypt hash writes only to secondary DB and emits no EventAdminCreating.
	preHash, err := bcrypt.GenerateFromPassword([]byte("initialPass1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	owner1, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Target:       contract.Target{DB: secondary},
		Username:     "owner",
		Name:         "Owner One",
		PasswordHash: string(preHash),
		RoleName:     "Tenant Owner",
	})
	if err != nil {
		t.Fatalf("EnsureOwner failed: %v", err)
	}
	if !owner1.Created || owner1.ID == 0 || owner1.RoleID == 0 {
		t.Fatalf("unexpected owner1 = %+v", owner1)
	}
	if adminEvents.Load() != 0 {
		t.Fatalf("EnsureOwner emitted EventAdminCreating %d times, want 0", adminEvents.Load())
	}

	// Default DB must remain untouched.
	defaultCounts, err := aula.Request(ctx, f.kit, contract.AdminStats, contract.AdminStatsInput{})
	if err != nil {
		t.Fatal(err)
	}
	if defaultCounts.Admins != 0 || defaultCounts.Roles != 0 {
		t.Fatalf("default DB polluted: %+v", defaultCounts)
	}

	// 3. Repeating EnsureOwner is idempotent and leaves password/role unchanged.
	owner2, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Target:   contract.Target{DB: secondary},
		Username: "owner",
		Name:     "Ignored",
		Password: "newPassword99",
		RoleName: "Other Role",
	})
	if err != nil {
		t.Fatalf("repeat EnsureOwner failed: %v", err)
	}
	if owner2.Created || owner2.ID != owner1.ID || owner2.RoleID != owner1.RoleID {
		t.Fatalf("repeat owner2 = %+v, want same ID/RoleID with Created=false", owner2)
	}
	row, err := secondary.Use[model.Administrator]().SelectHidden("PasswordHash").Where("ID", owner1.ID).First(ctx)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte("initialPass1")) != nil {
		t.Fatalf("repeat EnsureOwner altered original password: %v", err)
	}

	// OnlyIfEmpty skips creation when any admin exists.
	skipped, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Target:      contract.Target{DB: secondary},
		Username:    "second",
		Password:    "secret123",
		OnlyIfEmpty: true,
	})
	if err != nil || skipped.Created || skipped.ID != 0 {
		t.Fatalf("OnlyIfEmpty returned %+v, err=%v; want empty", skipped, err)
	}

	// 4. IssueSession validates TTL, truncates Device to 64 runes, and writes only to secondary DB.
	if _, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		Target: contract.Target{DB: secondary},
		TTL:    0,
	}); err == nil {
		t.Fatal("expected error for TTL=0")
	}
	if _, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		Target: contract.Target{DB: secondary},
		TTL:    13 * time.Hour,
	}); err == nil {
		t.Fatal("expected error for TTL>12h")
	}
	longDevice := strings.Repeat("d", 80)
	issued, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		Target: contract.Target{DB: secondary},
		Device: longDevice,
		TTL:    time.Hour,
	})
	if err != nil || issued.Token == "" || issued.Admin.ID != owner1.ID {
		t.Fatalf("IssueSession = %+v, err=%v", issued, err)
	}
	sess, err := secondary.Use[model.Session]().Where("TokenHash", service.TokenHash(issued.Token)).First(ctx)
	if err != nil || sess == nil || len([]rune(sess.Device)) != 64 {
		t.Fatalf("unexpected secondary session = %+v, err=%v", sess, err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		Target:  contract.Target{DB: secondary},
		AdminID: 9999,
		TTL:     time.Hour,
	}); !errors.Is(err, contract.ErrAdminNotFound) {
		t.Fatalf("missing admin IssueSession err = %v, want ErrAdminNotFound", err)
	}

	// 5. ResetAdminPassword validates password, missing user, updates hash, and deletes sessions.
	if _, err := aula.Request(ctx, f.kit, contract.ResetAdminPassword, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: secondary},
		Username: "owner",
		Password: "123",
	}); !errors.Is(err, contract.ErrPassword) {
		t.Fatalf("short password err = %v, want ErrPassword", err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.ResetAdminPassword, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: secondary},
		Username: "nobody",
		Password: "newPassword1",
	}); !errors.Is(err, contract.ErrAdminNotFound) {
		t.Fatalf("missing user err = %v, want ErrAdminNotFound", err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.ResetAdminPassword, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: secondary},
		Username: "owner",
		Password: "newPassword1",
	}); err != nil {
		t.Fatalf("ResetAdminPassword failed: %v", err)
	}
	sessCount, err := secondary.Use[model.Session]().Count(ctx)
	if err != nil || sessCount != 0 {
		t.Fatalf("sessions after reset = %d, err=%v; want 0", sessCount, err)
	}

	// 6. RevokeSessions supports single-admin and all-session revocation.
	if _, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{Target: contract.Target{DB: secondary}, AdminID: owner1.ID, TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{Target: contract.Target{DB: secondary}, AdminID: owner1.ID, TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	removed, err := aula.Request(ctx, f.kit, contract.RevokeSessions, contract.RevokeSessionsInput{Target: contract.Target{DB: secondary}})
	if err != nil || removed != 2 {
		t.Fatalf("RevokeSessions removed = %d, err=%v; want 2", removed, err)
	}

	// 7. Read-only contracts: ListAdmins, AdminStats (with/without lock), StorageUsage, FileExists, RunningJobs.
	listed, err := aula.Request(ctx, f.kit, contract.ListAdmins, contract.ListAdminsInput{Target: contract.Target{DB: secondary}, Limit: 500})
	if err != nil || len(listed) != 1 || listed[0].Username != "owner" || !listed[0].Superuser {
		t.Fatalf("ListAdmins = %+v, err=%v", listed, err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.AdminStats, contract.AdminStatsInput{Target: contract.Target{DB: secondary}, Lock: true}); !errors.Is(err, oro.ErrTransactionRequired) {
		t.Fatalf("AdminStats(Lock:true) outside tx err = %v, want ErrTransactionRequired", err)
	}
	if err := secondary.TransactionContext(ctx, func(txCtx context.Context) error {
		counts, err := aula.Request(txCtx, f.kit, contract.AdminStats, contract.AdminStatsInput{Target: contract.Target{DB: secondary}, Lock: true})
		if err != nil || counts.Admins != 1 || counts.Roles != 1 {
			return fmt.Errorf("locked AdminStats = %+v, err=%v", counts, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Unix()
	files := []*model.UploadedFile{
		{ID: "f_stored", Path: "p/1", Size: 100, Completed: true, Retired: false},
		{ID: "f_pending", Path: "p/2", Size: 40, Completed: false, Retired: false, ExpiresAt: now + 60},
		{ID: "f_expired", Path: "p/3", Size: 99, Completed: false, Retired: false, ExpiresAt: now - 60},
		{ID: "f_retired", Path: "p/4", Size: 200, Completed: true, Retired: true},
	}
	for _, rec := range files {
		if _, err := secondary.Use[model.UploadedFile]().Create(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	usage, err := aula.Request(ctx, f.kit, contract.StorageUsage, contract.StorageUsageInput{Target: contract.Target{DB: secondary}})
	if err != nil || usage.Stored != 100 || usage.Pending != 40 {
		t.Fatalf("StorageUsage = %+v, err=%v; want stored=100 pending=40", usage, err)
	}
	if _, err := aula.Request(ctx, f.kit, contract.StorageUsage, contract.StorageUsageInput{Target: contract.Target{DB: secondary}, Lock: true}); !errors.Is(err, oro.ErrTransactionRequired) {
		t.Fatalf("StorageUsage(Lock:true) outside tx err = %v, want ErrTransactionRequired", err)
	}
	if err := secondary.TransactionContext(ctx, func(txCtx context.Context) error {
		locked, err := aula.Request(txCtx, f.kit, contract.StorageUsage, contract.StorageUsageInput{Target: contract.Target{DB: secondary}, Lock: true})
		if err != nil || locked.Stored != 100 || locked.Pending != 40 {
			return fmt.Errorf("locked StorageUsage = %+v, err=%v", locked, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Explicit transaction-bound Target.DB (without TransactionContext/WithTx) must also satisfy Lock: true.
	if err := secondary.Transaction(ctx, func(tx *oro.DB) error {
		counts, err := aula.Request(ctx, f.kit, contract.AdminStats, contract.AdminStatsInput{Target: contract.Target{DB: tx}, Lock: true})
		if err != nil || counts.Admins != 1 || counts.Roles != 1 {
			return fmt.Errorf("explicit tx locked AdminStats = %+v, err=%v", counts, err)
		}
		locked, err := aula.Request(ctx, f.kit, contract.StorageUsage, contract.StorageUsageInput{Target: contract.Target{DB: tx}, Lock: true})
		if err != nil || locked.Stored != 100 || locked.Pending != 40 {
			return fmt.Errorf("explicit tx locked StorageUsage = %+v, err=%v", locked, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"f_stored", "f_pending", "f_retired"} {
		exists, err := aula.Request(ctx, f.kit, contract.FileExists, contract.FileExistsInput{Target: contract.Target{DB: secondary}, ID: id})
		if err != nil || !exists {
			t.Fatalf("FileExists(%s) = %v, err=%v; want true", id, exists, err)
		}
	}
	if exists, err := aula.Request(ctx, f.kit, contract.FileExists, contract.FileExistsInput{Target: contract.Target{DB: secondary}, ID: "missing"}); err != nil || exists {
		t.Fatalf("FileExists(missing) = %v, err=%v; want false", exists, err)
	}

	if _, err := secondary.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{JobID: "j1", Status: "running", Payload: `{"tenant":2}`, Meta: `{"tenant_id":2}`, QueuedAt: time.Now(), RunAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := secondary.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{JobID: "j2", Status: "succeeded", Payload: `{"tenant":3}`, QueuedAt: time.Now(), RunAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	jobs, err := aula.Request(ctx, f.kit, contract.RunningJobs, contract.RunningJobsInput{Target: contract.Target{DB: secondary}})
	if err != nil || len(jobs) != 1 || jobs[0].JobID != "j1" || jobs[0].Payload != `{"tenant":2}` || jobs[0].Meta != `{"tenant_id":2}` {
		t.Fatalf("RunningJobs = %+v, err=%v", jobs, err)
	}
}

func TestLoginExpiresAtIssueSessionAndAdminPasswordEditRevokesSessions(t *testing.T) {
	f := newRealAuthTest(t)
	ctx := context.Background()

	owner, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Username: "root",
		Name:     "Root",
		Password: "password123",
	})
	if err != nil {
		t.Fatal(err)
	}

	// IssueSession token works against /api/admin/me.
	issued, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		AdminID: owner.ID,
		Device:  "impersonate:1",
		TTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := f.do("GET", "/me", nil, "", issued.Token); w.Code != http.StatusOK {
		t.Fatalf("GET /me with issued session = %d: %s", w.Code, w.Body.String())
	}

	// Login returns expires_at matching 12h default and 30d remember.
	checkLogin := func(remember bool, wantMin, wantMax time.Duration) string {
		before := time.Now().UTC()
		w := f.doJSON("POST", "/login", map[string]any{"username": "root", "password": "password123", "remember": remember}, "")
		if w.Code != http.StatusOK {
			t.Fatalf("login failed: %d %s", w.Code, w.Body.String())
		}
		var resp struct {
			Data service.LoginResult `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		delta := resp.Data.ExpiresAt.Sub(before)
		if delta < wantMin || delta > wantMax {
			t.Fatalf("remember=%v expires_at delta = %s, want [%s, %s]", remember, delta, wantMin, wantMax)
		}
		return resp.Data.Token
	}
	rootToken := checkLogin(false, 11*time.Hour+50*time.Minute, 12*time.Hour+10*time.Minute)
	_ = checkLogin(true, 29*24*time.Hour+23*time.Hour, 30*24*time.Hour+time.Hour)

	// Create second admin and sign them in.
	w := f.doJSON("POST", "/administrators", map[string]any{
		"username": "bob",
		"name":     "Bob",
		"password": "bobPassword1",
		"enabled":  true,
	}, rootToken)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("create bob failed: %d %s", w.Code, w.Body.String())
	}
	bob, err := f.db.Use[model.Administrator]().Where("Username", "bob").First(ctx)
	if err != nil || bob == nil {
		t.Fatalf("find bob: %v %v", bob, err)
	}
	bobLogin := f.doJSON("POST", "/login", map[string]any{"username": "bob", "password": "bobPassword1"}, "")
	if bobLogin.Code != http.StatusOK {
		t.Fatalf("bob login failed: %d %s", bobLogin.Code, bobLogin.Body.String())
	}
	var bobResp struct {
		Data service.LoginResult `json:"data"`
	}
	_ = json.Unmarshal(bobLogin.Body.Bytes(), &bobResp)
	if w := f.do("GET", "/me", nil, "", bobResp.Data.Token); w.Code != http.StatusOK {
		t.Fatalf("bob /me before password change = %d", w.Code)
	}

	// Editing bob's password as root must revoke bob's active sessions immediately.
	w = f.doJSON("PUT", fmt.Sprintf("/administrators/%d", bob.ID), map[string]any{"password": "bobNewPassword2"}, rootToken)
	if w.Code != http.StatusOK {
		t.Fatalf("edit bob password = %d: %s", w.Code, w.Body.String())
	}
	if w := f.do("GET", "/me", nil, "", bobResp.Data.Token); w.Code != http.StatusUnauthorized {
		t.Fatalf("bob old token after password reset = %d, want 401", w.Code)
	}

	// Expired issued session cannot authenticate.
	expired, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		AdminID: bob.ID,
		TTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Use[model.Session]().Where("TokenHash", service.TokenHash(expired.Token)).Update(ctx, oro.Map{"Expires": time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	if w := f.do("GET", "/me", nil, "", expired.Token); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token /me = %d, want 401", w.Code)
	}
}

func TestEventAdminCreatingQuotaAndConcurrency(t *testing.T) {
	f := newRealAuthTest(t)
	ctx := context.Background()

	owner, err := aula.Request(ctx, f.kit, contract.EnsureOwner, contract.EnsureOwnerInput{
		Username: "root",
		Name:     "Root",
		Password: "password123",
	})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := aula.Request(ctx, f.kit, contract.IssueSession, contract.IssueSessionInput{
		AdminID: owner.ID,
		TTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var sawTx atomic.Bool
	f.kit.Events().On(contract.EventAdminCreating, func(evCtx context.Context, _ *event.EventOf[contract.AdminCreatingEvent]) error {
		if oro.TxFromContext(evCtx, f.kit.DB()) != nil {
			sawTx.Store(true)
		}
		mu.Lock()
		defer mu.Unlock()
		count, err := f.kit.DB().Use[model.Administrator]().UsePrimary().Count(evCtx)
		if err != nil {
			return err
		}
		if count >= 2 {
			return &route.HTTPError{Status: http.StatusConflict, Message: "admin quota reached"}
		}
		return nil
	}, event.Isolate(false))

	// Two requests race for the single remaining administrator slot (root occupies 1 of 2).
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	bodies := make([]string, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := f.doJSON("POST", "/administrators", map[string]any{
				"username": fmt.Sprintf("user%d", idx),
				"name":     fmt.Sprintf("User %d", idx),
				"password": "password123",
				"enabled":  true,
			}, issued.Token)
			statuses[idx] = w.Code
			bodies[idx] = w.Body.String()
		}(i)
	}
	wg.Wait()

	if !sawTx.Load() {
		t.Fatal("EventAdminCreating did not carry an active transaction for kit.DB()")
	}
	var succeeded, rejected int
	for i, code := range statuses {
		switch code {
		case http.StatusOK, http.StatusCreated:
			succeeded++
		case http.StatusConflict:
			rejected++
			if !strings.Contains(bodies[i], "admin quota reached") {
				t.Fatalf("conflict response missing listener message: %s", bodies[i])
			}
		}
	}
	if succeeded != 1 || rejected != 1 {
		t.Fatalf("statuses = %v, bodies = %v; want exactly 1 success and 1 conflict", statuses, bodies)
	}
	total, err := f.db.Use[model.Administrator]().Count(ctx)
	if err != nil || total != 2 {
		t.Fatalf("total admins = %d, err=%v; want 2", total, err)
	}
}

func TestEventFileCreatingAndCompleted(t *testing.T) {
	test := newFileTest(t, nil)
	ctx := context.Background()
	test.actor("valid", 0, []string{"*"})
	test.app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(test.root, "storage"))))

	// Configure a local public disk and backend upload mode.
	var reject atomic.Bool
	reject.Store(true)
	var sawTx atomic.Bool
	var completedEvents []contract.FileCompletedEvent
	var completedMu sync.Mutex

	test.app.Kit().Events().On(contract.EventFileCreating, func(evCtx context.Context, _ *event.EventOf[contract.FileCreatingEvent]) error {
		if oro.TxFromContext(evCtx, test.app.Kit().DB()) != nil {
			sawTx.Store(true)
		}
		if reject.Load() {
			return &route.HTTPError{Status: http.StatusConflict, Message: "storage quota exceeded"}
		}
		return nil
	}, event.Isolate(false))
	// EventFileCompleted listener returns an error; it must NOT break the upload response.
	test.app.Kit().Events().On(contract.EventFileCompleted, func(_ context.Context, ev *event.EventOf[contract.FileCompletedEvent]) error {
		completedMu.Lock()
		completedEvents = append(completedEvents, ev.Payload)
		completedMu.Unlock()
		return errors.New("metering failure should be isolated")
	})

	// 1. /upload/sign rejection preserves 409 and leaves no row.
	w := test.json("POST", "/upload/sign", map[string]any{"name": "a.txt", "size": 5, "type": "text/plain"}, "valid")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "storage quota exceeded") {
		t.Fatalf("/upload/sign = %d %s; want 409 storage quota exceeded", w.Code, w.Body.String())
	}

	// 2. /upload backend multipart rejection preserves 409 and cleans up disk file.
	multipartBody := func(name, content string) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, content)
		_ = writer.Close()
		return &buf, writer.FormDataContentType()
	}
	buf, ct := multipartBody("b.txt", "hello")
	w = test.request("POST", "/upload", buf, ct, "valid")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "storage quota exceeded") {
		t.Fatalf("/upload = %d %s; want 409 storage quota exceeded", w.Code, w.Body.String())
	}

	// 3. /files private library rejection preserves 409 and leaves no file on disk.
	buf, ct = multipartBody("c.txt", "hello")
	w = test.request("POST", "/files", buf, ct, "valid")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "storage quota exceeded") {
		t.Fatalf("/files = %d %s; want 409 storage quota exceeded", w.Code, w.Body.String())
	}
	// 3b. /file-attachments/{resource}/{id} rejection also preserves 409 and cleans up disk.
	parent := createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: 1, DepartmentID: 0})
	buf, ct = multipartBody("d.txt", "hello")
	w = test.request("POST", fmt.Sprintf("/file-attachments/%s/%d", workOrderResource, parent.ID), buf, ct, "valid")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "storage quota exceeded") {
		t.Fatalf("/file-attachments = %d %s; want 409 storage quota exceeded", w.Code, w.Body.String())
	}
	if entries, err := os.ReadDir(filepath.Join(test.root, "storage", "system-private-files", "private", "objects")); err == nil && len(entries) != 0 {
		t.Fatalf("expected private object cleanup on rejection, found %d files", len(entries))
	}
	if count, err := test.db.Use[model.UploadedFile]().Count(ctx); err != nil || count != 0 {
		t.Fatalf("expected 0 uploaded_files rows after rejections, got %d (err=%v)", count, err)
	}
	if !sawTx.Load() {
		t.Fatal("EventFileCreating did not execute inside a transaction")
	}

	// 4. Allow uploads and verify /upload/sign -> PUT -> /upload/complete emits EventFileCompleted.
	reject.Store(false)
	ticket := test.ticket("ok.txt", 5, "text/plain")
	w = test.request("PUT", ticket.URL, strings.NewReader("hello"), "text/plain", "")
	test.expect(w, http.StatusNoContent)
	w = test.json("POST", "/upload/complete", ticket.Complete, "valid")
	test.expect(w, http.StatusOK)
	// Repeating /upload/complete is idempotent and must not emit EventFileCompleted again.
	w = test.json("POST", "/upload/complete", ticket.Complete, "valid")
	test.expect(w, http.StatusOK)

	completedMu.Lock()
	got := append([]contract.FileCompletedEvent(nil), completedEvents...)
	completedMu.Unlock()
	if len(got) != 1 || got[0].ID != ticket.Complete["ticket"] || got[0].Size != 5 {
		t.Fatalf("EventFileCompleted = %+v, want single ID=%s Size=5", got, ticket.Complete["ticket"])
	}
}
