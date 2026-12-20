#!/usr/bin/env bash
# Builds the release files in dist/ (CI runs this when a v* tag is pushed):
#   DrumBrain-Setup-windows-amd64.exe   Windows installer, yt-dlp included
#   drumbrain-linux-amd64.tar.gz        Linux, yt-dlp included (./install.sh)
#   drumbrain-linux-arm64.tar.gz
#   drumbrain-macos-arm64, drumbrain-macos-amd64   plain programs (no bundle yet)
#   yt-dlp-source-<version>.tar.gz      source of the bundled yt-dlp (GPL)
# The asset names are what internal/update looks for: keep them in step.
# Needs: go, curl, sha256sum, tar, makensis (apt install nsis).
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION=${VERSION:-$(git describe --tags --always 2>/dev/null || echo dev)}
LDFLAGS="-s -w -X main.version=$VERSION"
YT=https://github.com/yt-dlp/yt-dlp/releases

rm -rf dist
mkdir -p dist/work/dl
dl=dist/work/dl

# yt-dlp: the newest release, checked against its published checksums.
yt_tag=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$YT/latest" | sed 's|.*/tag/||')
echo "yt-dlp $yt_tag"
for f in SHA2-256SUMS yt-dlp_linux yt-dlp_linux_aarch64 yt-dlp.exe yt-dlp.tar.gz; do
	curl -fsSL -o "$dl/$f" "$YT/download/$yt_tag/$f"
done
(cd "$dl" && grep -E ' (yt-dlp_linux|yt-dlp_linux_aarch64|yt-dlp\.exe|yt-dlp\.tar\.gz)$' SHA2-256SUMS | sha256sum -c -)
curl -fsSL -o "$dl/THIRD_PARTY_LICENSES.txt" "https://raw.githubusercontent.com/yt-dlp/yt-dlp/$yt_tag/THIRD_PARTY_LICENSES.txt"
cp "$dl/yt-dlp.tar.gz" "dist/yt-dlp-source-$yt_tag.tar.gz"

common() { # files every package carries
	cp LICENSE "$1/LICENSE.txt"
	cp packaging/README.txt packaging/THIRD-PARTY.txt packaging/licenses/GPL-3.0.txt "$1/"
	cp "$dl/THIRD_PARTY_LICENSES.txt" "$1/yt-dlp-THIRD_PARTY_LICENSES.txt"
}

# Linux: a drumbrain/ folder in a .tar.gz.
for arch in amd64 arm64; do
	d=dist/work/linux-$arch/drumbrain
	mkdir -p "$d"
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$d/drumbrain" ./cmd/drumbrain
	src=yt-dlp_linux; [ "$arch" = arm64 ] && src=yt-dlp_linux_aarch64
	install -m 755 "$dl/$src" "$d/yt-dlp"
	install -m 755 packaging/linux/install.sh "$d/install.sh"
	cp packaging/linux/drumbrain.desktop packaging/icons/drumbrain.png "$d/"
	common "$d"
	tar -C "dist/work/linux-$arch" --owner=0 --group=0 -czf "dist/drumbrain-linux-$arch.tar.gz" drumbrain
done

# Windows: the installer.
w=dist/work/windows
mkdir -p "$w"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$w/drumbrain.exe" ./cmd/drumbrain
cp "$dl/yt-dlp.exe" packaging/icons/drumbrain.ico "$w/"
common "$w"
${MAKENSIS:-makensis} -V2 -DVERSION="$VERSION" -DSRC="$(pwd)/$w" -DOUTFILE="$(pwd)/dist/DrumBrain-Setup-windows-amd64.exe" packaging/windows/drumbrain.nsi

# macOS: plain programs for now.
for arch in arm64 amd64; do
	CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "dist/drumbrain-macos-$arch" ./cmd/drumbrain
done

rm -rf dist/work
(cd dist && sha256sum -- * > SHA256SUMS.txt)
ls -l dist
