// Package web holds the pages served by Glass Forge: the app page and the
// manual (web/manual, also printed to PDF for each release).
package web

import "embed"

// Files are index.html and manual/.
//
//go:embed index.html icon.svg manual layouts
var Files embed.FS
