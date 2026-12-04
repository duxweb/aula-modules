package cmsservice

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/ai/tool"
)

type aiCollectionSave struct {
	ID         uint64                `json:"id,omitempty"`
	Collection model.CollectionInput `json:"collection"`
}
type aiSaved struct {
	ID   uint64 `json:"id"`
	Slug string `json:"slug"`
	Path string `json:"path"`
}
type aiEntries struct {
	Slug string `json:"slug"`
	EntryQuery
}
type aiWriteEntry struct {
	Slug string `json:"slug"`
	ID   uint64 `json:"id,omitempty"`
	EntryInput
}

func regTool[I, O any](s *Service, name, description, permission, label string, risk tool.Risk, check func(I) string, fn func(context.Context, I) (O, error)) error {
	return s.Kit.RegisterTool(tool.Define[I, O]{Name: name, Description: description, Permission: permission, Risk: risk, Handler: func(ctx context.Context, in I) (O, error) {
		var zero O
		ctx, e := s.Kit.ReportContext(ctx)
		if e != nil {
			return zero, e
		}
		required := permission
		if check != nil {
			required = check(in)
		}
		if !s.Kit.ReportAllowed(ctx, required) {
			return zero, aula.ReportPermissionDenied(required)
		}
		return fn(ctx, in)
	}}, aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "data", Label: description, LabelKey: label, RequireApproval: risk == tool.Write})
}
func (s *Service) RegisterTools() error {
	if err := regTool(s, "data.collections", "List content models, field schemas and publication settings", "data.collection.list", "cms.tool.collections", tool.Read, nil, s.Collections); err != nil {
		return err
	}
	if err := regTool(s, "data.collection.save", "Create or update a content model, singleton or public form. Supply the collection schema; use publish.enabled and publish.menu_parent to publish.", "data.collection.create", "cms.tool.collectionSave", tool.Write, func(in aiCollectionSave) string {
		if in.ID != 0 {
			return "data.collection.edit"
		}
		return "data.collection.create"
	}, func(ctx context.Context, in aiCollectionSave) (aiSaved, error) {
		c, e := s.SaveCollection(ctx, in.ID, in.Collection)
		if e != nil {
			return aiSaved{}, e
		}
		path := "/data/entries/" + c.Slug
		if c.Publish.Enabled {
			path = "/data/v/" + c.Slug
		}
		return aiSaved{c.ID, c.Slug, path}, nil
	}); err != nil {
		return err
	}
	if err := regTool(s, "data.entries.query", "Query permitted entries by model slug, status, keyword, and indexed fields", "data.entry.list", "cms.tool.query", tool.Read, nil, func(ctx context.Context, in aiEntries) (EntryList, error) {
		if in.PageSize <= 0 || in.PageSize > 50 {
			in.PageSize = 50
		}
		return s.Entries(ctx, in.Slug, in.EntryQuery)
	}); err != nil {
		return err
	}
	return regTool(s, "data.entries.save", "Create an entry or update its data by ID in a permitted model", "data.entry.create", "cms.tool.entrySave", tool.Write, func(in aiWriteEntry) string {
		if in.ID != 0 {
			return "data.entry.edit"
		}
		return "data.entry.create"
	}, func(ctx context.Context, in aiWriteEntry) (*model.Entry, error) {
		return s.SaveEntry(ctx, in.Slug, in.ID, in.EntryInput)
	})
}
