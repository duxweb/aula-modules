package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

func (state *controller) search(ctx *route.Context) error {
	input, err := ctx.Input[service.SearchInput]()
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.Source) == "" {
		input.Source = "admin"
	}
	res, err := state.Search(ctx.Context(), *input)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": res})
}

func (state *controller) listSearchLogs(ctx *route.Context) error {
	_ = state.Flush(ctx.Context())
	baseID := ctx.Query[uint64]("knowledge_base_id")
	zeroHitRaw := strings.ToLower(strings.TrimSpace(ctx.Query[string]("zero_hit")))
	zeroHit := zeroHitRaw == "true" || zeroHitRaw == "1"

	filtered := func() *oro.ModelQuery[model.SearchLog] {
		q := state.Kit.DB().Use[model.SearchLog]()
		if baseID > 0 {
			q = q.Where("KnowledgeBaseID", baseID)
		}
		if zeroHit {
			q = q.Where("HitCount", 0)
		}
		return q
	}
	page, size := max(ctx.Query[int]("page"), 1), ctx.Query[int]("pageSize")
	if size <= 0 {
		size = 20
	}
	size = min(size, 100)

	total, err := filtered().Count(ctx.Context())
	if err != nil {
		return err
	}
	items, err := filtered().OrderByDesc("ID").Limit(size).Offset((page - 1) * size).Get(ctx.Context())
	if err != nil {
		return err
	}
	baseIDs := make([]uint64, 0, len(items))
	for _, row := range items {
		baseIDs = append(baseIDs, row.KnowledgeBaseID)
	}
	bases, err := aula.NamesByID[model.KnowledgeBase](state.Kit, "Name", baseIDs...)(ctx.Context())
	if err != nil {
		return err
	}
	type searchLogRow struct {
		*model.SearchLog
		KnowledgeBaseName string `json:"knowledge_base_name,omitempty"`
	}
	rows := make([]searchLogRow, 0, len(items))
	for _, item := range items {
		var baseName string
		if item.KnowledgeBaseID > 0 {
			baseName = bases[strconv.FormatUint(item.KnowledgeBaseID, 10)]
		}
		rows = append(rows, searchLogRow{
			SearchLog:         item,
			KnowledgeBaseName: baseName,
		})
	}
	return ctx.JSON(map[string]any{
		"data": rows,
		"meta": map[string]int64{"total": total},
	})
}

func registerSearch(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	kit.Admin().Group.Post("/knowledge/search", state.search).Name("knowledge.search").Summary("Search knowledge bases with Bleve BM25")
	kit.Admin().Group.Get("/knowledge/search-logs", state.listSearchLogs).Name("knowledge.search.logs").Meta("labelKey", "knowledge.action.searchLogs").Summary("List knowledge search logs")
	if err := kit.Permissions().Resource("knowledge.search", "Search knowledge", "knowledge.searchMenu"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "knowledge.search",
		Path:     "/knowledge/search",
		Module:   "pages/search.js",
		Title:    "Search",
		TitleKey: "knowledge.searchMenu",
		Icon:     "search-01",
	}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.search").Icon("search-01").Parent("knowledge.content").Sort(30))
}
