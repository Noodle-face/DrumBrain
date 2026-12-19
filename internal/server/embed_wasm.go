//go:build js && wasm

package server

import "embed"

// The web version's page, scripts and drum kit are plain files next to the
// wasm (make web copies them to docs/), so the engine embeds only the page.
//
//go:embed web/index.html
var webFS embed.FS
