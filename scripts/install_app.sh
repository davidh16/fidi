#!/bin/bash
# Builds the menu bar app into ~/Applications and opens it. The menu item "Open at Login" starts it at login.
set -euo pipefail

app_name="Fidi"
repo_path="$(cd "$(dirname "$0")/.." && pwd)"
app_path="$HOME/Applications/$app_name.app"
data_path="$HOME/Library/Application Support/fidi"
app_executable_path="$app_path/Contents/MacOS/fidi"

# The app had the name "Coding Agent Bridge" before.
old_bundle_identifier="com.github.davidh16.coding-agent-bridge"
old_app_path="$HOME/Applications/Coding Agent Bridge.app"
old_data_path="$HOME/Library/Application Support/coding-agent-bridge"
old_log_path="$HOME/Library/Logs/coding-agent-bridge.log"
old_launch_agent_path="$HOME/Library/LaunchAgents/$old_bundle_identifier.plist"

stop_app() {
	local executable_path="$1"

	if pgrep -xf "$executable_path" >/dev/null; then
		echo "Stopping $executable_path. Its agent runs continue at the next start."
		pkill -TERM -xf "$executable_path" || true

		while pgrep -xf "$executable_path" >/dev/null; do
			sleep 1
		done
	fi
}

# Earlier versions started the app with a LaunchAgent. The app now opens like other apps.
if [[ -f "$old_launch_agent_path" ]]; then
	echo "Removing the old LaunchAgent."
	launchctl bootout "gui/$(id -u)/$old_bundle_identifier" 2>/dev/null || true
	rm -f "$old_launch_agent_path"
fi

stop_app "$old_app_path/Contents/MacOS/coding-agent-bridge"
stop_app "$app_executable_path"

if [[ -d "$old_app_path" ]]; then
	echo "Removing $old_app_path."
	rm -rf "$old_app_path"
fi

# The database and git store full paths into the data folder, so a link keeps the old paths working.
if [[ -d "$old_data_path" && ! -L "$old_data_path" && ! -e "$data_path" ]]; then
	echo "Moving the data to $data_path."
	mv "$old_data_path" "$data_path"
	ln -s "$data_path" "$old_data_path"
fi

if [[ -f "$old_log_path" && ! -e "$HOME/Library/Logs/fidi.log" ]]; then
	mv "$old_log_path" "$HOME/Library/Logs/fidi.log"
fi

echo "Building $app_path."
"$repo_path/scripts/build_app.sh" "0.0.0-dev" "$app_path"

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
elif [[ -f "$repo_path/.env" ]]; then
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi

open "$app_path"

echo "Fidi runs now. Open it later from Spotlight or Finder. Logs: ~/Library/Logs/fidi.log"
echo "To start it at each login, choose \"Open at Login\" in its menu."
