package admin

import (
	"github.com/duxweb/aula"
)

func Register(kit *aula.Kit) error {
	for _, register := range []func(*aula.Kit) error{registerAuthentication, registerAdministrators, registerRoles, registerDepartments, registerStorages, registerUploads, registerDictionaries, registerMenus, registerLogs, registerSettings, registerDashboard, registerPreferences} {
		if err := register(kit); err != nil {
			return err
		}
	}
	return nil
}
