package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestScheduleToolUsesActionAndTaskGrants(t *testing.T) {
	app := newConsistencyApp(t)
	kit := app.Kit()
	s := NewOps(kit)
	var calls atomic.Int32
	for _, key := range []string{"demo.automatic", "demo.manual"} {
		if err := kit.AddScheduledTask(aula.ScheduledTask{Key: key, Label: key, AIAllowed: key == "demo.automatic"}, func(context.Context, map[string]any) error {
			calls.Add(1)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RegisterTools(); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithInfo(t.Context(), &auth.Info{Data: core.Map{"id": uint64(41), "permissions": []string{"*"}}})
	restricted := aula.WithCaller(ctx, aula.Caller{Kind: aula.CallerAdmin, UID: "41", Permissions: []string{"system.schedule.create", "system.schedule.run"}})
	full := aula.WithCaller(ctx, aula.Caller{Kind: aula.CallerAdmin, UID: "41", Permissions: []string{"*"}})
	invoke := func(ctx context.Context, name string, input any) error {
		t.Helper()
		target, err := kit.Tools().Get("system.schedule." + name)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		_, err = target.Invoke(ctx, payload)
		return err
	}
	private, err := s.CreateJob(ctx, ScheduledJobInput{Name: "Private", TaskKey: "demo.manual", Mode: "direct", CronExpr: "0 7 * * *", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	save := aiScheduleSaveInput{Name: "Morning", TaskKey: "demo.automatic", CronExpr: "0 8 * * *", Mode: "direct"}
	if err := invoke(restricted, "save", save); err != nil {
		t.Fatal(err)
	}
	allowed, err := kit.DB().Use[model.ScheduledJob]().Where("TaskKey", save.TaskKey).First(ctx)
	if err != nil || allowed == nil {
		t.Fatalf("missing schedule: %v", err)
	}
	save.ID, save.Name = allowed.ID, "Updated"
	if err := invoke(restricted, "save", save); err == nil {
		t.Fatal("create grant used for update")
	}
	if err := invoke(full, "save", save); err != nil {
		t.Fatal(err)
	}
	save.ID = private.ID
	if err := invoke(full, "save", save); err == nil {
		t.Fatal("overwrote a task without AI opt-in")
	}
	save.ID, save.TaskKey = allowed.ID, "demo.manual"
	if err := invoke(full, "save", save); err == nil {
		t.Fatal("switched to a task without AI opt-in")
	}
	if err := invoke(full, "run", aiScheduleRunInput{ID: private.ID}); err == nil {
		t.Fatal("ran a task without AI opt-in")
	}
	if err := invoke(full, "run", aiScheduleRunInput{ID: allowed.ID}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("unexpected execution count %d", calls.Load())
	}
}
