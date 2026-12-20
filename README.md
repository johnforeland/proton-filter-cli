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

## Features

- **Filters as files**: one `.sieve` file per filter, versioned however you like.
- **Both directions**: sync, copy or delete filters locally, on Proton Mail, or on both.
- **See the difference**: compare both sides line by line before changing anything.
- **Safe changes**: every change is shown and asked about first.
- **Lint offline**: catches syntax errors and extensions Proton doesn't support, before anything is sent.
- **QR login**: scan a code with the Proton app. No password typed into the terminal.
- **Keyring storage**: sessions are kept in the macOS Keychain, Linux Secret Service or Windows Credential Manager.
- **Profiles**: keep several accounts apart with `--profile`.
- **Go library**: the same packages are importable from your own code.

## Installation

**Homebrew**

```bash
brew install johnforeland/tap/proton-filter
```

**Install script** for macOS and Linux

```bash
curl -fsSL https://raw.githubusercontent.com/johnforeland/proton-filter-cli/main/scripts/install.sh | sh
```

It installs to `~/.local/bin` (`--install-dir <dir>` changes that, `--version <x.y.z>` picks a release) and checks the download against the release's checksums.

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

Then set it up:

```bash
proton-filter init
proton-filter login
```

`proton-filter update` installs the newest release; for a copy installed with Homebrew or Go it prints the command to run. `proton-filter version` shows the version.

Building needs Go 1.26.3 or newer. You need a Proton Mail account; free accounts are limited to one filter.

> Before v1.2.0 the command was called `proton-filter-cli`. Saved sessions carry over.

## Quick start

```bash
proton-filter init                                     # where your .sieve files and backups live
proton-filter login                                    # scan the QR code with the Proton app
proton-filter copy --from proton --to local --all      # copy your existing filters there
proton-filter list                                     # compare Proton Mail with the files
proton-filter sync --from local --to proton            # make Proton Mail match the files
```

Run `proton-filter` with no arguments to pick a command from a menu instead:

```
[sync]
  sync to proton    Sync local filters to Proton
  sync local        Sync local filters with Proton

[manage]
  copy              Copy filters
  delete            Delete filters
  restore           Restore filters from a backup

[verify]
  lint              Check local filters offline
  list              Compare the filters on Proton Mail with local ones

[general]
  login             Sign in and save the session
  settings          Show or change settings
  init              Choose where filters and backups are stored
  update            Update to the newest release
  profile           Switch profile (now: default)

  quit
```

Every entry is a command you could type, and it's printed before it runs.

## Usage

```
proton-filter <command> [subcommand] [flags]
```

| Command | Description |
|---|---|
| `login` | Sign in with a QR code, or with `--password` |
| `lint` | Check local filters offline |
| `list` | Compare the filters on Proton Mail with local ones |
| `copy` | Copy chosen filters between local files and Proton Mail |
| `delete` | Delete chosen filters locally, from Proton Mail, or both |
| `restore` | Make a side match one of its backups again |
| `sync` | Make one side match the other: `--from local --to proton`, or the opposite |
| `settings` | Show or change where filters and backups are kept |
| `init` | Choose where filters and backups are stored |

