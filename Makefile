BINARY     := proton-filter-cli
FILTERS_DIR ?= ./examples

.PHONY: build test clean login sync sync-dry-run list setup

## Configure local git hooks (run once after cloning).
setup:
	git config core.hooksPath .githooks
	@echo "Git hooks installed (.githooks/pre-push)"

build:
	go build -o $(BINARY) ./cmd/proton-filter-cli/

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
