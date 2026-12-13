#!/bin/bash
# Installs the latest release of Fidi into ~/Applications and opens it.
# Usage: curl -fsSL https://raw.githubusercontent.com/davidh16/fidi/main/scripts/install.sh | bash
set -euo pipefail

release_url="https://github.com/davidh16/fidi/releases/latest/download"
app_path="$HOME/Applications/Fidi.app"
app_executable_path="$app_path/Contents/MacOS/fidi"
download_path="$(mktemp -d)"
trap 'rm -rf "$download_path"' EXIT

if [[ "$(uname -s)" != "Darwin" ]]; then
	echo "Fidi runs only on macOS." >&2
	exit 1
fi

echo "Downloading Fidi."
curl -fsSL -o "$download_path/Fidi.zip" "$release_url/Fidi.zip"
curl -fsSL -o "$download_path/Fidi.zip.sha256" "$release_url/Fidi.zip.sha256"
(cd "$download_path" && shasum -a 256 -c Fidi.zip.sha256 >/dev/null) || {
	echo "The download is damaged: its checksum does not match. Nothing was installed." >&2
	exit 1
}

if pgrep -xf "$app_executable_path" >/dev/null; then
	echo "Stopping Fidi. Its agent runs continue at the next start."
	pkill -TERM -xf "$app_executable_path" || true

	while pgrep -xf "$app_executable_path" >/dev/null; do
		sleep 1
	done
fi

mkdir -p "$HOME/Applications"
rm -rf "$app_path"
ditto -x -k "$download_path/Fidi.zip" "$HOME/Applications"
xattr -dr com.apple.quarantine "$app_path" 2>/dev/null || true

missing_tools=()
for required_tool in git gh claude codex; do
	command -v "$required_tool" >/dev/null || missing_tools+=("$required_tool")
done

if (( ${#missing_tools[@]} > 0 )); then
	echo "Warning: these tools are missing: ${missing_tools[*]}. Fidi needs git and gh, and the CLI of each agent that you use."
fi

open "$app_path"

echo "Fidi runs now. Find the helmet in the menu bar, and set it up from its Setup menu."
echo "To start it at each login, choose \"Open at Login\" in its menu. Logs: ~/Library/Logs/fidi.log"
