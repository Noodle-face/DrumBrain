//go:build js && wasm

// Command drumbrain-web is DrumBrain compiled to WebAssembly for the static
// web version (make web, served from docs/). It runs the same session and
// HTTP handler as the desktop app, but inside the browser tab: the page calls
// drumbrainRequest(method, path, contentType, body) instead of fetch, and the
// request is answered in-process. There is no language model (basic mode),
// nothing is written to disk, and song links need the desktop app.
package main

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"syscall/js"

	"github.com/Noodle-face/drumbrain/internal/audio"
	"github.com/Noodle-face/drumbrain/internal/server"
	"github.com/Noodle-face/drumbrain/internal/session"
)

var version = "web"

func main() {
	s, err := session.New("", nil) // in memory, phrase parser only
	if err != nil {
		panic(err)
	}
	s.Fetch = func(context.Context, string, float64, float64) (*audio.Clip, string, error) {
		// Shown as "I couldn't use that song: <this>."
		return nil, "", errors.New("song links only work in the desktop version of DrumBrain; here you can load an audio file of the song with the 🎧 Reference song button instead")
	}
	srv := server.New(s, "", version)
	srv.NoSongLinks = true
	h := srv.InProcess()

	js.Global().Set("drumbrainRequest", js.FuncOf(func(_ js.Value, args []js.Value) any {
		method, path, ctype := args[0].String(), args[1].String(), args[2].String()
		var body []byte
		if len(args) > 3 && !args[3].IsNull() && !args[3].IsUndefined() {
			body = make([]byte, args[3].Get("length").Int())
			js.CopyBytesToGo(body, args[3])
		}
		// A js.FuncOf callback must not block, so the request runs in a
		// goroutine and the page gets a Promise.
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, pa []js.Value) any {
			resolve := pa[0]
			go func() {
				req := httptest.NewRequest(method, path, bytes.NewReader(body))
				if ctype != "" {
					req.Header.Set("Content-Type", ctype)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				out := rec.Body.Bytes()
				arr := js.Global().Get("Uint8Array").New(len(out))
				js.CopyBytesToJS(arr, out)
				res := js.Global().Get("Object").New()
				res.Set("status", rec.Code)
				res.Set("contentType", rec.Header().Get("Content-Type"))
				res.Set("body", arr)
				resolve.Invoke(res)
			}()
			return nil
		}))
	}))
	if cb := js.Global().Get("drumbrainReady"); cb.Type() == js.TypeFunction {
		cb.Invoke()
	}
	select {}
}