Each file's name, without `.sieve`, is the filter's name in Proton Mail. Commands read the folder in the `filters-path` setting unless you pass `--filters-dir <dir>`; see [Settings](#settings). `proton-filter <command> --help` shows every flag.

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

`+` counts lines only in the local file, `-` lines only on Proton Mail. In a terminal the names are buttons: choose one to see its differences, git style, then **Back** returns to the same list. **Back** from the list returns to the menu. Outside a terminal, `--diff` prints the differences of every filter that differs.

### Sync

```bash
proton-filter sync --from local --to proton   # make Proton Mail match the local files
proton-filter sync --from proton --to local   # make the local files match Proton Mail
```

Giving one of `--from` and `--to` is enough. A sync compares both sides, then lets you choose what to do:

```console
Sync local → Proton

  [x] Create 5 rules
  [x] Update 2 rules
  [x] Delete 2 rules that only exist in Proton

  Go to confirmation
  Verify with a dry-run

  View details
  Cancel
```

A kind of change with nothing to do can't be ticked. **View details** shows the rules in a table, with the number of lines that differ for each update. **Verify with a dry-run** shows what the ticked changes would do, without changing anything. **Go to confirmation** sums it up and asks once more.

Every sync, copy and delete first makes a backup of each side it changes, and says so on screen. See [Backups](#backups).

From a script, or to skip the questions, untick kinds of change with flags and pass `--no-confirm`. Outside a terminal, nothing changes without it.

```bash
proton-filter sync --to proton --dry-run                              # only show what would change
proton-filter sync --to proton --no-delete --no-confirm               # create and update, never delete
proton-filter sync --to proton --no-create --no-delete --no-confirm   # only update rules in both places
```

- Syncing to Proton checks every script, offline and with Proton, before changing anything.
- It also deletes rules made in Proton Mail itself, unless you untick **Delete**. Use `copy` first to keep them as files.
- If the source side has no rules, a sync doesn't refuse: it shows a yellow warning that everything on the other side will be deleted, then does what you confirm. The backup makes that easy to revert.
- Disabled rules stay disabled when their script changes.

### Copy

```bash
proton-filter copy                                           # choose in a table
proton-filter copy --from proton --to local Spam Travel      # name them
proton-filter copy --from local --to proton --all --no-confirm
```

With no names in a terminal, `copy` shows a table with one row per filter:

```console
  Name         Local   Proton   Diff
  Newsletters  [ ]     [x]      differs +2 -1  view
  Receipts     [ ]     [ ]      same
  Spam         —       [ ]
  Travel       [x]     —
```

Tick **Local** to copy a filter to Proton, or **Proton** to copy it to local files. A filter on both sides is replaced. **view** in the Diff column opens the differences, and the ticks are kept when you come back. **Go to confirmation** lists the changes and where the backups will go. `--from` and `--to` limit the table to one direction.

### Delete

```bash
proton-filter delete                                 # choose in a table
proton-filter delete --from proton Old               # name them
proton-filter delete --from both Old Older --no-confirm
```

The same table, with a third column: tick **Local** to delete the file, **Proton** to delete the filter on Proton Mail, or **Both**. Backups are saved first, for each side that changes.

### Restore

```bash
proton-filter restore                                    # choose a backup in a table
proton-filter restore --side proton --dry-run 20261220T201100Z
proton-filter restore --side local --no-confirm 20261220T201100Z
```

Lists the backups made before each sync, copy and delete, newest first. Choosing one makes that side match it again, with the same ticks and confirmation as `sync`. The side's current filters are backed up first, so a restore can be undone with another one.

### Settings

```bash
proton-filter settings                       # show them, or choose one to change in a terminal
proton-filter settings filters-path ~/proton-filters
proton-filter settings backups-kept 20
proton-filter settings backup-path ~/proton-backups
```

| Setting | Default | Description |
|---|---|---|
| `filters-path` | `filters` in the profile's folder | Where the `.sieve` files are; `--filters-dir` overrides it |
| `backup-path` | `backups` in the profile's folder | Where backups are saved before changes |
| `backups-kept` | `10` | How many backups to keep per side (at least 1) |

Each profile has its own settings, filters and backups, so different accounts stay apart. Without `--profile` the profile is `default`. `proton-filter settings --profile work filters-path ~/work-filters` changes one profile's settings.

`settings.json` sits next to the profile's filters, and the two folders in it are stored **relative** to it, so the file can be committed.

### Init

```bash
proton-filter init                                # choose in a terminal
proton-filter init --app                          # the app folder
proton-filter init --profiles-in ~/proton         # a folder with one folder per profile
proton-filter init --default-in ./filters-repo    # just the default profile, in one folder
```

`init` asks where filters and backups are stored, and runs by itself the first time the menu opens in a terminal. You can run it again any time, from the menu too (under **settings**).

- **App folder** (`~/Library/Application Support/proton-filter` on macOS, `~/.config/proton-filter` on Linux): `<app>/<profile>/{filters,backups,settings.json}`. Nothing else to choose.
- **Custom folder**, relative or absolute (folders are suggested as you type). Then choose:
  - **Multiple profiles**: `<folder>/<profile>/{filters,backups,settings.json}`
  - **Single profile**: `<folder>/{filters,backups,settings.json}`, the default profile only

Paths are shown as `~/…` for your home folder.

**`init` never moves anything.** When the place changes, it prints where your files from before still are, and the command that goes back, for example:

```
Nothing was moved. Your filters and backups from before are still in:
  ~/Library/Application Support/proton-filter
Move or copy them into the new place if you want to keep using them.

To go back to the old place, run:
  proton-filter init --app
```

The choice is remembered in `config.json` in the app folder, which stays on your machine. In a git repo, add `backups/` to `.gitignore`.

### Profiles in the menu

When there is more than one profile, the menu asks which to use, with the last one selected. **profile** in the menu switches, or makes a new one. Menu entries add `--profile <name>` to the command they print and run. A command typed with no `--profile` always uses `default`.

### Backups

Every `sync`, `copy` and `delete` first backs up each side it changes, even for a single filter, and says where on its confirmation screen and dry run. Reverting is copying the files back.

```
<profile folder>/backups/<local|proton>/<utc time>/
  Spam.sieve        every filter on that side, from before the change
  Travel.sieve
  event.json        what ran
```

`event.json` records the command (`sync`, `copy` or `delete`), the UTC time, the profile, the side, the direction, and every change with its git-style diff:

```json
{
  "event": "sync",
  "time": "2026-12-20T14:30:05Z",
  "profile": "default",
  "side": "proton",
  "from": "local",
  "to": "proton",
  "filters_dir": "/Users/me/filters",
  "changes": [{ "name": "Old", "action": "delete", "diff": ["diff --git …", "-keep;"] }]
}
```

### Lint

```console
$ proton-filter lint
filters/bills.sieve:3:3: missing require "fileinto"
filters/spam.sieve:1:9: extension "envelope" is not supported by Proton Mail
```

`lint` needs no login and uses no network. It reports parse errors as `file:line:col`, rejects extensions Proton doesn't support, and runs each script through [go-sieve](https://github.com/foxcpp/go-sieve) to catch unknown commands and missing `require`s. It exits non-zero if any file fails.

Syncing to Proton runs the same lint first, then asks Proton to check every new or changed script before changing anything. If lint rejects a script that Proton accepts, `--skip-lint` skips the local check.

### Profiles

Every command takes `--profile <name>` (default: `default`). Each profile is a separate saved session, so a second account can't be mixed up with your main one:

```bash
proton-filter login --profile work
proton-filter sync --to proton --profile work --filters-dir ./work-filters
```

A profile is chosen only by this flag (or in the menu), never by an environment variable.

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
