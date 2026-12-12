#!/bin/bash
# Stops the menu bar app and removes it. The data and the settings stay.
set -euo pipefail

app_path="$HOME/Applications/Fidi.app"
app_executable_path="$app_path/Contents/MacOS/fidi"
# The app had the name "Coding Agent Bridge" before.
old_bundle_identifier="com.github.davidh16.coding-agent-bridge"

# Earlier versions started the app with a LaunchAgent.
launchctl bootout "gui/$(id -u)/$old_bundle_identifier" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$old_bundle_identifier.plist"

pkill -TERM -xf "$app_executable_path" 2>/dev/null || true

while pgrep -xf "$app_executable_path" >/dev/null; do
	sleep 1
done

rm -rf "$app_path"

echo "Removed the app. The data in ~/Library/Application Support/fidi stays."
