package service_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/storage"
)

type UploadedFile struct {
	ID, Storage, Path, Name, Type, MediaType, OwnerID string
	Size, ExpiresAt, UploadedAt                       int64
	DepartmentID                                      uint64
	Completed, Backend, Private, Exclusive, Retired   bool
}

func (UploadedFile) Define(s *oro.SchemaBuilder) {
	s.Table("system_uploaded_files")
	s.Field("ID").String().Size(32).Primary()
	s.Field("Storage").String().Size(64).Index()
	s.Field("Path").String().Size(512).Unique()
	s.Field("Name").String().Size(255)
	s.Field("Size").BigInt()
	s.Field("Type").String().Size(128)
	s.Field("MediaType").String().Size(128).Default("")
	s.Field("OwnerID").String().Size(128).Index()
	s.Field("DepartmentID").UnsignedBigInt().Default(0).Index()
	s.Field("ExpiresAt").BigInt().Index()
	s.Field("UploadedAt").BigInt().Default(0)
	s.Field("Completed").Bool().Default(false)
	s.Field("Backend").Bool().Default(false)
	s.Field("Private").Bool().Default(false)
	s.Field("Exclusive").Bool().Default(false)
	s.Field("Retired").Bool().Default(false)
}

func TestFileFolderLegacyMigrationDefaultsToRoot(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	config := setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")}
	open := func() *oro.DB {
		t.Helper()
		db, err := aula.OpenDatabase(ctx, root, config)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	legacy := open()
	if err := legacy.Register(UploadedFile{}); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	old := UploadedFile{ID: strings.Repeat("a", 32), Name: "legacy.txt", OwnerID: "1", Type: "text/plain", Size: 12,
		Storage: storage.DiskPrivate, UploadedAt: 1000, Completed: true, Private: true, Backend: true}
	old.Path = "objects/" + old.ID
	if _, err := legacy.Use[UploadedFile]().Create(ctx, &old); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(ctx); err != nil {
		t.Fatal(err)
	}
	privateRoot := filepath.Join(root, "storage", "system-private-files")
	if err := os.MkdirAll(privateRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	disk := storage.New(storage.Root(privateRoot)).MustOf(storage.DiskPrivate)
	if err := disk.PutString(ctx, old.Path, "legacy bytes"); err != nil {
		t.Fatal(err)
	}
	db := open()
	app := aula.New(runtime.BasePath(root)).Setup(aula.SetupConfig{Root: root}).Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{})
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	manager := app.Kit().Setup()
	if err := manager.Configure(ctx, config, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := manager.Complete(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := db.Use[model.UploadedFile]().Where("ID", old.ID).First(ctx)
	if err != nil || row == nil || row.FolderID != 0 || row.Path != old.Path || row.ID != old.ID || row.UploadedAt != old.UploadedAt || !row.Private {
		t.Fatalf("legacy migration changed file identity or root association: %+v, %v", row, err)
	}
	count, err := db.Use[model.FileFolder]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("migration invented real directories: %d, %v", count, err)
	}
	reader, _, err := service.NewFiles(app.Kit(), root).Open(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "legacy bytes" {
		t.Fatalf("legacy bytes changed: %q, %v", data, err)
	}
}
