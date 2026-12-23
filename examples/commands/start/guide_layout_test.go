package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fenced are the bodies of the ```sh blocks under the heading that starts
// with head, in order, or of its ```console blocks when console is true.
func fenced(t *testing.T, page, head string, console bool) []string {
	t.Helper()
	i := strings.Index(page, "\n## "+head)
	if i < 0 {
		t.Fatalf("the guide has no heading %q", head)
	}
	part := page[i+1:]
	if j := strings.Index(part[3:], "\n## "); j >= 0 {
		part = part[:j+3]
	}
	lang := "sh"
	if console {
		lang = "console"
	}
	var out []string
	for _, m := range regexp.MustCompile("(?s)```"+lang+"\n(.*?)```").FindAllStringSubmatch(part, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		t.Fatalf("%s: no ```%s block", head, lang)
	}
	return out
}

// The getting-started guide works when followed literally, in a layout
// like a reader's: the clone (named gqlkit, with its go.work) inside a
// folder that has a go.work of its own above both, and the app made where
// Step 2 says. Step 2's shell lines with gen/main.go written after its
// first block, Step 3's `go run ./gen` (its summary must be the page's),
// then main.go and Step 4's lines run in one shell, from the repo root as
// Step 1 says (the two files are this example's, which the page shows).
// No network: the clone's modules come in through the page's replace
// lines, a local proxy answers the version query for them, and every
// other module comes from the module cache. Blind test 3 (D9): inside
// the clone the root go.work broke `go run ./gen`, and `go get` took the
// last release, not the clone.
func TestGuideWorksFollowedLiterally(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the guide's app with the go command")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "docs", "commands", "getting-started.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	step2 := fenced(t, page, "Step 2", false)
	summary := fenced(t, page, "Step 3", true)[0]
	step4 := fenced(t, page, "Step 4", false)

	// The reader's disk: a folder with a go.work of its own, the clone in it.
	top := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(top, "go.work"), "go 1.25\n\nuse ./other\n")
	write(filepath.Join(top, "other", "go.mod"), "module example.com/other\n\ngo 1.25\n")
	clone := filepath.Join(top, "gqlkit")
	work, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(clone, "go.work"), string(work))
	schema, err := os.ReadFile(filepath.Join(root, "mockapi", "graph", "schema.graphqls"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(clone, "mockapi", "graph", "schema.graphqls"), string(schema))
	for _, mod := range []string{"gqlkit", "gqlkit-commands"} {
		if err := os.Symlink(filepath.Join(root, mod), filepath.Join(clone, mod)); err != nil {
			t.Fatal(err)
		}
	}
	// A local proxy knows one version of each clone module, as the module
	// proxy knows the releases; the replace lines take the clone instead.
	proxy := filepath.Join(top, "proxy")
	for _, mod := range []string{"github.com/ubgo/gqlkit/gqlkit", "github.com/ubgo/gqlkit/gqlkit-commands"} {
		dir := filepath.Join(proxy, filepath.FromSlash(mod), "@v")
		write(filepath.Join(dir, "list"), "v0.999.0\n")
		write(filepath.Join(dir, "v0.999.0.info"), `{"Version":"v0.999.0","Time":"2026-01-01T00:00:00Z"}`)
		write(filepath.Join(dir, "v0.999.0.mod"), "module "+mod+"\n")
	}
	modcache, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(strings.TrimSpace(string(modcache)), "cache", "download")

	gen, err := os.ReadFile(filepath.Join("gen", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	mainGo, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(top, "files")
	write(filepath.Join(files, "gen.go"), string(gen))
	write(filepath.Join(files, "main.go"), string(mainGo))

	script := "set -e\n" + step2[0] +
		"mkdir gen && cp \"$FILES/gen.go\" gen/main.go\n" +
		strings.Join(step2[1:], "") +
		"go run ./gen > \"$FILES/summary.txt\"\n" +
		"cp \"$FILES/main.go\" main.go\n" + strings.Join(step4, "")
	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = clone
	env := []string{"FILES=" + files, "GOPROXY=file://" + filepath.ToSlash(proxy) + ",file://" + filepath.ToSlash(cache), "GOSUMDB=off", "GOFLAGS=", "GOTOOLCHAIN=local"}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k != "GOWORK" && k != "GOFLAGS" && k != "GOPROXY" && k != "GOSUMDB" && k != "GOTOOLCHAIN" {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "GOWORK=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the guide's steps fail:\n%s\n%v\nscript:\n%s", out, err, script)
	}
	got, err := os.ReadFile(filepath.Join(files, "summary.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimPrefix(summary, "$ go run ./gen\n")
	if string(got) != want {
		t.Errorf("go run ./gen printed:\n%s\nthe page shows:\n%s", got, want)
	}
	if _, err := os.Stat(filepath.Join(top, "acme", "acme")); err != nil {
		t.Errorf("Step 4 built no ./acme beside the clone: %v", err)
	}
}
