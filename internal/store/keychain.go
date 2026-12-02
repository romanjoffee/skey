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

	// service is shared by every skey item; the account name is the key.
	service = "skey"

	// exitItemNotFound is security's exit code for errSecItemNotFound.
	exitItemNotFound = 44

	// maxCommand is the longest line "security -i" reads in one piece,
	// newline included. A longer line is split and runs as two commands.
	maxCommand = 4095
)

// errNoAccess means the Keychain is blocked, as in Codex's sandbox, where
// security reports every item as not found.
var errNoAccess = errors.New("cannot access the Keychain; if running in a sandbox (such as Codex's), run skey outside it")

// Keychain stores secrets as generic passwords in the login keychain.
type Keychain struct{}

var _ Store = Keychain{}

// Get returns the value stored for key. It uses -g because -w prints some
// values as hex, indistinguishable from plain values that look like hex.
func (Keychain) Get(key string) (string, error) {
	_, stderr, err := security(nil, "find-generic-password", "-s", service, "-a", key, "-g")
	if err != nil {
		return "", err
	}
	return parsePassword(stderr)
}

// Set stores value for key, replacing any existing value. The value goes to
// "security -i" over stdin, hex-encoded, so it never shows up in ps.
func (Keychain) Set(key, value string) error {
	prefix := fmt.Sprintf("add-generic-password -U -s %s -a %s -X ", quote(service), quote(key))
	if limit := (maxCommand - len(prefix) - 1) / 2; len(value) > limit {
		return fmt.Errorf("value is %d bytes, the limit is %d", len(value), limit)
	}
	command := prefix + hex.EncodeToString([]byte(value)) + "\n"
	_, _, err := security(strings.NewReader(command), "-i")
	// security -i stderr can echo the hex-encoded value, so leave it out.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("security add-generic-password: %w", exitErr)
	}
	return err
}

// Delete removes key.
func (Keychain) Delete(key string) error {
	_, _, err := security(nil, "delete-generic-password", "-s", service, "-a", key)
	return err
}

// List returns the stored key names, sorted. dump-keychain doesn't read
// secret values.
func (Keychain) List() ([]string, error) {
	dump, _, err := security(nil, "dump-keychain")
	if err != nil {
		return nil, err
	}
	keys := accountsForService(dump, service)
	slices.Sort(keys)
	return keys, nil
}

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

// keychainReachable reports whether the Keychain is not blocked.
func keychainReachable() bool {
	return exec.Command(securityPath, "list-keychains").Run() == nil
}

// parsePassword returns the value from find-generic-password -g output:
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

// accountsForService returns the accounts of svc's items in dump-keychain
// output. Each item starts with a `keychain: "..."` line, followed by:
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

// attribute returns the value of a `"name"<blob>="value"` line. It reports
// false for other names and non-string values such as <NULL>.
func attribute(line, name string) (string, bool) {
	value, ok := strings.CutPrefix(line, `"`+name+`"<blob>="`)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(value, `"`)
}

// quote double-quotes s for a "security -i" command line.
func quote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
