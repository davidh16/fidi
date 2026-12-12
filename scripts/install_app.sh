#!/bin/bash
# Builds the menu bar app, installs a LaunchAgent that starts it at login, and starts it now.
set -euo pipefail

app_name="Coding Agent Bridge"
launch_agent_label="com.github.davidh16.coding-agent-bridge"
repo_path="$(cd "$(dirname "$0")/.." && pwd)"
app_path="$HOME/Applications/$app_name.app"
data_path="$HOME/Library/Application Support/coding-agent-bridge"
launch_agent_path="$HOME/Library/LaunchAgents/$launch_agent_label.plist"
log_path="$HOME/Library/Logs/coding-agent-bridge.log"
gui_domain="gui/$(id -u)"

# escape_xml makes a value safe inside a plist string.
escape_xml() {
	sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' <<<"$1"
}

echo "Stopping the installed bridge, if it runs."
launchctl bootout "$gui_domain/$launch_agent_label" 2>/dev/null || true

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
	<key>CFBundleIdentifier</key><string>$launch_agent_label</string>
	<key>CFBundleExecutable</key><string>coding-agent-bridge</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleVersion</key><string>1</string>
	<key>LSUIElement</key><true/>
</dict>
</plist>
PLIST

codesign --force --sign - "$app_path"

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
else
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi

# A LaunchAgent starts with a minimal PATH, so it gets the PATH of this shell, where claude, codex, git and npx are found.
# KeepAlive starts the bridge again after a crash or a restart, but not after "Quit bridge", which ends with exit code 0.
mkdir -p "$(dirname "$launch_agent_path")"
cat >"$launch_agent_path" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>$launch_agent_label</string>
	<key>ProgramArguments</key>
	<array>
		<string>$(escape_xml "$app_path/Contents/MacOS/coding-agent-bridge")</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key><string>$(escape_xml "$PATH")</string>
		<key>MENU_BAR</key><string>true</string>
		<key>BRIDGE_LAUNCH_AGENT</key><string>true</string>
	</dict>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key><false/>
	</dict>
	<key>ProcessType</key><string>Interactive</string>
	<key>StandardOutPath</key><string>$(escape_xml "$log_path")</string>
	<key>StandardErrorPath</key><string>$(escape_xml "$log_path")</string>
</dict>
</plist>
PLIST

launchctl bootstrap "$gui_domain" "$launch_agent_path"

echo "The bridge runs now, and starts at each login. Logs: $log_path"
