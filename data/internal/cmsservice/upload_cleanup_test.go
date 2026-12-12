package cmsservice

import (
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/storage"
)

func TestEntryAndCollectionCleanup(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")
	col, err := s.SaveCollection(admin, 0, model.CollectionInput{Name: "Records", Slug: "records", Fields: model.Fields{{Key: "file", Label: "File", Type: "file", Public: true}}})
	if err != nil {
		t.Fatal(err)
	}
	file, e := s.StorePublicFile(admin, col, "file", "test.txt", strings.NewReader("file content"))
	if e != nil {
		t.Fatal(e)
	}
	raw, _, _ := strings.Cut(file.URL, "?")
	field, token, ok := parseStoredFile(raw)
	if !ok {
		t.Fatalf("file unavailable %v", file)
	}
	ref := uploadRef{col.ID, field, token}
	row, e := s.SaveEntry(admin, col.Slug, 0, EntryInput{Data: map[string]any{"file": map[string]any{"url": file.URL, "name": file.Name}}})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.expireUpload(admin, ref); e != nil {
		t.Fatal(e)
	}
	disk, e := s.Kit.Storage().Of(storage.DiskPrivate)
	if e != nil {
		t.Fatal(e)
	}
	if ok, e := disk.Exists(admin, ref.path()); !ok || e != nil {
		t.Fatal("missing file prior to deletion")
	}
	other, err := s.SaveEntry(admin, col.Slug, 0, EntryInput{Data: map[string]any{"file": raw}})
	if err != nil {
		t.Fatal(err)
	}
	if e = s.DeleteEntry(admin, col.Slug, row.ID); e != nil {
		t.Fatal(e)
	}
	if ok, e := disk.Exists(admin, ref.path()); !ok || e != nil {
		t.Fatal("shared attachment deleted")
	}
	if _, err = s.SaveEntry(admin, col.Slug, other.ID, EntryInput{Data: map[string]any{"file": nil}}); err != nil {
		t.Fatal(err)
	}
	if ok, e := disk.Exists(admin, ref.path()); ok || e != nil {
		t.Fatal("unreferenced attachment still present")
	}
	file, e = s.StorePublicFile(admin, col, "file", "next.txt", strings.NewReader("next attachment"))
	if e != nil {
		t.Fatal(e)
	}
	raw, _, _ = strings.Cut(file.URL, "?")
	_, ref.Token, _ = parseStoredFile(raw)
	if _, err = s.SaveEntry(admin, col.Slug, other.ID, EntryInput{Data: map[string]any{"file": raw}}); err != nil {
		t.Fatal(err)
	}
	if e = s.DeleteCollection(admin, col.ID); e != nil {
		t.Fatal(e)
	}
	if ok, e := disk.Exists(admin, ref.path()); ok || e != nil {
		t.Fatalf("file still exists after deleting entry and collection: exists=%v err=%v", ok, e)
	}
}
