package data

import (
	"context"
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/admin"
	"github.com/duxweb/aula-modules/data/api"
	"github.com/duxweb/aula-modules/data/event"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/aula/menu"
)

type Module struct{}

func (Module) Name() string { return "data" }

func (Module) Boot(ctx context.Context, k *aula.Kit) error {
	rs, ok := k.RouteRegistry().LookupService[*reportservice.Service]()
	if !ok {
		return errors.New("data: report service is unavailable")
	}
	if err := rs.SyncSchedules(ctx); err != nil {
		return err
	}
	return rs.RecoverExports(ctx)
}

func (Module) Register(_ context.Context, k *aula.Kit) error {
	if err := k.Models(
		model.Collection{},
		model.Entry{},
		model.EntryIndex{},
		model.Report{},
		model.ReportSnapshot{},
		model.ReportExport{},
	); err != nil {
		return err
	}
	if err := k.DeclareDataScope("data.entry", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		return err
	}
	if err := k.Menus().Add(menu.Dir("data", "Data").LabelKey("data.title").Icon("database").Sort(600)); err != nil {
		return err
	}
	if err := k.Menus().Add(
		menu.Dir("data.models", "Content models").LabelKey("data.group.models").Parent("data").Sort(10),
		menu.Dir("data.reports", "Reports").LabelKey("data.group.reports").Parent("data").Sort(20),
	); err != nil {
		return err
	}
	if err := k.AddWorkerQueue(
		aula.QueueDefinition{Name: "data", Label: "Data jobs", LabelKey: "data.queue.name", Retry: 3, TimeoutSec: 300},
		aula.WorkerDefinition{Name: "data", Label: "Data worker", LabelKey: "data.queue.worker", Concurrency: 4},
	); err != nil {
		return err
	}
	cs := cmsservice.New(k)
	rs := reportservice.New(k)
	k.RouteRegistry().Service(rs)
	if err := admin.Register(k, cs, rs); err != nil {
		return err
	}
	api.Register(k, cs)
	if err := cs.RegisterJobs(); err != nil {
		return err
	}
	if err := rs.RegisterJobs(); err != nil {
		return err
	}
	if err := cs.RegisterTools(); err != nil {
		return err
	}
	if err := rs.RegisterTools(); err != nil {
		return err
	}
	if err := event.Register(k, cs, rs); err != nil {
		return err
	}
	return k.Assets(assets)
}
