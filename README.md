# skey - sensitive key

[![Tests](https://img.shields.io/github/actions/workflow/status/romanjoffee/skey/test.yaml?branch=master&style=flat-square&label=tests)](https://github.com/romanjoffee/skey/actions/workflows/test.yaml)
[![Release](https://img.shields.io/github/actions/workflow/status/romanjoffee/skey/release.yaml?style=flat-square&label=release)](https://github.com/romanjoffee/skey/actions/workflows/release.yaml)
![Platform](https://img.shields.io/badge/platform-macOS-blue?style=flat-square)

## Still keeping secrets in plaintext .env files?

Give your agents the keys without giving away the secrets.

<p align="center">
  <img src="assets/demo.svg" alt="skey demo" width="720">
</p>

Keep secrets in the macOS Keychain instead of plaintext `.env` files.

Coding agents (**claude**, **codex**) can run your scripts with the secrets loaded, but never see the values.

## Install

```sh
brew install romanjoffee/tap/skey
skey setup
```

## Quick start

1. Store a secret. The value is read from a hidden prompt:

   ```sh
   skey set API_TOKEN
   ```

2. Commit a `.env` that references it. If `.env` exists, `skey set` adds the line for you, and asks before replacing an existing value:

   ```sh
   API_TOKEN=skey://API_TOKEN
   ```

3. Run your code through `skey run`. The code reads plain environment variables as usual:

   ```sh
   skey run -- python scripts/post.py
   ```

## How skey run works

`skey run` reads `.env` in the current directory (or `--env-file FILE`), adds the variables that are not already set, and replaces each `skey://KEY` with the stored value. Those values are shown as `<concealed by skey>` in the command's output, so an agent running it doesn't see them.

In CI, set the environment variables and run the script directly. A dotenv loader doesn't override variables that are already set, so the same code works both ways.

## Commands

```
skey set KEY    store or replace a value, read from stdin
skey get KEY    print a value
skey rm KEY     delete a key
skey ls         list key names
skey run [--env-file FILE] [--] CMD [ARG...]
                run CMD with the skey:// references in .env resolved
skey setup      let coding agents (Codex) use skey run
skey version    print the version
```

Key names are letters, digits and `_`, not starting with a digit. Values are stored as generic passwords in the login keychain, under service `skey`.

`skey get` prints the value, so an agent that runs it sends the value to its model provider. Use `skey run` from agents.

## Requirements

macOS (Apple silicon or Intel).
