# Security policy

## Reporting a vulnerability

Report vulnerabilities privately through [GitHub's private vulnerability reporting](https://github.com/Nantor/caddyfile-values/security/advisories/new). Do not open a public issue or pull request for them.

Include the adapter version, the Caddy version, and a minimal Caddyfile with its data files that shows the problem.

## Supported versions

Only the latest release receives security fixes.

## Scope

The Caddyfile and its data files are trusted server configuration, as described under "Trust and visibility" in the [README](README.md). Reports are in scope when the adapter breaks one of its own guarantees, for example:

- a data reference reads a file outside the main Caddyfile's directory, including through `..`, absolute paths or symlinks;
- a value from a data file is interpreted as additional Caddyfile tokens or directives;
- a crafted data file makes adaptation crash or exceed the documented size and count limits.

Vulnerabilities in Caddy itself belong to the [Caddy project](https://github.com/caddyserver/caddy/security).
