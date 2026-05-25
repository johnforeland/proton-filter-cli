# proton-filter-cli

A CLI tool and Go library for syncing local [Sieve](https://www.rfc-editor.org/rfc/rfc5228) filter files to [Proton Mail](https://proton.me). Add, edit, or delete a `.sieve` file and run one command to apply the changes.

## How it works

On every sync the tool:
1. Fetches all existing filters from the Proton API.
2. Walks a local directory for `*.sieve` files.
3. Computes a diff by matching **filename (without `.sieve`) ↔ filter name**:
   - File exists locally, not on server → **create**
   - File exists on server, not locally → **delete**
   - File exists in both with different content → **update**
   - File exists in both with identical content → **skip** (no API call)

> Renaming a file is treated as a delete + create.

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

- Go 1.21 or newer
- A Proton Mail account (paid plan recommended — free accounts are limited to 1 filter)

## CLI usage

### 1. Login (one-time setup)

```bash
proton-filter-cli login
```

You will be prompted for your Proton username and password. The password is not echoed to the terminal. On success the tokens are written to a credentials file (default: `$XDG_CONFIG_HOME/proton-filter-cli/credentials.json`, permissions `0600`):

```
Login successful.
Credentials saved to /Users/you/.config/proton-filter-cli/credentials.json
Subsequent sync / list calls will use this file automatically.
```

> Proton rotates the refresh token on every use. The CLI rewrites the file after each refresh so local runs keep working indefinitely without reauthenticating.

> For non-interactive use, set `PROTON_USERNAME` and `PROTON_PASSWORD` environment variables.

### 2. Sync filters

```bash
# Preview changes (no mutations):
proton-filter-cli sync --dry-run --filters-dir ./filters

# Apply changes:
proton-filter-cli sync --filters-dir ./filters
```

### 3. List server-side filters

```bash
proton-filter-cli list
```

### 4. Update GitHub Actions secrets with `gh`

After logging in, the CLI prints ready-to-paste `gh` commands to update your repository secrets:

```bash
proton-filter-cli login
# Login successful.
# Credentials saved to /Users/you/.config/proton-filter-cli/credentials.json
#
# To update GitHub Actions secrets for the current repo, run:
gh secret set PROTON_UID --body "<uid>"
gh secret set PROTON_REFRESH_TOKEN --body "<token>"
```

Copy and run the two `gh secret set` lines to push the fresh tokens straight into your repo's secrets — no manual copy-paste from the credentials file needed.

> Requires the [GitHub CLI](https://cli.github.com/) (`gh`) to be installed and authenticated.

### Token rotation

Proton rotates the refresh token on every use. The CLI always persists rotated tokens to the credentials cache file (default: `$XDG_CONFIG_HOME/proton-filter-cli/credentials.json`), regardless of the original auth source. This means:

- **First run with env-var tokens**: the CLI refreshes the token and saves the new pair to the cache. Subsequent runs use the cache automatically.
- **First run with username + password**: the CLI does an SRP login and saves the session to the cache. No further logins needed.
- **Subsequent runs**: the CLI uses the cache. Env vars are only tried if the cache is missing or expired.

## Environment variables

`sync` and `list` resolve authentication as a cascade — each source is tried in order, and failures fall through to the next:

1. Credentials cache file — written by `login` or any previous successful auth; auto-updated on every token refresh
2. `PROTON_UID` + `PROTON_REFRESH_TOKEN` — env vars; on success the rotated token is saved to the cache for future runs
3. `PROTON_USERNAME` + `PROTON_PASSWORD` — SRP login; session is saved to the cache automatically

| Variable | Used by | Description |
|---|---|---|
| `PROTON_UID` | `sync`, `list` | User ID (paired with `PROTON_REFRESH_TOKEN`) |
| `PROTON_REFRESH_TOKEN` | `sync`, `list` | Refresh token (paired with `PROTON_UID`) |
| `PROTON_USERNAME` | `login`, `sync`, `list` | Proton account username (prompted by `login` if unset) |
| `PROTON_PASSWORD` | `login`, `sync`, `list` | Proton account password (prompted by `login` if unset) |
| `PROTON_CREDENTIALS_FILE` | all | Override credentials file path (default: `$XDG_CONFIG_HOME/proton-filter-cli/credentials.json`) |
| `PROTON_API_BASE` | all | Override API base URL (optional) |

> The CLI never writes credentials to stdout or stderr. Tokens live only in the credentials file (mode `0600`) and in memory.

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
    result, err := syncer.Sync(local, client, true)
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
| `pkg/auth` | SRP login and token refresh |
| `pkg/credentials` | Load/save persistent session tokens to a local file |
| `pkg/sieve` | Load `.sieve` files from a directory |
| `pkg/syncer` | Reconciliation engine — diffs local vs remote and applies changes |

## GitHub Action

This repository is also a reusable GitHub Action. It installs the CLI, handles authentication with automatic token rotation via `actions/cache`, and runs the requested command.

### Quick start

```yaml
- uses: johnforeland/proton-filter-cli@main
  with:
    proton-username: ${{ secrets.PROTON_USERNAME }}
    proton-password: ${{ secrets.PROTON_PASSWORD }}
    filters-dir: ./filters
```

### Auth with cached token rotation

For faster runs (no SRP round-trip), provide UID + refresh token. The action caches the rotated token between runs so subsequent invocations don't need the original secret:

```yaml
- uses: johnforeland/proton-filter-cli@main
  with:
    # Tokens seed the cache on the first run; cached tokens are preferred afterwards.
    proton-uid: ${{ secrets.PROTON_UID }}
    proton-refresh-token: ${{ secrets.PROTON_REFRESH_TOKEN }}
    # Optional fallback if both cached and secret tokens expire:
    proton-username: ${{ secrets.PROTON_USERNAME }}
    proton-password: ${{ secrets.PROTON_PASSWORD }}
    filters-dir: ./filters
```

### Auth resolution order

The CLI handles the full auth cascade internally. The action simply passes all inputs as environment variables and lets the CLI try each source in order:

1. **Cached credentials** — restored from `actions/cache` (from a previous run)
2. **Secret tokens** — `PROTON_UID` + `PROTON_REFRESH_TOKEN` env vars
3. **Username + password** — `PROTON_USERNAME` + `PROTON_PASSWORD` env vars (SRP login)

On every successful auth the rotated token is saved to the cache file, so the next run starts at tier 1. If the cache expires (GitHub evicts after 7 days of inactivity), the CLI falls through to tier 2 or 3 automatically.

### Action inputs

| Input | Required | Default | Description |
|---|---|---|---|
| `command` | no | `sync` | CLI command: `sync` or `list` |
| `filters-dir` | no | `./filters` | Directory containing `.sieve` files |
| `dry-run` | no | `false` | Preview changes without applying |
| `proton-uid` | no | | Proton UID (paired with `proton-refresh-token`) |
| `proton-refresh-token` | no | | Proton refresh token (paired with `proton-uid`) |
| `proton-username` | no | | Proton username (SRP fallback) |
| `proton-password` | no | | Proton password (SRP fallback) |
| `version` | no | `latest` | CLI version to install (Go module version) |

### Security

- All secret inputs are masked via `::add-mask::` before any command runs
- Cached credentials are encrypted at rest by GitHub and scoped to the repository
- The CLI never prints tokens to stdout or stderr
- The credentials file in the cache uses `0600` permissions

## CI/CD

### Recommended: use the GitHub Action

```yaml
name: Sync Proton Filters

on:
  push:
    branches: [main]
    paths: ["filters/**"]
  workflow_dispatch:

jobs:
  sync:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@v4
      - uses: johnforeland/proton-filter-cli@main
        with:
          proton-username: ${{ secrets.PROTON_USERNAME }}
          proton-password: ${{ secrets.PROTON_PASSWORD }}
```

The action handles Go installation, token rotation, and caching automatically.

### Alternative: direct `go install`

If you prefer not to use the action, install the CLI manually and pass credentials via env vars:

```yaml
steps:
  - uses: actions/checkout@v4

  - uses: actions/setup-go@v5
    with:
      go-version: "1.26"

  - run: go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter-cli@latest

  - run: proton-filter-cli sync --filters-dir ./filters
    env:
      PROTON_USERNAME: ${{ secrets.PROTON_USERNAME }}
      PROTON_PASSWORD: ${{ secrets.PROTON_PASSWORD }}
```

> With direct `go install`, the CLI still persists rotated tokens to the credentials cache file. Set `PROTON_CREDENTIALS_FILE` to control where tokens are stored. If you only provide username + password, each run does an SRP login but caches the session for subsequent runs.

## Sieve support

Proton Mail supports Sieve version 2 with these extensions: `fileinto`, `imap4flags`, `environment`, `variables`, `relational`, `comparator-i;ascii-numeric`, and `spamtest`.

See [examples/example.sieve](examples/example.sieve) for a sample filter.

## Security model

Proton Mail does not offer OAuth scopes or limited-scope API tokens. Any authenticated session has broad account access.

This tool mitigates the risk in two ways:

1. **Application-level scope enforcement** — `api.Client` only exposes five methods: `ListFilters`, `CreateFilter`, `UpdateFilter`, `DeleteFilter`, `ValidateSieve`. There is no code path that reads mail, accesses contacts, calendar, Drive, or performs any other operation.
2. **No password in CI** — tokens stored in CI are a `UID` + `RefreshToken` pair, not your password. They can be revoked by logging out all sessions from [account.proton.me/security](https://account.proton.me/security).

For maximum isolation, consider using a dedicated Proton account used solely for filter management.

> **Note:** 2FA (TOTP/U2F) is not currently supported by the `login` command. Use an account without 2FA, or disable 2FA before running `login`.

## Contributing

### Setup

After cloning, run once to install local git hooks:

```bash
make setup
```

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

1. The commit message is inspected for `[breaking]`, `[feature]`, or `[bug]`.
2. The appropriate semver component is bumped from the latest git tag.
3. A new tag is created and [GoReleaser](https://goreleaser.com/) publishes binaries.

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
