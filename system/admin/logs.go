package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
)

// logAdministrators loads administrator names once per list request, so each
// row names who acted without a query per row.
func logAdministrators(ctx *crud.Context[model.Log], kit *aula.Kit) map[uint64]string {
	const key = "system.log.administrators"
	if cached, ok := ctx.Locals(key).(map[uint64]string); ok {
		return cached
	}
	names := map[uint64]string{}
	ids := make([]any, 0, len(ctx.ListModels()))
	seen := make(map[uint64]bool)
	for _, entry := range ctx.ListModels() {
		if entry.AdminID != 0 && !seen[entry.AdminID] {
			ids = append(ids, entry.AdminID)
			seen[entry.AdminID] = true
		}
	}
	if len(ids) == 0 {
		ctx.Locals(key, names)
		return names
	}
	if administrators, err := kit.DB().Use[model.Administrator]().Select("ID", "Name", "Username").Where(oro.Field("ID").In(ids...)).Get(ctx.Context.Context()); err == nil {
		for _, administrator := range administrators {
			names[administrator.ID] = administrator.Name
			if administrator.Name == "" {
				names[administrator.ID] = administrator.Username
			}
		}
	}
	ctx.Locals(key, names)
	return names
}

func registerLogs(kit *aula.Kit) error {
	return aula.Resource[model.Log](kit, "system.log", "/logs").
		Summary("Log").
		Label("Logs", "system.logs").
		Parent("system.audit").Icon("file-01").
		FrontendPath("/system/logs").
		Page("pages/logs.json").
		Search("Action", "IP").
		Filters(filter.Eq[string]("kind"), filter.Eq[bool]("success")).
		DateRange("created_at", "CreatedAt").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Log, *oro.ModelQuery[model.Log]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
			builder.TransformMap(func(ctx *crud.Context[model.Log], entry *model.Log) core.Map {
				// A failed sign-in has no administrator; an account deleted since
				// leaves its number, which is still worth more than a blank.
				name := logAdministrators(ctx, kit)[entry.AdminID]
				if name == "" && entry.AdminID != 0 {
					name = "#" + core.Cast[string](entry.AdminID)
				}
				return core.Map{
					"id": entry.ID, "kind": entry.Kind, "admin_id": entry.AdminID, "admin_name": name,
					"action": entry.Action, "ip": entry.IP, "success": entry.Success, "created_at": entry.CreatedAt,
				}
			}, crud.ListAction)
			// Last, so the transform does not replace the documented list schema.
			configureCRUDDocs(builder, "log", "logs")
		}).Register()
}
