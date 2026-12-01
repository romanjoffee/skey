package store

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

const (
	securityPath = "/usr/bin/security"

	// service is the Keychain service name shared by every skey item.
	// Each item's account name is the key.
	service = "skey"

	// exitItemNotFound is the exit code security returns for a missing item
	// (errSecItemNotFound, -25300).
	exitItemNotFound = 44
)

// errNoAccess means security could not reach the Keychain at all, as happens
// inside sandboxes such as Codex's. security then reports items as not found.
var errNoAccess = errors.New("cannot access the Keychain; if running in a sandbox (such as Codex's), run skey outside it")

// Keychain stores secrets as generic passwords in the macOS login keychain,
// using the security command-line tool.
type Keychain struct{}

var _ Store = Keychain{}

// Get returns the value stored for key.
//
// It reads the value with -g rather than -w: -w prints some values as hex
// with no way to tell them apart from plain values that look like hex.
func (Keychain) Get(key string) (string, error) {
	_, stderr, err := security(nil, "find-generic-password", "-s", service, "-a", key, "-g")
	if err != nil {
		return "", err
	}
	return parsePassword(stderr)
}

// Set stores value for key, replacing any existing value.
//
// The value is hex-encoded (-X), so any bytes, including newlines, are
// stored as-is. The command is sent to "security -i" over stdin, so the
// value never appears in a process's arguments, where ps could show it.
func (Keychain) Set(key, value string) error {
	command := fmt.Sprintf("add-generic-password -U -s %s -a %s -X %s\n",
		quote(service), quote(key), hex.EncodeToString([]byte(value)))
	_, _, err := security(strings.NewReader(command), "-i")
	return err
}

// Delete removes key.
func (Keychain) Delete(key string) error {
	_, _, err := security(nil, "delete-generic-password", "-s", service, "-a", key)
	return err
}

// List returns the stored key names, sorted.
//
// It reads item attributes with "security dump-keychain", which does not
// read secret values.
func (Keychain) List() ([]string, error) {
	dump, _, err := security(nil, "dump-keychain")
	if err != nil {
		return nil, err
	}
	keys := accountsForService(dump, service)
	slices.Sort(keys)
	return keys, nil
}

// security runs /usr/bin/security with args and returns its stdout and stderr.
func security(stdin io.Reader, args ...string) (stdout, stderr string, err error) {
	var outBuf, errBuf bytes.Buffer
	cmd := exec.Command(securityPath, args...)
	cmd.Stdin = stdin
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err = cmd.Run()
	if err != nil && !keychainReachable() {
		return "", "", errNoAccess
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == exitItemNotFound {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("security %s: %w: %s", args[0], err, strings.TrimSpace(errBuf.String()))
	}
	return outBuf.String(), errBuf.String(), nil
}

// keychainReachable reports whether security can read the keychain search
// list, which fails when the Keychain service is blocked.
func keychainReachable() bool {
	return exec.Command(securityPath, "list-keychains").Run() == nil
}

// parsePassword returns the value from the "password:" line that
// "find-generic-password -g" writes to stderr. Printable values are quoted;
// anything else is hex, followed by an escaped preview:
//
//	password: "plain value"
//	password: 0x6C696E65310A6C696E6532  "line1\012line2"
func parsePassword(out string) (string, error) {
	for line := range strings.Lines(out) {
		value, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "password: ")
		if !ok {
			continue
		}
		if hexValue, ok := strings.CutPrefix(value, "0x"); ok {
			hexValue, _, _ = strings.Cut(hexValue, " ")
			decoded, err := hex.DecodeString(hexValue)
			if err != nil {
				return "", fmt.Errorf("decode password: %w", err)
			}
			return string(decoded), nil
		}
		if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
			return value[1 : len(value)-1], nil
		}
		return "", fmt.Errorf("unexpected password format in security output")
	}
	return "", errors.New("no password in security output")
}

// accountsForService returns the account names of the items in a
// "security dump-keychain" listing whose service is svc.
//
// Each item in the listing starts with a `keychain: "..."` line, followed by
// attribute lines such as:
//
//	"acct"<blob>="OPENAI_API_KEY"
//	"svce"<blob>="skey"
func accountsForService(dump, svc string) []string {
	var accounts []string
	var account, itemService string

	endItem := func() {
		if itemService == svc && account != "" {
			accounts = append(accounts, account)
		}
		account, itemService = "", ""
	}

	for line := range strings.Lines(dump) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "keychain: ") {
			endItem()
		} else if v, ok := attribute(line, "acct"); ok {
			account = v
		} else if v, ok := attribute(line, "svce"); ok {
			itemService = v
		}
	}
	endItem()

	return accounts
}

// attribute returns the value of a dump-keychain line like `"name"<blob>="value"`.
// It reports false for other attributes and for values that are not plain
// strings, such as <NULL>.
func attribute(line, name string) (string, bool) {
	value, ok := strings.CutPrefix(line, `"`+name+`"<blob>="`)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(value, `"`)
}

// quote wraps s in double quotes for a "security -i" command line,
// escaping backslashes and double quotes.
func quote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
