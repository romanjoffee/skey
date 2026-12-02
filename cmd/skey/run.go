package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/romanjoffee/skey/internal/store"
)

const (
	// refPrefix marks an environment value as a reference to a skey key,
	// as in API_TOKEN=skey://API_TOKEN.
	refPrefix = "skey://"

	// defaultEnvFile is read by run when --env-file is not given, if it exists.
	defaultEnvFile = ".env"

	// mask replaces secret values in the output of run's command.
	mask = "<concealed by skey>"
)

// exitStatus is the exit code of the command started by run. main exits with
// it and prints nothing.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// runCommand runs a command with the skey:// references in its environment
// replaced by the stored values. The environment is skey's own, plus the
// variables from the env file that are not already set. Secret values are
// masked in the command's output.
//
// args is [--env-file FILE] [--] CMD [ARG...].
func runCommand(s store.Store, args []string) error {
	envFile, required := defaultEnvFile, false
	if len(args) >= 2 && args[0] == "--env-file" {
		envFile, required = args[1], true
		args = args[2:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return usageErrorf("run needs a command")
	}

	env := os.Environ()
	fileEnv, err := readEnvFile(envFile)
	if errors.Is(err, fs.ErrNotExist) && !required {
		err = nil
	}
	if err != nil {
		return err
	}
	for _, v := range fileEnv {
		name, _, _ := strings.Cut(v, "=")
		if _, set := os.LookupEnv(name); !set {
			env = append(env, v)
		}
	}

	secrets, err := resolveRefs(s, env)
	if err != nil {
		return err
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	stdout, stderr := newMaskWriter(os.Stdout, secrets), newMaskWriter(os.Stderr, secrets)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	// Ctrl-C reaches the command directly, through the terminal's process
	// group. Other signals, such as an agent stopping skey, are passed on.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	go func() {
		for sig := range signals {
			if sig != os.Interrupt {
				cmd.Process.Signal(sig)
			}
		}
	}()

	err = cmd.Wait()
	stdout.Flush()
	stderr.Flush()

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return exitStatus(128 + int(status.Signal()))
		}
		return exitStatus(exitErr.ExitCode())
	}
	return err
}

// resolveRefs replaces each skey:// reference in env, a list of NAME=VALUE
// entries, with the stored value. It returns the values it read.
func resolveRefs(s store.Store, env []string) ([]string, error) {
	var secrets []string
	for i, v := range env {
		name, value, _ := strings.Cut(v, "=")
		key, ok := strings.CutPrefix(value, refPrefix)
		if !ok {
			continue
		}
		if !keyPattern.MatchString(key) {
			return nil, usageErrorf("%s: invalid reference %q", name, value)
		}
		secret, err := s.Get(key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		env[i] = name + "=" + secret
		secrets = append(secrets, secret)
	}
	return secrets, nil
}

// readEnvFile returns the variables in a .env file as NAME=VALUE entries.
// Each line is NAME=VALUE, optionally starting with "export ". Blank lines
// and lines starting with # are skipped. A value in matching single or double
// quotes is used as-is without them; otherwise a " #" starts a comment.
func readEnvFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var env []string
	scanner := bufio.NewScanner(f)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		name, value, ok := strings.Cut(line, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !keyPattern.MatchString(name) {
			return nil, fmt.Errorf("%s:%d: expected NAME=VALUE", path, n)
		}
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		} else if before, _, found := strings.Cut(value, " #"); found {
			value = strings.TrimSpace(before)
		}
		env = append(env, name+"="+value)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return env, nil
}

// addEnvRef sets KEY=skey://KEY in the .env file at path, if the file exists.
// It adds the line if the file doesn't set KEY, and asks before replacing a
// line that sets KEY to something else.
func addEnvRef(path, key string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	ref := key + "=" + refPrefix + key

	lines := strings.Split(string(data), "\n")
	i := slices.IndexFunc(lines, func(line string) bool {
		name, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "export "), "=")
		return ok && strings.TrimSpace(name) == key
	})
	if i < 0 {
		if err := appendLineOnce(path, ref); err != nil {
			return err
		}
		fmt.Printf("added %s to %s\n", ref, path)
		return nil
	}

	_, value, _ := strings.Cut(lines[i], "=")
	if strings.TrimSpace(value) == refPrefix+key {
		return nil
	}
	ok, err := confirm(fmt.Sprintf("%s already sets %s. Replace it with %s?", path, key, ref))
	if err != nil || !ok {
		return err
	}
	lines[i] = ref
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	fmt.Printf("replaced %s in %s\n", key, path)
	return nil
}

// maskWriter writes to w with every secret replaced by mask. When output ends
// with the start of a secret, it holds that part back until more output
// arrives or Flush is called, so a secret split across writes is still masked.
type maskWriter struct {
	w        io.Writer
	secrets  []string
	replacer *strings.Replacer
	buf      string
}

func newMaskWriter(w io.Writer, secrets []string) *maskWriter {
	// Longest first, so a secret that contains another is masked whole.
	secrets = slices.DeleteFunc(slices.Clone(secrets), func(s string) bool { return s == "" })
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })

	var pairs []string
	for _, secret := range secrets {
		pairs = append(pairs, secret, mask)
	}
	return &maskWriter{w: w, secrets: secrets, replacer: strings.NewReplacer(pairs...)}
}

func (m *maskWriter) Write(p []byte) (int, error) {
	masked := m.replacer.Replace(m.buf + string(p))
	n := len(masked) - m.partialSecret(masked)
	if _, err := io.WriteString(m.w, masked[:n]); err != nil {
		return 0, err
	}
	m.buf = masked[n:]
	return len(p), nil
}

// partialSecret returns the length of the longest end of s that is the start
// of a secret.
func (m *maskWriter) partialSecret(s string) int {
	longest := 0
	for _, secret := range m.secrets {
		for n := min(len(secret)-1, len(s)); n > longest; n-- {
			if strings.HasSuffix(s, secret[:n]) {
				longest = n
				break
			}
		}
	}
	return longest
}

// Flush writes the output held back by Write.
func (m *maskWriter) Flush() error {
	_, err := io.WriteString(m.w, m.replacer.Replace(m.buf))
	m.buf = ""
	return err
}
