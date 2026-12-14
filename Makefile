-include .env
export

ifeq ($(shell uname),Darwin)
bridge_data_folder := $(HOME)/Library/Application Support/fidi
else
bridge_data_folder := $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/fidi
endif

.PHONY: run build install-app uninstall-app test test-unit test-integration test-e2e test-all reset-migration

run:
	go run .

build:
	go build -o bin/fidi .

install-app:
	if [ "$$(uname)" = Linux ]; then ./scripts/install_linux_app.sh; else ./scripts/install_app.sh; fi

uninstall-app:
	./scripts/uninstall_app.sh

test: test-unit

test-unit:
	go test ./... -v -count=1

test-integration:
	go test -tags=integration ./... -v -count=1

test-e2e:
	go test -tags=e2e ./... -v -count=1

test-all:
	go test -race -tags=integration,e2e ./... -v -count=1

reset-migration:
	@echo "Available migration versions:"
	@ls -1 migrations/*.up.sql | sed -E 's/.*\/([0-9]+)_.*\.up\.sql/\1/' | sort -n | uniq
	@printf "Enter version to revert to: "; read VERSION; \
	case "$$VERSION" in ''|*[!0-9]*) echo "The version must be a number."; exit 1;; esac; \
	sqlite3 "$${DATABASE_PATH:-$(bridge_data_folder)/bridge.db}" "UPDATE schema_migrations SET version = $$VERSION, dirty = 0;"
