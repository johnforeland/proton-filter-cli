# AGENTS.md

Go CLI and library that syncs local `.sieve` files to Proton Mail. There is no GitHub Action: people sync from their own terminal.

## Commands

- `make build`, `make test`, `go vet ./...`, `gofmt -l .`
- `proton-filter-cli check --filters-dir <dir>` checks `.sieve` files offline, with no login or network. It is always safe to run.
- `make install-local` installs this checkout as `proton-filter-local`, for testing next to a released `proton-filter-cli`.
- Tests are offline (`httptest`, and go-keyring's `MockInit` instead of the real keyring). The exception is `cmd/proton-filter-cli/live_test.go` (build tag `live`), which CI's Integration job runs on pull requests against the test account. It deletes every filter on that account, so never point it at a real one. Dry-run tests there must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the `test` keyring profile and sets CI's `PROTON_TEST_*` secrets. Don't run it unless asked; never read or print `.env`.
- `login`, `sync` and `list` use a real account. Don't run them unless asked, and then only with `--profile test`; `sync --dry-run` also rotates the token.

## Layout

- `cmd/proton-filter-cli`: commands; `--profile` and `--credentials-file` on every command; `PROTON_ACCESS_TOKEN` for tests
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA, CAPTCHA and token refresh
- `pkg/credentials`: sessions per profile, in the system keyring or an explicit file; `pkg/sieve`: file loading and the offline check (go-sieve, pinned pseudo-version; Proton's extension list in `ProtonExtensions`); `pkg/syncer`: diff and apply

## Rules

- Sync deletes nothing unless `--delete` is passed, and never when there are no local files. Deletes run before creates.
- Check every script offline before logging in, and with Proton before changing anything on the server. Keep `ProtonExtensions` matching Proton exactly.
- Refresh tokens are single-use: save the rotated token before any other request, and stop if saving fails. Validate local input before authenticating.
- A profile is chosen only by `--profile` (default `default`), never by an environment variable. Never fall back from one profile, file or token to another.
- Never print passwords or tokens. Keep `pkg/api` limited to `/mail/v4/filters`.
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every push to `main` that passes CI publishes a release.
