package admin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/duxweb/aula-modules/system/internal/model"
)

func TestNoticeReadAllUndoKeepsEarlierReadsAndOtherOwners(t *testing.T) {
	f := newUploadTest(t)
	ctx := context.Background()
	add := func(owner string, read bool) uint64 {
		row, err := f.db.Use[model.Notice]().Create(ctx, &model.Notice{RecipientID: owner, Title: "Test notice", Kind: "info", Read: read})
		if err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	existing := add("1", true)
	fresh := add("1", false)
	other := add("2", true)
	const path = "/system/notices/read"
	w := f.json("POST", path, map[string]any{}, "denied")
	f.expect(w, 200)
	var res struct {
		Data struct {
			Changed []uint64
			Unread  int
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Data.Unread != 0 || len(res.Data.Changed) != 1 || res.Data.Changed[0] != fresh {
		t.Fatalf("unexpected bulk result %s", w.Body.String())
	}
	f.expect(f.json("POST", path, map[string]any{"unread": true}, "denied"), 400)
	f.expect(f.json("POST", path, map[string]any{"unread": true, "ids": []uint64{fresh, other}}, "denied"), 200)
	for _, id := range []uint64{existing, fresh, other} {
		row, err := f.db.Use[model.Notice]().Where("ID", id).First(ctx)
		if err != nil || row == nil || row.Read != (id != fresh) || id == fresh && row.ReadAt != nil {
			t.Fatalf("unexpected notice after undo: %+v %v", row, err)
		}
	}
}
