-include .env
export

.PHONY: run build install-app uninstall-app test test-unit test-integration test-e2e test-all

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
