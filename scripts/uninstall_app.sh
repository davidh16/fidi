#!/bin/bash
# Runs "fidi uninstall" of the installed app. It removes this computer from the relay, and deletes Fidi and its data.
set -euo pipefail

if [[ "$(uname)" == Linux ]]; then
	installed_executable_path="$HOME/.local/bin/fidi"
else
	installed_executable_path="$HOME/Applications/Fidi.app/Contents/MacOS/fidi"

	# Earlier versions started the app with a LaunchAgent. The app had the name "Coding Agent Bridge" then.
	old_bundle_identifier="com.github.davidh16.coding-agent-bridge"
	launchctl bootout "gui/$(id -u)/$old_bundle_identifier" 2>/dev/null || true
	rm -f "$HOME/Library/LaunchAgents/$old_bundle_identifier.plist"
fi

if [[ ! -x "$installed_executable_path" ]]; then
	echo "Fidi is not installed at $installed_executable_path."
	exit 1
fi

"$installed_executable_path" uninstall
