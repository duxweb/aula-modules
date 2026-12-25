package event

import (
	"context"

	"github.com/duxweb/aula"
	systemContract "github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, menus *service.Menus, languages *service.Languages, dicts *service.Dictionaries, notices *service.Notices, ops *service.OpsService) error {
	return RegisterWithService(kit, menus, languages, dicts, notices, ops, service.NewAuth(kit))
}

// RegisterWithService shares the module authentication service across registrations.
func RegisterWithService(kit *aula.Kit, menus *service.Menus, languages *service.Languages, dicts *service.Dictionaries, notices *service.Notices, ops *service.OpsService, svc *service.Service) error {
	if err := aula.Handle(kit, aula.ReportAdminIdentity, svc.ReportAdministrator); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.CreateAdmin, svc.CreateFirstAdmin); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.AdminPermissions, func(ctx context.Context, input systemContract.AdminPermissionsInput) (systemContract.AdminPermissionsOutput, error) {
		permissions, err := svc.PermissionsFor(ctx, input.AdminID)
		return systemContract.AdminPermissionsOutput{Permissions: permissions}, err
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.EnsureOwner, svc.EnsureOwner); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.ResetAdminPassword, svc.ResetAdminPassword); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.IssueSession, svc.IssueSession); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.RevokeSessions, svc.RevokeTargetSessions); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.ListAdmins, svc.ListAdmins); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.AdminStats, svc.AdminStats); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.StorageUsage, func(ctx context.Context, input systemContract.StorageUsageInput) (systemContract.StorageBytes, error) {
		return service.StorageUsage(ctx, kit.DB(), input)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.FileExists, func(ctx context.Context, input systemContract.FileExistsInput) (bool, error) {
		return service.FileExists(ctx, kit.DB(), input)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.RunningJobs, func(ctx context.Context, input systemContract.RunningJobsInput) ([]systemContract.RunningJob, error) {
		return service.RunningJobs(ctx, kit.DB(), input)
	}); err != nil {
		return err
	}

	if ops != nil {
		if err := aula.Handle(kit, aula.ScheduleUpsert, func(ctx context.Context, job aula.ManagedScheduledJob) (bool, error) {
			_, err := ops.UpsertManagedJob(ctx, job)
			return err == nil, err
		}); err != nil {
			return err
		}
		if err := aula.Handle(kit, aula.ScheduleDelete, func(ctx context.Context, key string) (bool, error) {
			return true, ops.DeleteManagedJob(ctx, key)
		}); err != nil {
			return err
		}
	}
	if err := aula.Handle(kit, aula.NoticeSend, func(ctx context.Context, notice aula.Notice) (bool, error) {
		return true, notices.Send(ctx, notice)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.NoticeRoleRecipients, func(ctx context.Context, roles []uint64) ([]uint64, error) {
		if len(roles) == 0 {
			return nil, nil
		}
		ids := make([]any, len(roles))
		for i, id := range roles {
			ids[i] = id
		}
		rows, err := kit.DB().Use[model.Administrator]().UsePrimary().Select("ID").Where("Enabled", true).Where(oro.Field("RoleID").In(ids...)).Get(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]uint64, 0, len(rows))
		for _, row := range rows {
			result = append(result, row.ID)
		}
		return result, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.NoticeAllRecipients, func(ctx context.Context, _ struct{}) ([]uint64, error) {
		rows, err := kit.DB().Use[model.Administrator]().UsePrimary().Select("ID").Where("Enabled", true).Get(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]uint64, 0, len(rows))
		for _, row := range rows {
			result = append(result, row.ID)
		}
		return result, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.NoticeResolve, func(ctx context.Context, input aula.NoticeResolveInput) (bool, error) {
		return true, notices.Resolve(ctx, input)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SettingsGet, func(ctx context.Context, input aula.SettingValuesInput) (map[string]string, error) {
		query := kit.DB().Use[model.Setting]().Select("Key", "Value")
		values := make(map[string]string)
		if len(input.Keys) > 0 {
			rows, err := query.LoadByKeys(ctx, "Key", input.Keys, func(row *model.Setting) string { return row.Key })
			if err != nil {
				return nil, err
			}
			for _, key := range input.Keys {
				if row, ok := rows[key]; ok {
					values[key] = row.Value
				}
			}
			return values, nil
		}
		rows, err := query.Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			values[row.Key] = row.Value
		}
		return values, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SettingsSave, func(ctx context.Context, values map[string]string) (bool, error) {
		updates := make([]service.PreferenceValue, 0, len(values))
		for key, value := range values {
			updates = append(updates, service.PreferenceValue{Key: key, Value: value})
		}
		if err := service.SavePreferences(ctx, kit.DB(), updates); err != nil {
			return false, err
		}
		kit.InvalidateBrandingContext(ctx)
		return true, nil
	}); err != nil {
		return err
	}
	if dicts == nil {
		dicts = service.NewDictionaries(kit)
	}
	if err := aula.Handle(kit, aula.DictionariesGet, dicts.Stored); err != nil {
		return err
	}
	// The stored tree is the navigation; its routes still come from code.
	if err := aula.Handle(kit, aula.MenuTree, func(ctx context.Context, _ struct{}) ([]*menu.Node, error) {
		return menus.Tree(ctx)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, service.InstallMenus, func(ctx context.Context, _ struct{}) (bool, error) {
		return true, menus.Install(ctx)
	}); err != nil {
		return err
	}
	kit.OnLoadLanguages(languages.Load)
	if err := aula.Handle(kit, service.LoadLanguages, func(ctx context.Context, _ struct{}) (bool, error) {
		return true, languages.Load(ctx)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.RoleOptions, func(ctx context.Context, _ struct{}) ([]systemContract.RoleOption, error) {
		rows, err := kit.DB().Use[model.Role]().Select("ID", "Name").OrderBy("ID").Get(ctx)
		if err != nil {
			return nil, err
		}
		options := make([]systemContract.RoleOption, 0, len(rows))
		for _, row := range rows {
			options = append(options, systemContract.RoleOption{ID: row.ID, Name: row.Name})
		}
		return options, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, systemContract.AdminNames, func(ctx context.Context, input systemContract.AdminNamesInput) (map[string]string, error) {
		load := aula.NamesOf[model.Administrator](kit, "Name")
		if len(input.IDs) > 0 {
			load = aula.NamesByID[model.Administrator](kit, "Name", input.IDs...)
		}
		names, err := load(ctx)
		if err != nil {
			return nil, err
		}
		for id, name := range names {
			if name == "" {
				delete(names, id)
			}
		}
		return names, nil
	}); err != nil {
		return err
	}
	// A plugin's menus are seeded on its first load, hidden while it is
	// stopped because its pages are gone, and removed when it is uninstalled.
	kit.Events().On(aula.ModuleLoadedEvent, func(ctx context.Context, item *event.EventOf[string]) error {
		return menus.Install(ctx, item.Payload)
	}, event.ListenerName("system.menus.loaded"))
	kit.Events().On(aula.ModuleUnloadedEvent, func(_ context.Context, _ *event.EventOf[string]) error {
		menus.Invalidate()
		return nil
	}, event.ListenerName("system.menus.unloaded"))
	kit.Events().On(aula.ModuleUninstalledEvent, func(ctx context.Context, item *event.EventOf[string]) error {
		return menus.Uninstall(ctx, item.Payload)
	}, event.ListenerName("system.menus.uninstalled"), event.Isolate(false))

	return nil
}
