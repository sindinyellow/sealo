package sealo

import "embed"

// WebDistFS embeds the compiled frontend static assets for single-binary delivery.
//
//go:embed all:web/dist
var WebDistFS embed.FS
