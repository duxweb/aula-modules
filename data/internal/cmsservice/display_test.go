package cmsservice

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
)

func TestListDisplaysScopedRelationAndPreservesAttachments(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")
	targets := model.CollectionInput{Name: "Teams", Slug: "teams", TitleField: "name", Fields: model.Fields{{Key: "name", Label: "Name", Type: "text"}}, Access: model.AccessConfig{DataScopeEnabled: true}}
	if _, err := s.SaveCollection(admin, 0, targets); err != nil {
		t.Fatal(err)
	}
	team, err := s.SaveEntry(admin, "teams", 0, EntryInput{Data: map[string]any{"name": "Internal team"}})
	if err != nil {
		t.Fatal(err)
	}
	def := model.CollectionInput{Name: "Events", Slug: "events", Fields: model.Fields{
		{Key: "team", Label: "Team", Type: "relation", Relation: &model.Relation{Collection: "teams"}},
		{Key: "dept", Label: "Department", Type: "relation", Relation: &model.Relation{Resource: "departments", LabelField: "label"}},
		{Key: "picture", Label: "Image", Type: "image"}, {Key: "docs", Label: "Files", Type: "file", Multiple: true},
		{Key: "lines", Label: "Rows", Type: "repeater", Subfields: []model.FieldSchema{{Key: "item", Label: "Item", Type: "text"}}},
	}}
	for _, f := range def.Fields {
		def.ListConfig.Columns = append(def.ListConfig.Columns, model.ListColumn{Key: f.Key})
	}
	if _, err = s.SaveCollection(admin, 0, def); err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveEntry(admin, "events", 0, EntryInput{Data: map[string]any{"team": team.ID, "dept": 7, "picture": map[string]any{"name": "image.png", "url": "/photos/full.png", "thumbnail": "/photos/thumb.png"}, "docs": []any{"/docs/one.txt?download=1", map[string]any{"name": "Two", "url": "/docs/two.txt"}}, "lines": []any{map[string]any{"item": "1"}, map[string]any{"item": "2"}}}})
	if err != nil {
		t.Fatal(err)
	}
	rows, total, err := s.AdminList(admin, "events", EntryQuery{})
	if err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("rows %v total %d err %v", rows, total, err)
	}
	row := rows[0]
	for key, want := range map[string]any{"_cms_label_team": "Internal team", "_cms_label_dept": "Engineering", "_cms_label_picture": "image.png", "_cms_image_picture": "/photos/thumb.png", "_cms_label_docs": "one.txt, Two", "_cms_label_lines": 2} {
		if row[key] != want {
			t.Errorf("%s: got %v want %v", key, row[key], want)
		}
	}
	if fmt.Sprint(row["team"]) != fmt.Sprint(team.ID) || row["picture"].(map[string]any)["url"] != "/photos/full.png" {
		t.Fatal(row)
	}
	hidden, _, err := s.AdminList(contentActor(2, "data.entry.list"), "events", EntryQuery{})
	if err != nil || len(hidden) != 1 || hidden[0]["_cms_label_team"] != nil {
		t.Fatalf("inaccessible target: %v %v", hidden, err)
	}
}

func TestPrivateImageThumbnailIsBoundToVisibleRow(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")
	f := model.FieldSchema{Key: "photo", Label: "Photo", Type: "image", Public: true, ListVisible: true}
	def := model.CollectionInput{Name: "Photos", Slug: "photos", Fields: model.Fields{f}, Access: model.AccessConfig{DataScopeEnabled: true}}
	col, err := s.SaveCollection(admin, 0, def)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 144, 70))); err != nil {
		t.Fatal(err)
	}
	img, err := s.StorePublicFile(admin, col, f.Key, "example.png", &buf)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveEntry(admin, col.Slug, 0, EntryInput{Data: map[string]any{f.Key: map[string]any{"name": img.Name, "url": img.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		rows, _, err := s.AdminList(admin, col.Slug, EntryQuery{})
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		prefix := "data:image/jpeg;base64,"
		src, _ := rows[0][f.ListImageKey()].(string)
		if !strings.HasPrefix(src, prefix) {
			t.Fatalf("private thumbnail unavailable: %q", src)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(src, prefix))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width != 72 || cfg.Height != 35 {
			t.Fatal(cfg, err)
		}
	}
	rows, _, err := s.AdminList(contentActor(2, "data.entry.list"), col.Slug, EntryQuery{})
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
