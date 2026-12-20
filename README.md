# proton-filter-cli

A command-line tool and Go library for syncing local [Sieve](https://www.rfc-editor.org/rfc/rfc5228) filter files to [Proton Mail](https://proton.me). Add, edit, or delete a `.sieve` file and run one command to apply the changes.

## How it works

On every sync the tool:
1. Fetches all existing filters from the Proton API.
2. Walks a local directory for `*.sieve` files.
3. Computes a diff by matching **filename (without `.sieve`) ↔ filter name**:
   - File exists locally, not on server → **create**
   - File exists on server, not locally → **keep**, or **delete** with `--delete`
   - File exists in both with different content → **update**
   - File exists in both with identical content → **skip** (no API call)

Before logging in, it checks every script offline (see [Lint filters offline](#4-lint-filters-offline)). Before changing anything, it asks Proton to check every new or changed script too, and stops if one is invalid. Disabled filters stay disabled when their script changes.

> Renaming a file creates a new filter. The old one stays until you sync with `--delete`.

## Installation

### Go install

```bash
go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter-cli@latest
```

### GitHub Releases

Download prebuilt binaries from [Releases](https://github.com/johnforeland/proton-filter-cli/releases).

### From source

```bash
git clone https://github.com/johnforeland/proton-filter-cli
cd proton-filter-cli
make build
```

## Requirements

- Go 1.26.3 or newer (not needed for the prebuilt binaries)
- A Proton Mail account (paid plan recommended — free accounts are limited to 1 filter)

## CLI usage

Run `proton-filter-cli` with no arguments to pick a command from a menu: **login** (qr, password) and **filter** (lint, current, dry-run, sync). Use the arrow keys and Enter; Esc goes back. Each entry is a command you could type, and it's printed before it runs. When it finishes, you're back at the menu. `proton-filter-cli --help` lists the commands, and `proton-filter-cli <command> <subcommand> --help` shows a command's flags.

### 1. Login (one-time setup)

```bash
proton-filter-cli login
```

`login` shows a QR code. Scan it with Proton Mail on your phone (Settings, then **Sign in on another device**). The CLI waits up to 9 minutes for the approval, then saves a session of its own, which appears in your account's session list like any other sign-in. No password, 2FA code or CAPTCHA is asked for here. The phone also sends your mailbox key password, sealed to a one-time key in the code; this tool doesn't need it and never opens it.

Without a signed-in device, sign in with a password instead:

```bash
proton-filter-cli login --password
```

You will be prompted for your Proton username, your password (not echoed) and, if your account uses 2FA, a code from your authenticator app. If Proton asks for a CAPTCHA, `login` prints a link: solve it in the browser, then press Enter. Security keys are not supported.

The session (an account ID and a refresh token, never your password) is saved in the system keyring: macOS Keychain, Linux Secret Service or Windows Credential Manager. Proton rotates the refresh token on every use, and the CLI saves each new one before it does anything else.

### 2. Sync filters

```bash
# Preview changes (no mutations):
proton-filter-cli filter sync --dry-run --filters-dir ./filters

# Apply changes (in a terminal, asks first):
proton-filter-cli filter sync --filters-dir ./filters

# Also delete server filters that have no local file:
proton-filter-cli filter sync --delete --filters-dir ./filters
```

In a terminal, `filter sync` first works out what would change and shows it as a count (new, changed and removed filters). Then choose **Start sync**, **View details** to see each filter, or **Stop**. `--yes` skips the question; outside a terminal, as in scripts, it never asks.

`--delete` also removes filters you made in Proton Mail itself. It refuses to run if the folder has no `.sieve` files. Deletes are applied first, so a rename works even on Proton's free plan, which allows one active filter.

### 3. Show the filters on Proton Mail

```bash
proton-filter-cli filter current
```

### 4. Lint filters offline

```bash
proton-filter-cli filter lint --filters-dir ./filters
```

```
filters/bills.sieve:3:3: missing require "fileinto"
filters/spam.sieve:1:9: extension "envelope" is not supported by Proton Mail
```

`filter lint` needs no login and sends nothing over the network. For each file it:

1. Parses it, and reports errors as `file:line:col`.
2. Allows only the extensions Proton Mail supports, and rejects any other `require`, including ones that are standard Sieve but not supported by Proton, such as `envelope`, `body`, `copy` or `reject`.
3. Loads it in [go-sieve](https://github.com/foxcpp/go-sieve)'s interpreter, which catches unknown commands, wrong arguments and missing `require`s. Scripts that use `spamtest` or `include` skip this step, since go-sieve doesn't support them, and get a note saying so.

It exits non-zero if any file fails. `filter sync`, dry runs included, runs the same lint before it logs in, so a broken script never uses up a token. go-sieve accepts some invalid scripts, so Proton's own check still runs before anything changes. If lint ever rejects a script that Proton accepts, `filter sync --skip-lint` skips it.

### Profiles

Every command takes `--profile <name>`, `filter lint` included, though it doesn't use it. Without it, the profile is `default`. Each profile is its own keyring entry, so a second account, such as one for testing, can never be mixed up with your real one:

```bash
proton-filter-cli login --profile test
proton-filter-cli filter sync --profile test --dry-run --filters-dir ./filters
```

A profile is chosen only by the flag, never by an environment variable, so a missing variable can't switch accounts. Because every command accepts it, a hook can require `--profile test` for anything an agent runs.

### Credentials file

Where there is no keyring, or when you want one, keep sessions in a JSON file instead: pass `--credentials-file <path>` or set `PROTON_CREDENTIALS_FILE`. The file holds one entry per profile and is written with mode `0600`. It is used only when you ask for it, never as a fallback.

### What the keyring protects against

On macOS, the keyring library writes items with `/usr/bin/security`, so any process running as you can read them with `security find-generic-password -w`. The keyring keeps the token out of files on disk, in backups and in repositories. It does not protect it from programs you run, including coding agents. Keep agents away from your real account with their own controls, such as Claude Code deny rules for `login`, `filter sync` and the `security` command.

## Environment variables

| Variable | Used by | Description |
|---|---|---|
| `PROTON_USERNAME` | `login --password` | Proton account username (prompted if unset) |
| `PROTON_PASSWORD` | `login --password` | Proton account password (prompted if unset) |
| `PROTON_CREDENTIALS_FILE` | all | Keep sessions in this file instead of the keyring |
| `PROTON_UID` + `PROTON_ACCESS_TOKEN` | `filter sync`, `filter current` | A short-lived access token, for automated tests. Used as is: no profile is read, nothing is refreshed or saved, and it can't be combined with `--profile` |

> The CLI never prints credentials.

## Use as a Go library

The packages under `pkg/` are importable from any Go project:

```go
import (
    "github.com/johnforeland/proton-filter-cli/pkg/api"
    "github.com/johnforeland/proton-filter-cli/pkg/auth"
    "github.com/johnforeland/proton-filter-cli/pkg/sieve"
    "github.com/johnforeland/proton-filter-cli/pkg/syncer"
)
```

### Example: programmatic sync

```go
package main

import (
    "fmt"
    "log"

    "github.com/johnforeland/proton-filter-cli/pkg/api"
    "github.com/johnforeland/proton-filter-cli/pkg/auth"
    "github.com/johnforeland/proton-filter-cli/pkg/sieve"
    "github.com/johnforeland/proton-filter-cli/pkg/syncer"
)

func main() {
    // Refresh tokens to get an access token.
    accessToken, newRefresh, err := auth.RefreshTokens(
        api.DefaultAPIBase, "your-uid", "your-refresh-token",
    )
    if err != nil {
        log.Fatal(err)
    }

    // Create a scoped API client.
    client := api.New(api.DefaultAPIBase, "your-uid", accessToken, nil)

    // Load local .sieve files.
    local, err := sieve.LoadDir("./filters")
    if err != nil {
        log.Fatal(err)
    }

    // Reconcile local vs remote (dry-run).
    result, err := syncer.Sync(local, client, syncer.Options{DryRun: true})
    if err != nil {
        log.Fatal(err)
    }

    for _, c := range result.Changes {
        fmt.Printf("%s  %s\n", c.Action, c.Name)
    }
    _ = newRefresh // store this for the next run
}
```

### Available packages

| Package | Description |
|---|---|
| `pkg/api` | HTTP client scoped to `/mail/v4/filters` — list, create, update, delete, validate |
| `pkg/auth` | SRP login, two-factor codes and token refresh |
| `pkg/credentials` | Session storage per profile: system keyring, or a JSON file |
| `pkg/sieve` | Load `.sieve` files from a directory, and check them offline |
| `pkg/syncer` | Reconciliation engine — diffs local vs remote and applies changes |

## Sieve support

Proton Mail supports Sieve version 2 with these extensions: `fileinto`, `imap4flags`, `environment`, `variables`, `relational`, `comparator-i;ascii-numeric`, `spamtest` and `include` (for `return`, as in Proton's own generated filters). `filter lint` and `filter sync` reject any other `require`.

See [examples/example.sieve](examples/example.sieve) for a sample filter.

## Security model

Proton Mail does not offer OAuth scopes or limited-scope API tokens. Any authenticated session has broad account access.

This tool mitigates the risk in two ways:

1. **Application-level scope enforcement** — `api.Client` only exposes five methods: `ListFilters`, `CreateFilter`, `UpdateFilter`, `DeleteFilter`, `ValidateSieve`. There is no code path that reads mail, accesses contacts, calendar, Drive, or performs any other operation.
2. **No password stored** — only a session (account ID and refresh token) is kept, in the system keyring. Revoke it by logging out the session at [account.proton.me/security](https://account.proton.me/security).

For maximum isolation, consider using a dedicated Proton account used solely for filter management.

> **Note:** `login` supports 2FA with an authenticator app. Accounts that only allow security keys are not supported.

## Contributing

### Setup

After cloning, run once to install local git hooks:

```bash
make setup
```

The `pre-push` hook also gives CI a token for a Proton test account (no 2FA), so pull requests can test against it. Put its login, and nothing else, in a gitignored `.env`:

```bash
PROTON_TEST_USERNAME=...
PROTON_TEST_PASSWORD=...
```

On push, the hook refreshes the test session, which it keeps in the `test` keyring profile and never in `default` (logging in only when it has expired). It saves the new refresh token there and sets two repository secrets with `gh`: `PROTON_TEST_UID` and a short-lived `PROTON_TEST_ACCESS_TOKEN`. CI has three jobs: **Build** (build, vet, govulncheck), **Test** (offline tests) and **Integration**, which runs only on your own pull requests, not Dependabot's or forks'. Integration runs `cmd/proton-filter-cli/live_test.go` on the test account, which must be used only for this. It sets up each situation sync can meet and checks that a dry run plans the right change, sends no write request (a guard refuses them before they leave) and leaves every filter exactly as it was. Then it creates, updates and deletes a filter for real. With a fresh token, GitHub's runners don't log in, which is where Proton asks for a CAPTCHA. If the token has expired (say, when you re-run CI later), they fall back to logging in with the `PROTON_TEST_USERNAME` and `PROTON_TEST_PASSWORD` repository secrets, which may meet a CAPTCHA. If Proton asks your own login for a CAPTCHA, the hook prints a link: solve it in the browser and press Enter. The refresh token never leaves your machine. Without `.env`, the hook and CI skip this. Run it by hand with `make test-session`.

### Branch naming

All branches must follow one of these patterns:

| Pattern | Version bump | Example |
|---|---|---|
| `feature/<description>` | minor (`0.x.0`) | `feature/add-login` |
| `bug/<description>` | patch (`0.0.x`) | `bug/fix-token-refresh` |
| `breaking/<description>` | major (`x.0.0`) | `breaking/remove-v1-api` |

The local `pre-push` hook and CI both reject branches that don't match. Direct pushes to `main` are allowed and produce a **patch** bump.

### PR titles

When you open a PR, the title is automatically set to `[feature] add login`, `[bug] fix token refresh`, etc., based on the branch name. You can edit it before merging.

### Releases

Releases are fully automated. When a commit lands on `main` (via merge, squash, or direct push):

1. CI must pass.
2. The commit's subject line is inspected for `[breaking]`, `[feature]` or `[bug]` (the PR title, for squash merges), and for the branch name in merge commits.
3. The appropriate semver component is bumped from the latest git tag.
4. A new tag is created and [GoReleaser](https://goreleaser.com/) publishes binaries.

No manual tagging required.

## Running tests

```bash
go test ./...
```

All tests are unit tests using Go's `testing` package and `net/http/httptest` for HTTP mocking. No network access required.

## Project structure

```
cmd/proton-filter-cli/
  main.go                     CLI entry point (login / sync / list)
pkg/
  api/
    client.go                 HTTP client — filter endpoints only
    filters.go                list / create / update / delete / validate
    filters_test.go
  auth/
    srp.go                    SRP login via go-srp (ProtonMail official library)
    session.go                Token refresh (POST /auth/v4/refresh)
    session_test.go
  sieve/
    loader.go                 Walk directory and load *.sieve files
    loader_test.go
  syncer/
    syncer.go                 Diff logic — create / update / delete / skip
    syncer_test.go
examples/
  example.sieve               Sample filter file
.goreleaser.yml               Release configuration
```

## License

MIT
