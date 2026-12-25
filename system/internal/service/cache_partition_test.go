package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
)

type partitionCtxKey struct{}

func withTestPartition(ctx context.Context, part string) context.Context {
	return context.WithValue(ctx, partitionCtxKey{}, part)
}

func testPartitionFrom(ctx context.Context) string {
	part, _ := ctx.Value(partitionCtxKey{}).(string)
	return part
}

type routingTestConnector struct {
	dbs map[string]*sql.DB
}

func (c *routingTestConnector) Connect(context.Context) (driver.Conn, error) {
	return &routingTestConn{dbs: c.dbs}, nil
}

func (c *routingTestConnector) Driver() driver.Driver { return nil }

type routingTestConn struct {
	dbs map[string]*sql.DB
}

func (c *routingTestConn) pick(ctx context.Context) *sql.DB {
	part := testPartitionFrom(ctx)
	if db, ok := c.dbs[part]; ok {
		return db
	}
	return c.dbs["a"]
}

func (c *routingTestConn) Prepare(query string) (driver.Stmt, error) {
	return &routingTestStmt{conn: c, query: query}, nil
}
func (c *routingTestConn) PrepareContext(_ context.Context, query string) (driver.Stmt, error) {
	return &routingTestStmt{conn: c, query: query}, nil
}
func (c *routingTestConn) Close() error              { return nil }
func (c *routingTestConn) Begin() (driver.Tx, error) { return nil, driver.ErrSkip }

type routingTestStmt struct {
	conn  *routingTestConn
	query string
}

func (s *routingTestStmt) Close() error  { return nil }
func (s *routingTestStmt) NumInput() int { return -1 }
func (s *routingTestStmt) Exec(args []driver.Value) (driver.Result, error) {
	return nil, driver.ErrSkip
}
func (s *routingTestStmt) Query(args []driver.Value) (driver.Rows, error) {
	return nil, driver.ErrSkip
}
func (s *routingTestStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.conn.ExecContext(ctx, s.query, args)
}
func (s *routingTestStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.conn.QueryContext(ctx, s.query, args)
}

func (c *routingTestConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	rows, err := c.pick(ctx).QueryContext(ctx, query, vals...)
	if err != nil {
		return nil, err
	}
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return nil, err
	}
	return &sqlRowsAdapter{rows: rows, cols: cols}, nil
}

func (c *routingTestConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return c.pick(ctx).ExecContext(ctx, query, vals...)
}

type sqlRowsAdapter struct {
	rows *sql.Rows
	cols []string
}

func (r *sqlRowsAdapter) Columns() []string { return r.cols }
func (r *sqlRowsAdapter) Close() error      { return r.rows.Close() }

func (r *sqlRowsAdapter) Next(dest []driver.Value) error {
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	vals := make([]any, len(dest))
	ptrs := make([]any, len(dest))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := r.rows.Scan(ptrs...); err != nil {
		return err
	}
	for i, v := range vals {
		dest[i] = v
	}
	return nil
}

type dualPartitionEnv struct {
	kit *aula.Kit
	dbA *oro.DB
	dbB *oro.DB
	rdb *oro.DB
}

func newDualPartitionEnv(t *testing.T) *dualPartitionEnv {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	openSQLite := func(name string) *oro.DB {
		db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
			Driver: "sqlite",
			DSN:    filepath.Join(root, name),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}, &model.Menu{}, &model.Dictionary{}, &model.DictionaryItem{}, &model.APIApp{}); err != nil {
			_ = db.Close(ctx)
			t.Fatal(err)
		}
		if err := db.Sync(ctx); err != nil {
			_ = db.Close(ctx)
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close(ctx) })
		return db
	}
	dbA := openSQLite("a.sqlite")
	dbB := openSQLite("b.sqlite")
	sqlA, err := dbA.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	sqlB, err := dbB.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	routingSQL := sql.OpenDB(&routingTestConnector{dbs: map[string]*sql.DB{"a": sqlA, "b": sqlB}})
	t.Cleanup(func() { _ = routingSQL.Close() })

	rdb, err := oro.Open(oro.Config{
		Connections: map[string]oro.ConnectionConfig{
			"default": {Driver: sqlite.Wrap(routingSQL, sqlite.DriverName("sqlite"), sqlite.OwnsDB(false))},
		},
		Timeout: oro.TimeoutConfig{Connect: 5 * time.Second, Query: 10 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close(ctx) })

	app := aula.New().Database(rdb)
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)
	return &dualPartitionEnv{kit: kit, dbA: dbA, dbB: dbB, rdb: rdb}
}

