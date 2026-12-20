# AGENTS.md

Go CLI and library that syncs local `.sieve` files to Proton Mail. There is no GitHub Action: people sync from their own terminal.

**Agents use only the Proton test account, never the user's personal one.** Run every `proton-filter-cli` and `proton-filter-local` command with `--profile test`, `filter lint` included. Never run one with no `--profile` or with any other profile, and never reach Proton another way (a credentials file, `PROTON_ACCESS_TOKEN`, raw API requests) except for the test account. A Claude Code hook blocks these commands without `--profile test`; follow the rule even where no hook runs.

## Commands

- `make build`, `make test`, `go vet ./...`, `gofmt -l .`
- `proton-filter-cli filter lint --profile test --filters-dir <dir>` checks `.sieve` files offline, with no login or network.
- `make install-local` installs this checkout as `proton-filter-local`, for testing next to a released `proton-filter-cli`.
- Tests are offline (`httptest`, and go-keyring's `MockInit` instead of the real keyring). The exception is `cmd/proton-filter-cli/live_test.go` (build tag `live`), which CI's Integration job runs on pull requests against the test account. It deletes every filter on that account, so never point it at a real one. Dry-run tests there must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the `test` keyring profile and sets CI's `PROTON_TEST_*` secrets. Don't run it unless asked; never read or print `.env`.
- `login`, `filter current` and `filter sync` reach Proton. Run them only with `--profile test`, and `login` only when asked; `filter sync --dry-run` also rotates the token.

## Layout

- `cmd/proton-filter-cli`: commands; `--profile` and `--credentials-file` on every command; `PROTON_ACCESS_TOKEN` for tests
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA, CAPTCHA, QR login (session fork) and token refresh
- `pkg/credentials`: sessions per profile, in the system keyring or an explicit file; `pkg/sieve`: file loading and the offline check (go-sieve, pinned pseudo-version; Proton's extension list in `ProtonExtensions`); `pkg/syncer`: diff and apply

## Rules

- `filter sync` deletes nothing unless `--delete` is passed, and never when there are no local files. Deletes run before creates.
- Lint every script offline before logging in, and with Proton before changing anything on the server. Keep `ProtonExtensions` matching Proton exactly.
- Refresh tokens are single-use: save the rotated token before any other request, and stop if saving fails. Validate local input before authenticating.
- A profile is chosen only by `--profile` (default `default`), never by an environment variable. Never fall back from one profile, file or token to another.
- Never print passwords or tokens. Keep `pkg/api` limited to `/mail/v4/filters`.
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every push to `main` that passes CI publishes a release.
- PR descriptions are short: a few bullets grouped under **Features**, **Bugs**, **Breaking**, **Refactor** and **Docs** (only the groups that apply), each saying what changed for the user, in a few words. No implementation details, test lists, internal reasoning, or references to private discussion or other tools ("cleaned up help output", not how or why it was styled).
