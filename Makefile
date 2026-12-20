VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: release build test dist clean run web

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o drumbrain ./cmd/drumbrain

run: build
	./drumbrain

test:
	go vet ./...
	GOOS=js GOARCH=wasm go vet ./cmd/drumbrain-web
	go test ./...

# Static binaries for every platform; no runtime dependencies.
dist:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-linux-amd64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-linux-arm64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-windows-amd64.exe ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-macos-arm64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-macos-amd64       ./cmd/drumbrain

# Release packages in dist/ (Windows installer + Linux .tar.gz with yt-dlp
# bundled). CI runs this for v* tags; needs makensis (apt install nsis).
release:
	VERSION=$(VERSION) scripts/release.sh

# Static web version in docs/ (GitHub Pages can serve that folder). The Go
# engine runs in the browser as WebAssembly: basic mode, no song links.
GOROOT := $(shell go env GOROOT)
WASM_EXEC := $(firstword $(wildcard $(GOROOT)/lib/wasm/wasm_exec.js $(GOROOT)/misc/wasm/wasm_exec.js))
web:
	mkdir -p docs
	GOOS=js GOARCH=wasm go build -trimpath -ldflags "$(LDFLAGS)" -o docs/drumbrain.wasm ./cmd/drumbrain-web
	cp "$(WASM_EXEC)" docs/wasm_exec.js
	cp cmd/drumbrain-web/web.js internal/server/web/app.css internal/server/web/app.js internal/server/web/synth.js internal/server/web/kit.js internal/server/web/desktop.js internal/server/web/icon.png docs/
	rm -rf docs/kit docs/fonts && cp -r internal/server/web/kit docs/kit && cp -r internal/server/web/fonts docs/fonts
	awk '/<script src="synth.js">/ { print "<script src=\"wasm_exec.js\"></script>"; print "<script src=\"web.js\"></script>" } { print }' internal/server/web/index.html > docs/index.html
	touch docs/.nojekyll
	@ls -l docs/drumbrain.wasm

clean:
	rm -rf drumbrain drumbrain.exe dist
