package files

import (
	"bytes"
	"context"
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
	for _, blocked := range []string{
		"/pending/abc.png",
		"pending/abc.png",
		"/tenants/acme/uploads/a.png",
		"tenants/acme/a.png",
		"/partitions/t1/a.png",
		"partitions/t1/a.png",
	} {
		if _, ok, err := ReadPublic(ctx, kit, blocked, 4); ok || err == nil {
			t.Fatalf("ReadPublic(%q) should be rejected, got ok=%v err=%v", blocked, ok, err)
		}
	}
	if _, err := db.Use[model.UploadedFile]().Where("ID", "ref").Update(ctx, map[string]any{"Private": true}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadPublic(ctx, kit, ref, 3); ok || err == nil {
		t.Fatal("private metadata accepted")
	}
}

func TestReadPublicPartitionedUsesStrictAllowlist(t *testing.T) {
	type partKey struct{}
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "partitioned_public.db"})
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
	kit.SetPartition(func(ctx context.Context) string {
		p, _ := ctx.Value(partKey{}).(string)
		return p
	})
	disk := localDisk(t, kit.Storage())
	if err := disk.PutString(ctx, "docs/item", "xyz"); err != nil {
		t.Fatal(err)
	}
	if err := disk.PutString(ctx, "custom/docs/item", "secret"); err != nil {
		t.Fatal(err)
	}
	record := &model.UploadedFile{ID: "ref-p", Name: "note.txt", Path: "docs/item", Storage: storage.DiskPublic, Completed: true, Size: 3}
	if _, err := db.Use[model.UploadedFile]().Create(ctx, record); err != nil {
		t.Fatal(err)
	}

	partCtx := context.WithValue(ctx, partKey{}, "tenant-a")
	for _, allowed := range []string{"/api/system/files/ref-p/note.txt", "/admin/uploads/docs/item", "/uploads/docs/item"} {
		data, ok, err := ReadPublic(partCtx, kit, allowed, 3)
		if err != nil || !ok || string(data) != "xyz" {
			t.Fatalf("partitioned ReadPublic(%q) failed: ok=%v err=%v data=%q", allowed, ok, err, data)
		}
	}
	for _, blocked := range []string{
		"docs/item",
		"/custom/docs/item",
		"/partitions/t1/a.png",
		"/exports/dump.zip",
		"/uploads/pending/a.png",
		"/uploads/Tenants/acme/a.png",
		"/uploads/Partitions/t1/a.png",
	} {
		if _, ok, err := ReadPublic(partCtx, kit, blocked, 10); ok || err == nil {
			t.Fatalf("partitioned ReadPublic(%q) should be rejected, got ok=%v err=%v", blocked, ok, err)
		}
	}

	// Non-partitioned mode must block mixed-case internal prefixes.
	for _, blocked := range []string{"/uploads/Tenants/x.png", "/uploads/Partitions/x.png", "/uploads/Pending/x.png"} {
		if _, ok, err := ReadPublic(ctx, kit, blocked, 10); ok || err == nil {
			t.Fatalf("ReadPublic(%q) should be rejected, got ok=%v err=%v", blocked, ok, err)
		}
	}
}
