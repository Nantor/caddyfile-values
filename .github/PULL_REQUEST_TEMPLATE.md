## What and why

<!-- Describe the change and link the issue it resolves, for example "Fixes #12". -->

## Checklist

- [ ] An issue describes the bug or agreed feature (not needed for typos and small documentation fixes).
- [ ] New or changed behaviour is covered by a test in `adapter_test.go`.
- [ ] `gofmt -l .`, `go vet ./...` and `go test -race ./...` are clean.
- [ ] `README.md` is updated if syntax, limits or error behaviour changed.
- [ ] Any change to which files can be read, or to how values become Caddyfile tokens, is called out above.
