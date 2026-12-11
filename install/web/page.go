package web

import (
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/assets"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

const (
	adminURL = "/admin"
	apiURL   = "/api/admin/install"
)

type localeChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// installPage renders the standalone installer, independent of the admin UI.
type installPage struct {
	kit      *aula.Kit
	template *template.Template
	fallback map[string]map[string]string
}

func newInstallPage(kit *aula.Kit, assetFS, views fs.FS) (*installPage, error) {
	view, err := template.ParseFS(views, "views/install.html")
	if err != nil {
		return nil, err
	}
	fallback, err := loadFallbackLocales(assetFS)
	if err != nil {
		return nil, err
	}
	return &installPage{kit: kit, template: view, fallback: fallback}, nil
}

func loadFallbackLocales(assetFS fs.FS) (map[string]map[string]string, error) {
	messages := map[string]map[string]string{}
	entries, err := fs.ReadDir(assetFS, "locales")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		locale := strings.TrimSuffix(entry.Name(), ".json")
		data, err := fs.ReadFile(assetFS, path.Join("locales", entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed := map[string]string{}
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, err
		}
		messages[locale] = parsed
	}
	return messages, nil
}

func (page *installPage) localePayload(ctx *route.Context) (defaultLocale string, hasAccept bool, choices []localeChoice, messages map[string]map[string]string) {
	enabled := page.kit.Locales()
	if len(enabled) == 0 {
		for loc := range page.fallback {
			enabled = append(enabled, loc)
		}
		slices.Sort(enabled)
	}
	if len(enabled) == 0 {
		enabled = []string{assets.FallbackLocale}
	}

	choices = make([]localeChoice, 0, len(enabled))
	messages = make(map[string]map[string]string, len(enabled)+1)
	messages[assets.FallbackLocale] = page.installMessagesFor(assets.FallbackLocale)
	for _, loc := range enabled {
		choices = append(choices, localeChoice{
			Value: loc,
			Label: page.kit.LocaleLabel(loc),
		})
		if loc != assets.FallbackLocale {
			messages[loc] = page.installMessagesFor(loc)
		}
	}

	var r *http.Request
	if ctx != nil {
		r = ctx.Request()
	}
	accept := ""
	if r != nil {
		accept = strings.TrimSpace(r.Header.Get("Accept-Language"))
	}
	hasAccept = accept != ""
	if ctx != nil {
		if lang := strings.TrimSpace(ctx.Lang()); lang != "" {
			defaultLocale = lang
		}
	}
	if defaultLocale == "" {
		if hasAccept {
			defaultLocale = page.kit.Locale(accept)
		} else {
			defaultLocale = page.kit.DefaultLocale()
		}
	}
	return defaultLocale, hasAccept, choices, messages
}

func (page *installPage) installMessagesFor(locale string) map[string]string {
	out := map[string]string{}
	if base, ok := page.fallback[locale]; ok {
		for k, v := range base {
			if strings.HasPrefix(k, "install.") && v != "" {
				out[k] = v
			}
		}
	}
	if page.kit != nil && page.kit.AssetRegistry() != nil {
		if merged, err := page.kit.AssetRegistry().Messages(locale); err == nil {
			for k, v := range merged {
				if strings.HasPrefix(k, "install.") && v != "" {
					out[k] = v
				}
			}
		}
	}
	return out
}

func (page *installPage) render(w io.Writer, ctx *route.Context, state string, checks []setup.EnvironmentCheck) error {
	defaultLocale, hasAccept, choices, messages := page.localePayload(ctx)
	return page.template.Execute(w, map[string]any{
		"AdminURL": adminURL,
		"Boot": map[string]any{
			"state":       state,
			"checks":      checks,
			"locale":      defaultLocale,
			"hasAccept":   hasAccept,
			"locales":     choices,
			"messages":    messages,
			"statusURL":   apiURL + "/status",
			"databaseURL": apiURL + "/database",
			"completeURL": apiURL + "/complete",
		},
	})
}
