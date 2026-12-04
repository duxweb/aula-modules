package admin_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"golang.org/x/crypto/bcrypt"
)

const (
	revokeSessionsPermission = "system.administrator.revoke_sessions"
	sessionTestPassword      = "only-for-session-tests"
)

type sessionTest struct {
	*uploadTest
	passwordHash string
}

func newSessionTest(t *testing.T) *sessionTest {
	t.Helper()
	ctx, root := context.Background(), t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")})
	if err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{})
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(sessionTestPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return &sessionTest{&uploadTest{t: t, app: app, db: db, root: root}, string(hash)}
}

func (test *sessionTest) administrator(username string, superuser bool, permissions ...string) *model.Administrator {
	test.t.Helper()
	ctx := context.Background()
	admin := &model.Administrator{Username: username, PasswordHash: test.passwordHash, Enabled: true, Superuser: superuser}
	if len(permissions) > 0 {
		encoded, err := json.Marshal(test.app.Kit().Permissions().Normalize(permissions))
		if err != nil {
			test.t.Fatal(err)
		}
		role, err := test.db.Use[model.Role]().Create(ctx, &model.Role{Name: username, Permissions: string(encoded)})
		if err != nil {
			test.t.Fatal(err)
		}
		admin.RoleID = role.ID
	}
	created, err := test.db.Use[model.Administrator]().Create(ctx, admin)
	if err != nil {
		test.t.Fatal(err)
	}
	return created
}

func (test *sessionTest) login(admin *model.Administrator, remember bool) string {
	test.t.Helper()
	w := test.json(http.MethodPost, "/login", map[string]any{"username": admin.Username, "password": sessionTestPassword, "remember": remember}, "")
	if w.Code != http.StatusOK {
		test.t.Fatalf("login for %s returned %d", admin.Username, w.Code)
	}
	var response struct{ Data struct{ Token string } }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.Token == "" {
		test.t.Fatalf("login for %s did not return a token", admin.Username)
	}
	return response.Data.Token
}

func revokeSessionsPath(id uint64) string {
	return fmt.Sprintf("/administrators/%d/revoke-sessions", id)
}

func (test *sessionTest) revoke(token string, admin *model.Administrator, want int64) {
	test.t.Helper()
	w := test.request(http.MethodPost, revokeSessionsPath(admin.ID), nil, "", token)
	test.expect(w, http.StatusOK)
	var result struct{ Data struct{ Revoked *int64 } }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Data.Revoked == nil || *result.Data.Revoked != want {
		test.t.Fatalf("revocation result = %s, want count %d", w.Body, want)
	}
}

func (test *sessionTest) me(token string, want int) {
	test.t.Helper()
	test.expect(test.request(http.MethodGet, "/me", nil, "", token), want)
}

