# AGENTS.md

Go CLI (`proton-filter`) and library that syncs local `.sieve` files to Proton Mail. See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, branches and releases.

**Agents use only a Proton test account, never a personal one.** Run every `proton-filter` and `proton-filter-dev` command with `--profile test`, `lint` included. Never run one with no `--profile` or with another profile, and never reach Proton another way (a credentials file, `PROTON_ACCESS_TOKEN`, raw API requests) except for the test account. Don't run `login` unless asked.

## Commands

- `make build`, `make test`, `go vet ./...`, `go vet -tags live ./...`, `gofmt -l .`
- `proton-filter-dev lint --profile test --filters-dir <dir>` checks `.sieve` files offline.
- `make install-dev` installs this checkout as `proton-filter-dev`.
- Tests are offline (`httptest`, go-keyring's `MockInit`). `cmd/proton-filter/live_test.go` (tag `live`) runs in CI against the test account and deletes every filter there; dry-run tests must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the `test` profile and sets CI secrets. Don't run it unless asked; never read or print `.env`. Keep it in the pre-push hook.
- Every command that reaches Proton rotates the token, `--dry-run` included. Never run `copy`, `delete` or `sync` without `--dry-run` unless asked.

## Layout

- `cmd/proton-filter`: commands and menu; `--profile` and `--credentials-file` on every command
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA, CAPTCHA, QR login (session fork), token refresh
- `pkg/credentials`: sessions per profile (keyring service name stays `proton-filter-cli`, so old sessions keep working); `pkg/sieve`: loading and offline lint (go-sieve pinned; `ProtonExtensions`); `pkg/syncer`: diff and apply

## Rules

- Every menu entry runs a command line exactly as typed, and prints it first ("sync to proton" runs `sync --from local --to proton`). Add a command and its menu entry together. Say "Proton", not "cloud", everywhere.
- `sync --to proton` makes Proton match the local files, deletions included (unless `--no-delete`). With nothing on the source side it warns in yellow instead of refusing (`syncer.Options.AllowEmpty`; the library still refuses by default). Deletes run before creates.
- Commands that change filters or files (`sync`, `copy`, `delete`) show the changes and ask first; outside a terminal they change nothing without `--no-confirm`. A sync lets the person untick create, update and delete (`--no-create`, `--no-update`, `--no-delete`) and verify with a dry-run, then confirms. `copy` and `delete` are tables of both sides (`showGrid`) that remember ticks while the diff is viewed. Cancelling goes straight back to the menu.
- Every `sync`, `copy` and `delete` backs up each side it changes before changing it (always on, `backups-kept` is at least 1), writes `event.json` beside the files (`backup.go`: event, time in UTC, side, changes with diffs), says so on every confirmation screen and dry run, and stops if the backup fails. Everything a profile owns lives in `<app folder>/<profile>/` (`settings.json`, `filters/`, `backups/`); settings are per profile, and the folder of `.sieve` files is the profile's `filters-path`, which `--filters-dir` overrides. No `--profile` means `default`. Tests must point `appDir` at a temporary folder (`setup` does).
- Lint every script offline before logging in, and with Proton before changing anything. Keep `ProtonExtensions` matching Proton exactly.
- Refresh tokens are single-use: save the rotated token before any other request, and stop if saving fails.
- A profile is chosen only by `--profile` (default `default`), never by an environment variable. Never fall back from one profile, file or token to another.
- Never print passwords or tokens. Keep `pkg/api` limited to `/mail/v4/filters`.
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every merge to `main` that passes CI publishes a release.
- PR descriptions are short: a few bullets grouped under **Features**, **Bugs**, **Breaking**, **Refactor** and **Docs** (only the groups that apply), each saying what changed for the user, in a few words. No implementation details, test lists, internal reasoning, or references to private discussion or other tools.
