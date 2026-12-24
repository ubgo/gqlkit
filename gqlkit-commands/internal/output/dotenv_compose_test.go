package output

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// envTexts are the hard texts and random ones, those an environment can
// hold: every one without a zero byte.
func envTexts() []string {
	var out []string
	for _, s := range append(append([]string{}, hardTexts...), randomTexts(3000)...) {
		if !strings.ContainsRune(s, 0) {
			out = append(out, s)
		}
	}
	return out
}

// envFile is the texts as rows V0, V1, ... in a key-value style.
func envFile(t *testing.T, style string, texts []string) string {
	t.Helper()
	rows := make([]any, len(texts))
	for i, s := range texts {
		rows[i] = map[string]any{"k": fmt.Sprintf("V%d", i), "v": s}
	}
	var b strings.Builder
	if err := (Format{Kind: commandspec.FormatKeyValue, Key: ".k", Value: ".v", Style: style}).Write(&b, rows, Options{Context: t.Context()}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// C:\data\ in single quotes made the whole env_file unreadable. A
// file in the dotenv style is read back by the real docker compose
// (env_file) as exactly the values, nothing expanded: every hard text and
// random ones. Skipped when docker compose is not installed.
func TestDotenvReadByDockerCompose(t *testing.T) {
	t.Parallel()
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		t.Skip("docker compose is not available:", err)
	}
	texts := envTexts()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.env"), []byte(envFile(t, commandspec.KVDotenv, texts)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  app:\n    image: busybox\n    env_file: app.env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("docker", "compose", "-p", "dotenv-check", "config", "--format", "json")
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, stderr.String())
	}
	var cfg struct {
		Services map[string]struct {
			Environment map[string]*string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	got := cfg.Services["app"].Environment
	for i, want := range texts {
		v := got[fmt.Sprintf("V%d", i)]
		if v == nil {
			t.Errorf("%q is missing", want)
			continue
		}
		// compose config prints a literal $ as $$ (its output can be read again).
		if s := strings.ReplaceAll(*v, "$$", "$"); s != want {
			t.Errorf("compose reads %q, want %q", s, want)
		}
	}
}

// The shell style is read back by a shell (eval) as exactly the values.
func TestShellStyleReadByAShell(t *testing.T) {
	t.Parallel()
	texts := envTexts()
	script := envFile(t, commandspec.KVShell, texts) + "i=0; while [ $i -lt " + fmt.Sprint(len(texts)) + " ]; do eval \"printf '%s\\\\0' \\\"\\$V$i\\\"\"; i=$((i+1)); done"
	for _, shell := range []string{"sh", "bash"} {
		cmd := exec.Command(shell)
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", shell, err)
		}
		got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		if len(got) != len(texts) {
			t.Fatalf("%s gives %d values, want %d", shell, len(got), len(texts))
		}
		for i, want := range texts {
			if got[i] != want {
				t.Errorf("%s reads %q, want %q", shell, got[i], want)
			}
		}
	}
}

// A zero byte fits no environment variable: the two styles for one refuse
// it instead of dropping it.
func TestEnvStylesRefuseAZeroByte(t *testing.T) {
	t.Parallel()
	for _, style := range []string{commandspec.KVDotenv, commandspec.KVShell} {
		var b strings.Builder
		err := (Format{Kind: commandspec.FormatKeyValue, Key: ".k", Value: ".v", Style: style}).Write(&b, []any{map[string]any{"k": "A", "v": "a\x00b"}}, Options{Context: t.Context()})
		if err == nil || b.Len() > 0 || strings.Contains(err.Error(), "a\x00b") {
			t.Errorf("%q: %v, wrote %q", style, err, b.String())
		}
	}
}
