package system

import "embed"

//go:embed all:pages all:locales all:ext
var assets embed.FS
