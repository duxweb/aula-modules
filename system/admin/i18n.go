package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/runa/route"
)

// translator looks up module messages in the requester's language. Lumi sends
// the current interface language as Accept-Language on every data request.
func translator(ctx *route.Context, kit *aula.Kit) (func(key, fallback string) string, error) {
	messages, err := kit.AssetRegistry().Messages(kit.Locale(ctx.Request().Header.Get("Accept-Language")))
	if err != nil {
		return nil, err
	}
	return func(key, fallback string) string {
		if translated := messages[key]; key != "" && translated != "" {
			return translated
		}
		return fallback
	}, nil
}
