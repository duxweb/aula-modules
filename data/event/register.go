// Package event connects content and report services to Aula extension points.
package event

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, collections *cmsservice.Service, reports *reportservice.Service) error {
	if err := registerCollections(kit, collections); err != nil {
		return err
	}
	kit.AddDynamicPages("data.report.published.pages", func(ctx context.Context) ([]aula.DynamicPage, error) {
		if kit.DB() == nil {
			return nil, nil
		}
		return reports.PublishedPages(ctx)
	})
	return nil
}

func registerCollections(kit *aula.Kit, collections *cmsservice.Service) error {
	kit.AddDynamicPages("data.published.pages", collections.PublishedPages)
	kit.Events().On(aula.AssistantMentionsEvent, func(ctx context.Context, e *event.EventOf[*aula.AssistantMentions]) error {
		if e.Payload == nil {
			return nil
		}
		items, err := collections.AssistantMentions(ctx)
		if err != nil {
			return err
		}
		e.Payload.Items = append(e.Payload.Items, items...)
		return nil
	}, event.ListenerName("data.entry.mentions"))
	kit.Events().On(aula.ReportDatasetsEvent, func(ctx context.Context, e *event.EventOf[*aula.ReportDatasets]) error {
		if e.Payload == nil {
			return nil
		}
		items, err := collections.ReportDatasets(ctx)
		if err != nil {
			return err
		}
		e.Payload.Items = append(e.Payload.Items, items...)
		return nil
	}, event.ListenerName("data.report.datasets"))
	if err := aula.Handle(kit, aula.ReportQueryNamespace("data"), collections.QueryCollectionReport, event.ListenerName("data.report.query")); err != nil {
		return err
	}
	return aula.Handle(kit, aula.ReportSourceNamespace("data"), collections.CollectionReportSource, event.ListenerName("data.report.source"))
}
