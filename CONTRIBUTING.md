# Contributing

## Reporting problems and ideas

- Bugs and feature requests go through the [issue forms](https://github.com/Nantor/caddyfile-values/issues/new/choose).
- Security vulnerabilities are reported privately; see [SECURITY.md](SECURITY.md).

## Proposing changes

1. Open an issue before starting on a new feature or a behaviour change, so the design can be agreed first. Bug fixes with a test and documentation fixes can go straight to a pull request.
2. Fork the repository and create a branch from `main`.
3. Keep a pull request to one topic and fill in the pull request template.

`main` is protected: changes arrive through pull requests, the `test` and `build` checks must pass, and review conversations must be resolved before merging.

## Development

Requires Go 1.24 or newer and [xcaddy](https://github.com/caddyserver/xcaddy). From the repository root:

```sh
gofmt -l .
go mod tidy -diff
go vet ./...
go test -race ./...
xcaddy build v2.8.0 --with "github.com/Nantor/caddyfile-values=$PWD"
./caddy adapt --adapter caddyfile-values --config example/Caddyfile --pretty --validate
```

CI runs the same checks and also verifies Windows and macOS builds.

Optionally, if you use [mise](https://mise.jdx.dev/), `mise.toml` pins the Go and `xcaddy` versions and provides task shortcuts (`mise tasks`):

```sh
mise install
mise run check
mise run adapt
```

## What a change needs

- A test for every new behaviour and every fixed bug, including the error message a user sees.
- An updated `README.md` when syntax, limits or error behaviour change.
- No silent fallbacks: an unreadable file, an invalid document or a missing key fails adaptation.
- Data reads stay inside the main Caddyfile's directory, and values from data files are never parsed again as Caddyfile text. A change that touches either rule needs an issue first.

## Releases

Maintainers release by pushing a [semantic version](https://go.dev/doc/modules/version-numbers) tag from `main`:

```sh
git tag -a v0.1.0 -m v0.1.0
git push origin v0.1.0
```

The release workflow runs CI again, makes the version available on the Go module proxy and creates the GitHub release with generated notes. Tags containing `-`, such as `v0.2.0-rc.1`, become prereleases. Release tags cannot be moved or deleted, because the Go module proxy keeps every published version; fix a bad release with a new patch version.
