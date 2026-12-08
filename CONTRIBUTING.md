# Contributing

## Setup

Go (see `go.mod`), Node 26 with pnpm 10, and optionally Docker.

```sh
brew install pre-commit changie golangci-lint gitleaks goreleaser cosign   # macOS
pre-commit install --install-hooks && pre-commit install --hook-type pre-push
make ui build test                  # build the web page and binary, run the Go and UI tests
make lint
```

Run the page with hot reload: `ECHO_KEY_NAME=... ECHO_KEY=... go run ./cmd/echo-requests serve` in one terminal and
`cd ui && pnpm dev` in another. The dev server proxies `/api` to port 8090.

## Layout

| Path | What |
|---|---|
| `echoreq/` | Echo platform API client |
| `manifest/` | file parsers |
| `resolve/` | latest versions from the public registries |
| `check/` | per-version answers and the request for what's missing |
| `cover/` | package-level SBOM coverage |
| `web/` | the page's server and API; `web/dist` is the embedded build of `ui/` |
| `ui/` | the React, Tailwind and shadcn (base-nova) web page |
| `cmd/echo-requests/` | the command line |

## Documentation

User documentation is Markdown: `README.md` and `docs/NN-name.md`. It is embedded in the binary (`embed.go`), shown in the
web page's **Docs** tab and printed by `echo-requests docs`, and GitHub renders the same files. Rules:

- Write for customers. No internal systems, names or credentials.
- A guide's first `# ` heading is its title; the numeric filename prefix sets the order and is not part of its URL.
- Link between guides with relative paths (`[text](02-using-the-web-page.md#anchor)`); the app turns them into in-app
  navigation. `TestEmbeddedGuidesAreWellFormed` fails on a broken cross-link.
- Raw HTML is ignored in the app (the README's logo block only shows on GitHub), so keep content in plain Markdown.
- After editing, `make ui build` and open the Docs tab to check the result.

## Testing the updater

`update/` is tested against a fake GitHub (real release JSON, a real archive and checksum file). To try it by hand, serve
a fake release (a `/repos/brandonatecho/echo-requests/releases/latest` JSON whose assets point at a `tar.gz` of a newer
build plus `checksums.txt`), build an older copy with
`-ldflags "-X github.com/brandonatecho/echo-requests/internal/version.Version=0.1.0"`, and run it with
`ECHO_REQUESTS_UPDATE_API=http://127.0.0.1:PORT` and `HOME` set to a scratch folder (the skip state lives in the user
config folder). The override exists for this and is not documented for users.

## Adding a file format

Add a parser to `manifest/formats.go`, route it by file name in `pick` (`manifest/manifest.go`), list it in `Supported`,
the [supported files guide](docs/03-supported-files.md) and the UI's format line, and cover it in
`manifest/manifest_test.go`, including what it leaves out and why.

## Keeping the client in step with Echo's API

Echo publishes its OpenAPI spec at <https://api.echohq.com/swagger/v2-json>. A trimmed copy (only the operations this
module calls) is vendored in `echoreq/testdata/echo-openapi-v2.json`, and `echoreq/contract_test.go` checks the client
against it offline: every operation exists, the permissions and body limits still hold, and every JSON field the client
decodes still exists with the same type.

- `make spec` refreshes the vendored copy and re-runs the contract test.
- `make spec-check` fails if the copy is stale.
- `.github/workflows/spec-sync.yml` does this weekly and opens a PR; the PR says whether the contract test still passes.
  Echo's API versions are incremental, so v2 changes are expected to be additive.

If you add a call to another endpoint, add it to `USED` in `scripts/sync-openapi.py` and to the contract test.

## Changelog

Every user-visible change needs an entry. Run `changie new`, pick a kind (Added, Changed, Deprecated, Removed, Fixed,
Security), and commit the file in `.changes/unreleased/`. CI fails PRs without one.

## Releasing

```sh
changie batch auto      # picks major/minor/patch from the entries; writes .changes/vX.Y.Z.md
changie merge           # regenerates CHANGELOG.md
git add -A && git commit -m "Release $(changie latest)"
git tag -a "$(changie latest)" -m "$(changie latest)" && git push --follow-tags   # annotated: --follow-tags skips lightweight tags
```

The `Release` workflow builds the web page and binaries for linux, darwin and windows (amd64, arm64) with GoReleaser,
generates a Syft SBOM per archive, signs `checksums.txt` with keyless cosign, attests build provenance, and publishes a
GitHub release with the changie notes.

Local dry run: `goreleaser release --snapshot --clean --skip=sign` (it builds the web page, so run it from a clean tree).
