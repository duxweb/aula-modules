package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	systemContract "github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/route"
)

// The table the session store keeps conversations in.
const sessionTable = "runa_ai_sessions"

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
		if page < 1 {
			page = 1
		}
		if size < 1 || size > 100 {
			size = 30
		}
		db := state.Kit.DB()
		query := db.Table(sessionTable)
		if keyword := strings.TrimSpace(ctx.Query[string]("keyword")); keyword != "" {
			query = query.Where(oro.Field("title").Contains(keyword))
		}
		total, err := query.Count(ctx.Context())
		if err != nil {
			return err
		}
		rows, err := query.OrderByDesc("updated_at").Limit(size).Offset((page - 1) * size).Get(ctx.Context())
		if err != nil {
			return err
		}
		owners, assistants := map[string]string{}, map[string]string{}
		ownerIDs := make([]uint64, 0, len(rows))
		assistantIDs := make([]any, 0, len(rows))
		for _, row := range rows {
			if id := fmt.Sprint(row["owner_id"]); id != "" && id != "<nil>" {
				if _, seen := owners[id]; !seen {
					owners[id] = ""
					if parsed, parseErr := strconv.ParseUint(id, 10, 64); parseErr == nil && parsed > 0 {
						ownerIDs = append(ownerIDs, parsed)
					}
				}
			}
			if id := fmt.Sprint(row["assistant_id"]); id != "" && id != "<nil>" {
				if _, seen := assistants[id]; !seen {
					assistants[id] = ""
					assistantIDs = append(assistantIDs, id)
				}
			}
		}
		if len(ownerIDs) > 0 {
			if resolved, reqErr := aula.Request(ctx.Context(), state.Kit, systemContract.AdminNames, systemContract.AdminNamesInput{IDs: ownerIDs}); reqErr == nil {
				for key, name := range resolved {
					owners[key] = name
				}
			}
		}
		if len(assistantIDs) > 0 {
			if found, err := db.Use[model.Assistant]().Select("ID", "Name").Where(oro.Field("ID").In(assistantIDs...)).Get(ctx.Context()); err == nil {
				for _, item := range found {
					assistants[fmt.Sprint(item.ID)] = item.Name
				}
			}
		}
		items := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			owner, assistant := fmt.Sprint(row["owner_id"]), fmt.Sprint(row["assistant_id"])
			items = append(items, map[string]any{
				"id": row["session_id"], "title": row["title"], "owner_id": owner, "owner_name": owners[owner],
				"assistant_name": assistants[assistant], "created_at": row["created_at"], "updated_at": row["updated_at"],
			})
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]any{"total": total, "page": page, "page_size": size}})
	}).Name("ai.session.all").Meta("labelKey", "ai.action.allSessions").Summary("List every administrator's conversations").Schema(route.TypedSchema[conversationListQuery, map[string]any]())
	admin.Get("/ai/conversations/{id}", func(ctx *route.Context) error {
		id := ctx.Param[string]("id")
		row, err := state.Kit.DB().Table(sessionTable).Where("session_id", id).First(ctx.Context())
		if err != nil {
			return err
		}
		if row == nil {
			return ctx.Error(http.StatusNotFound, "Conversation not found")
		}
		history, err := state.Sessions.History(ctx.Context(), fmt.Sprint(row["owner_id"]), id)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		messages := make([]*schema.Message, 0, len(history))
		for _, item := range history {
			messages = append(messages, item.Value)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"id": id, "title": row["title"], "messages": uistream.Messages(messages)}})
	}).Name("ai.session.read").Meta("labelKey", "ai.action.readSession").Summary("Read any administrator's conversation").Schema(route.TypedSchema[sessionIDInput, map[string]any]())
	return nil
}
