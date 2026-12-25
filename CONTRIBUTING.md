# Contributing

Thanks for helping. Bug reports, ideas and pull requests are all welcome; for a larger change, open an issue first so we can agree on the approach.

## Setup

```bash
git clone https://github.com/johnforeland/proton-filter-cli
cd proton-filter-cli
make setup        # install the git hooks
make test         # offline tests
make install-dev  # install this checkout as `proton-filter-dev`, next to a released `proton-filter`
```

Before opening a pull request, run `go vet ./...` and `gofmt -l .` (it should print nothing). CI also runs [staticcheck](https://staticcheck.dev).

## Tests

`go test ./...` runs offline: HTTP is faked with `httptest`, and the keyring with go-keyring's mock.

`internal/cli/live_test.go` (build tag `live`) runs against a real Proton account in CI. **It deletes every filter on that account**, so only ever point it at a test account made for it.

### Integration tests on your own fork (optional)

Integration runs only on pull requests from branches in this repository; forks and Dependabot skip it. To run it on your own fork, make a separate Proton account without 2FA and put its login in a gitignored `.env`:

```bash
PROTON_TEST_USERNAME=...
PROTON_TEST_PASSWORD=...
```

The `pre-push` hook then refreshes that account's session in the `test` account and sets the `PROTON_TEST_UID` and `PROTON_TEST_ACCESS_TOKEN` repository secrets with `gh`. Run it by hand with `make test-session`. Without `.env`, the hook skips this.

`make login`, `make list`, `make sync-dry-run` and `make sync` run the CLI with `--account test` on `./examples`; their backups go to `./test`.

## Branches and pull requests

Name branches `feature/<name>`, `bug/<name>` or `breaking/<name>`. The pre-push hook and CI reject other names. The pull request title is set from the branch (`[feature] …`), and it decides the next version:

| Branch | Release |
|---|---|
| `feature/*` | minor |
| `bug/*` | patch |
| `breaking/*` | major |

Pull requests are squash-merged. Every merge to `main` that passes CI is tagged and released with [GoReleaser](https://goreleaser.com/).

Keep pull request descriptions short: a few bullets under **Features**, **Bugs**, **Breaking**, **Refactor** or **Docs**, saying what changed for users. The description becomes the release text, so keep it up to date.

## Ground rules

- Commands that change filters or files show the changes and ask first; outside a terminal they need `--no-confirm`.
- Menu entries are commands you can type, and run exactly as typed.
- Lint locally before logging in, and with Proton before changing anything.
- Refresh tokens are single-use: save the new one before any other request.
- Never print passwords or tokens.
- `pkg/api` only talks to Proton's filter endpoints.
