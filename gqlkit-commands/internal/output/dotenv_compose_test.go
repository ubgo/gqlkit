package output

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// dotenvCases are values that dotenv readers get wrong when quoting is
// wrong: $ (compose expands it), quotes, backslashes, #, spaces, line
// breaks, tabs and non-ASCII.
var dotenvCases = map[string]string{
	"PLAIN":     "abc123",
	"DOLLAR":    "pa$$word$HOME${USER}",
	"SINGLE":    "it's $HOME",
	"DOUBLE":    `say "hi"`,
	"BACKSLASH": `C:\path\n\t`,
	"HASH":      "a b # not a comment",
	"LINES":     "line1\nline2",
	"BOTH":      `it's "both" \ $X`,
	"UNICODE":   "naïve ünïcode",
	"EQUALS":    "a=b=c",
	"EMPTY":     "",
}

// TestQuoteDotenvReadByDockerCompose: a file written with QuoteDotenv is
// read back by the real docker compose (env_file) as exactly the values,
// nothing expanded. Skipped when docker compose is not installed.
func TestQuoteDotenvReadByDockerCompose(t *testing.T) {
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		t.Skip("docker compose is not available:", err)
	}
	dir := t.TempDir()
	var b strings.Builder
	for k, v := range dotenvCases {
		b.WriteString(k + "=" + QuoteDotenv(v) + "\n")
	}
	env := filepath.Join(dir, "app.env")
	if err := os.WriteFile(env, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  app:\n    image: busybox\n    env_file: app.env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("docker", "compose", "-p", "dotenv-check", "config", "--format", "json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, out)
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
	for k, want := range dotenvCases {
		v := got[k]
		if v == nil {
			t.Errorf("%s: missing (file line %s=%s)", k, k, QuoteDotenv(want))
			continue
		}
		// compose config prints a literal $ as $$ (its output can be read again).
		if s := strings.ReplaceAll(*v, "$$", "$"); s != want {
			t.Errorf("%s: compose read %q, want %q (file line %s=%s)", k, s, want, k, QuoteDotenv(want))
		}
	}
}
