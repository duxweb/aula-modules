package web

import (
	"encoding/json"
	"html/template"
	"io"
	"io/fs"

	"github.com/duxweb/aula/setup"
)

const (
	adminURL = "/admin"
	apiURL   = "/api/admin/install"
)

var pageLocales = []string{"en-US", "zh-CN"}

// installPage renders the standalone installer, independent of the admin UI.
type installPage struct {
	template *template.Template
	messages map[string]map[string]string
}

func newInstallPage(assets, views fs.FS) (*installPage, error) {
	view, err := template.ParseFS(views, "views/install.html")
	if err != nil {
		return nil, err
	}
	messages := make(map[string]map[string]string, len(pageLocales))
	for _, locale := range pageLocales {
		data, err := fs.ReadFile(assets, "locales/"+locale+".json")
		if err != nil {
			return nil, err
		}
		entries := map[string]string{}
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, err
		}
		messages[locale] = entries
	}
	return &installPage{template: view, messages: messages}, nil
}

func (page *installPage) render(w io.Writer, state string, checks []setup.EnvironmentCheck) error {
	return page.template.Execute(w, map[string]any{
		"AdminURL": adminURL,
		"Boot": map[string]any{
			"state":       state,
			"checks":      checks,
			"messages":    page.messages,
			"statusURL":   apiURL + "/status",
			"databaseURL": apiURL + "/database",
			"completeURL": apiURL + "/complete",
		},
	})
}
