# AGENTS.md

Go CLI, library and composite GitHub Action (`action.yml`) that syncs local `.sieve` files to Proton Mail.

## Commands

- `make build`, `make test`, `go vet ./...`, `gofmt -l .`
- `make install-local` installs this checkout as `proton-filter-local`, for testing next to a released `proton-filter-cli`.
- Tests are offline (`httptest`). The exception is `cmd/proton-filter-cli/live_test.go` (build tag `live`), which CI's Integration job runs on pull requests against the test account. It deletes every filter on that account, so never point it at a real one. Dry-run tests there must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the test session in `.env` and sets CI's `PROTON_TEST_*` secrets. Don't run it unless asked; never read or print `.env`.
- `make sync`, `login` and `list` use a real account. Don't run them unless asked; `sync --dry-run` also rotates the token.

## Layout

- `cmd/proton-filter-cli`: commands and the auth cascade (cache file, then token env vars, then username/password)
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA and token refresh
- `pkg/credentials`: token file; `pkg/sieve`: file loading; `pkg/syncer`: diff and apply

## Rules

- Sync deletes nothing unless `--delete` is passed, and never when there are no local files.
- Validate every script before changing anything on the server.
- Refresh tokens are single-use: save the rotated token immediately, and validate local input before authenticating.
- Never print passwords or tokens, except for `login --print-secrets`. Never cache them in public repos. Keep `pkg/api` limited to `/mail/v4/filters`.
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every push to `main` that passes CI publishes a release.
