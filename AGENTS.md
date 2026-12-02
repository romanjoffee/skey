# AGENTS.md

skey is a macOS CLI that stores secrets in the login Keychain. See README.md for what it does.

## Constraints

- Go, standard library only. Keychain access goes through `/usr/bin/security`, no cgo.
- macOS only (arm64, amd64). Linux, Windows and other backends are out of scope.
- Keep the code minimal and readable. No features beyond what's asked.

## Layout

- `cmd/skey/main.go`: command dispatch, usage text, exit codes, set/get/rm/ls.
- `cmd/skey/run.go`: `skey run`: .env parsing, `skey://` resolution, output masking, signal and exit code passing.
- `cmd/skey/setup.go`: `skey setup`: adds the Codex rule.
- `internal/store`: the `Store` interface and its Keychain implementation.
- `.github/`: test and release workflows, release scripts.

## Decisions

- `set` never takes the value as an argument, so it stays out of `ps`. The Keychain write goes to `security -i` over stdin, hex-encoded.
- `set` writes `KEY=skey://KEY` to `.env` in the current directory if the file exists. It appends the line if there's no `KEY=` line, and asks before replacing one with another value. It never creates `.env`.
- Agents send command output to their model provider, so agents use `skey run`, which masks secret values, and never `skey get`. The Codex rule allows only `skey run`.
- `skey run` doesn't override variables that are already set, matching dotenv loaders.
- Ctrl-C is not forwarded by `skey run`: the child gets it from the terminal's process group. SIGTERM and SIGHUP are forwarded.
- Codex's sandbox blocks the Keychain, and `security` then reports items as not found. skey checks `security list-keychains` and reports a blocked Keychain (exit 3) instead of key not found (exit 1).

## Check before committing

```sh
gofmt -l . && go vet ./... && go test ./... && go build ./...
```

Unit tests in `cmd/skey/main_test.go` cover get, set and run with an in-memory store. Test Keychain changes by hand with a throwaway key.

## Release

Pushing a `v*` tag runs `.github/workflows/release.yaml`. It builds a universal binary, uploads `skey_$VERSION_darwin_all.tar.gz` and its checksums to GitHub Releases, and writes `Formula/skey.rb` to `romanjoffee/homebrew-tap` using the `HOMEBREW_TAP_TOKEN` secret.
