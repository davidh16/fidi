#!/bin/bash
# Builds Fidi.app as one universal program for Apple Silicon and Intel Macs.
# Usage: build_app.sh <version> <app path>
set -euo pipefail

app_version="$1"
app_path="$2"
repo_path="$(cd "$(dirname "$0")/.." && pwd)"
build_path="$(mktemp -d)"
minimum_macos_version="13.0"
trap 'rm -rf "$build_path"' EXIT

# Each chip type gets its own build with its own C compiler target.
for go_architecture in arm64 amd64; do
	clang_architecture="$go_architecture"
	[[ "$go_architecture" == "amd64" ]] && clang_architecture="x86_64"

	(cd "$repo_path" && CGO_ENABLED=1 GOOS=darwin GOARCH="$go_architecture" \
		CC="clang -arch $clang_architecture" MACOSX_DEPLOYMENT_TARGET="$minimum_macos_version" \
		go build -trimpath -o "$build_path/fidi-$go_architecture" .)
done

rm -rf "$app_path"
mkdir -p "$app_path/Contents/MacOS" "$app_path/Contents/Resources"
lipo -create -output "$app_path/Contents/MacOS/fidi" "$build_path/fidi-arm64" "$build_path/fidi-amd64"
cp "$repo_path/assets/Fidi.icns" "$app_path/Contents/Resources/Fidi.icns"

# LSUIElement hides the Dock icon, so the app shows only in the menu bar.
cat >"$app_path/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>Fidi</string>
	<key>CFBundleDisplayName</key><string>Fidi</string>
	<key>CFBundleIdentifier</key><string>com.github.davidh16.fidi</string>
	<key>CFBundleExecutable</key><string>fidi</string>
	<key>CFBundleIconFile</key><string>Fidi</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$app_version</string>
	<key>CFBundleVersion</key><string>$app_version</string>
	<key>LSMinimumSystemVersion</key><string>$minimum_macos_version</string>
	<key>LSUIElement</key><true/>
</dict>
</plist>
PLIST

# The app gets an ad-hoc signature.
codesign --force --sign - "$app_path"
