BINARY     := proton-filter-cli
FILTERS_DIR ?= ./examples

.PHONY: build install-local test-session test clean login sync sync-dry-run list setup

## Configure local git hooks (run once after cloning).
setup:
	git config core.hooksPath .githooks
	@echo "Git hooks installed (.githooks/pre-push)"

## Refresh the Proton test session in .env and set CI's token (also run by pre-push).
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

## Run once locally to get your PROTON_UID and PROTON_REFRESH_TOKEN.
## You will be prompted for username and password interactively.
login: build
	./$(BINARY) login

## Sync filters to Proton Mail.
## Requires PROTON_UID and PROTON_REFRESH_TOKEN to be set.
sync: build
	./$(BINARY) sync --filters-dir $(FILTERS_DIR)

## Preview changes without applying them.
sync-dry-run: build
	./$(BINARY) sync --dry-run --filters-dir $(FILTERS_DIR)

## List all filters currently on the server.
list: build
	./$(BINARY) list
