# AGENTS.md

Go CLI (`proton-filter`) and library that syncs local `.sieve` files to Proton Mail. See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, branches and releases.

**Agents use only a Proton test account, never a personal one.** Run every `proton-filter` and `proton-filter-dev` command with `--profile test`, `lint` included. Never run one with no `--profile` or with another profile, and never reach Proton another way (a credentials file, `PROTON_ACCESS_TOKEN`, raw API requests) except for the test account. Don't run `login` or `logout` unless asked (`logout` ends the test session). The one exception is the demo build (`demo/setup.sh`, tag `demo`): it reaches only a mock Proton on `127.0.0.1`, with a fake session and a throwaway `$HOME`, so it needs no `--profile test` and may run any command, `sync` without `--dry-run` included.

## Commands

- `make build`, `make test`, `go vet ./...`, `go vet -tags live ./...`, `go vet -tags demo ./...`, `gofmt -l .`
- `make demo` re-records the GIFs in `docs/` (sync, copy, delete, login) (needs `vhs` and `gifsicle`).
- `proton-filter-dev lint --profile test --filters-dir <dir>` checks `.sieve` files offline.
- `make install-dev` installs this checkout as `proton-filter-dev`.
- Tests are offline (`httptest`, go-keyring's `MockInit`). `internal/cli/live_test.go` (tag `live`) runs in CI against the test account and deletes every filter there; dry-run tests must keep the write guard and the before/after snapshot.
- `make test-session` (also run by the pre-push hook) refreshes the `test` profile and sets CI secrets. Don't run it unless asked; never read or print `.env`. Keep it in the pre-push hook.
- Every command that reaches Proton rotates the token, `--dry-run` included. Never run `copy`, `delete` or `sync` without `--dry-run` unless asked.

## Layout

- `cmd/proton-filter`: the entry point only; `internal/cli`: commands, menu, help and flags (`--profile` and `--credentials-file` on every command). Everything it reaches outside itself (terminal, keyring, clock, app folder, API address) is a field of `deps` in `deps.go`; tests replace fields, never package variables
- `internal/ui`: colours, tables, screens, grid, spinner and prompts, with no Proton knowledge; `internal/config`: profile folders, layout and settings; `internal/backup`: backups and `event.json`; `internal/paths`: `~` and folder helpers; `internal/protonhttp`: request headers shared by `pkg/api` and `pkg/auth`
- `pkg/api`: filter endpoints only; `pkg/auth`: SRP login, 2FA, CAPTCHA, QR login (session fork), token refresh, sign-out
- `demo`: the README GIF. `demo/server` is a mock of the filter and token endpoints (in memory, seeded from `demo/server/seed`, loopback only); `demo/files` are the local filters; `demo/setup.sh` builds the server and a `-tags demo` binary (`internal/cli/demo_on.go` points it at the mock and refuses any other address, `demo_off.go` is the normal build), makes a throwaway `$HOME` and fake session; `demo/sync.tape` and `demo/login.tape` are the recordings. Never part of a release
- `pkg/credentials`: sessions per profile (keyring service name stays `proton-filter-cli`, so old sessions keep working); `pkg/sieve`: loading and offline lint (go-sieve pinned; `ProtonExtensions`); `pkg/syncer`: plan and apply, in both directions; `pkg/diff`: line diffs

## Rules

- The demo must always match the CLI. Any change to `sync --from local --to proton`, `copy`, `delete`, `run` or `login` (command, flags, screens, prompts, wording, colours, menu entry) or to the endpoints `pkg/api` and `pkg/auth` call is made in the same PR in `demo/` (tapes, sample files, mock server; `demo/server/main_test.go` fails when the mock no longer answers them), and `make demo` is re-run so the GIFs are committed up to date. A new command or flow worth showing gets its own tape and GIF, and a `make demo` line.
- Keep everything the program prints slim. The reader is someone who manages Proton filters from a terminal and understands what they chose: no explanations, tips, hints or summaries of what a screen already shows. A screen needs a title, its choices, and at most one short line of context. Don't repeat the same notice in several places.
- Spacing: `main()` prints one blank line at startup in a terminal, and the menu prints one blank line after a command's output. Screens, grids and prompts add no blank lines of their own, and headers don't start with one.

- Every menu entry runs a command line exactly as typed, and prints it first ("sync to proton" runs `sync --from local --to proton`). Add a command and its menu entry together. Say "Proton", not "cloud", everywhere.
- `sync --to proton` makes Proton match the local files, deletions included (unless `--no-delete`). With nothing on the source side it warns in yellow instead of refusing (`syncer.Options.AllowEmpty`; the library still refuses by default). Deletes run before creates.
- Commands that change filters or files (`sync`, `copy`, `delete`, `rename`) show the changes and ask first; outside a terminal they change nothing without `--no-confirm`. Scripts are checked before anything is asked or backed up; after the answer Proton is listed again, and any difference stops the command. After a failure, the output lists only what worked and still names the backups. A sync lets the person untick create, update and delete (`--no-create`, `--no-update`, `--no-delete`) and verify with a dry-run; its screen shows the table of changes live above the boxes, and "Sync filters" starts it (no confirmation step). `copy` and `delete` are tables of both sides (`showGrid`) that remember ticks while the side-by-side diff is viewed, then confirm. Cancelling goes straight back to the menu.
- Every `sync`, `copy` and `delete` (and no other command) backs up each side it changes before changing it (always on, `backups-kept` is at least 1), writes `event.json` beside the files (`backup.go`: event, time in UTC, side, changes with diffs; `backup` lists them with `backup.List` and opens one in the file manager), says where the old filters went after the change (never on a confirmation screen or dry run, which write no backup), and stops if the backup fails. A profile's `settings.json`, `filters/` and `backups/` live together; where depends on the layout chosen with `init` and remembered in `<app folder>/config.json` (`layout.go`: flat `<root>/<profile>`, single `<root>` for the default profile only; no config means flat in the app folder). Folders in `settings.json` are relative to it, so it can be committed. The folder of `.sieve` files is the profile's `filters-path`; `--filters-dir` overrides it. No `--profile` means `default`; the menu adds `--profile` for the profile chosen at startup (`profile.go`).
- `init` and the first-run wizard write the user's real config: agents never run them (tests point `appDir` at a temp folder). `init` never moves files (it prints the old place); keep it that way. Show paths with `tilde()`. Folder prompts use `readPath` (a small raw-mode prompt that lists matching folders as you type), faked in tests. Tests must point `appDir` at a temporary folder (`setup` does).
- `filters.json` in the filters folder (`sieve.State`) is optional: without it, never change status or order. `sync --to local` writes it; `copy` carries status only; `delete` and `rename` update it. Backups include it.
- Lint every script offline before logging in, and with Proton before changing anything. Keep `ProtonExtensions` matching Proton exactly.
- Refresh tokens are single-use: save the rotated token before any other request, and stop if saving fails.
- A profile is chosen only by `--profile` (default `default`), never by an environment variable. Never fall back from one profile, file or token to another.
- Never print passwords or tokens. Keep `pkg/api` limited to `/mail/v4/filters` and `/mail/v4/messages/apply-filters` (the `run` command).
- Branches: `feature/*`, `bug/*` or `breaking/*`. Every merge to `main` that passes CI publishes a release.
- PR descriptions are short: a few bullets grouped under **Features**, **Bugs**, **Breaking**, **Refactor** and **Docs** (only the groups that apply), each saying what changed for the user, in a few words. No implementation details, test lists, internal reasoning, or references to private discussion or other tools.
