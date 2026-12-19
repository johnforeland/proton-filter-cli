# proton-filter-cli

A CLI tool and Go library for syncing local [Sieve](https://www.rfc-editor.org/rfc/rfc5228) filter files to [Proton Mail](https://proton.me). Add, edit, or delete a `.sieve` file and run one command to apply the changes.

## How it works

On every sync the tool:
1. Fetches all existing filters from the Proton API.
2. Walks a local directory for `*.sieve` files.
3. Computes a diff by matching **filename (without `.sieve`) ↔ filter name**:
   - File exists locally, not on server → **create**
   - File exists on server, not locally → **keep**, or **delete** with `--delete`
   - File exists in both with different content → **update**
   - File exists in both with identical content → **skip** (no API call)

Before changing anything, it asks Proton to check every new or changed script, and stops if one is invalid. Disabled filters stay disabled when their script changes.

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

### 1. Login (one-time setup)

```bash
proton-filter-cli login
```

You will be prompted for your Proton username, your password (not echoed) and, if your account uses 2FA, a code from your authenticator app. Security keys are not supported. On success the tokens are written to a credentials file with permissions `0600`:

- macOS: `~/Library/Application Support/proton-filter-cli/credentials.json`
- Linux: `$XDG_CONFIG_HOME/proton-filter-cli/credentials.json`, or `~/.config/...` if unset

```
Login successful.
Credentials saved to /Users/you/Library/Application Support/proton-filter-cli/credentials.json
Subsequent sync / list calls will use this file automatically.
```

> Proton rotates the refresh token on every use. The CLI rewrites the file after each refresh so local runs keep working indefinitely without reauthenticating.

> For non-interactive use without 2FA, set the `PROTON_USERNAME` and `PROTON_PASSWORD` environment variables.

### 2. Sync filters

```bash
# Preview changes (no mutations):
proton-filter-cli sync --dry-run --filters-dir ./filters

# Apply changes:
proton-filter-cli sync --filters-dir ./filters

# Also delete server filters that have no local file:
proton-filter-cli sync --delete --filters-dir ./filters
```

`--delete` also removes filters you made in Proton Mail itself. It refuses to run if the folder has no `.sieve` files. Deletes are applied first, so a rename works even on Proton's free plan, which allows one active filter.

### 3. List server-side filters

```bash
proton-filter-cli list
```

### 4. Create a session for GitHub Actions

```bash
proton-filter-cli login --print-secrets
```

This logs in, prints two `gh secret set` commands and saves nothing on your machine. Refresh tokens work only once, so CI needs a session of its own. Run the two commands in the repository that syncs your filters. They contain secrets, so don't share the output.

> Requires the [GitHub CLI](https://cli.github.com/) (`gh`) to be installed and authenticated.

### Token rotation

Proton rotates the refresh token on every use. The CLI always persists rotated tokens to the credentials cache file (see [Login](#1-login-one-time-setup) for its location), regardless of the original auth source. This means:

- **First run with env-var tokens**: the CLI refreshes the token and saves the new pair to the cache. Subsequent runs use the cache automatically.
- **First run with username + password**: the CLI does an SRP login and saves the session to the cache. No further logins needed.
- **Subsequent runs**: the CLI uses the cache. Env vars are only tried if the cache is missing or expired.

## Environment variables

`sync` and `list` resolve authentication as a cascade — each source is tried in order, and failures fall through to the next:

1. Credentials cache file — written by `login` or any previous successful auth; auto-updated on every token refresh
2. `PROTON_UID` + `PROTON_REFRESH_TOKEN` — env vars; on success the rotated token is saved to the cache for future runs
3. `PROTON_USERNAME` + `PROTON_PASSWORD` — SRP login; session is saved to the cache automatically. Not possible for accounts with 2FA

| Variable | Used by | Description |
|---|---|---|
| `PROTON_UID` | `sync`, `list` | User ID (paired with `PROTON_REFRESH_TOKEN`) |
| `PROTON_REFRESH_TOKEN` | `sync`, `list` | Refresh token (paired with `PROTON_UID`) |
| `PROTON_ACCESS_TOKEN` | `sync`, `list` | Short-lived access token (paired with `PROTON_UID`), used as is and never refreshed or saved. Tried first; if Proton rejects it, the other sources are tried |
| `PROTON_USERNAME` | `login`, `sync`, `list` | Proton account username (prompted by `login` if unset) |
| `PROTON_PASSWORD` | `login`, `sync`, `list` | Proton account password (prompted by `login` if unset) |
| `PROTON_CREDENTIALS_FILE` | all | Override the credentials file path |

> The CLI never prints credentials, except when you ask for them with `login --print-secrets`. Otherwise tokens live only in the credentials file (mode `0600`) and in memory.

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
| `pkg/credentials` | Load/save persistent session tokens to a local file |
| `pkg/sieve` | Load `.sieve` files from a directory |
| `pkg/syncer` | Reconciliation engine — diffs local vs remote and applies changes |

## GitHub Action

This repository is also a reusable GitHub Action. It installs the CLI, logs in and runs the requested command.

### With 2FA: token-based auth (private repositories only)

Run `proton-filter-cli login --print-secrets` and set the two secrets it prints, then:

```yaml
concurrency: proton-sync # refresh tokens work only once, so never run two at a time

steps:
  - uses: johnforeland/proton-filter-cli@v0.1.0
    with:
      proton-uid: ${{ secrets.PROTON_UID }}
      proton-refresh-token: ${{ secrets.PROTON_REFRESH_TOKEN }}
      cache-credentials: true
      filters-dir: ./filters
```

Each run saves the rotated token in the Actions cache for the next one. GitHub removes caches that go unused for 7 days. If that happens or the session expires, the run fails: run `login --print-secrets` again and update both secrets.

### Without 2FA: username and password

```yaml
- uses: johnforeland/proton-filter-cli@v0.1.0
  with:
    proton-username: ${{ secrets.PROTON_USERNAME }}
    proton-password: ${{ secrets.PROTON_PASSWORD }}
    filters-dir: ./filters
```

### Action inputs

| Input | Default | Description |
|---|---|---|
| `command` | `sync` | CLI command: `sync` or `list` |
| `filters-dir` | `./filters` | Directory containing `.sieve` files |
| `dry-run` | `false` | Preview changes without applying |
| `delete` | `false` | Delete server filters that have no local file |
| `cache-credentials` | `false` | Keep the rotated token in the Actions cache. Refused in public repositories |
| `proton-uid` | | Proton UID (paired with `proton-refresh-token`) |
| `proton-refresh-token` | | Proton refresh token (needs `cache-credentials`) |
| `proton-access-token` | | Short-lived access token (paired with `proton-uid`); never refreshed or cached. For CI tests |
| `proton-username` | | Proton username (not for accounts with 2FA) |
| `proton-password` | | Proton password (not for accounts with 2FA) |

### Security

- The ref in `uses:` decides both the action and the CLI, which is built from that same commit. Pin a release tag such as `@v0.1.0`, or for the strictest pin a full commit SHA (`@<sha> # v0.1.0`), rather than `@main`.
- The refresh token gives full access to your Proton account, and pull requests from forks can read a public repository's cache. The action therefore refuses `cache-credentials` unless the repository is private.
- In a private repository, anyone who can run workflows can read the cache.
- Secret inputs and cached tokens are masked in logs.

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
      - uses: actions/checkout@v7
      - uses: johnforeland/proton-filter-cli@v0.1.0
        with:
          proton-username: ${{ secrets.PROTON_USERNAME }}
          proton-password: ${{ secrets.PROTON_PASSWORD }}
```

The action handles Go installation, token rotation, and caching automatically.

### Alternative: direct `go install`

If you prefer not to use the action, install the CLI manually and pass credentials via env vars:

```yaml
steps:
  - uses: actions/checkout@v7

  - uses: actions/setup-go@v7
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
2. **No password needed in CI** — private repositories can use a `UID` + `RefreshToken` pair instead of your password. They can be revoked by logging out all sessions from [account.proton.me/security](https://account.proton.me/security).

For maximum isolation, consider using a dedicated Proton account used solely for filter management.

> **Note:** `login` supports 2FA with an authenticator app. Accounts that only allow security keys are not supported.

## Contributing

### Setup

After cloning, run once to install local git hooks:

```bash
make setup
```

The `pre-push` hook also gives CI a token for a Proton test account (no 2FA), so pull requests can dry-run `./examples` against it. Put its login in a gitignored `.env`:

```bash
PROTON_TEST_USERNAME=...
PROTON_TEST_PASSWORD=...
```

On push, the hook refreshes that test session (logging in only when it has expired), saves the new refresh token back to `.env`, and sets two repository secrets with `gh`: `PROTON_TEST_UID` and a short-lived `PROTON_TEST_ACCESS_TOKEN`. CI has three jobs: **Build** (build, vet, govulncheck), **Test** (offline tests) and **Integration**, which runs only on your own pull requests, not Dependabot's or forks'. Integration dry-runs the action with that token, then runs `cmd/proton-filter-cli/live_test.go` on the test account, which must be used only for this. It sets up each situation sync can meet and checks that a dry run plans the right change, sends no write request (a guard refuses them before they leave) and leaves every filter exactly as it was. Then it creates, updates and deletes a filter for real. With a fresh token, GitHub's runners don't log in, which is where Proton asks for a CAPTCHA. If the token has expired (say, when you re-run CI later), they fall back to logging in with the `PROTON_TEST_USERNAME` and `PROTON_TEST_PASSWORD` repository secrets, which may meet a CAPTCHA. If Proton asks your own login for a CAPTCHA, the hook prints a link: solve it in the browser and press Enter. `login` does the same. The refresh token never leaves your machine. Without `.env`, the hook and CI skip this. Run it by hand with `make test-session`.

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
