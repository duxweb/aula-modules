package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
)

// ReaderPages publishes one stable reader route per enabled, visible base.
func (state *Service) ReaderPages(ctx context.Context) ([]aula.DynamicPage, error) {
	const documentList = "knowledge.document.list"
	if !state.Kit.AdminAllowed(ctx, "knowledge.base.list") ||
		!state.Kit.AdminAllowed(ctx, documentList) ||
		!state.Kit.AdminAllowed(ctx, "knowledge.chunk.list") {
		return nil, nil
	}

	bases := state.selectedBases(ctx).UsePrimary().Select("ID", "Name", "Icon").Where("Enabled", true)
	var pages []aula.DynamicPage
	for base, err := range bases.LazyByID(ctx, 200) {
		if err != nil {
			return nil, err
		}
		id := strconv.FormatUint(base.ID, 10)
		icon := strings.TrimSpace(base.Icon)
		if icon == "" {
			icon = "book-open-01"
		}
		pages = append(pages, aula.DynamicPage{
			Name:       "knowledge.reader." + id,
			Path:       "/knowledge/bases/" + id + "/read",
			Title:      base.Name,
			Icon:       icon,
			ModuleURL:  "/admin/assets/knowledge/pages/documents.js",
			Permission: documentList,
			InMenu:     true,
			MenuParent: "knowledge.content",
			MenuSort:   40,
		})
	}
	return pages, nil
}
