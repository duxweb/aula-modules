package admin

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
	"golang.org/x/crypto/bcrypt"
)

// Keep broad labels only. Never persist the raw user agent.
func deviceLabel(agent string) string {
	match := func(options ...string) string {
		for i := 0; i < len(options); i += 2 {
			if strings.Contains(agent, options[i]) {
				return options[i+1]
			}
		}
		return ""
	}
	browser := match("Edg/", "Edge", "OPR/", "Opera", "Firefox/", "Firefox", "FxiOS/", "Firefox", "Chrome/", "Chrome", "CriOS/", "Chrome", "Safari/", "Safari")
	platform := match("iPhone", "iOS", "iPad", "iPadOS", "Android", "Android", "Windows", "Windows", "Macintosh", "macOS", "Linux", "Linux")
	if browser == "" || platform == "" {
		return browser + platform
	}
	return browser + " / " + platform
}

type profileQuery struct {
	DevicePage int `query:"devicePage"`
}

type profileInput struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}
type profilePasswordInput struct {
	Current  string `json:"current"`
	Password string `json:"password"`
}

func registerProfile(kit *aula.Kit, svc *service.Service) {
	admin := kit.Admin()
	const endpoint = "/me/profile"
	route.Get[profileQuery, meOutput](admin, endpoint, func(ctx *route.Context, input *profileQuery) (*meOutput, error) {
		ctx.Response().Header().Set("Cache-Control", "no-store")
		id := signedInID(ctx)
		user, err := kit.DB().Use[model.Administrator]().UsePrimary().Where("ID", id).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if user == nil || !user.Enabled || id == 0 {
			return nil, ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		roleName := ""
		if user.RoleID != 0 && !user.Superuser {
			role, err := kit.DB().Use[model.Role]().Where("ID", user.RoleID).First(ctx.Context())
			if err != nil {
				return nil, err
			}
			if role != nil {
				roleName = role.Name
			}
		}
		const pageSize = 10
		current := service.TokenHash(auth.Header("Authorization").Token(ctx))
		active := kit.DB().Use[model.Session]().UsePrimary().Select("Device", "TokenHash", "SignedInAt", "Expires").
			Where("AdminID", id).Where(oro.Field("Expires").Gt(time.Now().Unix()))
		// Keep this device visible even if newer sessions span multiple pages.
		device, err := active.Where("TokenHash", current).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		others, err := active.Where(oro.Field("TokenHash").NotEq(current)).OrderByDesc("SignedInAt", "TokenHash").
			Paginate(pageSize).Page(ctx.Context(), max(1, input.DevicePage))
		if err != nil {
			return nil, err
		}
		sessions := others.Items
		if device != nil {
			sessions = append([]*model.Session{device}, sessions...)
		}
		devices := make([]core.Map, 0, len(sessions))
		for _, s := range sessions {
			device := s.Device
			if device == "" && s.TokenHash == current {
				device = deviceLabel(ctx.Request().UserAgent())
			}
			devices = append(devices, core.Map{"device": device, "current": s.TokenHash == current, "signed_in": s.SignedInAt, "expires": s.Expires})
		}
		return &meOutput{Data: core.Map{"id": user.ID, "name": user.Name, "username": user.Username, "avatar": user.Avatar, "role": roleName, "superuser": user.Superuser, "created": user.CreatedAt, "devices": devices, "other_devices": others.Total, "device_page_size": pageSize}}, nil
	}).Name("system.profile.show").Summary("Read my profile and active devices").SkipPermission()
	route.Put[profileInput, successOutput](admin, endpoint, func(ctx *route.Context, input *profileInput) (*successOutput, error) {
		id := signedInID(ctx)
		if id == 0 {
			return nil, ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		name := strings.TrimSpace(input.Name)
		if name == "" || utf8.RuneCountInString(name) > 128 || len(input.Avatar) > 2048 {
			return nil, ctx.Error(http.StatusUnprocessableEntity, "system.profile.invalid")
		}
		_, err := kit.DB().Use[model.Administrator]().Where("ID", id).Where("Enabled", true).Update(ctx.Context(), oro.Map{"Name": name, "Avatar": input.Avatar})
		if err != nil {
			return nil, err
		}
		svc.InvalidateAdminContext(ctx.Context(), id)
		return &successOutput{Data: map[string]bool{"ok": true}}, nil
	}).Name("system.profile.update").Summary("Change my display name and avatar").SkipPermission()
	route.Post[emptyInput, successOutput](admin, endpoint+"/sign-out-others", func(ctx *route.Context, _ *emptyInput) (*successOutput, error) {
		id := signedInID(ctx)
		token := auth.Header("Authorization").Token(ctx)
		if id == 0 || token == "" {
			return nil, ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		if _, err := svc.RevokeSessions(ctx.Context(), id, id, token, ctx.Request().RemoteAddr); err != nil {
			return nil, err
		}
		svc.InvalidateAdminSessionsContext(ctx.Context(), id)
		return &successOutput{Data: map[string]bool{"ok": true}}, nil
	}).Name("system.profile.revoke").Summary("Sign out my other devices").SkipPermission()
	route.Put[profilePasswordInput, successOutput](admin, endpoint+"/password", func(ctx *route.Context, input *profilePasswordInput) (*successOutput, error) {
		id := signedInID(ctx)
		token := auth.Header("Authorization").Token(ctx)
		if id == 0 || token == "" {
			return nil, ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		user, err := kit.DB().Use[model.Administrator]().UsePrimary().SelectHidden("PasswordHash").Where("ID", id).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if user == nil || !user.Enabled || len(input.Current) > 72 || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.Current)) != nil {
			return nil, ctx.Error(http.StatusUnprocessableEntity, "system.profile.wrongPassword")
		}
		hash, err := service.HashPassword(input.Password)
		if err != nil {
			return nil, ctx.Error(http.StatusUnprocessableEntity, "system.profile.passwordHint")
		}
		err = kit.DB().TransactionContext(ctx.Context(), func(tx context.Context) error {
			n, err := kit.DB().Use[model.Administrator]().Where("ID", id).Where("Enabled", true).Where("PasswordHash", user.PasswordHash).Update(tx, oro.Map{"PasswordHash": hash})
			if err != nil {
				return err
			}
			if n != 1 {
				return ctx.Error(http.StatusConflict, "system.profile.wrongPassword")
			}
			_, err = kit.DB().Use[model.Session]().Where("AdminID", id).Where(oro.Field("TokenHash").NotEq(service.TokenHash(token))).Delete(tx)
			return err
		})
		if err != nil {
			return nil, err
		}
		svc.InvalidateAdminContext(ctx.Context(), id)
		svc.InvalidateAdminSessionsContext(ctx.Context(), id)
		return &successOutput{Data: map[string]bool{"ok": true}}, nil
	}).Name("system.profile.password").Summary("Update my password and sign out other devices").SkipPermission()
}