func TestAuthCachePartitionIsolation(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")
	ctxB := withTestPartition(ctx, "b")

	// Admin ID 1 in partition A is a superuser; Admin ID 1 in partition B has no permissions.
	roleA, err := env.dbA.Use[model.Role]().Create(ctx, &model.Role{Name: "All", Permissions: `["*"]`})
	if err != nil {
		t.Fatal(err)
	}
	adminA, err := env.dbA.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "u", Name: "A", RoleID: roleA.ID, Enabled: true, Superuser: false})
	if err != nil {
		t.Fatal(err)
	}
	roleB, err := env.dbB.Use[model.Role]().Create(ctx, &model.Role{Name: "None", Permissions: `[]`})
	if err != nil {
		t.Fatal(err)
	}
	adminB, err := env.dbB.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "u", Name: "B", RoleID: roleB.ID, Enabled: true, Superuser: false})
	if err != nil {
		t.Fatal(err)
	}
	if adminA.ID != 1 || adminB.ID != 1 {
		t.Fatalf("expected both admins to have ID 1, got A=%d B=%d", adminA.ID, adminB.ID)
	}

	svc := &Service{DB: env.rdb, DisableCache: false, partition: env.kit.Partition}
	svc.getCache()

	permsA, err := svc.PermissionsFor(ctxA, 1)
	if err != nil || !slices.Equal(permsA, []string{"*"}) {
		t.Fatalf("partition A permissions = %v, err=%v; want [*]", permsA, err)
	}
	permsB, err := svc.PermissionsFor(ctxB, 1)
	if err != nil || len(permsB) != 0 {
		t.Fatalf("partition B permissions = %v, err=%v; want []", permsB, err)
	}

	// Updating role in B must not evict A's cached role.
	if _, err := env.dbB.Use[model.Role]().Where("ID", roleB.ID).Update(ctx, oro.Map{"Permissions": `["crm.lead.list"]`}); err != nil {
		t.Fatal(err)
	}
	svc.InvalidateRolePartition("b", roleB.ID)
	permsB, err = svc.PermissionsFor(ctxB, 1)
	if err != nil || !slices.Equal(permsB, []string{"crm.lead.list"}) {
		t.Fatalf("partition B updated permissions = %v, err=%v", permsB, err)
	}
	svc.cache.mu.RLock()
	_, stillCachedA := svc.cache.roles[authIDKey{partition: "a", id: roleA.ID}]
	svc.cache.mu.RUnlock()
	if !stillCachedA {
		t.Fatal("invalidating partition B unexpectedly evicted partition A's role cache")
	}
}

