// Package web serves the embedded TeamX user interface.
package web

import "embed"

//go:embed assets/*.html assets/*.css assets/*.js assets/*.mjs assets/*.svg assets/features/*.mjs assets/features/interaction-cards/*.mjs assets/styles/*.css assets/vendor/*.mjs
var files embed.FS
