package admin

import (
	"context"
	"fmt"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/audit"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/resource"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/validate"
)

func auditResource(kit *aula.Kit) func(*resource.Resource) {
	return func(res *resource.Resource) { res.Use(audited(kit)) }
}

// audited records every write a route handles in the operation log.
func audited(kit *aula.Kit) route.Middleware {
	return func(next route.Handler) route.Handler {
		return func(ctx *route.Context) error {
			err := next(ctx)
			if ctx.Request().Method != http.MethodGet {
				info := aula.AuthInfo(ctx)
				var id uint64
				if info != nil {
					id = core.Cast[uint64](info.Data["id"])
				}
				_ = writeLog(ctx, kit.DB(), "operation", id, err == nil)
			}
			return err
		}
	}
}

func configureCRUDDocs[Model any, Query any](builder *crud.Builder[Model, Query], singular, plural string) {
	for _, action := range []struct {
		name     crud.Action
		verb     string
		resource string
	}{
		{crud.ListAction, "List", plural},
		{crud.ShowAction, "Show", singular},
		{crud.CreateAction, "Create", singular},
		{crud.EditAction, "Edit", singular},
		{crud.DeleteAction, "Delete", singular},
	} {
		if route := builder.Route(action.name); route != nil {
			route.Summary(action.verb + " " + action.resource)
		}
	}
	list := builder.Route(crud.ListAction)
	if list == nil {
		return
	}
	list.Schema(route.SchemaInfo{
		InputFields: []validate.FieldSchema{
			{Source: "query", Name: "page", Field: "page", Type: "integer"},
			{Source: "query", Name: "pageSize", Field: "pageSize", Type: "integer"},
		},
		Response: &route.TypeSchema{
			Type: "object",
			Properties: map[string]*route.TypeSchema{
				"data": {Type: "array", Items: &route.TypeSchema{Type: "object", Additional: true}},
				"meta": {Type: "object", Properties: map[string]*route.TypeSchema{"total": {Type: "integer"}}},
			},
		},
		ResponseContentType: "application/json",
	})
}

func writeLog(ctx *route.Context, db *oro.DB, kind string, id uint64, success bool) error {
	status := http.StatusOK
	if !success {
		status = http.StatusUnauthorized
	}
	return audit.Record(ctx.Context(), audit.FuncWriter(func(ctx context.Context, entry audit.Entry) error {
		_, err := db.Use[model.Log]().Create(ctx, &model.Log{Kind: kind, AdminID: id, Action: entry.Route, IP: entry.IP, Success: entry.Success})
		return err
	}), audit.Entry{
		Action: kind, Route: ctx.Route().RouteName, Method: ctx.Request().Method, Path: ctx.Request().URL.Path,
		Status: status, Success: success, ActorID: fmt.Sprint(id), IP: ctx.Request().RemoteAddr,
		UserAgent: ctx.Request().UserAgent(),
	})
}
