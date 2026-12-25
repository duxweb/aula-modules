package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/queue"
	"golang.org/x/crypto/bcrypt"
)

func TestQueueRetryRestoresMetaAndRejectsCorruptedOrTruncatedMeta(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "queue_meta.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.QueueJobRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	app := aula.New().Database(db)
	kit := app.Kit()
	var captured *queue.JobMessage
	kit.Queues().RegisterDriver("memory", queue.MemoryDriver())
	kit.Queues().Queue("default", queue.Use("memory"))
	kit.Queues().Job[json.RawMessage]("send.mail", func(context.Context, *queue.Job[json.RawMessage]) error { return nil })
	kit.Queues().UsePush(func(next queue.PushHandlerFunc) queue.PushHandlerFunc {
		return func(ctx context.Context, name string, job *queue.JobMessage) (string, error) {
			copied := *job
			captured = &copied
			return next(ctx, name, job)
		}
	})
	ops := NewOps(kit)

	// 1. Valid tenant meta must be persisted and restored on RetryQueueJob.
	storedMeta := storeQueueMeta(core.Map{"tenant_id": float64(7), "tenant_code": "acme"})
	rec, err := db.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{
		JobID: "j-meta", Queue: "default", JobName: "send.mail", Status: "failed",
		Attempt: 1, MaxAttempt: 2, Payload: `{"id":1}`, Meta: storedMeta,
		QueuedAt: time.Now(), RunAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.RetryQueueJob(ctx, rec.ID); err != nil {
		t.Fatalf("RetryQueueJob failed: %v", err)
	}
	if captured == nil || captured.Meta["tenant_code"] != "acme" || captured.Meta["tenant_id"] != float64(7) {
		t.Fatalf("retried job lost meta: %+v", captured)
	}

	// 2. Truncated or corrupted meta must be rejected without pushing.
	for name, badMeta := range map[string]string{
		"truncated": `{"tenant_id":7}` + truncatedPayloadMarker,
		"corrupted": `{not-json`,
	} {
		captured = nil
		bad, err := db.Use[model.QueueJobRecord]().Create(ctx, &model.QueueJobRecord{
			JobID: "j-" + name, Queue: "default", JobName: "send.mail", Status: "failed",
			Attempt: 1, MaxAttempt: 1, Payload: `{}`, Meta: badMeta,
			QueuedAt: time.Now(), RunAt: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ops.RetryQueueJob(ctx, bad.ID); err == nil {
			t.Fatalf("expected %s meta retry to be rejected", name)
		}
		if captured != nil {
			t.Fatalf("%s meta unexpectedly pushed job", name)
		}
	}
}

func TestQueueObserverBackfillsMetaOnStartWhenInnerPushClonesJob(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "queue_observer_backfill.sqlite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.QueueJobRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	app := aula.New().Database(db)
	kit := app.Kit()
	kit.Queues().RegisterDriver("memory", queue.MemoryDriver())
	kit.Queues().Queue("default", queue.Use("memory"))
	kit.Queues().Job[json.RawMessage]("send.mail", func(context.Context, *queue.Job[json.RawMessage]) error { return nil })

	ops := NewOps(kit)
	// Register InstallQueueObserver first (outer middleware), mirroring host wiring.
	ops.InstallQueueObserver()

	// Inner middleware mimics TenantPushMiddleware: clones job and injects tenant Meta on first push only.
	var firstCloned *queue.JobMessage
	var retried *queue.JobMessage
	pushes := 0
	kit.Queues().UsePush(func(next queue.PushHandlerFunc) queue.PushHandlerFunc {
		return func(ctx context.Context, name string, job *queue.JobMessage) (string, error) {
			pushes++
			if pushes == 1 {
				cloned := *job
				cloned.Meta = core.Map{"tenant_id": float64(42), "tenant_code": "acme"}
				firstCloned = &cloned
				return next(ctx, name, &cloned)
			}
			copied := *job
			retried = &copied
			return next(ctx, name, job)
		}
	})

	jobID, err := kit.Queues().PushMessage(ctx, "default", "send.mail", []byte(`{"id":9}`), queue.PushOptions{Retry: 0})
	if err != nil {
		t.Fatal(err)
	}
	// Outer observer wrote the producer record before seeing the inner clone's Meta.
	pending, err := db.Use[model.QueueJobRecord]().Where("JobID", jobID).First(ctx)
	if err != nil || pending == nil {
		t.Fatalf("expected pending record, got row=%v err=%v", pending, err)
	}
	if pending.Meta != "" {
		t.Fatalf("expected outer producer record to have empty Meta before worker start, got %q", pending.Meta)
	}

	// Worker receives the cloned message with full tenant Meta.
	delivery := *firstCloned
	delivery.ID = jobID
	delivery.Queue = "default"
	delivery.Attempt = 1
	delivery.MaxAttempt = 0
	started := time.Now()
	if err := ops.startQueueHistory(&delivery, "worker-1", started); err != nil {
		t.Fatalf("startQueueHistory failed: %v", err)
	}
	if err := ops.finishQueueHistory(&delivery, "worker-1", started, errors.New("boom")); err != nil {
		t.Fatalf("finishQueueHistory failed: %v", err)
	}

	failed, err := db.Use[model.QueueJobRecord]().Where("JobID", jobID).First(ctx)
	if err != nil || failed == nil {
		t.Fatalf("expected failed record, got row=%v err=%v", failed, err)
	}
	if failed.Status != "failed" || !strings.Contains(failed.Meta, `"tenant_code":"acme"`) {
		t.Fatalf("expected failed record with backfilled Meta, got status=%q meta=%q", failed.Status, failed.Meta)
	}

	if _, err := ops.RetryQueueJob(ctx, failed.ID); err != nil {
		t.Fatalf("RetryQueueJob failed: %v", err)
	}
	if retried == nil || retried.Meta["tenant_code"] != "acme" || retried.Meta["tenant_id"] != float64(42) {
		t.Fatalf("retried job did not preserve backfilled tenant meta: %+v", retried)
	}
}

func TestTargetDBPartitionPreventsCrossPartitionEvictionMistake(t *testing.T) {
	env := newDualPartitionEnv(t)
	ctx := context.Background()
	ctxPlatform := withTestPartition(ctx, "platform")
	ctxTenant := withTestPartition(ctx, "tenant-a")

	roleP, err := env.dbA.Use[model.Role]().Create(ctx, &model.Role{Name: "P", Permissions: `["*"]`})
	if err != nil {
		t.Fatal(err)
	}
	adminP, err := env.dbA.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "plat", Name: "Plat", RoleID: roleP.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	roleT, err := env.dbB.Use[model.Role]().Create(ctx, &model.Role{Name: "T", Permissions: `["*"]`})
	if err != nil {
		t.Fatal(err)
	}
	adminT, err := env.dbB.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "owner", Name: "Tenant", RoleID: roleT.ID, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	tokT := TokenHash("tok-tenant")
	if _, err := env.dbB.Use[model.Session]().Create(ctx, &model.Session{TokenHash: tokT, AdminID: adminT.ID, Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}

	svc := &Service{DB: env.rdb, DisableCache: false, partition: env.kit.Partition}
	svc.getCache()

	// Warm both partitions with admin ID 1.
	if _, err := svc.loadAdmin(ctxPlatform, adminP.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.loadAdmin(ctxTenant, adminT.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.loadSession(ctxTenant, tokT); err != nil {
		t.Fatal(err)
	}

	// Caller ctx is "platform", Target.DB is dbB (tenant) with explicit Target.Partition = "tenant-a".
	// Must evict tenant-a (NOT platform).
	if _, err := svc.ResetAdminPassword(ctxPlatform, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: env.dbB, Partition: "tenant-a"},
		Username: "owner",
		Password: "newPassword1",
	}); err != nil {
		t.Fatal(err)
	}
	svc.cache.mu.RLock()
	_, platCached := svc.cache.admins[authIDKey{partition: "platform", id: adminP.ID}]
	_, tenantCached := svc.cache.admins[authIDKey{partition: "tenant-a", id: adminT.ID}]
	_, tenantSessCached := svc.cache.sessions[authSessionKey{partition: "tenant-a", tokenHash: tokT}]
	svc.cache.mu.RUnlock()
	if !platCached {
		t.Fatal("resetting tenant-a with explicit Target.Partition evicted platform cache")
	}
	if tenantCached || tenantSessCached {
		t.Fatalf("resetting tenant-a failed to evict tenant-a cache: admin=%v sess=%v", tenantCached, tenantSessCached)
	}

	// Caller ctx is "platform", Target.DB is dbB with empty Target.Partition -> must evict all partitions, NOT only "platform".
	if _, err := svc.loadAdmin(ctxTenant, adminT.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnsureOwner(ctxPlatform, contract.EnsureOwnerInput{
		Target:   contract.Target{DB: env.dbB},
		Username: "owner2",
		Password: "newPassword2",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RevokeTargetSessions(ctxPlatform, contract.RevokeSessionsInput{
		Target:  contract.Target{DB: env.dbB},
		AdminID: adminT.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// Reloading tenant-a with ID 1 under empty Target.Partition must have evicted tenant-a as well.
	if _, err := svc.loadAdmin(ctxTenant, adminT.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResetAdminPassword(ctxPlatform, contract.ResetAdminPasswordInput{
		Target:   contract.Target{DB: env.dbB},
		Username: "owner",
		Password: "newPassword3",
	}); err != nil {
		t.Fatal(err)
	}
	svc.cache.mu.RLock()
	_, tenantStillCached := svc.cache.admins[authIDKey{partition: "tenant-a", id: adminT.ID}]
	svc.cache.mu.RUnlock()
	if tenantStillCached {
		t.Fatal("ResetAdminPassword with explicit Target.DB and empty Target.Partition left target tenant cached")
	}
}

func TestStorageValidationAndPartitionIsolation(t *testing.T) {
	ctx := context.Background()

	// Local root validation.
	if _, err := validateLocalStorageRoot("../escape", false); err == nil {
		t.Fatal("expected traversal root rejected")
	}
	if _, err := validateLocalStorageRoot(`a\b`, false); err == nil {
		t.Fatal("expected backslash root rejected")
	}
	if _, err := validateLocalStorageRoot("/data/uploads", false); err != nil {
		t.Fatalf("expected absolute root allowed in default partition: %v", err)
	}
	if _, err := validateLocalStorageRoot("/data/uploads", true); err == nil {
		t.Fatal("expected absolute root rejected in non-empty partition")
	}

	// SSRF validation.
	if !isBlockedStorageIP(netip.MustParseAddr("169.254.169.254"), false) {
		t.Fatal("cloud metadata IP must always be blocked")
	}
	if isBlockedStorageIP(netip.MustParseAddr("127.0.0.1"), false) {
		t.Fatal("loopback must remain allowed in default partition for local MinIO")
	}
	for _, ip := range []string{
		"127.0.0.1", "10.0.0.5", "172.16.0.1", "192.168.1.2",
		"100.64.0.1", "169.254.169.254", "198.18.0.1", "240.0.0.1",
		"::1", "fc00::1", "fe80::1", "64:ff9b::10.0.0.1", "64:ff9b:1::10.0.0.1",
	} {
		if !isBlockedStorageIP(netip.MustParseAddr(ip), true) {
			t.Fatalf("expected %s blocked in partitioned mode", ip)
		}
	}
	for _, pub := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if isBlockedStorageIP(netip.MustParseAddr(pub), true) {
			t.Fatalf("expected public IP %s allowed in partitioned mode", pub)
		}
	}
	if err := validateStorageEndpoint(ctx, "http://127.0.0.1:9000", false, false); err != nil {
		t.Fatalf("default partition loopback MinIO should remain allowed: %v", err)
	}
	if err := validateStorageEndpoint(ctx, "http://127.0.0.1:9000", true, false); err == nil {
		t.Fatal("partitioned loopback endpoint must be rejected")
	}
	if err := validateStorageEndpoint(ctx, "http://127.0.0.1:9000", true, true); err != nil {
		t.Fatalf("explicit allowPrivate must permit internal endpoint: %v", err)
	}
	if err := validateStorageEndpoint(ctx, "http://169.254.169.254/latest", false, false); err == nil {
		t.Fatal("metadata endpoint must be rejected even in default partition")
	}

	// Dial-time SSRF protection (prevents DNS rebinding and blocks direct private targets).
	for _, target := range []string{
		"127.0.0.1:443",
		"169.254.169.254:80",
		"198.18.0.1:443",
		"[64:ff9b::1]:443",
		"[::ffff:127.0.0.1]:443",
		"localhost:9000",
	} {
		if conn, err := safePartitionedDialContext(ctx, "tcp", target); err == nil {
			_ = conn.Close()
			t.Fatalf("safePartitionedDialContext(%q) should be rejected", target)
		}
	}

	// Redirect guard must reject redirects into forbidden endpoints.
	safeClient := newSafePartitionedHTTPClient()
	redirectReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://169.254.169.254/latest/meta-data/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := safeClient.CheckRedirect(redirectReq, []*http.Request{redirectReq}); err == nil {
		t.Fatal("CheckRedirect must reject redirect to metadata IP")
	}

	// Partitioned S3 disk construction with a public IP endpoint must succeed.
	s3Item := &model.Storage{
		Name: "pub-s3", Driver: "s3", Bucket: "bucket", Region: "us-east-1",
		Endpoint: "https://1.1.1.1:9000", AccessKey: "ak", SecretKey: "sk", Enabled: true,
	}
	if _, err := (&StorageService{Partition: testPartitionFrom}).ConfiguredDiskContext(withTestPartition(ctx, "a"), s3Item); err != nil {
		t.Fatalf("partitioned S3 ConfiguredDiskContext failed: %v", err)
	}

	// Partitioned local disks must map to separate directories.
	root := t.TempDir()
	svc := &StorageService{Root: root, Partition: testPartitionFrom}
	item := &model.Storage{Name: "custom", Driver: "local", Root: "custom-files", Enabled: true}
	diskA, err := svc.ConfiguredDiskContext(withTestPartition(ctx, "a"), item)
	if err != nil {
		t.Fatal(err)
	}
	diskB, err := svc.ConfiguredDiskContext(withTestPartition(ctx, "b"), item)
	if err != nil {
		t.Fatal(err)
	}
	if err := diskA.PutString(ctx, "k.txt", "from-a"); err != nil {
		t.Fatal(err)
	}
	if exists, err := diskB.Exists(ctx, "k.txt"); err != nil || exists {
		t.Fatalf("partition B saw partition A file: exists=%v err=%v", exists, err)
	}
}

func TestPrivateFilesPartitionIsolation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "files.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.UploadedFile{}, &model.FileFolder{}, &model.FileReference{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	app := aula.New().Database(db)
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)
	files := NewFiles(kit, root)

	// Default partition stays at storage/system-private-files.
	if got := files.rootFor(context.Background()); got != filepath.Join(root, "storage", "system-private-files") {
		t.Fatalf("default private root = %q", got)
	}
	rootA := files.rootFor(withTestPartition(ctx, "tenant-a"))
	rootB := files.rootFor(withTestPartition(ctx, "tenant-b"))
	if rootA == rootB || !strings.Contains(rootA, filepath.Join("partitions", "tenant-a")) {
		t.Fatalf("unexpected partition private roots: a=%q b=%q", rootA, rootB)
	}
	// Unsafe partition names must never escape partitions/.
	rootTraversal := files.rootFor(withTestPartition(ctx, "../../etc"))
	if !strings.HasPrefix(rootTraversal, filepath.Join(root, "storage", "system-private-files", "partitions", "_p-")) {
		t.Fatalf("unsafe partition was not hashed safely: %q", rootTraversal)
	}
	// Case-distinct names must not collide on case-insensitive filesystems.
	upperDir := safePartitionDir("TenantA")
	lowerDir := safePartitionDir("tenanta")
	if upperDir == lowerDir || !strings.HasPrefix(upperDir, "_p-") || lowerDir != "tenanta" {
		t.Fatalf("unexpected case partition dirs: upper=%q lower=%q", upperDir, lowerDir)
	}
	// Literal p-<32hex> must never collide with a hashed partition.
	if got := safePartitionDir("p-0123456789abcdef0123456789abcdef"); strings.HasPrefix(got, "_p-") {
		t.Fatalf("literal p-<hex> collided with hashed prefix: %q", got)
	}
	if _, err := files.disk(withTestPartition(ctx, "tenant-a"), true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(rootA)
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("partition dir permissions = %v (err=%v), want 0700", info.Mode().Perm(), err)
	}

	// Reject world-readable parent partitions/ directory.
	badRoot := t.TempDir()
	badFiles := NewFiles(kit, badRoot)
	badParts := filepath.Join(badRoot, "storage", "system-private-files", "partitions")
	if err := os.MkdirAll(filepath.Dir(badParts), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(badParts, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := badFiles.disk(withTestPartition(ctx, "tenant-a"), true); err == nil {
		t.Fatal("expected world-readable partitions/ parent dir rejected")
	}

	// Reject symlinked parent partitions/ directory.
	symRoot := t.TempDir()
	symTarget := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(symTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	symBase := filepath.Join(symRoot, "storage", "system-private-files")
	if err := os.MkdirAll(symBase, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(symTarget, filepath.Join(symBase, "partitions")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFiles(kit, symRoot).disk(withTestPartition(ctx, "tenant-a"), true); err == nil {
		t.Fatal("expected symlinked partitions/ parent dir rejected")
	}
}

func TestDashboardQueueStatusesAndPartitionGating(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "dash.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}, &model.Log{}, &model.UploadedFile{}, &model.ScheduledJob{}, &model.QueueJobRecord{}, &model.Setting{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for _, job := range []*model.QueueJobRecord{
		{JobID: "p1", Status: "pending", QueuedAt: now, RunAt: now},
		{JobID: "d1", Status: "delayed", QueuedAt: now, RunAt: now},
		{JobID: "s1", Status: "succeeded", QueuedAt: now, RunAt: now},
		{JobID: "f1", Status: "failed", QueuedAt: now, RunAt: now},
	} {
		if _, err := db.Use[model.QueueJobRecord]().Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}

	app := aula.New().Database(db)
	kit := app.Kit()
	kit.SetPartition(testPartitionFrom)
	allowAll := func(string) bool { return true }

	// Default partition (single-tenant / platform) sees fixed queue statuses and host telemetry.
	plat, err := Dashboard(ctx, kit, now.Add(-time.Hour), 7, allowAll)
	if err != nil {
		t.Fatal(err)
	}
	platRaw, _ := json.Marshal(plat)
	platJobs := plat["ops"].(core.Map)
	if platJobs["queuePending"] != int64(2) || platJobs["queueCompleted"] != int64(1) || platJobs["queueFailed"] != int64(1) {
		t.Fatalf("unexpected platform queue stats: %s", platRaw)
	}
	platSys := plat["system"].(core.Map)
	if _, ok := platSys["goroutines"]; !ok {
		t.Fatalf("platform dashboard should include host telemetry: %+v", platSys)
	}

	// Non-empty tenant partition omits host telemetry and global queue stats.
	tenant, err := Dashboard(withTestPartition(ctx, "tenant-a"), kit, now.Add(-time.Hour), 7, allowAll)
	if err != nil {
		t.Fatal(err)
	}
	tenantSys := tenant["system"].(core.Map)
	for _, secretKey := range []string{"goroutines", "memAllocBytes", "memSysBytes", "cpuCores", "dbOpenConns", "runtime", "platform"} {
		if _, leaked := tenantSys[secretKey]; leaked {
			t.Fatalf("tenant dashboard leaked host field %q: %+v", secretKey, tenantSys)
		}
	}
	tenantJobs := tenant["ops"].(core.Map)
	if tenantJobs["queuePending"] != int64(0) || tenantJobs["queueCompleted"] != int64(0) || tenantJobs["queueFailed"] != int64(0) {
		t.Fatalf("tenant dashboard leaked global queue stats: %+v", tenantJobs)
	}
}

type stubRoundTripper struct{}

func (stubRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unused")
}

func TestSafePartitionedHTTPClientDisablesProxyAndHandlesCustomDefaultTransport(t *testing.T) {
	orig := http.DefaultTransport
	defer func() { http.DefaultTransport = orig }()
	http.DefaultTransport = stubRoundTripper{}

	client := newSafePartitionedHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("expected Proxy to be nil on safe partitioned HTTP client")
	}
}

func TestDictionariesStoredWithNilDBDoesNotPanic(t *testing.T) {
	dicts := NewDictionaries(aula.New().Kit())
	entries, err := dicts.Stored(context.Background(), "status")
	if err != nil || entries != nil {
		t.Fatalf("Stored with nil DB = (%v, %v), want (nil, nil)", entries, err)
	}
}

func TestMenusOuterTransactionContextRollbackAndCommit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "menus_tx.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.Menu{}, &model.InstalledModule{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	kit := aula.New().Database(db).Kit()
	menus := NewMenus(kit)

	// Warm empty cache before outer transaction.
	if rows, err := menus.Rows(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("initial menus = %v, err=%v; want empty", rows, err)
	}

	// Rollback inside outer TransactionContext must not persist row.
	sentinel := errors.New("rollback")
	err = db.TransactionContext(ctx, func(txCtx context.Context) error {
		if _, err := menus.Create(txCtx, MenuInput{Kind: "group", Titles: map[string]string{"en-US": "Temp"}}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected rollback sentinel, got %v", err)
	}
	if rows, err := menus.Rows(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("after rollback menus = %d, err=%v; want 0", len(rows), err)
	}

	// Commit inside outer TransactionContext must update DB and invalidate cache even if read concurrently before commit.
	if err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		if _, err := menus.Create(txCtx, MenuInput{Kind: "group", Titles: map[string]string{"en-US": "Kept"}}); err != nil {
			return err
		}
		// Warm cache with pre-commit snapshot while outer tx is still open.
		if rows, err := menus.Rows(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("pre-commit read saw %d rows (err=%v), want 0", len(rows), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("outer commit failed: %v", err)
	}
	rows, err := menus.Rows(ctx)
	if err != nil || len(rows) != 1 || rows[0].Title != "Kept" {
		t.Fatalf("post-commit menus = %+v, err=%v; want single 'Kept' group", rows, err)
	}
}

func TestContractsHardeningFixes(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "contracts_hard.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(&model.Administrator{}, &model.Role{}, &model.Department{}, &model.Session{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	svc := &Service{DB: db}

	// 1. Strict bcrypt regex rejects truncated/malformed strings.
	for _, bad := range []string{"$2a$10$short", "$2z$10$" + strings.Repeat("a", 53), "$2a$03$" + strings.Repeat("a", 53)} {
		if _, err := svc.EnsureOwner(ctx, contract.EnsureOwnerInput{Username: "u", PasswordHash: bad}); !errors.Is(err, contract.ErrPassword) {
			t.Fatalf("EnsureOwner accepted malformed hash %q: err=%v", bad, err)
		}
	}

	// 2. Concurrent EnsureOwner calls for the same username must succeed idempotently.
	validHash, err := bcrypt.GenerateFromPassword([]byte("strongPass1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	owners := make([]contract.Owner, 4)
	for i := range 4 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			owners[idx], errs[idx] = svc.EnsureOwner(ctx, contract.EnsureOwnerInput{
				Username:     "concurrent-owner",
				PasswordHash: string(validHash),
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent EnsureOwner[%d] failed: %v", i, err)
		}
		if owners[i].ID == 0 || owners[i].ID != owners[0].ID {
			t.Fatalf("concurrent EnsureOwner[%d] returned mismatched ID: %+v vs %+v", i, owners[i], owners[0])
		}
	}

	// 3. IssueSession requires TTL >= 1s.
	if _, err := svc.IssueSession(ctx, contract.IssueSessionInput{AdminID: owners[0].ID, TTL: 500 * time.Millisecond}); err == nil {
		t.Fatal("expected IssueSession to reject sub-second TTL")
	}
	issued, err := svc.IssueSession(ctx, contract.IssueSessionInput{AdminID: owners[0].ID, TTL: time.Second})
	if err != nil || issued.Token == "" {
		t.Fatalf("expected IssueSession to accept 1s TTL, got %+v err=%v", issued, err)
	}

	// 4. RevokeTargetSessions with explicit tx *oro.DB (not bound in ctx) defers cache invalidation until commit.
	hash := TokenHash(issued.Token)
	svc.getCache()
	if _, err := svc.loadSession(ctx, hash); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(ctx, func(tx *oro.DB) error {
		if _, err := svc.RevokeTargetSessions(ctx, contract.RevokeSessionsInput{
			Target:  contract.Target{DB: tx},
			AdminID: owners[0].ID,
		}); err != nil {
			return err
		}
		svc.cache.mu.RLock()
		_, stillCached := svc.cache.sessions[authSessionKey{partition: "", tokenHash: hash}]
		svc.cache.mu.RUnlock()
		if !stillCached {
			t.Fatal("expected session cache to remain intact until explicit tx commits")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svc.cache.mu.RLock()
	_, afterCommit := svc.cache.sessions[authSessionKey{partition: "", tokenHash: hash}]
	svc.cache.mu.RUnlock()
	if afterCommit {
		t.Fatal("expected session cache evicted after explicit tx committed")
	}
}
