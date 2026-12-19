//go:build !(js && wasm)

package server

import "embed"

// webFS is the GUI, including the sampled drum kit (web/kit).
//
//go:embed web
var webFS embed.FS
