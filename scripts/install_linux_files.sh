#!/bin/bash
# Installs a built Linux package of Fidi into the home folder, adds it to the app menu of the desktop, and starts it.
# Usage: install_linux_files.sh <package folder>
# The package folder holds the program fidi, the icons fidi.png and fidi.svg, and this script.
set -euo pipefail

package_path="$1"
executable_path="$HOME/.local/bin/fidi"
data_path="${XDG_CONFIG_HOME:-$HOME/.config}/fidi"
desktop_entry_path="${XDG_DATA_HOME:-$HOME/.local/share}/applications/fidi.desktop"
icon_folder_path="${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor"
icon_path="$icon_folder_path/256x256/apps/fidi.png"
log_path="${XDG_STATE_HOME:-$HOME/.local/state}/fidi/fidi.log"

if pgrep -xf "$executable_path" >/dev/null; then
	echo "Stopping $executable_path. Its agent runs continue at the next start."
	pkill -TERM -xf "$executable_path" || true

	while pgrep -xf "$executable_path" >/dev/null; do
		sleep 1
	done
fi

mkdir -p "$(dirname "$executable_path")" "$(dirname "$icon_path")" "$icon_folder_path/scalable/apps" "$(dirname "$desktop_entry_path")" "$data_path"
install -m 755 "$package_path/fidi" "$executable_path"
cp "$package_path/fidi.png" "$icon_path"
cp "$package_path/fidi.svg" "$icon_folder_path/scalable/apps/fidi.svg"

# FIDI_DESKTOP_APP makes the program show its menu and write its logs to a file.
# Icon has the full path, because the app grid does not always find a new icon by its name.
# StartupWMClass connects the dialog windows to this entry, so they show the Fidi icon.
# The action "Uninstall Fidi" stops the running Fidi, and opens its uninstall dialog.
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
Actions=uninstall;

[Desktop Action uninstall]
Name=Uninstall Fidi
Exec=env FIDI_DESKTOP_APP=true FIDI_UNINSTALL=true "$executable_path"
DESKTOP_ENTRY

missing_tools=()
for required_tool in git gh claude codex; do
	command -v "$required_tool" >/dev/null || missing_tools+=("$required_tool")
done

if (( ${#missing_tools[@]} > 0 )); then
	echo "Warning: these tools are missing: ${missing_tools[*]}. Fidi needs git and gh, and the CLI of each agent that you use."
fi

FIDI_DESKTOP_APP=true setsid "$executable_path" >/dev/null 2>&1 </dev/null &

echo "Fidi runs now. Find the helmet in the top bar, and set it up from its Setup menu."
echo "Open it later from the app menu of the desktop. To start it at each login, choose \"Open at Login\" in its menu."
echo "On GNOME, the tray icon shows only with the AppIndicator extension. Ubuntu has it already. Logs: $log_path"
