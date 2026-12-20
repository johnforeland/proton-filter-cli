# proton-filter

[![CI](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/johnforeland/proton-filter-cli)](https://github.com/johnforeland/proton-filter-cli/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/johnforeland/proton-filter-cli.svg)](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Keep your [Proton Mail](https://proton.me/mail) filters as [Sieve](https://www.rfc-editor.org/rfc/rfc5228) files in a folder, and sync them in either direction.

```console
$ proton-filter sync --from local --to proton
Sync local → Proton

  [x] Create 5 rules
  [x] Update 2 rules
  [ ] Delete 2 rules that only exist in Proton

  Go to confirmation
  Verify with a dry-run

  View details
> Cancel
```

- One `.sieve` file per filter; the file name is the filter's name.
- Every change is shown and asked about first, and each side is backed up before it changes.
- Filters are linted offline before anything is sent.
- Sign in with a QR code; sessions live in your system keyring.

## Install

```bash
brew install johnforeland/tap/proton-filter
```

or

```bash
curl -fsSL https://raw.githubusercontent.com/johnforeland/proton-filter-cli/main/scripts/install.sh | sh
```

or `go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter@latest`, or a binary from the [releases page](https://github.com/johnforeland/proton-filter-cli/releases). Building needs Go 1.26.3 or newer.

## Quick start

```bash
proton-filter init                                  # where your .sieve files and backups live
proton-filter login                                 # scan the QR code with the Proton app
proton-filter copy --from proton --to local --all   # copy your existing filters to files
proton-filter list                                  # compare Proton with the files
proton-filter sync --from local --to proton         # make Proton match the files
```

Run `proton-filter` with no arguments for a menu; each entry is a command that is printed before it runs. `proton-filter <command> --help` shows every flag.

## Commands

| Command | Description |
|---|---|
| `login` | Sign in with a QR code, or with `--password` |
| `lint` | Check local filters offline |
| `list` | Compare the filters on Proton with local ones |
| `copy` | Copy chosen filters between local files and Proton |
| `delete` | Delete chosen filters locally, on Proton, or both |
| `restore` | Make a side match one of its backups again |
| `sync` | Make one side match the other: `--from local --to proton`, or the opposite |
| `settings` | Show or change where filters and backups are kept |
| `init` | Choose where filters and backups are stored |
| `update` | Install the newest release |

Outside a terminal, nothing changes without `--no-confirm`. `sync` also takes `--dry-run`, `--no-create`, `--no-update` and `--no-delete`. Syncing to Proton deletes filters made in Proton itself unless you pass `--no-delete`.

## Backups

`sync`, `copy`, `delete` and `restore` first back up each side they change, to `<profile folder>/backups/<local|proton>/<utc time>/`: every filter on that side, plus an `event.json` saying what ran and what changed. `restore` lists them. `backups-kept` (default 10) limits how many are kept per side.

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

Proton has no scoped API tokens, so any session can reach the whole account. This tool limits what it does instead: its API client only touches filters, your password is never stored, the saved refresh token is replaced on every use, and credentials are never printed. Revoke the session any time under [Security settings](https://account.proton.me/u/0/mail/security).

Any program running as you can read the keyring. Give coding agents and scripts a separate profile on a test account.

The install script and `update` check downloads against the release's checksums. Set `PROTON_FILTER_VERIFY=1` when installing to also verify the checksums file's signature with `gh attestation verify`.

## Go library

The same packages are importable: [`pkg/api`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/api), [`pkg/auth`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/auth), [`pkg/credentials`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/credentials), [`pkg/sieve`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/sieve) and [`pkg/syncer`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/syncer).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Not affiliated with or endorsed by Proton AG.
