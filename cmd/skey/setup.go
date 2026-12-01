package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// codexRule lets Codex run "skey run" without a prompt and outside its
// sandbox, which blocks the Keychain.
const codexRule = `prefix_rule(pattern = ["skey", "run"], decision = "allow")`

// setup configures the coding agents found on this machine to use skey run.
// It is safe to run more than once.
func setup() error {
	codexHome, err := codexHome()
	if err != nil {
		return err
	}
	if _, err := os.Stat(codexHome); err == nil {
		rules := filepath.Join(codexHome, "rules", "default.rules")
		if err := appendLineOnce(rules, codexRule); err != nil {
			return fmt.Errorf("codex: %w", err)
		}
	}

	fmt.Println("skey setup complete")
	return nil
}

// codexHome returns Codex's config directory: $CODEX_HOME, or ~/.codex.
func codexHome() (string, error) {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

// appendLineOnce appends line to the file at path unless the file already
// contains it, creating the file and its directory if needed.
func appendLineOnce(path, line string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	content := string(data)
	if slices.Contains(strings.Split(content, "\n"), line) {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		line = "\n" + line
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
