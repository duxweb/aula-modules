package data

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/admin"
	"github.com/duxweb/aula-modules/data/api"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/event"
)

type Module struct{}

func (Module) Name() string { return "data" }

func (Module) Boot(ctx context.Context, k *aula.Kit) error {
	rs := reportservice.New(k)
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
	if err := k.AddQueueWorker(aula.WorkerDefinition{Name: "data", Label: "Data worker", LabelKey: "data.queue.worker", Concurrency: 4}); err != nil {
		return err
	}
	if err := k.AddQueue(aula.QueueDefinition{Name: "data", Label: "Data jobs", LabelKey: "data.queue.name", Workers: []string{"data"}, Retry: 3, TimeoutSec: 300}); err != nil {
		return err
	}
	cs := cmsservice.New(k)
	rs := reportservice.New(k)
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
	if err := cmsservice.RegisterEcosystem(k); err != nil {
		return err
	}
	k.Events().On(aula.ReportPagesEvent, func(ctx context.Context, item *event.EventOf[*aula.ReportPublishedPages]) error {
		if k.DB() == nil {
			return nil
		}
		pages, err := rs.PublishedPages(ctx)
		if err != nil {
			return err
		}
		item.Payload.Items = append(item.Payload.Items, pages...)
		return nil
	}, event.ListenerName("data.report.published.pages"))
	return k.Assets(assets)
}
