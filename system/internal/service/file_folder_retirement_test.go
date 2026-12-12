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

type FileFolder struct {
	oro.Model
	ParentID, OwnerID, DepartmentID uint64
	Name                            string
}

func (FileFolder) Define(s *oro.SchemaBuilder) {
	s.Table("system_file_folders")
	s.Field("ParentID").UnsignedBigInt().Default(0).Index()
	s.Field("Name").String().Size(255)
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("DepartmentID").UnsignedBigInt().Default(0).Index()
}

func TestFileFolderRetirementMigrationPreservesLegacyAssociations(t *testing.T) {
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
	if err := legacy.Register(FileFolder{}, model.UploadedFile{}, model.FileReference{}); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	parent, err := legacy.Use[FileFolder]().Create(ctx, &FileFolder{Name: "Legacy parent", OwnerID: 7, DepartmentID: 9})
	if err != nil {
		t.Fatal(err)
	}
	child, err := legacy.Use[FileFolder]().Create(ctx, &FileFolder{ParentID: parent.ID, Name: "Legacy child", OwnerID: 7, DepartmentID: 9})
	if err != nil {
		t.Fatal(err)
	}
	old := model.UploadedFile{ID: strings.Repeat("b", 32), Name: "legacy.txt", OwnerID: "7", DepartmentID: 9, FolderID: child.ID,
		Storage: storage.DiskPrivate, Size: 12, Type: "text/plain", Completed: true, Private: true, Backend: true, UploadedAt: 1000}
	old.Path = "objects/" + old.ID
	if _, err := legacy.Use[model.UploadedFile]().Create(ctx, &old); err != nil {
		t.Fatal(err)
	}
	ref, err := legacy.Use[model.FileReference]().Create(ctx, &model.FileReference{FileID: old.ID, ParentResource: "legacy.record", ParentID: 42})
	if err != nil {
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
	for _, before := range []*FileFolder{parent, child} {
		after, err := db.Use[model.FileFolder]().Where("ID", before.ID).First(ctx)
		if err != nil || after == nil || after.Retired || after.ID != before.ID || after.ParentID != before.ParentID || after.Name != before.Name ||
			after.OwnerID != before.OwnerID || after.DepartmentID != before.DepartmentID || after.CreatedAt != before.CreatedAt || after.UpdatedAt != before.UpdatedAt {
			t.Fatalf("migration changed existing folder: %+v, before %+v (%v)", after, before, err)
		}
	}
	row, err := db.Use[model.UploadedFile]().Where("ID", old.ID).First(ctx)
	if err != nil || row == nil || *row != old {
		t.Fatalf("migration changed private identity/association: %+v, want %+v (%v)", row, old, err)
	}
	afterRef, err := db.Use[model.FileReference]().Where("ID", ref.ID).First(ctx)
	if err != nil || afterRef == nil || *afterRef != *ref {
		t.Fatalf("migration changed reference: %+v, want %+v (%v)", afterRef, ref, err)
	}
	reader, _, err := service.NewFiles(app.Kit(), root).Open(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	bytes, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || string(bytes) != "legacy bytes" {
		t.Fatalf("migration changed object: %q, read=%v, close=%v", bytes, readErr, closeErr)
	}
	if _, err := db.Use[model.FileFolder]().Where("ID", child.ID).Update(ctx, oro.Map{"Retired": true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := db.Use[model.FileFolder]().Where("ID", child.ID).First(ctx)
	if err != nil || after == nil || !after.Retired {
		t.Fatalf("repeat migration resurrected tombstone: %+v, %v", after, err)
	}
}
