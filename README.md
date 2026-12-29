# caddyfile-values

[![CI](https://github.com/Nantor/caddyfile-values/actions/workflows/ci.yml/badge.svg)](https://github.com/Nantor/caddyfile-values/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Nantor/caddyfile-values)](https://github.com/Nantor/caddyfile-values/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/Nantor/caddyfile-values.svg)](https://pkg.go.dev/github.com/Nantor/caddyfile-values)
[![Go Version](https://img.shields.io/github/go-mod/go-version/Nantor/caddyfile-values)](go.mod)
[![Caddy 2](https://img.shields.io/badge/Caddy-v2-1f8ceb)](https://caddyserver.com/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A **Caddy 2 config adapter** that pulls scalar values from local **YAML** and **JSON** files when adapting a Caddyfile—using Caddy’s own lexer, `import` handling, and HTTP server setup.

Keep ports, upstreams, messages, and environment-specific settings in structured data files instead of duplicating Caddyfiles.

---

## Highlights

- **Native Caddyfile feel** — `import`, snippets, site blocks, and runtime placeholders (`{env.*}`, `{http.*}`) keep working as usual.
- **YAML & JSON with JSON Pointer** — select strings, numbers, and booleans from `.yaml`, `.yml`, or `.json` files via [RFC 6901](https://www.rfc-editor.org/rfc/rfc6901) pointers (`/upstreams/0`).
- **Safe token expansion** — resolved values stay inside their existing token and are never re-lexed into extra directives or arguments.
- **Confined to the config directory** — `..`, absolute paths, and symlinks escaping the main Caddyfile’s directory are rejected.
- **Fail-fast validation** — missing files, missing keys, duplicate keys, YAML anchors/merges, or non-scalar targets fail adaptation with file and line context.

---

## Quick look

<table>
<tr>
<th><code>Caddyfile</code></th>
<th><code>settings.yml</code> &amp; <code>settings.json</code></th>
</tr>
<tr>
<td>

```caddyfile
{value:settings.yml@/listen/address} {
	respond /healthz "{value:settings.yml@/health/message}" {value:settings.json@/health/status}
	reverse_proxy {value:settings.json@/upstreams/0}
}
```

</td>
<td>

```yaml
# settings.yml
listen:
  address: "http://localhost:8080"
health:
  message: "Service is healthy"
```

```json
{
  "health": { "status": 200 },
  "upstreams": ["127.0.0.1:9000"]
}
```

</td>
</tr>
</table>

---

## Install

Build a custom `caddy` binary with [xcaddy](https://github.com/caddyserver/xcaddy) (requires **Caddy 2.8.0+** and **Go 1.24+**). Newer Caddy releases may require a newer Go version. Pin a [released version](https://github.com/Nantor/caddyfile-values/releases) with `@`:

```sh
xcaddy build --with github.com/Nantor/caddyfile-values@v0.1.0
```

Or in a `Dockerfile` (`caddy:2-builder` ships Go 1.27 and `xcaddy`):

```dockerfile
FROM caddy:2-builder AS builder
RUN xcaddy build --with github.com/Nantor/caddyfile-values@v0.1.0

FROM caddy:2
COPY --from=builder /usr/bin/caddy /usr/bin/caddy
```

Run, validate, or reload by passing `--adapter caddyfile-values`:

```sh
caddy validate --adapter caddyfile-values --config Caddyfile
caddy run      --adapter caddyfile-values --config Caddyfile
caddy reload   --adapter caddyfile-values --config Caddyfile
```

> [!NOTE]
> Values are read **at adaptation time**, not per request, and data files are not watched automatically. Run `caddy reload` after changing a YAML or JSON file.

---

## Syntax & reference rules

### Reference format

```text
{value:<relative-file>@<json-pointer>}
```

| Example | Selects |
| --- | --- |
| `{value:settings.yml@/listen/address}` | `listen.address` in `settings.yml` |
| `{value:settings.json@/upstreams/0}` | First element of the `upstreams` array |
| `{value:settings.json@/a~1b/~0name}` | Key `~name` inside key `a/b` (`~1` = `/`, `~0` = `~`) |
| `{value:scalar.json@}` | Root value when the whole file is a single scalar |
| `"Region: {value:settings.yml@/region}"` | Embedded inside a larger quoted token |
| `{!value:not-a-lookup}` | Literal `{value:not-a-lookup}` (escaped) |

- Supported extensions: `.json`, `.yaml`, `.yml`.
- The first `@` ends the file path, so file or directory names containing `@` cannot be referenced; the pointer itself may contain `@`.
- It is not a URL: `%` has no special meaning.
- The syntax reserves `{value:` and closes at the next `}`, so keys containing `}` cannot be selected. Quote the token if the reference itself contains whitespace.

### Escaping literal `{value:`

Write `{!value:` to keep `{value:` as literal text:

- `{!value: 1}` becomes `{value: 1}` without looking anything up.
- Exactly one `!` is removed, so `{!!value:x}` becomes `{!value:x}`.
- This behaves identically in the main Caddyfile, imported files, and snippets.
- Backslashes before a reference are ordinary text (`C:\sites\{value:settings.yml@/name}` expands after `C:\sites\`). Note that in imported files and snippets, Caddy itself strips one backslash directly before `{`, so write `C:\sites\\{value:...}` there.

### Allowed values

- Only **scalars** (`string`, `number`, `boolean`) can be selected. Selecting an object, an array, or `null` is an error.
- Values must be **single-line UTF-8** without tabs or other control characters.
- Spaces, quotes, and `#` inside a value stay inside the same Caddyfile token—they never split arguments or start comments.
- YAML numeric spellings are passed through verbatim; use standard decimal numbers where Caddy directives expect decimal input.
- In YAML, block scalars with `|` or `>` keep a trailing newline and are rejected; use `|-` or `>-` (or a plain/quoted string) instead. A folded `>-` scalar joins lines with spaces and is accepted; a multi-line `|-` scalar is rejected.
- Duplicate keys, multiple YAML documents, YAML anchors/aliases, merge keys (`<<`), and non-string map keys are rejected.

### Paths, imports, and limits

- All data file paths resolve relative to the **main Caddyfile’s directory**, even when the `{value:...}` reference lives inside an `import`ed file or snippet.
- Absolute paths, `..`, backslashes, and symlinks pointing outside the main Caddyfile’s directory are rejected.
- Only regular files are read, capped at **1 MiB per file**, **64 distinct data files per adaptation**, and **128 nesting levels**. Each file is parsed at most once per adaptation (after normalizing an optional `./` prefix).
- Resolution runs **after** native `import` and snippet expansion, and **before** site addresses and HTTP directives are parsed:
  - References work inside imported files and snippets, but cannot dynamically choose an `import` target.
  - Site address references must resolve to a single non-empty address without spaces or commas. Caddy placeholders such as `{env.APP_DOMAIN}` can still be used alongside or inside the resolved address wherever Caddy allows them.
- Pass a file path via `--config`: `stdin` (`-`) and raw admin API bodies do not carry a filename for relative lookups. For admin API deployments, run `caddy adapt` first and push the resulting JSON.

---

## Local development & demo

With **Go 1.24+** and [xcaddy](https://github.com/caddyserver/xcaddy) installed (module-download access required):

```sh
go test -race ./...
xcaddy build v2.8.0 --with "github.com/Nantor/caddyfile-values=$PWD"
./caddy adapt --adapter caddyfile-values --config example/Caddyfile --pretty --validate
```

`=$PWD` tells `xcaddy` to compile against your local checkout instead of fetching from GitHub.

The [compatibility workflow](.github/workflows/caddy-compatibility.yml) tests every stable Caddy 2 release from 2.8.0 onward, including newly published releases.

Try the included example server:

```sh
./caddy run --adapter caddyfile-values --config example/Caddyfile
# In another terminal:
curl -i http://localhost:8080/healthz
```

Expected response: `HTTP/1.1 200 OK` with body `Service is healthy` (no upstream needed; other paths proxy to `127.0.0.1:9000`).

<details>
<summary><strong>Optional: using <code>mise</code></strong></summary>

If you use [mise](https://mise.jdx.dev/), `mise.toml` pins Go and `xcaddy` and provides task shortcuts (`mise tasks` to list all):

```sh
mise install
mise run check   # fmt, go mod tidy -diff, go vet, race tests, cross-builds
mise run adapt   # build ./caddy and adapt + validate example/Caddyfile
mise run run     # build ./caddy and run example/Caddyfile
```

</details>

---

## Trust & security model

> [!IMPORTANT]
> **Do not use this adapter as a secret store.** Selected values end up in adapted Caddy JSON, Caddy’s autosaved config, and directive error messages.

Treat both the Caddyfile and its YAML/JSON files as **trusted server configuration**:

- Keep the configuration directory writable only by trusted users.
- Directives still parse their arguments normally, so directives that expand runtime placeholders (`{env.*}`, `{http.*}`) will still expand them if they appear in a resolved value.
- The directory confinement applies to `{value:...}` lookups, not to Caddy’s built-in `import` or other file-reading directives.

To report a security vulnerability, please use [private vulnerability reporting](SECURITY.md).

---

## Contributing & License

Contributions, bug reports, and feature discussions are welcome—see [CONTRIBUTING.md](CONTRIBUTING.md).

Released under the [MIT License](LICENSE).
