package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/route"
)

type conversationListQuery struct {
	Page     int    `query:"page" desc:"Page number (starting at 1)"`
	PageSize int    `query:"pageSize" desc:"Items per page (1-100, default 30)"`
	Keyword  string `query:"keyword" desc:"Filter conversations by title keyword"`
}

// registerConversationRoutes lets those who look after AI use read every
// administrator's conversations, approvals included, without taking part.
func (state *controller) registerConversationRoutes() error {
	admin := state.Kit.Admin().Group
	admin.Get("/ai/conversations", func(ctx *route.Context) error {
		page, size := ctx.Query[int]("page"), ctx.Query[int]("pageSize", ctx.Query[int]("page_size"))
		if size < 1 || size > 100 {
			size = 30
		}
		page, size, offset, err := (aula.PageQuery{Page: page, PageSize: size}).Checked()
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		rows, total, err := state.Sessions.ListAll(ctx.Context(), strings.TrimSpace(ctx.Query[string]("keyword")), size, offset)
		if err != nil {
			return err
		}
		var ids relatedNameIDs
		for _, row := range rows {
			assistantID, err := strconv.ParseUint(row.AssistantID, 10, 64)
			if err != nil {
				assistantID = 0
			}
			ids.add(row.OwnerID, assistantID, 0)
		}
		names := ids.load(ctx.Context(), state.Kit)
		items := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			items = append(items, map[string]any{
				"id": row.ID, "title": row.Title, "owner_id": row.OwnerID, "owner_name": names.owners[row.OwnerID],
				"assistant_name": names.assistants[row.AssistantID], "created_at": row.CreatedAt, "updated_at": row.UpdatedAt,
			})
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]any{"total": total, "page": page, "page_size": size}})
	}).Name("ai.session.all").Meta("labelKey", "ai.action.allSessions").Summary("List every administrator's conversations").Schema(route.TypedSchema[conversationListQuery, map[string]any]())
	admin.Get("/ai/conversations/{id}", func(ctx *route.Context) error {
		id := ctx.Param[string]("id")
		row, err := state.Sessions.FindByID(ctx.Context(), id)
		if err != nil {
			return err
		}
		if row == nil {
			return ctx.Error(http.StatusNotFound, "Conversation not found")
		}
		history, err := state.Sessions.History(ctx.Context(), row.OwnerID, id)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		messages := make([]*schema.Message, 0, len(history))
		for _, item := range history {
			messages = append(messages, item.Value)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"id": id, "title": row.Title, "messages": uistream.Messages(messages)}})
	}).Name("ai.session.read").Meta("labelKey", "ai.action.readSession").Summary("Read any administrator's conversation").Schema(route.TypedSchema[sessionIDInput, map[string]any]())
	return nil
}
