package seed

import (
	"context"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// Apply seeds default free search engines when none have been configured yet.
func Apply(ctx context.Context, db *oro.DB) error {
	if db == nil {
		return nil
	}
	count, err := db.Use[model.SearchEngine]().Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	defaults := []*model.SearchEngine{
		{
			Name:       "DuckDuckGo",
			Driver:     "duckduckgo",
			Priority:   100,
			MaxResults: 5,
			TimeoutSec: 15,
			Enabled:    true,
			IsDefault:  true,
		},
		{
			Name:       "Wikipedia",
			Driver:     "wikipedia",
			Priority:   200,
			MaxResults: 5,
			TimeoutSec: 15,
			Enabled:    true,
			IsDefault:  false,
		},
		{
			Name:       "SearXNG",
			Driver:     "searxng",
			BaseURL:    "http://127.0.0.1:8080",
			Priority:   300,
			MaxResults: 5,
			TimeoutSec: 15,
			Enabled:    false,
			IsDefault:  false,
		},
	}
	for _, item := range defaults {
		if _, err := db.Use[model.SearchEngine]().Create(ctx, item); err != nil {
			return err
		}
	}
	return nil
}
