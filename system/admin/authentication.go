package admin

import (
	"context"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type loginInput struct {
	Username string `json:"username" validate:"required"`
	Password string `json:"password" validate:"required"`
	Remember bool   `json:"remember"`
}

type loginOutput struct {
	Data service.LoginResult `json:"data"`
}

type emptyInput struct{}

type successOutput struct {
	Data map[string]bool `json:"data"`
}

type meOutput struct {
	Data core.Map `json:"data"`
}

func registerAuthentication(kit *aula.Kit, svc *service.Service) error {
	if err := kit.SetDataScopeResolver(svc.ResolveDataScope); err != nil {
		return err
	}
	kit.Auth().Auth("default", svc)
	if err := aula.Handle(kit, aula.ReportAdminIdentity, svc.ReportAdministrator); err != nil {
		return err
	}
	if err := aula.Handle(kit, contract.CreateAdmin, svc.CreateFirstAdmin); err != nil {
		return err
	}
	if err := aula.Handle(kit, contract.AdminPermissions, func(ctx context.Context, input contract.AdminPermissionsInput) (contract.AdminPermissionsOutput, error) {
		permissions, err := svc.PermissionsFor(ctx, input.AdminID)
		return contract.AdminPermissionsOutput{Permissions: permissions}, err
	}); err != nil {
		return err
	}
	if err := kit.Permissions().Resource("system.permission", "Permission names", "system.permissions"); err != nil {
		return err
	}
	admin := kit.Admin()
	route.Post[loginInput, loginOutput](admin, "/login", func(ctx *route.Context, input *loginInput) (*loginOutput, error) {
		result, err := svc.Login(ctx.Context(), input.Username, input.Password, input.Remember)
		_ = writeLog(ctx, kit.DB(), "login", result.User.ID, err == nil)
		if err != nil {
			return nil, ctx.Error(http.StatusUnauthorized, "Invalid username or password")
		}
		return &loginOutput{Data: result}, nil
	}).Name("system.auth.login").Summary("Sign in").SkipAuth().SkipPermission()
	route.Get[emptyInput, meOutput](admin, "/me", func(ctx *route.Context, _ *emptyInput) (*meOutput, error) {
		info := aula.AuthInfo(ctx)
		return &meOutput{Data: core.Map{"user": core.Map{"id": info.Data["id"], "name": info.Data["name"], "avatar": info.Data["avatar"], "username": info.Data["username"]}, "permissions": info.Data["permissions"]}}, nil
	}).Name("system.auth.me").Summary("Current administrator").SkipPermission()
	route.Post[emptyInput, successOutput](admin, "/logout", func(ctx *route.Context, _ *emptyInput) (*successOutput, error) {
		tokenHash := service.TokenHash(auth.Header("Authorization").Token(ctx))
		_, err := kit.DB().Use[model.Session]().Where("TokenHash", tokenHash).Delete(ctx.Context())
		if err == nil {
			svc.InvalidateSession(tokenHash)
		}
		return &successOutput{Data: map[string]bool{"ok": true}}, err
	}).Name("system.auth.logout").Summary("Sign out").SkipPermission()
	admin.Get("/permissions", func(ctx *route.Context) error {
		return ctx.JSON(core.Map{"data": authmiddleware.PermissionInfo(kit.RouteRegistry().Routes())})
	}).Name("system.permission.list").Summary("List route permissions").Schema(route.TypedSchema[emptyInput, core.Map]())

	return nil
}
