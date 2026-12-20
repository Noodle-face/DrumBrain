#!/bin/sh
# Installs DrumBrain for this user (no admin rights needed):
#   ~/.local/share/drumbrain/      the program and yt-dlp
#   ~/.local/bin/drumbrain         a link, so "drumbrain" works in a terminal
#   your app menu                  a DrumBrain entry
# Run it from the unpacked folder:  ./install.sh      (./install.sh --uninstall to remove)
set -e
here=$(cd "$(dirname "$0")" && pwd)
data=${XDG_DATA_HOME:-$HOME/.local/share}
dest=$data/drumbrain
bin=$HOME/.local/bin
apps=$data/applications
icons=$data/icons/hicolor/256x256/apps

if [ "$1" = "--uninstall" ]; then
	rm -rf "$dest" "$bin/drumbrain" "$apps/drumbrain.desktop" "$icons/drumbrain.png"
	echo "DrumBrain removed. Your sessions in ~/DrumBrain were kept."
	exit 0
fi

mkdir -p "$dest" "$bin" "$apps" "$icons"
for f in drumbrain yt-dlp drumbrain.png drumbrain.desktop LICENSE.txt THIRD-PARTY.txt GPL-3.0.txt yt-dlp-THIRD_PARTY_LICENSES.txt README.txt install.sh; do
	[ -f "$here/$f" ] && cp "$here/$f" "$dest/$f.new" && mv "$dest/$f.new" "$dest/$f"
done
chmod 755 "$dest/drumbrain" "$dest/yt-dlp" "$dest/install.sh"
ln -sf "$dest/drumbrain" "$bin/drumbrain"
cp "$here/drumbrain.png" "$icons/drumbrain.png"
sed "s|@EXEC@|$dest/drumbrain|" "$here/drumbrain.desktop" > "$apps/drumbrain.desktop"
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$apps" >/dev/null 2>&1 || true
echo "DrumBrain is installed. Open it from your app menu, or run: drumbrain"
case ":$PATH:" in *":$bin:"*) ;; *) echo "(To run it from a terminal, add $bin to your PATH.)" ;; esac
