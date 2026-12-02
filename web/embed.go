// Package web holds the pages served by Glass Forge.
package web

import _ "embed"

// Index is the troubleshoot page.
//
//go:embed index.html
var Index []byte
