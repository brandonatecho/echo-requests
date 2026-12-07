// Package echorequests embeds the project's user documentation so the binary carries its own guides.
package echorequests

import "embed"

// Docs holds README.md and docs/*.md. The web page's Docs tab and `echo-requests docs` read from it.
//
//go:embed README.md docs/*.md
var Docs embed.FS
