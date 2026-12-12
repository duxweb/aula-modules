package files

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/storage"
)

func localDisk(t *testing.T, registry *storage.Registry) storage.Disk {
	t.Helper()
	registry.RegisterDriver("test", storage.LocalDriver(storage.Root(t.TempDir())))
	registry.Disk(storage.DiskPublic, storage.Use("test"))
	disk, err := registry.Of(storage.DiskPublic)
	if err != nil {
		t.Fatal(err)
	}
	return disk
}

func TestStreamUploadChecksTypeSizeAndCleansFailures(t *testing.T) {
	ctx := t.Context()
	disk := localDisk(t, storage.New())
	for _, size := range []int{2, 800} {
		for _, delta := range []int{-1, 0, 1} {
			data := strings.Repeat("a", size+delta)
			err := StreamUpload(ctx, disk, "doc", int64(size), "application/octet-stream", strings.NewReader(data))
			if delta != 0 {
				if !errors.Is(err, ErrUploadSize) {
					t.Fatal(err)
				}
				if _, err := disk.GetBytes(ctx, "doc"); err == nil {
					t.Fatal("retained partial upload")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				got, err := disk.GetBytes(ctx, "doc")
				if err != nil || !bytes.Equal(got, []byte(data)) {
					t.Fatal(err)
				}
				if err := disk.Delete(ctx, "doc"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := StreamUpload(ctx, disk, "image", 4, "image/png", strings.NewReader("text")); !errors.Is(err, ErrUploadType) {
		t.Fatal(err)
	}
}

func TestReadPublicResolvesMetadataAndChecksLimits(t *testing.T) {
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "public.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(model.UploadedFile{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	kit := aula.New().Database(db).Kit()
	disk := localDisk(t, kit.Storage())
	if err := disk.PutString(ctx, "docs/item", "abc"); err != nil {
		t.Fatal(err)
	}
	record := &model.UploadedFile{ID: "ref", Name: "note one", Path: "docs/item", Storage: storage.DiskPublic, Completed: true, Size: 3}
	if _, err := db.Use[model.UploadedFile]().Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	const ref = "/api/system/files/ref/note%20one"
	for _, url := range []string{ref, "/admin/uploads/docs/item", "/uploads/docs/item", "docs/item"} {
		data, ok, err := ReadPublic(ctx, kit, url, 3)
		if err != nil || !ok || string(data) != "abc" {
			t.Fatal(url, ok, err)
		}
	}
	if _, _, err := ReadPublic(ctx, kit, ref, 2); !errors.Is(err, core.ErrTooLarge) {
		t.Fatal(err)
	}
	if _, ok, err := ReadPublic(ctx, kit, "https://example.org/docs/item", 4); ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, _, err := ReadPublic(ctx, kit, "/uploads/%2e%2e/docs/item", 4); err == nil {
		t.Fatal("accepted parent path")
	}
	if _, err := db.Use[model.UploadedFile]().Where("ID", "ref").Update(ctx, map[string]any{"Private": true}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadPublic(ctx, kit, ref, 3); ok || err == nil {
		t.Fatal("private metadata accepted")
	}
}
