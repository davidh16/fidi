#!/bin/bash
# Installs the latest release of Fidi and opens it: on macOS into ~/Applications, on Linux into ~/.local/bin.
# Usage: curl -fsSL https://raw.githubusercontent.com/davidh16/fidi/main/scripts/install.sh | bash
set -euo pipefail

release_url="https://github.com/davidh16/fidi/releases/latest/download"
download_path="$(mktemp -d)"
trap 'rm -rf "$download_path"' EXIT

# download_release_file downloads a file of the latest release and checks it against its .sha256 file.
download_release_file() {
	local release_file_name="$1"

	curl -fsSL -o "$download_path/$release_file_name" "$release_url/$release_file_name"
	curl -fsSL -o "$download_path/$release_file_name.sha256" "$release_url/$release_file_name.sha256"
	local checksum_command="shasum -a 256 -c"
	command -v sha256sum >/dev/null && checksum_command="sha256sum -c"

	(cd "$download_path" && $checksum_command "$release_file_name.sha256" >/dev/null) || {
		echo "The download is damaged: its checksum does not match. Nothing was installed." >&2
		exit 1
	}
}

install_on_macos() {
	local app_path="$HOME/Applications/Fidi.app"
	local app_executable_path="$app_path/Contents/MacOS/fidi"

	echo "Downloading Fidi."
	download_release_file Fidi.zip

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

	local missing_tools=()
	for required_tool in git gh claude codex; do
		command -v "$required_tool" >/dev/null || missing_tools+=("$required_tool")
	done

	if (( ${#missing_tools[@]} > 0 )); then
		echo "Warning: these tools are missing: ${missing_tools[*]}." \
			"Fidi needs git and gh, and the CLI of each agent that you use."
	fi

	open "$app_path"

	echo "Fidi runs now. Find the helmet in the menu bar, and set it up from its Setup menu."
	echo "To start it at each login, choose \"Open at Login\" in its menu. Logs: ~/Library/Logs/fidi.log"
}

install_on_linux() {
	local package_architecture

	case "$(uname -m)" in
		x86_64) package_architecture=amd64 ;;
		aarch64 | arm64) package_architecture=arm64 ;;
		*)
			echo "Fidi has no Linux package for $(uname -m). Build it from a clone, as the README says." >&2
			exit 1
			;;
	esac

	# The program uses these libraries of the system for its dialogs.
	local missing_libraries=()
	local library_list
	library_list="$(PATH="$PATH:/sbin:/usr/sbin" ldconfig -p 2>/dev/null || true)"

	for required_library in libgtk-4.so.1 libadwaita-1.so.0 libjson-glib-1.0.so.0; do
		[[ -z "$library_list" ]] || grep -q "$required_library" <<<"$library_list" || missing_libraries+=("$required_library")
	done

	if (( ${#missing_libraries[@]} > 0 )); then
		echo "Fidi needs these libraries: ${missing_libraries[*]}. On Ubuntu or Debian, install them with:" >&2
		echo "  sudo apt install libgtk-4-1 libadwaita-1-0 libjson-glib-1.0-0" >&2
		exit 1
	fi

	local package_file_name="fidi-linux-$package_architecture.tar.gz"
	local package_path="$download_path/fidi-linux-$package_architecture"

	echo "Downloading Fidi."
	download_release_file "$package_file_name"
	tar -xzf "$download_path/$package_file_name" -C "$download_path"

	"$package_path/install_linux_files.sh" "$package_path"
}

case "$(uname -s)" in
	Darwin) install_on_macos ;;
	Linux) install_on_linux ;;
	*)
		echo "Fidi runs only on macOS and Linux." >&2
		exit 1
		;;
esac
