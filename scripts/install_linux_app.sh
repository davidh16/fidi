#!/bin/bash
# Builds Fidi from this clone, installs it into the home folder, and starts it. The menu item "Open at Login" starts it at login.
set -euo pipefail

repo_path="$(cd "$(dirname "$0")/.." && pwd)"
data_path="${XDG_CONFIG_HOME:-$HOME/.config}/fidi"
package_path="$(mktemp -d)"
trap 'rm -rf "$package_path"' EXIT

echo "Building Fidi."
"$repo_path/scripts/build_linux_package.sh" "$package_path"

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
elif [[ -f "$repo_path/.env" ]]; then
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi

"$package_path/install_linux_files.sh" "$package_path"
