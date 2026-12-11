package event

import (
	"context"
	"fmt"

	"github.com/duxweb/aula"
	systemContract "github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, menus *service.Menus, languages *service.Languages, dicts *service.Dictionaries, notices *service.Notices, ops *service.OpsService) error {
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
		rows, err := kit.DB().Use[model.Setting]().Get(ctx)
		if err != nil {
			return nil, err
		}
		selected := make(map[string]struct{}, len(input.Keys))
		for _, key := range input.Keys {
			selected[key] = struct{}{}
		}
		values := make(map[string]string)
		for _, row := range rows {
			if len(selected) > 0 {
				if _, exists := selected[row.Key]; !exists {
					continue
				}
			}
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
		kit.InvalidateBranding()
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
	if err := aula.Handle(kit, systemContract.AdminNames, func(ctx context.Context, input systemContract.AdminNamesInput) (map[string]string, error) {
		query := kit.DB().Use[model.Administrator]().Select("ID", "Name")
		if len(input.IDs) > 0 {
			ids := make([]any, len(input.IDs))
			for i, id := range input.IDs {
				ids[i] = id
			}
			query = query.Where(oro.Field("ID").In(ids...))
		}
		rows, err := query.Get(ctx)
		if err != nil {
			return nil, err
		}
		names := make(map[string]string, len(rows))
		for _, row := range rows {
			if row.Name != "" {
				names[fmt.Sprint(row.ID)] = row.Name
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
