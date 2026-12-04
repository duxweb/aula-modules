package data

import "embed"

//go:embed all:pages locales
var assets embed.FS
