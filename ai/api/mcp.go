package api

import (
	"context"
	"net/http"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/runa/ai/mcp"
	"github.com/duxweb/runa/route"
)

func registerMCP(kit *aula.Kit, state *service.Service) error {
	handler, err := mcp.NewHandler(mcp.Config{
		Name:  "aula-ai",
		Tools: state.Kit.Tools(),
		Resolve: func(ctx context.Context, request *http.Request) (mcp.Identity, error) {
			return state.ResolveMCPIdentity(ctx, request)
		},
		Audit: func(ctx context.Context, record mcp.AuditRecord) error {
			duration := time.Duration(0)
			if !record.FinishedAt.IsZero() {
				duration = record.FinishedAt.Sub(record.StartedAt)
			}
			return state.WriteAudit(ctx, model.ToolAudit{
				OwnerID: record.AdminID, ToolName: record.ToolName, Permission: record.Permission, Risk: string(record.Risk),
				Arguments: string(record.Arguments), Status: record.Status, StartedAt: record.StartedAt,
				Duration: duration, Error: record.Error,
			})
		},
	})
	if err != nil {
		return err
	}
	group := state.Kit.RouteRegistry().Group("/api/mcp")
	group.Any("/ai", func(ctx *route.Context) error {
		handler.ServeHTTP(ctx.Response(), ctx.Request())
		return nil
	}).Name("ai.mcp").Summary("MCP tools endpoint").SkipAuth().SkipPermission().SkipDoc()
	return nil
}
