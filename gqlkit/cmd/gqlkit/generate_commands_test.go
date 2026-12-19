package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runGenCommands runs `gqlkit generate-commands args...` in-process.
func runGenCommands(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newGenerateCommandsCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

// TestGenerateCommandsWriteCheckPrint walks the subcommand's modes on a
// schema whose two input objects clash: it writes both files and prints
// the clash notes; --check passes while they are fresh and fails naming
// the stale file after an edit; --print writes the list to stdout only.
func TestGenerateCommandsWriteCheckPrint(t *testing.T) {
	dir := t.TempDir()
	sdl := `input F { name: String } type W { id: ID! name: String } type Query { ws(a: F, b: F): [W!]! }`
	cfg := `{"app":{"name":"demo"},"commands":{"ws":{"name":"w list"}}}`
	schema, config, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "c.jsonc"), filepath.Join(dir, "gen")
	for p, b := range map[string]string{schema: sdl, config: cfg} {
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, errOut, err := runGenCommands(t, "-s", schema, "-c", config, "-o", out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"note: command w list: --name (a.name) clashes with argument b.name; named --a-name",
		"wrote " + filepath.Join(out, "commands.gen.json"),
		"wrote " + filepath.Join(out, "llms.txt"),
	} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if _, _, err := runGenCommands(t, "-s", schema, "-c", config, "-o", out, "--check"); err != nil {
		t.Fatalf("--check on fresh files: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "llms.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err = runGenCommands(t, "-s", schema, "-c", config, "-o", out, "--check")
	if !errors.Is(err, errStale) || !strings.Contains(err.Error(), "llms.txt") || strings.Contains(err.Error(), "commands.gen.json") {
		t.Fatalf("--check on a stale file: %v", err)
	}
	stdout, errOut, err := runGenCommands(t, "-s", schema, "-c", config, "-o", filepath.Join(dir, "none"), "--print")
	if err != nil || !strings.HasPrefix(stdout, "{") || strings.Contains(errOut, "wrote") {
		t.Fatalf("--print: %v\n%s\n%s", err, stdout, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Fatal("--print wrote files")
	}
}

// TestGenerateCommandsSummary: every run prints which commands are paged
// and in which style, which list commands are left unpaged, and the hints
// (a relay shape the config could page) on stderr; --summary prints the
// same as JSON on stdout and writes nothing.
func TestGenerateCommandsSummary(t *testing.T) {
	dir := t.TempDir()
	sdl := `type PageInfo { hasNextPage: Boolean! endCursor: String }
type W { id: ID! } type WC { nodes: [W!]! pageInfo: PageInfo! }
type Query { ws(first: Int, after: String): WC! xs(first: Int, after: String): WC! tags: [String!]! }`
	cfg := `{"app":{"name":"demo"},"commands":{"ws":{"paging":{"style":"relay"}}}}`
	schema, config, out := filepath.Join(dir, "s.graphql"), filepath.Join(dir, "c.jsonc"), filepath.Join(dir, "gen")
	for p, b := range map[string]string{schema: sdl, config: cfg} {
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, errOut, err := runGenCommands(t, "-s", schema, "-c", config, "-o", out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"paged:\n  ws list (ws): relay, from commands.<field>.paging\n",
		"not paged (fetched once, as the server answers):\n  tag list (tags)\n  xs list (xs)\n",
		`xs list: xs looks like relay paging; add "commands": { "xs": { "paging": { "style": "relay" } } } to page it`,
	} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	stdout, _, err := runGenCommands(t, "-s", schema, "-c", config, "-o", filepath.Join(dir, "none"), "--summary")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Paged []struct{ Command, Style string }
		Hints []struct{ Kind, Command string }
	}
	if err := json.Unmarshal([]byte(stdout), &s); err != nil || len(s.Paged) != 1 || s.Paged[0].Style != "relay" || len(s.Hints) != 1 || s.Hints[0].Command != "xs list" {
		t.Fatalf("--summary: %v %+v\n%s", err, s, stdout)
	}
	if _, err := os.Stat(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Fatal("--summary wrote files")
	}
}
