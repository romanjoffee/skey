// Command skey stores secrets in the macOS Keychain.
//
// Usage:
//
//	skey set KEY    store or replace a value, read from stdin
//	skey get KEY    print a value
//	skey rm KEY     delete a key
//	skey ls         list key names
//	skey run [--env-file FILE] [--] CMD [ARG...]
//	                run CMD with the skey:// references in .env resolved
//	skey setup      one-time setup if you use Codex
//	skey version    print the version
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"

	"github.com/romanjoffee/skey/internal/store"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: skey <command> [args]

commands:
  set KEY    store or replace a value, read from stdin
  get KEY    print a value
  rm KEY     delete a key
  ls         list key names
  run [--env-file FILE] [--] CMD [ARG...]
             run CMD with the skey:// references in .env resolved
  setup      one-time setup if you use Codex
  version    print the version
`

// Exit codes.
const (
	exitOK       = 0
	exitNotFound = 1
	exitUsage    = 2
	exitFailure  = 3
)

// keyPattern limits key names to valid environment variable names.
var keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// errEmptyValue means set was given an empty value.
var errEmptyValue = errors.New("empty value")

// usageError is an error in how skey was invoked. main prints the usage
// text after it.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usageErrorf(format string, args ...any) error {
	return usageError{fmt.Sprintf(format, args...)}
}

func isUsageError(err error) bool {
	var u usageError
	return errors.As(err, &u)
}

func main() {
	err := run(os.Args[1:], store.Keychain{})
	var status exitStatus
	if errors.As(err, &status) {
		os.Exit(int(status))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "skey:", err)
	}
	if isUsageError(err) {
		fmt.Fprint(os.Stderr, usage)
	}
	os.Exit(exitCode(err))
}

func run(args []string, s store.Store) error {
	if len(args) == 0 {
		return usageErrorf("missing command")
	}
	command, args := args[0], args[1:]

	switch command {
	case "set", "get", "rm":
		key, err := keyArg(command, args)
		if err != nil {
			return err
		}
		switch command {
		case "set":
			return set(s, key)
		case "get":
			return get(s, key)
		default:
			return remove(s, key)
		}
	case "ls":
		if len(args) != 0 {
			return usageErrorf("ls takes no arguments")
		}
		return list(s)
	case "run":
		return runCommand(s, args)
	case "setup":
		if len(args) != 0 {
			return usageErrorf("setup takes no arguments")
		}
		return setup()
	case "version":
		fmt.Println(version)
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return usageErrorf("unknown command %q", command)
	}
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, store.ErrNotFound):
		return exitNotFound
	case isUsageError(err), errors.Is(err, errEmptyValue):
		return exitUsage
	default:
		return exitFailure
	}
}

// keyArg returns the single KEY argument of command, after validating it.
func keyArg(command string, args []string) (string, error) {
	if len(args) != 1 {
		return "", usageErrorf("%s takes exactly one KEY", command)
	}
	key := args[0]
	if !keyPattern.MatchString(key) {
		return "", usageErrorf("invalid key %q: use letters, digits and _, not starting with a digit", key)
	}
	return key, nil
}

func get(s store.Store, key string) error {
	value, err := s.Get(key)
	if err != nil {
		return err
	}
	fmt.Println(value)
	return nil
}

func set(s store.Store, key string) error {
	value, err := readValue(key)
	if err != nil {
		return err
	}
	if value == "" {
		return errEmptyValue
	}
	if err := s.Set(key, value); err != nil {
		return err
	}
	return addEnvRef(defaultEnvFile, key)
}

// remove deletes key after the user answers y on stdin.
func remove(s store.Store, key string) error {
	ok, err := confirm(key + " will be permanently deleted from the Keychain. Continue?")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("not deleted")
	}
	return s.Delete(key)
}

// confirm prints question to stderr and reports whether the user answers y
// on stdin.
func confirm(question string) (bool, error) {
	fmt.Fprintf(os.Stderr, "%s [y/N] ", question)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return false, fmt.Errorf("read answer: %w", err)
	}
	if err == io.EOF {
		fmt.Fprintln(os.Stderr) // no answer, so end the prompt line
	}
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes", nil
}

func list(s store.Store) error {
	keys, err := s.List()
	if err != nil {
		return err
	}
	for _, key := range keys {
		fmt.Println(key)
	}
	return nil
}

// readValue reads a secret from stdin. On a terminal it prompts with echo
// off; otherwise it reads all of stdin. One trailing newline is removed.
func readValue(key string) (string, error) {
	var value string
	var err error
	if isTerminal(os.Stdin) {
		value, err = readHidden(key + ": ")
	} else {
		var data []byte
		data, err = io.ReadAll(os.Stdin)
		value = string(data)
	}
	if err != nil {
		return "", fmt.Errorf("read value: %w", err)
	}
	value = strings.TrimSuffix(value, "\n")
	value = strings.TrimSuffix(value, "\r")
	return value, nil
}

// readHidden prints prompt to stderr and reads one line from the terminal
// without echoing it.
func readHidden(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)

	if err := stty("-echo"); err != nil {
		return "", err
	}
	defer func() {
		stty("echo")
		fmt.Fprintln(os.Stderr)
	}()

	// Turn echo back on if the user presses Ctrl-C at the prompt.
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)
	go func() {
		<-interrupted
		stty("echo")
		fmt.Fprintln(os.Stderr)
		os.Exit(130)
	}()

	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err == io.EOF {
		err = nil
	}
	return line, err
}

// stty changes terminal settings for stdin.
func stty(setting string) error {
	cmd := exec.Command("stty", setting)
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("stty %s: %w", setting, err)
	}
	return nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
