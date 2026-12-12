#!/bin/bash
# Builds the menu bar app into ~/Applications and opens it. The menu item "Open at Login" starts it at login.
set -euo pipefail

app_name="Coding Agent Bridge"
bundle_identifier="com.github.davidh16.coding-agent-bridge"
repo_path="$(cd "$(dirname "$0")/.." && pwd)"
app_path="$HOME/Applications/$app_name.app"
data_path="$HOME/Library/Application Support/coding-agent-bridge"
app_executable_path="$app_path/Contents/MacOS/coding-agent-bridge"
old_launch_agent_path="$HOME/Library/LaunchAgents/$bundle_identifier.plist"

# Earlier versions started the app with a LaunchAgent. The app now opens like other apps.
if [[ -f "$old_launch_agent_path" ]]; then
	echo "Removing the old LaunchAgent."
	launchctl bootout "gui/$(id -u)/$bundle_identifier" 2>/dev/null || true
	rm -f "$old_launch_agent_path"
fi

if pgrep -xf "$app_executable_path" >/dev/null; then
	echo "Stopping the installed bridge. Its agent runs continue at the next start."
	pkill -TERM -xf "$app_executable_path" || true

	while pgrep -xf "$app_executable_path" >/dev/null; do
		sleep 1
	done
fi

echo "Building $app_path."
rm -rf "$app_path"
mkdir -p "$app_path/Contents/MacOS"
(cd "$repo_path" && go build -o "$app_path/Contents/MacOS/coding-agent-bridge" .)

# LSUIElement hides the Dock icon, so the app shows only in the menu bar.
cat >"$app_path/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>$app_name</string>
	<key>CFBundleDisplayName</key><string>$app_name</string>
	<key>CFBundleIdentifier</key><string>$bundle_identifier</string>
	<key>CFBundleExecutable</key><string>coding-agent-bridge</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleVersion</key><string>1</string>
	<key>LSMinimumSystemVersion</key><string>13.0</string>
	<key>LSUIElement</key><true/>
</dict>
</plist>
PLIST

codesign --force --sign - "$app_path"

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
elif [[ -f "$repo_path/.env" ]]; then
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi

open "$app_path"

echo "The bridge runs now. Open it later from Spotlight or Finder. Logs: ~/Library/Logs/coding-agent-bridge.log"
echo "To start it at each login, choose \"Open at Login\" in its menu."
