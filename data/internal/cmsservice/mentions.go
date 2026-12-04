package cmsservice

import (
	"context"
	"slices"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/event"
)

const entryListPermission = "data.entry.list"

func ecosystemCollections(ctx context.Context, kit *aula.Kit) ([]*model.Collection, error) {
	if kit.DB() == nil || !kit.ReportAllowed(ctx, entryListPermission) {
		return nil, nil
	}
	cols, err := kit.DB().Use[model.Collection]().Where("Enabled", true).OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	// A model's role matrix hides it from roles that may not list its entries.
	s := New(kit)
	return slices.DeleteFunc(cols, func(c *model.Collection) bool { return !s.access(ctx, c).Can(model.ActionList) }), nil
}

func RegisterEcosystem(kit *aula.Kit) error {
	kit.Events().On(aula.CMSPagesEvent, func(ctx context.Context, e *event.EventOf[*aula.CMSPublishedPages]) error {
		cols, err := ecosystemCollections(ctx, kit)
		if err != nil {
			return err
		}
		for _, col := range cols {
			src := "/api/admin/data/specs/" + col.Slug + "/list.json"
			if col.Kind == "singleton" {
				src = "/api/admin/data/specs/" + col.Slug + "/form.json?mode=singleton"
			}
			e.Payload.Items = append(e.Payload.Items, aula.CMSPublishedPage{Unlisted: !col.Publish.Enabled, Slug: col.Slug, Title: col.Name, Kind: col.Kind, Icon: col.Icon, Path: "/data/v/" + col.Slug, SpecURL: src, MenuParent: col.Publish.MenuParent, MenuSort: col.Publish.MenuSort, Permission: entryListPermission})
		}
		return nil
	}, event.ListenerName("data.published.pages"))
	kit.Events().On(aula.AssistantMentionsEvent, func(ctx context.Context, e *event.EventOf[*aula.AssistantMentions]) error {
		cols, err := ecosystemCollections(ctx, kit)
		if err != nil {
			return err
		}
		for _, col := range cols {
			if !col.MentionsEnabled() {
				continue
			}
			e.Payload.Items = append(e.Payload.Items, aula.AssistantMention{
				Value: "data." + col.Slug, Label: col.Name, Icon: col.Icon, Module: "data", Permission: entryListPermission,
				Source: &aula.AssistantMentionSource{Resource: "data/" + col.Slug + "/entries", LabelField: "title", ValueField: "id", SearchField: "keyword", PageSize: 20},
			})
		}
		return nil
	}, event.ListenerName("data.entry.mentions"))
	return registerReportDatasets(kit)
}