func TestMenusCachePartitionIsolation(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")
	ctxB := withTestPartition(ctx, "b")

	if _, err := env.dbA.Use[model.Menu]().Create(ctx, &model.Menu{Kind: "group", PresetKey: "group-a", Title: "Group A", Sort: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.dbB.Use[model.Menu]().Create(ctx, &model.Menu{Kind: "group", PresetKey: "group-b", Title: "Group B", Sort: 10}); err != nil {
		t.Fatal(err)
	}

	menus := NewMenus(env.kit)
	rowsA, err := menus.Rows(ctxA)
	if err != nil || len(rowsA) != 1 || rowsA[0].PresetKey != "group-a" {
		t.Fatalf("partition A menus = %+v, err=%v", rowsA, err)
	}
	rowsB, err := menus.Rows(ctxB)
	if err != nil || len(rowsB) != 1 || rowsB[0].PresetKey != "group-b" {
		t.Fatalf("partition B menus = %+v, err=%v", rowsB, err)
	}
}

func TestDictionariesCachePartitionIsolation(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")
	ctxB := withTestPartition(ctx, "b")

	if _, err := env.dbA.Use[model.DictionaryItem]().Create(ctx, &model.DictionaryItem{Dict: "crm.source", Value: "web", Labels: oro.JSONRaw(`{"en-US":"Web A"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.dbB.Use[model.DictionaryItem]().Create(ctx, &model.DictionaryItem{Dict: "crm.source", Value: "referral", Labels: oro.JSONRaw(`{"en-US":"Ref B"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}

	dicts := NewDictionaries(env.kit)
	entriesA, err := dicts.Stored(ctxA, "crm.source")
	if err != nil || len(entriesA) != 1 || entriesA[0].Value != "web" {
		t.Fatalf("partition A dict = %+v, err=%v", entriesA, err)
	}
	entriesB, err := dicts.Stored(ctxB, "crm.source")
	if err != nil || len(entriesB) != 1 || entriesB[0].Value != "referral" {
		t.Fatalf("partition B dict = %+v, err=%v", entriesB, err)
	}

	// Invalidate partition A only and verify partition B stays cached.
	dicts.invalidate(ctxA, "crm.source")
	if _, cachedB := dicts.entriesCache().Get(dictCacheKey{partition: "b", code: "crm.source"}); !cachedB {
		t.Fatal("invalidating partition A unexpectedly evicted partition B's dictionary cache")
	}

	// Dictionaries.Delete and Order must join outer TransactionContext: rollback keeps both DB and cache intact.
	// Use env.dbA directly because routingTestConn does not implement BeginTx.
	txKit := aula.New().Database(env.dbA).Kit()
	txKit.SetPartition(testPartitionFrom)
	txDicts := NewDictionaries(txKit)
	if _, err := env.dbA.Use[model.Dictionary]().Create(ctx, &model.Dictionary{Code: "custom.tags", Names: oro.JSONRaw(`{"en-US":"Tags"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.dbA.Use[model.DictionaryItem]().Create(ctx, &model.DictionaryItem{Dict: "custom.tags", Value: "a", Sort: 10, Labels: oro.JSONRaw(`{"en-US":"A"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.dbA.Use[model.DictionaryItem]().Create(ctx, &model.DictionaryItem{Dict: "custom.tags", Value: "b", Sort: 20, Labels: oro.JSONRaw(`{"en-US":"B"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if entries, err := txDicts.Stored(ctxA, "custom.tags"); err != nil || len(entries) != 2 {
		t.Fatalf("warm custom.tags = %+v, err=%v", entries, err)
	}

	rollbackErr := oro.ErrTransactionRequired
	if err := env.dbA.TransactionContext(ctxA, func(txCtx context.Context) error {
		if err := txDicts.Order(txCtx, "custom.tags", []string{"b", "a"}); err != nil {
			return err
		}
		if err := txDicts.Delete(txCtx, "custom.tags"); err != nil {
			return err
		}
		return rollbackErr
	}); err != rollbackErr {
		t.Fatalf("expected rollback sentinel, got %v", err)
	}
	if row, err := env.dbA.Use[model.Dictionary]().Where("Code", "custom.tags").First(ctx); err != nil || row == nil {
		t.Fatalf("expected dictionary preserved after rollback, row=%v err=%v", row, err)
	}
	if entries, err := txDicts.Stored(ctxA, "custom.tags"); err != nil || len(entries) != 2 || entries[0].Value != "a" {
		t.Fatalf("expected original cached order after rollback, got %+v err=%v", entries, err)
	}

	// Committing Order invalidates cache after commit.
	if err := env.dbA.TransactionContext(ctxA, func(txCtx context.Context) error {
		return txDicts.Order(txCtx, "custom.tags", []string{"b", "a"})
	}); err != nil {
		t.Fatal(err)
	}
	if entries, err := txDicts.Stored(ctxA, "custom.tags"); err != nil || len(entries) != 2 || entries[0].Value != "b" {
		t.Fatalf("expected reordered entries after commit, got %+v err=%v", entries, err)
	}
}

func TestAPIAppsCachePartitionIsolation(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")
	ctxB := withTestPartition(ctx, "b")

	if _, err := env.dbA.Use[model.APIApp]().Create(ctx, &model.APIApp{
		Name:             "App A",
		AppKey:           "ak_shared_key",
		SecretCiphertext: "secret-a",
		Enabled:          true,
	}); err != nil {
		t.Fatal(err)
	}

	svc := &APIAppService{
		kit:       env.kit,
		partition: env.kit.Partition,
		cache:     make(map[apiAppCacheKey]cachedAPIApp),
	}

	// A cache miss (negative cache) in partition B must not poison partition A.
	appB, err := svc.ResolveApp(ctxB, "ak_shared_key")
	if err != nil || appB != nil {
		t.Fatalf("partition B ResolveApp = %+v, err=%v; want nil", appB, err)
	}
	appA, err := svc.ResolveApp(ctxA, "ak_shared_key")
	if err != nil || appA == nil || appA.Secret != "secret-a" {
		t.Fatalf("partition A ResolveApp = %+v, err=%v; want secret-a", appA, err)
	}
	// Repeating B should still return nil from negative cache without leaking A.
	appB, err = svc.ResolveApp(ctxB, "ak_shared_key")
	if err != nil || appB != nil {
		t.Fatalf("partition B second ResolveApp = %+v, err=%v; want nil", appB, err)
	}
}

func TestParseRawInt64(t *testing.T) {
	tests := []struct {
		name string
		row  oro.Map
		key  string
		want int64
	}{
		{name: "nil row", row: nil, key: "stored", want: 0},
		{name: "mysql bytes", row: oro.Map{"stored": []byte("12345")}, key: "stored", want: 12345},
		{name: "uppercase key bytes", row: oro.Map{"STORED": []byte(" 987 ")}, key: "stored", want: 987},
		{name: "string", row: oro.Map{"pending": "42"}, key: "pending", want: 42},
		{name: "int64", row: oro.Map{"stored": int64(7)}, key: "stored", want: 7},
		{name: "nil value", row: oro.Map{"stored": nil}, key: "stored", want: 0},
	}
	for _, tc := range tests {
		got, err := parseRawInt64(tc.row, tc.key)
		if err != nil || got != tc.want {
			t.Errorf("%s: got (%d, %v), want (%d, nil)", tc.name, got, err, tc.want)
		}
	}
}

func TestExplicitTargetDBInvalidatesAuthCache(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")

	adminA, err := env.dbA.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "alice", Name: "Alice", Enabled: true, Superuser: true})
	if err != nil {
		t.Fatal(err)
	}
	tokenHashA := TokenHash("tok-a")
	if _, err := env.dbA.Use[model.Session]().Create(ctx, &model.Session{TokenHash: tokenHashA, AdminID: adminA.ID, Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	adminB, err := env.dbB.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "bob", Name: "Bob", Enabled: true, Superuser: true})
	if err != nil {
		t.Fatal(err)
	}
	tokenHashB := TokenHash("tok-b")
	if _, err := env.dbB.Use[model.Session]().Create(ctx, &model.Session{TokenHash: tokenHashB, AdminID: adminB.ID, Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}

	svc := &Service{DB: env.rdb, DisableCache: false, partition: env.kit.Partition}
	svc.getCache()

	warm := func(c context.Context, adminID uint64, hash string) {
		if _, err := svc.loadAdmin(c, adminID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.loadSession(c, hash); err != nil {
			t.Fatal(err)
		}
	}

	// 1. ResetAdminPassword with explicit Target.DB and Target.Partition evicts only that partition.
	warm(ctxA, adminA.ID, tokenHashA)
	warm(withTestPartition(ctx, "b"), adminB.ID, tokenHashB)
	if _, err := svc.ResetAdminPassword(ctxA, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: env.dbA, Partition: "a"},
		Username: "alice",
		Password: "newPassword1",
	}); err != nil {
		t.Fatal(err)
	}
	svc.cache.mu.RLock()
	_, adminACached := svc.cache.admins[authIDKey{partition: "a", id: adminA.ID}]
	_, sessACached := svc.cache.sessions[authSessionKey{partition: "a", tokenHash: tokenHashA}]
	_, adminBCached := svc.cache.admins[authIDKey{partition: "b", id: adminB.ID}]
	svc.cache.mu.RUnlock()
	if adminACached || sessACached {
		t.Fatalf("explicit Target.DB reset failed to evict partition A cache: admin=%v sess=%v", adminACached, sessACached)
	}
	if !adminBCached {
		t.Fatal("partitioned Target.DB reset unexpectedly evicted partition B")
	}

	// 2. RevokeTargetSessions with explicit Target.DB and NO partition in ctx evicts across partitions.
	warm(ctxA, adminA.ID, tokenHashA)
	if _, err := env.dbA.Use[model.Session]().Create(ctx, &model.Session{TokenHash: tokenHashA, AdminID: adminA.ID, Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	warm(ctxA, adminA.ID, tokenHashA)
	if _, err := svc.RevokeTargetSessions(ctx, contract.RevokeSessionsInput{
		Target:  contract.Target{DB: env.dbA},
		AdminID: 0,
	}); err != nil {
		t.Fatal(err)
	}
	svc.cache.mu.RLock()
	sessCount := len(svc.cache.sessions)
	svc.cache.mu.RUnlock()
	if sessCount != 0 {
		t.Fatalf("unpartitioned explicit Target.DB RevokeTargetSessions left %d cached sessions", sessCount)
	}
}

func TestMenusSyncInInvalidatesAfterCommit(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxA := withTestPartition(ctx, "a")

	if err := env.dbA.Register(&model.InstalledModule{}); err != nil {
		t.Fatal(err)
	}
	if err := env.dbA.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	menus := NewMenus(env.kit)
	// Seed cache with empty rows before transaction commits.
	if rows, err := menus.Rows(ctxA); err != nil || len(rows) != 0 {
		t.Fatalf("initial rows = %+v, err=%v", rows, err)
	}

	if err := env.dbA.Transaction(ctx, func(tx *oro.DB) error {
		if _, err := menus.SyncIn(ctxA, tx, []string{}); err != nil {
			return err
		}
		// Simulate a concurrent reader refilling the cache before tx commits.
		if _, err := menus.Rows(ctxA); err != nil {
			return err
		}
		menus.mu.Lock()
		_, refilled := menus.cached["a"]
		menus.mu.Unlock()
		if !refilled {
			t.Fatal("expected concurrent reader to refill partition cache before commit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	menus.mu.Lock()
	_, stillCached := menus.cached["a"]
	menus.mu.Unlock()
	if stillCached {
		t.Fatal("expected tx.OnCommit to evict partition cache after SyncIn transaction committed")
	}
}
