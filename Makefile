BINARY     := proton-filter
VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
LDFLAGS    := -X github.com/johnforeland/proton-filter-cli/v2/internal/cli.version=$(VERSION)
FILTERS_DIR ?= ./examples

.PHONY: build install-dev test-session test test-verbose clean login sync sync-dry-run list setup demo

## Configure local git hooks (run once after cloning).
setup:
	git config core.hooksPath .githooks
	@echo "Git hooks installed (.githooks/pre-push)"

## Refresh the test profile's session and set CI's token (also run by pre-push).
test-session:
	go run ./tools/test-session

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/proton-filter/

## Install this checkout as 'proton-filter-dev', next to any released
## 'proton-filter', for testing local changes.
install-dev:
	go build -o "$$(go env GOPATH)/bin/proton-filter-dev" ./cmd/proton-filter/
	@echo "Installed $$(go env GOPATH)/bin/proton-filter-dev"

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

## Make the test account match FILTERS_DIR (asks first).
sync: build
	./$(BINARY) sync --from local --to proton --profile $(PROFILE) --filters-dir $(FILTERS_DIR)

## Preview changes without applying them.
sync-dry-run: build
	./$(BINARY) sync --from local --to proton --profile $(PROFILE) --dry-run --filters-dir $(FILTERS_DIR)

## Compare the test account's filters with FILTERS_DIR.
list: build
	./$(BINARY) list --profile $(PROFILE) --filters-dir $(FILTERS_DIR)

## Re-render docs/demo-sync.gif, docs/demo-run.gif and docs/demo-login.gif. Needs vhs and
## gifsicle. Runs a demo build (tag 'demo') against a mock Proton on
## 127.0.0.1: no real profile, keyring or network. Run it whenever a command,
## flag, prompt or menu entry changes.
DEMOS := sync copy delete run login
demo:
	for d in $(DEMOS); do vhs demo/$$d.tape && gifsicle -O3 --lossy=30 --colors 128 docs/demo-$$d.gif -o docs/demo-$$d.gif || exit 1; done
