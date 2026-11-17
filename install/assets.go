package install

import "embed"

//go:embed all:pages all:locales
var assets embed.FS

//go:embed views/install.html
var views embed.FS
