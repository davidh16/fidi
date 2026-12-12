#!/bin/bash
# Stops the menu bar app and removes it. The data and the settings stay.
set -euo pipefail

bundle_identifier="com.github.davidh16.coding-agent-bridge"
app_path="$HOME/Applications/Coding Agent Bridge.app"
app_executable_path="$app_path/Contents/MacOS/coding-agent-bridge"

# Earlier versions started the app with a LaunchAgent.
launchctl bootout "gui/$(id -u)/$bundle_identifier" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$bundle_identifier.plist"

pkill -TERM -xf "$app_executable_path" 2>/dev/null || true

while pgrep -xf "$app_executable_path" >/dev/null; do
	sleep 1
done

rm -rf "$app_path"

echo "Removed the app. The data in ~/Library/Application Support/coding-agent-bridge stays."
