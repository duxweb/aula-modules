package extensions

import "embed"

//go:embed all:pages settings locales
var assets embed.FS
