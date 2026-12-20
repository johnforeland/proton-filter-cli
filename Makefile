BINARY     := proton-filter-cli
FILTERS_DIR ?= ./examples

.PHONY: build install-local test-session test clean login sync sync-dry-run list setup

## Configure local git hooks (run once after cloning).
setup:
	git config core.hooksPath .githooks
	@echo "Git hooks installed (.githooks/pre-push)"

## Refresh the test profile's session and set CI's token (also run by pre-push).
test-session:
	go run ./tools/test-session

build:
	go build -o $(BINARY) ./cmd/proton-filter-cli/

## Install this checkout as 'proton-filter-local', next to any released
## 'proton-filter-cli', for testing local changes.
install-local:
	go build -o "$$(go env GOPATH)/bin/proton-filter-local" ./cmd/proton-filter-cli/
	@echo "Installed $$(go env GOPATH)/bin/proton-filter-local"

test:
	go test ./...

test-verbose:
	go test -v ./...

clean:
	rm -f $(BINARY)

## These use the 'test' profile, never your default one.
PROFILE := test

## Log in to the test account and save its session in the keyring.
login: build
	./$(BINARY) login --profile $(PROFILE)

## Sync FILTERS_DIR to the test account.
sync: build
	./$(BINARY) filter sync --profile $(PROFILE) --filters-dir $(FILTERS_DIR)

## Preview changes without applying them.
sync-dry-run: build
	./$(BINARY) filter sync --profile $(PROFILE) --dry-run --filters-dir $(FILTERS_DIR)

## List all filters currently on the server.
list: build
	./$(BINARY) filter current --profile $(PROFILE)
