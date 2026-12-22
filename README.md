# proton-filter

[![CI](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/johnforeland/proton-filter-cli)](https://github.com/johnforeland/proton-filter-cli/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/johnforeland/proton-filter-cli/v2.svg)](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Keep your [Proton Mail](https://proton.me/mail) filters as [Sieve](https://www.rfc-editor.org/rfc/rfc5228) files in a folder, and sync them in either direction.

<img src="docs/demo-sync.gif" width="800" alt="proton-filter sync --from local --to proton: the changes are listed, one diff is viewed, a dry run verifies them, and the sync is confirmed" />

- One `.sieve` file per filter
- Safe deployment with automatic backups before any change
- Filters are linted before anything is sent
- Sign in with a QR code and only keeping a refresh token, safely stored in system keyring.

## Installation

#### Brew 

```bash
brew install johnforeland/tap/proton-filter
```

#### sh

```bash
curl -fsSL https://raw.githubusercontent.com/johnforeland/proton-filter-cli/main/scripts/install.sh | sh
```

#### go

```bash
go install github.com/johnforeland/proton-filter-cli/v2/cmd/proton-filter@latest
```

#### Binary

Download and install a binary from [releases page](https://github.com/johnforeland/proton-filter-cli/releases).

## Quick start

```bash
proton-filter                                       # interactive menu
proton-filter init                                  # where your .sieve files and backups live
proton-filter login                                 # scan the QR code with the Proton app
proton-filter copy --from proton --to local --all   # copy your existing filters to files
proton-filter list                                  # compare Proton with the files
proton-filter sync --from local --to proton         # make Proton match the files
```

## Commands

| Command | Description |
|---|---|
| `login` | Sign in with a QR code, or with `--password` |
| `logout` | End the session on Proton and delete it from this machine |
| `lint` | Check local filters offline |
| `list` | Compare the filters on Proton with local ones |
| `copy` | Copy chosen filters between local files and Proton |
| `delete` | Delete chosen filters locally, on Proton, or both |
| `rename` | Rename a filter locally and on Proton |
| `run` | Run filters on Proton on every email in every existing folder |
| `backup` | Show the backups of each side; choose one to open its folder |
| `sync` | Make one side match the other: `--from local --to proton`, or the opposite |
| `settings` | Show or change where filters and backups are kept |
| `init` | Choose where filters and backups are stored |
| `update` | Install the newest release |

### Sync

<img src="docs/demo-run.gif" width="800" alt="proton-filter run: All filters is ticked and the run on every email in every existing folder is confirmed" />

### Login

<img src="docs/demo-login.gif" width="800" alt="proton-filter login: a QR code is shown, and the session is saved once a signed-in Proton app approves it" />

### Copy

<img src="docs/demo-copy.gif" alt="proton-filter copy: a diff is viewed side by side, a filter is ticked for Proton, and the copy is confirmed" />

### Delete

<img src="docs/demo-delete.gif" alt="proton-filter delete: two filters that only exist on Proton are ticked, and the delete is confirmed" />

## Syncing and filter order

- `sync --to local` sync all Proton filters to local files (1-to-1 copy).
- `sync --to proton` sync all local filters to Proton (1-to-1 copy).
- `copy` carries a filter's status, not the order.

A `filters.json` beside the `.sieve` files holds which filters are disabled and the order they run in. See [examples](/examples).

## Profiles and settings

| Setting | Default | Description |
|---|---|---|
| `filters-path` | `filters` in the profile's folder | Where the `.sieve` files are; `--filters-dir` overrides it |
| `backup-path` | `backups` in the profile's folder | Where backups are saved |
| `backups-kept` | `10` | Backups kept per side (at least 1) |

## Environment Variables

| Variable | Description |
|---|---|
| `PROTON_USERNAME`, `PROTON_PASSWORD` | With `login --password`: skip the prompts |
| `PROTON_CREDENTIALS_FILE` | Keep sessions in this `0600` JSON file instead of the keyring (same as `--credentials-file`) |
| `PROTON_UID`, `PROTON_ACCESS_TOKEN` | Use a short-lived token as is, without a saved session. For automated tests |

## Security

Proton has no scoped API tokens, so a session can reach the whole account. This tool only touches filters and never stores your password. The refresh token is kept in your system keyring, which any program running as you can read. End a session with `logout` or under [Security settings](https://account.proton.me/u/0/mail/security).

The install script and `update` verify checksums. Set `PROTON_FILTER_VERIFY=1` when installing to also verify their signature.

## Go library

The same packages are importable: [`pkg/api`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2/pkg/api), [`pkg/auth`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2/pkg/auth), [`pkg/credentials`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2/pkg/credentials), [`pkg/sieve`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2/pkg/sieve) and [`pkg/syncer`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/v2/pkg/syncer).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Not affiliated with or endorsed by Proton AG.
