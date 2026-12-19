VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test dist clean run

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o drumbrain ./cmd/drumbrain

run: build
	./drumbrain

test:
	go vet ./...
	go test ./...

# Static binaries for every platform; no runtime dependencies.
dist:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-linux-amd64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-linux-arm64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-windows-amd64.exe ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-macos-arm64       ./cmd/drumbrain
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/drumbrain-macos-amd64       ./cmd/drumbrain

clean:
	rm -rf drumbrain drumbrain.exe dist
