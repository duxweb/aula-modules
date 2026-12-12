package cmsservice

import (
	"context"
	"regexp"
	"slices"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
)

const entryListPermission = "data.entry.list"

var cmsSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,95}$`)

func (s *Service) ecosystemCollections(ctx context.Context) ([]*model.Collection, error) {
	kit := s.Kit
	if kit.DB() == nil || !kit.ReportAllowed(ctx, entryListPermission) {
		return nil, nil
	}
	cols, err := kit.DB().Use[model.Collection]().Where("Enabled", true).OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	// A model's role matrix hides it from roles that may not list its entries.
	return slices.DeleteFunc(cols, func(c *model.Collection) bool { return !s.access(ctx, c).Can(model.ActionList) }), nil
}

func (s *Service) PublishedPages(ctx context.Context) ([]aula.DynamicPage, error) {
	var items []aula.DynamicPage
	cols, err := s.ecosystemCollections(ctx)
	if err != nil {
		return nil, err
	}
	for _, col := range cols {
		if !cmsSlugPattern.MatchString(col.Slug) || (col.Kind != "collection" && col.Kind != "form" && col.Kind != "singleton") {
			continue
		}
		base := "/api/admin/data/specs/" + col.Slug + "/"
		src := base + "list.json"
		if col.Kind == "singleton" {
			src = base + "form.json?mode=singleton"
		}
		items = append(items, aula.DynamicPage{
			Name:       "data.entries." + col.Slug,
			Path:       "/data/entries/" + col.Slug,
			Title:      col.Name,
			Icon:       col.Icon,
			Owner:      "data",
			SpecURL:    src,
			Permission: entryListPermission,
		})
		if !col.Publish.Enabled {
			continue
		}
		parent := col.Publish.MenuParent
		if parent == "" {
			parent = "data.models"
		}
		items = append(items, aula.DynamicPage{
			Name:       "data.published." + col.Slug,
			Path:       "/data/v/" + col.Slug,
			Title:      col.Name,
			Icon:       col.Icon,
			Owner:      "data",
			SpecURL:    src,
			Permission: entryListPermission,
			InMenu:     true,
			MenuParent: parent,
			MenuSort:   col.Publish.MenuSort,
		})
		if col.Kind != "singleton" {
			for _, action := range []string{"create", "edit"} {
				formPath := "/data/v/" + col.Slug + "/" + action
				formSpec := base + "form.json?route=1"
				if action == "edit" {
					formPath += "/:id"
					formSpec += "&mode=admin_edit"
				}
				items = append(items, aula.DynamicPage{
					Name:       "data.published." + col.Slug + "." + action,
					Path:       formPath,
					Title:      col.Name,
					Icon:       col.Icon,
					Owner:      "data",
					SpecURL:    formSpec,
					Permission: "data.entry." + action,
				})
			}
		}
	}
	return items, nil
}

func (s *Service) AssistantMentions(ctx context.Context) ([]aula.AssistantMention, error) {
	var items []aula.AssistantMention
	cols, err := s.ecosystemCollections(ctx)
	if err != nil {
		return nil, err
	}
	for _, col := range cols {
		if !col.MentionsEnabled() {
			continue
		}
		items = append(items, aula.AssistantMention{
			Value: "data." + col.Slug, Label: col.Name, Icon: col.Icon, Module: "data", Permission: entryListPermission,
			Source: &aula.AssistantMentionSource{Resource: "data/" + col.Slug + "/entries", LabelField: "title", ValueField: "id", SearchField: "keyword", PageSize: 20},
		})
	}
	return items, nil
}
