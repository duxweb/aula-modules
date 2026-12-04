package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/extensions/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

type controller struct {
	kit *aula.Kit
	s   *service.Service
}

type empty struct{}

type byName struct {
	Name string `param:"name"`
}

// Register wires Extension Center permissions, menus, settings section, and admin APIs.
func Register(kit *aula.Kit, s *service.Service) error {
	for _, res := range []struct{ key, label, title string }{
		{"extensions.market", "Extension Center", "extensions.title"},
		{"extensions.plugin", "Plugins", "extensions.plugins"},
		{"extensions.source", "Software sources", "extensions.sources"},
	} {
		if err := kit.Permissions().Resource(res.key, res.label, res.title); err != nil {
			return err
		}
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "extensions.market.list",
		Path:     "/extensions",
		Module:   "pages/index.js",
		Title:    "Extension Center",
		TitleKey: "extensions.title",
		Icon:     "blocks",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("extensions.market.list").Icon("blocks").Sort(950)); err != nil {
		return err
	}
	if err := kit.AddSettingsSection(aula.SettingsSection{
		Name:           "extensions",
		Label:          "Extension sources",
		LabelKey:       "extensions.settings.title",
		Description:    "Configure plugin, module, skill, and MCP software sources",
		DescriptionKey: "extensions.settings.desc",
		Icon:           "blocks",
		Sort:           60,
		Page:           "settings/sources.json",
		Permission:     "extensions.source.edit",
	}); err != nil {
		return err
	}

	c := controller{kit: kit, s: s}
	g := kit.Admin().Resource("/extensions").Name("extensions.market")
	g.Get("capabilities", "/capabilities", func(r *route.Context) error {
		rt := c.kit.Plugins()
		supported := false
		if rt != nil {
			_, supported, _ = rt.List(r.Context())
		}
		return r.JSON(map[string]any{
			"data": map[string]any{
				"has_plugins":       rt != nil,
				"plugins_supported": supported,
				"has_skills":        c.kit.HasHandler(aula.SkillsInstallRequest.Name()),
				"has_mcp":           c.kit.HasHandler(aula.MCPInstallRequest.Name()),
			},
		})
	}).SkipPermission().Summary("Check available extension capabilities").Schema(route.TypedSchema[empty, map[string]any]())

	c.registerSettings()
	c.registerPlugins()
	c.registerMarket()
	return nil
}
