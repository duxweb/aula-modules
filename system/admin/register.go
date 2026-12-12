package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
)

// Register mounts the system module's admin controllers. menus is the
// navigation store the module also serves the manifest from; languages is
// the store the asset registry takes added languages and changed texts from.
func Register(kit *aula.Kit, menus *service.Menus, languages *service.Languages, dictionaries *service.Dictionaries, notices *service.Notices, ops *service.OpsService, apiApps *service.APIAppService) error {
	return RegisterWithService(kit, menus, languages, dictionaries, notices, ops, apiApps, &service.Service{DB: kit.DB()})
}

// RegisterWithService shares the module authentication service across registrations.
func RegisterWithService(kit *aula.Kit, menus *service.Menus, languages *service.Languages, dictionaries *service.Dictionaries, notices *service.Notices, ops *service.OpsService, apiApps *service.APIAppService, authSvc *service.Service) error {
	if dictionaries == nil {
		dictionaries = service.NewDictionaries(kit)
	}
	for _, register := range []func(*aula.Kit) error{
		func(kit *aula.Kit) error { return registerAuthentication(kit, authSvc) },
		func(kit *aula.Kit) error { return registerAdministrators(kit, authSvc) },
		func(kit *aula.Kit) error { return registerRoles(kit, authSvc) },
		func(kit *aula.Kit) error { return registerDepartments(kit, authSvc) },
		registerStorages, registerUploads, registerFiles,
		func(kit *aula.Kit) error { return registerDictionaries(kit, dictionaries) },
		func(kit *aula.Kit) error { return registerMenus(kit, menus) },
		func(kit *aula.Kit) error { return registerLanguages(kit, languages) },
		func(kit *aula.Kit) error { return registerTranslations(kit, languages) },
		registerLogs, registerSettings, registerDashboard, registerPreferences,
		func(kit *aula.Kit) error { return registerNotices(kit, notices) },
		func(kit *aula.Kit) error { return registerOps(kit, ops) },
		func(kit *aula.Kit) error { return registerAPIApps(kit, apiApps) },
		registerSettingsSections,
	} {
		if err := register(kit); err != nil {
			return err
		}
	}
	return nil
}
