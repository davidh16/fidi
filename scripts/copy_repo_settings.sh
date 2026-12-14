#!/bin/bash
# Copies the .env of the clone into the data folder of the app, when the data folder has none.
# Usage: copy_repo_settings.sh <repo path> <data path>
set -euo pipefail

repo_path="$1"
data_path="$2"

mkdir -p "$data_path"

if [[ -f "$data_path/.env" ]]; then
	echo "Keeping the settings in $data_path/.env."
elif [[ -f "$repo_path/.env" ]]; then
	cp "$repo_path/.env" "$data_path/.env"
	chmod 600 "$data_path/.env"
	echo "Copied .env to $data_path/.env. Change the settings of the app there."
fi
