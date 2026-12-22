# proton-filter

[![CI](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/johnforeland/proton-filter-cli)](https://github.com/johnforeland/proton-filter-cli/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/johnforeland/proton-filter-cli.svg)](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Keep your [Proton Mail](https://proton.me/mail) filters as [Sieve](https://www.rfc-editor.org/rfc/rfc5228) files in a folder, and sync them in either direction.

<img src="docs/demo-sync.gif" width="800" alt="proton-filter sync --from local --to proton: the changes are listed, one diff is viewed, a dry run verifies them, and the sync is confirmed" />

- One `.sieve` file per filter; the file name is the filter's name.
- Every change is shown and asked about first, and each side is backed up before it changes.
- Filters are linted offline before anything is sent.
- Sign in with a QR code; sessions live in your system keyring.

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
go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter@latest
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

<img src="docs/demo-login.gif" width="800" alt="proton-filter login: a QR code is shown, and the session is saved once a signed-in Proton app approves it" />

| `copy` | `delete` |
|---|---|
| <img src="docs/demo-copy.gif" width="400" alt="proton-filter copy: a diff is viewed side by side, a filter is ticked for Proton, and the copy is confirmed" /> | <img src="docs/demo-delete.gif" width="400" alt="proton-filter delete: two filters that only exist on Proton are ticked, and the delete is confirmed" /> |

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

<img src="docs/demo-run.gif" width="800" alt="proton-filter run: All filters is ticked and the run on every email in every existing folder is confirmed" />

## Status and order

A `filters.json` beside the `.sieve` files holds which filters are disabled and the order they run in:

```json
{
  "order": ["vip-sender", "newsletters"],
  "disabled": ["newsletters"]
}
```

- `sync --to local` writes it.
- `sync --to proton` enables, disables and orders filters as it says. Filters not in `order` go last. Without the file, status and order are left alone.
- `copy` carries a filter's status, not the order.

With no local filters, `sync --to proton` deletes every filter on Proton. It asks first; with `--no-confirm` it also needs `--allow-empty`.

## Drift

`list --exit-code` and `sync --dry-run --exit-code` exit with 0 when the sides match, 2 when they differ and 1 on an error. `--diff` prints the differences.

## Backups

`sync`, `copy` and `delete` will make a backup before any change. Run `backup` to list them and open one in Finder or Explorer, then copy back the filters you want, with `filters.json` to keep their status and order. Default is 10 backups stored.

`copy` and `sync` read linked `.sieve` and `filters.json` files, but don't write through a symbolic link.

## Profiles and settings

Every command takes `--profile <name>` (default `default`); each profile has its own session, filters, backups and `settings.json`. A profile is never chosen by an environment variable.

| Setting | Default | Description |
|---|---|---|
| `filters-path` | `filters` in the profile's folder | Where the `.sieve` files are; `--filters-dir` overrides it |
| `backup-path` | `backups` in the profile's folder | Where backups are saved |
| `backups-kept` | `10` | Backups kept per side (at least 1) |

`init` picks the folder layout and never moves files.

## Environment

| Variable | Description |
|---|---|
| `PROTON_USERNAME`, `PROTON_PASSWORD` | With `login --password`: skip the prompts |
| `PROTON_CREDENTIALS_FILE` | Keep sessions in this `0600` JSON file instead of the keyring (same as `--credentials-file`) |
| `PROTON_UID`, `PROTON_ACCESS_TOKEN` | Use a short-lived token as is, without a saved session. For automated tests |

## Sieve support

Proton supports these extensions: `fileinto`, `imap4flags`, `environment`, `variables`, `relational`, `comparator-i;ascii-numeric`, `spamtest` and `include`. Any other `require` is rejected. See [examples/example.sieve](examples/example.sieve) and Proton's [Sieve filter guide](https://proton.me/support/sieve-advanced-custom-filters).

## Security

Proton has no scoped API tokens, so any session can reach the whole account. This tool limits what it does instead: its API client only touches filters, your password is never stored, the saved refresh token is replaced on every use, and credentials are never printed. Refresh tokens are stored in your OS Keychain, and any program running as you can read the keyring. `logout` ends a profile's session; you can also revoke it any time under [Security settings](https://account.proton.me/u/0/mail/security).

The install script and `update` check downloads against the release's checksums. Set `PROTON_FILTER_VERIFY=1` when installing to also verify the checksums file's signature with `gh attestation verify`.

## Go library

The same packages are importable: [`pkg/api`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/api), [`pkg/auth`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/auth), [`pkg/credentials`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/credentials), [`pkg/sieve`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/sieve) and [`pkg/syncer`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/syncer).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Not affiliated with or endorsed by Proton AG.
