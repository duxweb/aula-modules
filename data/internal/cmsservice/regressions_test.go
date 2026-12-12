package cmsservice

import (
	"encoding/json"
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
)

func TestCMSServiceRegressions(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")

	// 1. ValidateCollection rejects invalid Option.Tone and ListColumn.{Align,Fixed,Width}.
	badTone := model.CollectionInput{
		Name: "Tones", Slug: "tones",
		Fields: model.Fields{{Key: "state", Label: "State", Type: "select", Options: []model.Option{{Label: "A", Value: "a", Tone: "purple"}}}},
	}
	if _, err := s.SaveCollection(admin, 0, badTone); err == nil {
		t.Fatal("expected invalid option tone to fail validation")
	}
	badCol := model.CollectionInput{
		Name: "Cols", Slug: "cols",
		Fields:     model.Fields{{Key: "title", Label: "Title", Type: "text"}},
		ListConfig: model.ListConfig{Columns: []model.ListColumn{{Key: "title", Align: "justify"}}},
	}
	if _, err := s.SaveCollection(admin, 0, badCol); err == nil {
		t.Fatal("expected invalid column align to fail validation")
	}
	badFixed := badCol
	badFixed.ListConfig.Columns = []model.ListColumn{{Key: "title", Fixed: "top"}}
	if _, err := s.SaveCollection(admin, 0, badFixed); err == nil {
		t.Fatal("expected invalid column fixed to fail validation")
	}
	badWidth := badCol
	badWidth.ListConfig.Columns = []model.ListColumn{{Key: "title", Width: 5000}}
	if _, err := s.SaveCollection(admin, 0, badWidth); err == nil {
		t.Fatal("expected invalid column width to fail validation")
	}

	// 2. Filtering datetime fields with YYYY-MM-DD gte/lte returns 200 and includes same-day timestamps.
	col, err := s.SaveCollection(admin, 0, model.CollectionInput{
		Name: "Events", Slug: "events",
		Fields: model.Fields{
			{Key: "title", Label: "Title", Type: "text", Required: true},
			{Key: "starts_at", Label: "Starts At", Type: "datetime", Indexed: true, Filterable: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveEntry(admin, col.Slug, 0, EntryInput{Data: map[string]any{"title": "Noon", "starts_at": "2026-11-30T12:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveEntry(admin, col.Slug, 0, EntryInput{Data: map[string]any{"title": "Next", "starts_at": "2026-12-01T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Entries(admin, col.Slug, EntryQuery{Filters: map[string]any{"starts_at[gte]": "2026-11-30", "starts_at[lte]": "2026-11-30"}})
	if err != nil {
		t.Fatalf("datetime YYYY-MM-DD filter failed: %v", err)
	}
	if list.Total != 1 || list.Items[0].Title != "Noon" {
		t.Fatalf("expected 1 same-day event, got total=%d items=%+v", list.Total, list.Items)
	}

	// 3. AI tools data.collection.save & cms.entries.save honor .edit when id != 0.
	if err = s.RegisterTools(); err != nil {
		t.Fatal(err)
	}
	editor := contentActor(2, "data.collection.edit", "data.entry.edit", "data.entry.list")
	colTool, err := s.Kit.Tools().Get("data.collection.save")
	if err != nil {
		t.Fatal(err)
	}
	createPayload, _ := json.Marshal(map[string]any{"collection": map[string]any{"name": "New", "slug": "new-one", "fields": []map[string]any{{"key": "title", "label": "Title", "type": "text"}}}})
	if _, err = colTool.Invoke(editor, createPayload); err == nil {
		t.Fatal("editor without .create should not create collection")
	}
	updatePayload, _ := json.Marshal(map[string]any{"id": col.ID, "collection": map[string]any{"name": "Events Updated", "slug": "events", "fields": []map[string]any{{"key": "title", "label": "Title", "type": "text", "required": true}, {"key": "starts_at", "label": "Starts At", "type": "datetime", "indexed": true, "filterable": true}}}})
	if _, err = colTool.Invoke(editor, updatePayload); err != nil {
		t.Fatalf("editor with .edit should update collection: %v", err)
	}
	entryTool, err := s.Kit.Tools().Get("data.entries.save")
	if err != nil {
		t.Fatal(err)
	}
	entryCreate, _ := json.Marshal(map[string]any{"slug": col.Slug, "data": map[string]any{"title": "Blocked"}})
	if _, err = entryTool.Invoke(editor, entryCreate); err == nil {
		t.Fatal("editor without .create should not create entry")
	}
	entryUpdate, _ := json.Marshal(map[string]any{"slug": col.Slug, "id": list.Items[0].ID, "data": map[string]any{"title": "Noon Edited", "starts_at": "2026-11-30T12:00:00Z"}})
	if _, err = entryTool.Invoke(editor, entryUpdate); err != nil {
		t.Fatalf("editor with .edit should update entry: %v", err)
	}
}

func TestReportStatusOptionsKeepEditorDefaults(t *testing.T) {
	for _, tc := range []struct {
		kind, initial string
		options       []string
	}{
		{"collection", "published", []string{"draft", "published", "archived"}},
		{"singleton", "published", []string{"draft", "published", "archived"}},
		{"form", "pending", []string{"pending", "processed", "ignored"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			col := &model.Collection{CollectionInput: model.CollectionInput{Kind: tc.kind}}
			statuses := model.EntryStatuses(tc.kind)
			dataset := collectionDataset(col)
			if statuses[0] != tc.initial || model.EntryStatuses(tc.kind)[0] != tc.initial {
				t.Fatalf("report changed the editor default for %s", tc.kind)
			}
			for _, field := range dataset.Fields {
				if field.Name != "status" {
					continue
				}
				if len(field.Options) != len(tc.options) {
					t.Fatalf("unexpected report options: %v", field.Options)
				}
				for i, status := range tc.options {
					if !validStatus(col, status) || field.Options[i].Value != status {
						t.Fatalf("expected valid status %s at index %d, got %v", status, i, field.Options[i])
					}
				}
				return
			}
			t.Fatal("missing report status field")
		})
	}
}
