package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/romanjoffee/skey/internal/store"
)

// memStore is an in-memory store.Store.
type memStore map[string]string

func (m memStore) Get(key string) (string, error) {
	v, ok := m[key]
	if !ok {
		return "", store.ErrNotFound
	}
	return v, nil
}
func (m memStore) Set(key, value string) error { m[key] = value; return nil }
func (m memStore) Delete(key string) error     { delete(m, key); return nil }
func (m memStore) List() ([]string, error)     { return nil, nil }

// setStdin makes os.Stdin read input.
func setStdin(t *testing.T, input string) {
	r, w, _ := os.Pipe()
	io.WriteString(w, input)
	w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old })
}

// stdout runs skey with args and returns what it writes to stdout.
func stdout(t *testing.T, s store.Store, args ...string) (string, error) {
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w
	err := run(args, s)
	os.Stdout = old
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out), err
}

// chdirWithEnv moves to a new directory, with a .env holding env if it's not empty.
func chdirWithEnv(t *testing.T, env string) {
	t.Chdir(t.TempDir())
	if env != "" {
		os.WriteFile(".env", []byte(env), 0o644)
	}
}

func readEnv() string {
	data, _ := os.ReadFile(".env")
	return string(data)
}

func TestGet(t *testing.T) {
	out, err := stdout(t, memStore{"API_TOKEN": "secret"}, "get", "API_TOKEN")
	if err != nil || out != "secret\n" {
		t.Errorf("got %q, %v; want %q", out, err, "secret\n")
	}

	_, err = stdout(t, memStore{}, "get", "MISSING")
	if !errors.Is(err, store.ErrNotFound) || exitCode(err) != exitNotFound {
		t.Errorf("missing key: err = %v, want ErrNotFound", err)
	}
}

func TestSet(t *testing.T) {
	chdirWithEnv(t, "")
	setStdin(t, "secret\n")
	s := memStore{}
	if _, err := stdout(t, s, "set", "API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if s["API_TOKEN"] != "secret" {
		t.Errorf("stored %q, want %q", s["API_TOKEN"], "secret")
	}
	if _, err := os.Stat(".env"); err == nil {
		t.Error("set created .env")
	}
}

func TestSetAddsEnvRef(t *testing.T) {
	chdirWithEnv(t, "A=1\n")
	setStdin(t, "secret")
	if _, err := stdout(t, memStore{}, "set", "API_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if got, want := readEnv(), "A=1\nAPI_TOKEN=skey://API_TOKEN\n"; got != want {
		t.Errorf(".env = %q, want %q", got, want)
	}
}

func TestSetReplacesEnvValue(t *testing.T) {
	const env = "A=1\nexport API_TOKEN=plain\nB=2"
	for answer, want := range map[string]string{
		"y\n": "A=1\nAPI_TOKEN=skey://API_TOKEN\nB=2",
		"n\n": env,
	} {
		chdirWithEnv(t, env)
		setStdin(t, answer)
		if err := addEnvRef(".env", "API_TOKEN"); err != nil {
			t.Fatal(err)
		}
		if got := readEnv(); got != want {
			t.Errorf("answer %q: .env = %q, want %q", answer, got, want)
		}
	}
}

func TestRunMasksSecrets(t *testing.T) {
	chdirWithEnv(t, "API_TOKEN=skey://API_TOKEN\nPLAIN=visible\n")
	out, err := stdout(t, memStore{"API_TOKEN": "secret"}, "run", "--", "sh", "-c", `echo "$API_TOKEN $PLAIN"`)
	if want := mask + " visible\n"; err != nil || out != want {
		t.Errorf("got %q, %v; want %q", out, err, want)
	}
}

func TestRunKeepsSetVariables(t *testing.T) {
	chdirWithEnv(t, "API_TOKEN=skey://API_TOKEN\n")
	t.Setenv("API_TOKEN", "from-env")
	out, err := stdout(t, memStore{}, "run", "printenv", "API_TOKEN")
	if err != nil || out != "from-env\n" {
		t.Errorf("got %q, %v; want %q", out, err, "from-env\n")
	}
}

func TestRunExitStatus(t *testing.T) {
	chdirWithEnv(t, "")
	err := run([]string{"run", "sh", "-c", "exit 7"}, memStore{})
	if status, ok := err.(exitStatus); !ok || status != 7 {
		t.Errorf("err = %v, want exit status 7", err)
	}
}

func TestMaskWriterSplitSecret(t *testing.T) {
	var out strings.Builder
	w := newMaskWriter(&out, []string{"secret"})
	w.Write([]byte("a sec"))
	w.Write([]byte("ret b"))
	w.Flush()
	if want := "a " + mask + " b"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}
