package system

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/admin"
	"github.com/duxweb/aula-modules/system/contract"
	moduleevent "github.com/duxweb/aula-modules/system/event"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/seed"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula-modules/system/internal/upgrade"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
)

// Module reads administrator and API application state from the primary by default.
// Only when one process handles all reads and writes, set local_auth_cache = true
// under [system] in config/app.toml before startup to enable process-local caches.
// Leave this off for multiple workers, replicas, or external administration.
// Multi-database hosts that switch databases by context MUST register
// aula.Kit.SetPartition before enabling local_auth_cache.
type Module struct{}

func (Module) Name() string { return "system" }

// Boot seeds the preset menus of modules installed since the last start. A
// module already installed adds only presets it declared since and loses the
// menus of presets it dropped, so menus an administrator deleted stay
// deleted. It then layers the stored languages
// and texts over the module locale files.
func (Module) Boot(ctx context.Context, kit *aula.Kit) error {
	if _, err := aula.Request(ctx, kit, service.InstallMenus, struct{}{}); err != nil {
		return err
	}
	_, err := kit.LoadLanguages(ctx)
	return err
}

func (Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := service.RegisterReportDatasets(kit); err != nil {
		return err
	}
	kit.DeclareSourceEvents(
		contract.EventAdminCreating,
		contract.EventFileCreating,
		contract.EventFileCompleted,
		contract.EnsureOwner.Name(),
		contract.ResetAdminPassword.Name(),
		contract.IssueSession.Name(),
		contract.RevokeSessions.Name(),
		contract.ListAdmins.Name(),
		contract.AdminStats.Name(),
		contract.StorageUsage.Name(),
		contract.FileExists.Name(),
		contract.RunningJobs.Name(),
	)
	if err := kit.Models(model.Administrator{}, model.Role{}, model.Department{}, model.Setting{}, model.Dictionary{}, model.DictionaryItem{}, model.Menu{}, model.InstalledModule{}, model.Language{}, model.Translation{}, model.Session{}, model.Log{}, model.Storage{}, model.UploadedFile{}, model.FileFolder{}, model.FileReference{}, model.Notice{}, model.ScheduledJob{}, model.ScheduleRunLog{}, model.QueueJobRecord{}, model.APIApp{}, model.StatBucket{}); err != nil {
		return err
	}
	if err := kit.Seed(func(ctx context.Context, db *oro.DB) error { return seed.Apply(ctx, db) }); err != nil {
		return err
	}
	menus := service.NewMenus(kit)
	if err := upgrade.Register(kit, menus); err != nil {
		return err
	}

	if err := kit.Menus().Add(menu.Dir("system", "System").LabelKey("system.title").Icon("settings").Sort(900).Children(
		menu.Dir("system.access", "Access control").LabelKey("system.group.access").Sort(10),
		menu.Dir("system.config", "Configuration").LabelKey("system.group.config").Sort(20),
		menu.Dir("system.ops", "Operations").LabelKey("system.group.ops").Sort(25),
		menu.Dir("system.audit", "Audit").LabelKey("system.group.audit").Sort(30),
	)); err != nil {
		return err
	}
	languages := service.NewLanguages(kit)
	dictionaries := service.NewDictionaries(kit)
	notices := service.NewNotices(kit)
	ops := service.NewOps(kit)
	ops.InstallQueueObserver()
	if err := ops.RegisterBuiltins(); err != nil {
		return err
	}
	if err := ops.RegisterTools(); err != nil {
		return err
	}
	statsStore := service.NewStatsStore(kit)
	kit.SetStatsStore(statsStore)
	apiApps, err := service.NewAPIApps(kit)
	if err != nil {
		return err
	}
	kit.SetAPIAppResolver(apiApps.ResolveApp)
	kit.Schedules().OnStart(ops.SyncSchedules)
	authService := service.NewAuth(kit)
	if err := admin.RegisterWithService(kit, menus, languages, dictionaries, notices, ops, apiApps, authService); err != nil {
		return err
	}
	if err := moduleevent.RegisterWithService(kit, menus, languages, dictionaries, notices, ops, authService); err != nil {
		return err
	}
	return kit.Assets(assets)
}
