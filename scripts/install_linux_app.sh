#!/bin/bash
# Builds Fidi into ~/.local/bin, adds it to the app menu of the desktop, and starts it. The menu item "Open at Login" starts it at login.
set -euo pipefail

repo_path="$(cd "$(dirname "$0")/.." && pwd)"
executable_path="$HOME/.local/bin/fidi"
data_path="${XDG_CONFIG_HOME:-$HOME/.config}/fidi"
desktop_entry_path="${XDG_DATA_HOME:-$HOME/.local/share}/applications/fidi.desktop"
icon_folder_path="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor"
icon_path="$icon_folder_path/256x256/apps/fidi.png"
log_path="${XDG_STATE_HOME:-$HOME/.local/state}/fidi/fidi.log"

# The SQLite driver is written in C, so the build needs a C compiler.
if ! command -v gcc >/dev/null; then
	echo "Fidi needs gcc to build. Install it, for example with: sudo apt install build-essential" >&2
	exit 1
fi

# The dialogs use GTK 4 and libadwaita, and the build needs their headers.
if ! pkg-config --exists gtk4 libadwaita-1 json-glib-1.0; then
	echo "Fidi needs the GTK 4, libadwaita and json-glib headers to build. Install them with:" >&2
	echo "  sudo apt install pkg-config libgtk-4-dev libadwaita-1-dev libjson-glib-dev" >&2
	exit 1
fi

if pgrep -xf "$executable_path" >/dev/null; then
	echo "Stopping $executable_path. Its agent runs continue at the next start."
	pkill -TERM -xf "$executable_path" || true

	while pgrep -xf "$executable_path" >/dev/null; do
		sleep 1
	done
fi

echo "Building $executable_path."
mkdir -p "$(dirname "$executable_path")"
(cd "$repo_path" && CGO_ENABLED=1 go build -o "$executable_path" .)

mkdir -p "$(dirname "$icon_path")" "$icon_folder_path/scalable/apps" "$(dirname "$desktop_entry_path")"
cp "$repo_path/assets/fidi-app-icon-256.png" "$icon_path"
cp "$repo_path/assets/fidi-app-icon.svg" "$icon_folder_path/scalable/apps/fidi.svg"

# FIDI_DESKTOP_APP makes the program show its menu and write its logs to a file.
# Icon has the full path, because the app grid does not always find a new icon by its name.
# StartupWMClass connects the dialog windows to this entry, so they show the Fidi icon.
cat >"$desktop_entry_path" <<DESKTOP_ENTRY
[Desktop Entry]
Type=Application
Name=Fidi
Comment=Runs coding agents on Linear issues
Exec=env FIDI_DESKTOP_APP=true "$executable_path"
Icon=$icon_path
StartupWMClass=fidi
Terminal=false
Categories=Development;
DESKTOP_ENTRY

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
elif [[ -f "$repo_path/.env" ]]; then
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi

FIDI_DESKTOP_APP=true setsid "$executable_path" >/dev/null 2>&1 </dev/null &

echo "Fidi runs now. Open it later from the app menu of the desktop. Logs: $log_path"
echo "To start it at each login, choose \"Open at Login\" in its menu."
echo "On GNOME, the tray icon shows only with the AppIndicator extension. Ubuntu has it already."
