# AGENTS.md

Go CLI (`proton-filter`) and library that syncs local `.sieve` files to Proton Mail. See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, branches and releases.

**Agents use only a Proton test account, never a personal one.** Run every `proton-filter` and `proton-filter-dev` command with `--profile test`, `lint` included. Never run one with no `--profile` or with another profile, and never reach Proton another way (a credentials file, `PROTON_ACCESS_TOKEN`, raw API requests) except for the test account. Don't run `login` unless asked.

## Commands

- `make build`, `make test`, `go vet ./...`, `go vet -tags live ./...`, `gofmt -l .`
- `proton-filter-dev lint --profile test --filters-dir <dir>` checks `.sieve` files offline.
- `make install-dev` installs this checkout as `proton-filter-dev`.
- Tests are offline (`httptest`, go-keyring's `MockInit`). `cmd/proton-filter/live_test.go` (tag `live`) runs in CI against the test account and deletes every filter there; dry-run tests must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the `test` profile and sets CI secrets. Don't run it unless asked; never read or print `.env`. Keep it in the pre-push hook.
- Every command that reaches Proton rotates the token, `--dry-run` included. Never run `fetch`, `sync cloud` or `sync local` without `--dry-run` unless asked.

## Layout

- `cmd/proton-filter`: commands and menu; `--profile` and `--credentials-file` on every command
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA, CAPTCHA, QR login (session fork), token refresh
- `pkg/credentials`: sessions per profile (keyring service name stays `proton-filter-cli`, so old sessions keep working); `pkg/sieve`: loading and offline lint (go-sieve pinned; `ProtonExtensions`); `pkg/syncer`: diff and apply

## Rules

- Every menu entry runs a command line exactly as typed, and prints it first ("Sync to cloud" runs `sync cloud`). Add a command and its menu entry together.
- `sync cloud` makes Proton match the local files, deletions included (unless `--no-delete`), but never when there are no local files; `sync local` never runs when Proton has no filters. Deletes run before creates.
- Commands that change filters or files show the changes and ask first; outside a terminal they change nothing without `--no-confirm`. A sync lets the person untick create, update and delete (`--no-create`, `--no-update`, `--no-delete`), then confirms. Cancelling goes straight back to the menu. New files from `fetch` are written without asking.
- A sync backs up the side it changes before changing it, and stops if the backup fails. Tests must point `appDir` at a temporary folder (`setup` does).
- Lint every script offline before logging in, and with Proton before changing anything. Keep `ProtonExtensions` matching Proton exactly.
- Refresh tokens are single-use: save the rotated token before any other request, and stop if saving fails.
- A profile is chosen only by `--profile` (default `default`), never by an environment variable. Never fall back from one profile, file or token to another.
- Never print passwords or tokens. Keep `pkg/api` limited to `/mail/v4/filters`.
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every merge to `main` that passes CI publishes a release.
- PR descriptions are short: a few bullets grouped under **Features**, **Bugs**, **Breaking**, **Refactor** and **Docs** (only the groups that apply), each saying what changed for the user, in a few words. No implementation details, test lists, internal reasoning, or references to private discussion or other tools.
