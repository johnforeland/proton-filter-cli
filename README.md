# proton-filter

[![CI](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/johnforeland/proton-filter-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/johnforeland/proton-filter-cli)](https://github.com/johnforeland/proton-filter-cli/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/johnforeland/proton-filter-cli.svg)](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Keep your [Proton Mail](https://proton.me/mail) filters as [Sieve](https://www.rfc-editor.org/rfc/rfc5228) files in a folder, and sync them in either direction.

```console
$ proton-filter sync cloud
Sync local → cloud

[x] Create 5 rules
[x] Update 2 rules
[ ] Delete 2 rules that only exist in cloud

> Go to confirmation
  View details
  Cancel
```

## Features

- **Filters as files**: one `.sieve` file per filter, versioned however you like.
- **Both directions**: push local files to Proton Mail, or pull Proton's filters into files.
- **See the difference**: compare both sides line by line before changing anything.
- **Safe changes**: every change is shown and asked about first.
- **Lint offline**: catches syntax errors and extensions Proton doesn't support, before anything is sent.
- **QR login**: scan a code with the Proton app. No password typed into the terminal.
- **Keyring storage**: sessions are kept in the macOS Keychain, Linux Secret Service or Windows Credential Manager.
- **Profiles**: keep several accounts apart with `--profile`.
- **Go library**: the same packages are importable from your own code.

## Installation

**Go**

```bash
go install github.com/johnforeland/proton-filter-cli/cmd/proton-filter@latest
```

**Prebuilt binaries** for macOS and Linux are on the [releases page](https://github.com/johnforeland/proton-filter-cli/releases).

**From source**

```bash
git clone https://github.com/johnforeland/proton-filter-cli
cd proton-filter-cli
make build
```

Building needs Go 1.26.3 or newer. You need a Proton Mail account; free accounts are limited to one filter.

> Before v1.2.0 the command was called `proton-filter-cli`. Saved sessions carry over.

## Quick start

```bash
proton-filter login          # scan the QR code with the Proton app
proton-filter fetch --all    # copy your existing filters into ./filters
proton-filter list           # compare Proton Mail with ./filters
proton-filter sync cloud     # make Proton Mail match ./filters
```

Run `proton-filter` with no arguments to pick a command from a menu instead. Every menu entry is a command you could type, and it's printed before it runs.

## Usage

```
proton-filter <command> [subcommand] [flags]
```

| Command | Description |
|---|---|
| `login` | Sign in with a QR code, or with `--password` |
| `lint` | Check local filters offline |
| `list` | Compare the filters on Proton Mail with local ones |
| `fetch` | Copy chosen filters from Proton Mail to local files |
| `sync cloud` | Make Proton Mail match the local files |
| `sync local` | Make the local files match Proton Mail |
| `settings` | Show or change where backups go and how many are kept |

Each file's name, without `.sieve`, is the filter's name in Proton Mail. Every command reads `./filters` unless you pass `--filters-dir <dir>`. `proton-filter <command> --help` shows every flag.

### Login

```bash
proton-filter login
```

`login` shows a QR code. In Proton Mail on your phone, open Settings, then **Sign in on another device**, and scan it. If you can't scan it, type the code printed under it. The code lasts 9 minutes. The new session appears in your account's session list like any other sign-in.

To sign in with a password instead:

```bash
proton-filter login --password
```

It asks for your username, password and, if you use one, a code from your authenticator app. If Proton asks for a CAPTCHA, it prints a link to solve it in a browser. Security keys are not supported.

### List

```console
$ proton-filter list
┌─────────────┬──────────┬────────────────┬───────┐
│ Name        │ Status   │ Local          │ Diff  │
├─────────────┼──────────┼────────────────┼───────┤
│ Newsletters │ enabled  │ differs        │ +2 -1 │
├─────────────┼──────────┼────────────────┼───────┤
│ Receipts    │ enabled  │ same           │       │
├─────────────┼──────────┼────────────────┼───────┤
│ Spam        │ disabled │ only on Proton │ +0 -6 │
├─────────────┼──────────┼────────────────┼───────┤
│ Travel      │ -        │ only local     │ +4 -0 │
└─────────────┴──────────┴────────────────┴───────┘
```

`+` counts lines only in the local file, `-` lines only on Proton Mail. `--diff` also prints those lines.

### Sync

```bash
proton-filter sync cloud   # make Proton Mail match the local files
proton-filter sync local   # make the local files match Proton Mail
```

A sync compares both sides, then lets you choose what to do:

```console
Sync local → cloud

[x] Create 5 rules
[x] Update 2 rules
[x] Delete 2 rules that only exist in cloud

  Go to confirmation
  View details
  Cancel
```

A kind of change with nothing to do can't be ticked. **View details** shows the rules in a table, with the number of lines that differ for each update. **Go to confirmation** sums it up and asks once more before anything changes.

Before a sync changes anything, it saves a backup of the side being changed: `<backup-path>/<profile>/<cloud|local>/<date-time>`. See [Settings](#settings).

From a script, or to skip the questions, untick kinds of change with flags and pass `--no-confirm`. Outside a terminal, nothing changes without it.

```bash
proton-filter sync cloud --dry-run                          # only show what would change
proton-filter sync cloud --no-delete --no-confirm           # create and update, never delete
proton-filter sync cloud --no-create --no-delete --no-confirm   # only update rules in both places
```

- `sync cloud` checks every script, offline and with Proton, before changing anything, and refuses to run on a folder with no `.sieve` files.
- It also deletes rules made in Proton Mail itself, unless you untick **Delete**. Use `fetch` first to keep them as files.
- `sync local` refuses to run when Proton Mail has no rules.
- Disabled rules stay disabled when their script changes.

### Fetch

`fetch` copies chosen rules from Proton Mail into files. With no names it shows a list to pick from; rules whose local file differs are red. Name them (`fetch Spam Travel`) or pass `--all` to skip the list. New files are written without asking; overwriting a file is shown first and asked once.

### Settings

```bash
proton-filter settings                       # show them, or choose one to change in a terminal
proton-filter settings backups-kept 20
proton-filter settings backup-path ~/proton-backups
```

| Setting | Default | Description |
|---|---|---|
| `backup-path` | the app's data folder, `backups` | Where backups are saved before each sync |
| `backups-kept` | `10` | How many to keep per profile and side; `0` turns backups off |

Settings are saved in `settings.json` in the app's data folder: `~/Library/Application Support/proton-filter` on macOS, `~/.config/proton-filter` on Linux.

### Lint

```console
$ proton-filter lint
filters/bills.sieve:3:3: missing require "fileinto"
filters/spam.sieve:1:9: extension "envelope" is not supported by Proton Mail
```

`lint` needs no login and uses no network. It reports parse errors as `file:line:col`, rejects extensions Proton doesn't support, and runs each script through [go-sieve](https://github.com/foxcpp/go-sieve) to catch unknown commands and missing `require`s. It exits non-zero if any file fails.

`sync cloud` runs the same lint first, then ask Proton to check every new or changed script before changing anything. If lint rejects a script that Proton accepts, `--skip-lint` skips the local check.

### Profiles

Every command takes `--profile <name>` (default: `default`). Each profile is a separate saved session, so a second account can't be mixed up with your main one:

```bash
proton-filter login --profile work
proton-filter sync cloud --profile work --filters-dir ./work-filters
```

A profile is chosen only by this flag, never by an environment variable.

## Configuration

| Variable | Used by | Description |
|---|---|---|
| `PROTON_USERNAME` | `login --password` | Username; asked for if unset |
| `PROTON_PASSWORD` | `login --password` | Password; asked for if unset |
| `PROTON_CREDENTIALS_FILE` | all | Store sessions in this JSON file instead of the keyring |
| `PROTON_UID`, `PROTON_ACCESS_TOKEN` | commands that reach Proton | Use this short-lived token as is, without a saved session. For automated tests |

`--credentials-file <path>` does the same as `PROTON_CREDENTIALS_FILE`. The file is written with mode `0600` and is used only when you ask for it, never as a fallback.

## Sieve support

Proton Mail supports these extensions: `fileinto`, `imap4flags`, `environment`, `variables`, `relational`, `comparator-i;ascii-numeric`, `spamtest` and `include`. Any other `require` is rejected. See [examples/example.sieve](examples/example.sieve) for a sample filter, and Proton's [Sieve filter guide](https://proton.me/support/sieve-advanced-custom-filters) for more.

## Security

Proton has no scoped API tokens: any session can reach the whole account. This tool limits what it does instead:

- The API client only lists, creates, updates, deletes and checks filters. There is no code that reads mail, contacts or anything else.
- Your password is never stored. Only a session (account ID and refresh token) is saved, and the token is replaced on every use. Revoke it any time under [Security settings](https://account.proton.me/u/0/mail/security) in your Proton account.
- Credentials are never printed.

The keyring keeps the session out of files, backups and repositories, but any program running as you can read it. If you use coding agents or scripts, give them a separate profile on a test account, and don't give them access to your main one.

## Go library

```bash
go get github.com/johnforeland/proton-filter-cli
```

| Package | Description |
|---|---|
| [`pkg/api`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/api) | Client for Proton's filter endpoints only |
| [`pkg/auth`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/auth) | Password and QR login, two-factor codes and token refresh |
| [`pkg/credentials`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/credentials) | Session storage per profile, in the keyring or a file |
| [`pkg/sieve`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/sieve) | Load `.sieve` files and lint them offline |
| [`pkg/syncer`](https://pkg.go.dev/github.com/johnforeland/proton-filter-cli/pkg/syncer) | Compare local and remote filters, and apply the changes |

<details>
<summary>Example: dry-run sync</summary>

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
	access, newRefresh, err := auth.RefreshTokens(api.DefaultAPIBase, "uid", "refresh-token")
	if err != nil {
		log.Fatal(err)
	}
	_ = newRefresh // refresh tokens are single-use: save this one for next time

	client := api.New(api.DefaultAPIBase, "uid", access, nil)
	local, err := sieve.LoadDir("./filters")
	if err != nil {
		log.Fatal(err)
	}
	result, err := syncer.Sync(local, client, syncer.Options{DryRun: true})
	if err != nil {
		log.Fatal(err)
	}
	for _, c := range result.Changes {
		fmt.Println(c.Action, c.Name)
	}
}
```

</details>

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)

This project is not affiliated with or endorsed by Proton AG.
