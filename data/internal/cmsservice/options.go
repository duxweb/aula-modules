package cmsservice

import (
	"context"

	"github.com/duxweb/aula-modules/data/internal/model"
)

// DictionaryOptions translates selectable entries for public forms and designer samples.
func (s *Service) DictionaryOptions(ctx context.Context, code, language string) ([]model.Option, error) {
	entries, err := s.Kit.Dictionaries().Get(ctx, code)
	if err != nil {
		return nil, err
	}
	locale := s.Kit.Locale(language)
	translate := s.Kit.TranslatorFor(locale)
	options := make([]model.Option, 0, len(entries))
	for _, entry := range entries {
		if !entry.Disabled {
			options = append(options, model.Option{Value: entry.Value, Label: entry.Text(locale, translate), Tone: entry.Tone})
		}
	}
	return options, nil
}
