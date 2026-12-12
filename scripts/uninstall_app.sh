#!/bin/bash
# Stops the menu bar app, and removes it and its LaunchAgent. The data and the settings stay.
set -euo pipefail

launch_agent_label="com.github.davidh16.coding-agent-bridge"

launchctl bootout "gui/$(id -u)/$launch_agent_label" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$launch_agent_label.plist"
rm -rf "$HOME/Applications/Coding Agent Bridge.app"

echo "Removed the app and its LaunchAgent. The data in ~/Library/Application Support/coding-agent-bridge stays."
