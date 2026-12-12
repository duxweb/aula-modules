package admin

import (
	"context"
	"errors"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

type statusInput struct{}

type statusOutput struct {
	Data struct {
		State         string `json:"state"`
		DatabaseReady bool   `json:"database_ready"`
		AdminReady    bool   `json:"admin_ready"`
	} `json:"data"`
}

type databaseInput struct {
	Driver      string `json:"driver"`
	DSN         string `json:"dsn"`
	TablePrefix string `json:"table_prefix"`
}

type databaseOutput struct {
	Data struct {
		RestartRequired bool `json:"restart_required"`
	} `json:"data"`
}

type administratorInput struct {
	Username string `json:"username" validate:"required"`
	Name     string `json:"name"`
	Password string `json:"password" validate:"required"`
}

type administratorOutput struct {
	Data map[string]bool `json:"data"`
}

// requireNotInstalled blocks installer write endpoints once config/database.toml
// and storage/install.lock mark the installation as complete.
func requireNotInstalled(manager *setup.Manager) route.Middleware {
	return func(next route.Handler) route.Handler {
		return func(ctx *route.Context) error {
			state, err := manager.State()
			if err != nil {
				return err
			}
			if state == setup.Ready {
				return ctx.Error(http.StatusNotFound, "Installation is complete")
			}
			return next(ctx)
		}
	}
}

func Register(kit *aula.Kit) error {
	manager := kit.Setup()
	if manager == nil {
		return errors.New("install: Aula setup is not enabled")
	}
	admin := kit.Admin()
	admin.Get("/install/environment", func(ctx *route.Context) error {
		state, err := manager.State()
		if err != nil {
			return err
		}
		if state == setup.Ready {
			return ctx.Error(http.StatusNotFound, "Installation is complete")
		}
		return ctx.JSON(map[string]any{"data": manager.Environment()})
	}).Name("install.environment").Summary("Check installation requirements").SkipAuth().SkipPermission().SkipDoc()
	route.Get[statusInput, statusOutput](admin, "/install/status", func(_ *route.Context, _ *statusInput) (*statusOutput, error) {
		state, err := manager.State()
		if err != nil {
			return nil, err
		}
		result := &statusOutput{}
		result.Data.State = string(state)
		result.Data.DatabaseReady = kit.DB() != nil
		result.Data.AdminReady = kit.HasHandler(contract.CreateAdmin.Name())
		return result, nil
	}).Name("install.status").Summary("Read installation state").SkipAuth().SkipPermission().SkipDoc()
	route.Post[databaseInput, databaseOutput](admin, "/install/database", func(ctx *route.Context, input *databaseInput) (*databaseOutput, error) {
		config := setup.DatabaseConfig{Driver: input.Driver, DSN: input.DSN, TablePrefix: input.TablePrefix}
		err := manager.Configure(ctx.Context(), config, func(ctx context.Context, value setup.DatabaseConfig) error {
			database, err := aula.PrepareDatabase(ctx, manager.Root(), value)
			if err != nil {
				return err
			}
			return database.Close(ctx)
		})
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		result := &databaseOutput{}
		result.Data.RestartRequired = true
		kit.RestartAfterResponse(ctx)
		return result, nil
	}).Use(requireNotInstalled(manager)).Name("install.database.configure").Summary("Configure the project database").SkipAuth().SkipPermission().SkipDoc()
	route.Post[administratorInput, administratorOutput](admin, "/install/complete", func(ctx *route.Context, input *administratorInput) (*administratorOutput, error) {
		if kit.DB() == nil || !kit.HasHandler(contract.CreateAdmin.Name()) {
			return nil, ctx.Error(http.StatusConflict, "Administrator setup is not ready. Wait for the application to restart.")
		}
		err := manager.Complete(ctx.Context(), func(ctx context.Context) error {
			_, err := aula.Request(ctx, kit, contract.CreateAdmin, contract.CreateAdminInput{
				Username: input.Username,
				Name:     input.Name,
				Password: input.Password,
			})
			return err
		})
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		kit.RestartAfterResponse(ctx)
		return &administratorOutput{Data: map[string]bool{"restart_required": true}}, nil
	}).Use(requireNotInstalled(manager)).Name("install.complete").Summary("Create the first administrator").SkipAuth().SkipPermission().SkipDoc()

	return nil
}
