#!/bin/bash
# Builds the Linux package of Fidi for the architecture of this machine: the program, the icons and the install script.
# Usage: build_linux_package.sh <package folder>
set -euo pipefail

package_path="$1"
repo_path="$(cd "$(dirname "$0")/.." && pwd)"

# The SQLite driver and the dialogs use C code, so the build needs a C compiler.
if ! command -v gcc >/dev/null; then
	echo "Fidi needs gcc to build. Install it, for example with: sudo apt install build-essential" >&2
	exit 1
fi

# The dialogs use GTK 4 and libadwaita, and the build needs their headers.
if ! pkg-config --exists gtk4 libadwaita-1 json-glib-1.0; then
	echo "Fidi needs the GTK 4, libadwaita and json-glib headers to build. Install them with:" >&2
	echo "  sudo apt install pkg-config libgtk-4-dev libadwaita-1-dev libjson-glib-dev" >&2
	exit 1
fi

mkdir -p "$package_path"
(cd "$repo_path" && CGO_ENABLED=1 go build -trimpath -o "$package_path/fidi" .)
cp "$repo_path/assets/fidi-app-icon-256.png" "$package_path/fidi.png"
cp "$repo_path/assets/fidi-app-icon.svg" "$package_path/fidi.svg"
cp "$repo_path/scripts/install_linux_files.sh" "$package_path/install_linux_files.sh"