func TestAdministratorSessionRevocation(t *testing.T) {
	test := newSessionTest(t)
	ctx := context.Background()
	root := test.administrator("session-root", true)
	operator := test.administrator("session-operator", false, revokeSessionsPermission)
	editor := test.administrator("session-editor", false, "system.administrator.edit")
	target := test.administrator("session-target", false)
	rootToken, rootOther := test.login(root, false), test.login(root, true)
	operatorToken, editorToken := test.login(operator, false), test.login(editor, false)
	targetToken, targetRemembered := test.login(target, false), test.login(target, true)
	if _, err := test.db.Use[model.Session]().Create(ctx, &model.Session{TokenHash: "expired-test-session", AdminID: target.ID, Expires: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}

	path := revokeSessionsPath(target.ID)
	test.expect(test.request(http.MethodPost, path, nil, "", ""), http.StatusUnauthorized)
	test.expect(test.request(http.MethodPost, path, nil, "", editorToken), http.StatusForbidden)
	test.expect(test.request(http.MethodPost, revokeSessionsPath(root.ID), nil, "", operatorToken), http.StatusForbidden)
	test.expect(test.request(http.MethodPost, revokeSessionsPath(target.ID+100), nil, "", operatorToken), http.StatusNotFound)
	test.me(rootOther, http.StatusOK)
	test.me(targetToken, http.StatusOK)
	test.me(targetRemembered, http.StatusOK)

	w := test.request(http.MethodGet, "/administrators", nil, "", operatorToken)
	test.expect(w, http.StatusOK)
	var list struct {
		Data []struct {
			ID      uint64
			Allowed *bool `json:"can_revoke_sessions"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	allowed := make(map[uint64]*bool, len(list.Data))
	for _, row := range list.Data {
		allowed[row.ID] = row.Allowed
	}
	for id, want := range map[uint64]bool{root.ID: false, operator.ID: true, target.ID: true} {
		if allowed[id] == nil || *allowed[id] != want {
			t.Errorf("administrator %d: can_revoke_sessions should be %t", id, want)
		}
	}

	test.revoke(operatorToken, target, 2)
	test.me(targetToken, http.StatusUnauthorized)
	test.me(targetRemembered, http.StatusUnauthorized)
	test.me(operatorToken, http.StatusOK)
	test.me(editorToken, http.StatusOK)
	test.me(rootOther, http.StatusOK)
	log, err := test.db.Use[model.Log]().Where("Kind", "operation").Where("AdminID", operator.ID).Where("Success", true).First(ctx)
	if want := fmt.Sprintf("%s target=%d revoked=2", revokeSessionsPermission, target.ID); err != nil || log == nil || log.Action != want || log.IP == "" {
		t.Fatalf("no attributable revocation audit for administrator %d: %v", target.ID, err)
	}
	test.revoke(operatorToken, target, 0)
	test.me(test.login(target, false), http.StatusOK)

	if _, err := test.db.Use[model.Role]().Where("ID", operator.RoleID).Update(ctx, oro.Map{"Permissions": `["*"]`}); err != nil {
		t.Fatal(err)
	}
	test.expect(test.request(http.MethodPost, revokeSessionsPath(root.ID), nil, "", operatorToken), http.StatusForbidden)
	test.revoke(rootToken, root, 1)
	test.me(rootToken, http.StatusOK)
	test.me(rootOther, http.StatusUnauthorized)
}

func TestAdministratorSessionRevocationRollsBackWithoutAudit(t *testing.T) {
	test := newSessionTest(t)
	root := test.administrator("session-root", true)
	target := test.administrator("session-target", false)
	rootToken, targetToken := test.login(root, false), test.login(target, false)
	if _, err := test.db.Raw(`ALTER TABLE system_logs RENAME TO unavailable_audit_logs`).Exec(context.Background()); err != nil {
		t.Fatal(err)
	}
	test.expect(test.request(http.MethodPost, revokeSessionsPath(target.ID), nil, "", rootToken), http.StatusInternalServerError)
	test.me(targetToken, http.StatusOK)
}

func TestEndedAdministratorSessionStopsRealtime(t *testing.T) {
	test := newSessionTest(t)
	admin := test.administrator("session-listener", false)
	endedToken, activeToken := test.login(admin, false), test.login(admin, false)
	server := httptest.NewServer(test.app.Kit().RouteRegistry().Handler())
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	openStream := func(token string) *bufio.Reader {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/admin/realtime", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatalf("realtime status %d, content type %s", response.StatusCode, response.Header.Get("Content-Type"))
		}
		reader := bufio.NewReader(response.Body)
		for _, want := range []string{"retry: 3000\n", ": ready\n", "\n"} {
			if got, err := reader.ReadString('\n'); err != nil || got != want {
				t.Fatalf("stream setup returned %q, %v", got, err)
			}
		}
		return reader
	}
	ended, active := openStream(endedToken), openStream(activeToken)
	test.expect(test.request(http.MethodPost, "/logout", nil, "", endedToken), http.StatusOK)
	test.me(endedToken, http.StatusUnauthorized)
	if err := test.app.Kit().Publish(ctx, aula.RealtimeMessage{Channel: "session-test", Type: "checked"}); err != nil {
		t.Fatal(err)
	}
	if got, err := ended.ReadString('\n'); got != "" || err != io.EOF {
		t.Fatalf("ended session stream remained readable: %q, %v", got, err)
	}
	if got, err := active.ReadString('\n'); err != nil || !strings.HasPrefix(got, "id: ") {
		t.Fatalf("active session stream lost the event id: %q, %v", got, err)
	}
	if got, err := active.ReadString('\n'); err != nil || !strings.Contains(got, `"channel":"session-test"`) {
		t.Fatalf("active session stream lost the payload: %q, %v", got, err)
	}
}
