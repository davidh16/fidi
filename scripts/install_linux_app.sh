#!/bin/bash
# Builds Fidi from this clone, installs it into the home folder, and starts it. The menu item "Open at Login" starts it at login.
set -euo pipefail

repo_path="$(cd "$(dirname "$0")/.." && pwd)"
data_path="${XDG_CONFIG_HOME:-$HOME/.config}/fidi"
package_path="$(mktemp -d)"
trap 'rm -rf "$package_path"' EXIT

echo "Building Fidi."
"$repo_path/scripts/build_linux_package.sh" "$package_path"

"$repo_path/scripts/copy_repo_settings.sh" "$repo_path" "$data_path"

"$package_path/install_linux_files.sh" "$package_path"
