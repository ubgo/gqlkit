// Package shipped sweeps the examples of the repository as a person gets them:
// each is built, its help is compared with the kept one, and its flags are typed
// in a process of its own.
package shipped

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const examples = "../../../../examples/commands"

// example is how one of them is built and told where its server is.
type example struct {
	name, schema string
	// host is the variable with the server's address, and path what follows it.
	host, path string
	kinds      map[string]string
	rootFlags  []string
	// swap is text of its main.go and what stands there instead, for the two
	// that have no such variable.
	swap    [2]string
	allowed map[string]string
	unswept map[string]string
}

var all = []example{
	{name: "acme", schema: "../../../mockapi/graph/schema.graphqls", host: "ACME_HOST", kinds: map[string]string{"DateTime": commandspec.ArgTime, "Metadata": commandspec.ArgJSON}},
	{name: "custom", schema: "schema.graphqls", host: "WIDGETS_HOST", rootFlags: []string{"workspace", "project"}},
	{name: "output", schema: "fakeapi/schema.graphqls", host: "ACME_ENV_HOST", kinds: map[string]string{"DateTime": commandspec.ArgTime}},
	{name: "paging", schema: "schema.graphql", host: "SHOP_HOST"},
	{name: "shaping", schema: "schema/shop.graphqls", host: "SWEPT_HOST", swap: [2]string{"store.New().Send", `commands.HTTPSender(os.Getenv("SWEPT_HOST"), nil); _ = store.New`}},
	{name: "start", schema: "schema.graphqls", host: "SWEPT_HOST", swap: [2]string{`"http://localhost:8081/query"`, `os.Getenv("SWEPT_HOST")`}},
}

func TestSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("the sweep starts some ten thousand processes")
	}
	if _, err := os.Stat(examples); err != nil {
		t.Skip("the module stands without the repository's examples")
	}
	for _, x := range all {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(examples, x.name)
			text, err := os.ReadFile(filepath.Join(dir, x.schema))
			if err != nil {
				t.Fatal(err)
			}
			schema, bad := gqlparser.LoadSchema(&ast.Source{Input: string(text)})
			if bad != nil {
				t.Fatal(bad)
			}
			program := x.build(t, dir)
			if x.name != "acme" { // its own test keeps its help
				t.Run("help", func(t *testing.T) {
					harness.CompareHelp(t, x.name+".help.golden", x.name, func(args ...string) harness.Result {
						out, err := exec.Command(program, args...).Output()
						if err != nil {
							t.Fatalf("%v: %v", args, err)
						}
						return harness.Result{Stdout: string(out)}
					})
				})
			}
			(&harness.Sweep{
				Schema: schema, Kinds: x.kinds, RootFlags: x.rootFlags, Allowed: x.allowed, Unswept: x.unswept,
				Resolvers: []func(c *harness.Call) any{harness.MadeUp(schema, x.kinds)},
				Run: func(t *testing.T, resolve func(c *harness.Call) any) func([]string, string) (harness.Result, []harness.Request) {
					url, begin, requests := harness.Serve(t, schema, resolve)
					home := t.TempDir()
					return func(args []string, stdin string) (harness.Result, []harness.Request) {
						begin()
						cmd := exec.Command(program, args...)
						cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), x.host + "=" + url + x.path}
						cmd.Stdin = strings.NewReader(stdin)
						var out, errs bytes.Buffer
						cmd.Stdout, cmd.Stderr = &out, &errs
						var exit *exec.ExitError
						if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
							t.Fatal(err)
						}
						return harness.Result{Code: cmd.ProcessState.ExitCode(), Stdout: out.String(), Stderr: errs.String()}, requests()
					}
				},
			}).Test(t)
		})
	}
}

// build compiles the example, with swap applied to a copy of its main.go.
func (x example) build(t *testing.T, dir string) string {
	t.Helper()
	tmp := t.TempDir()
	program := filepath.Join(tmp, x.name+".exe")
	args := []string{"build", "-o", program}
	if x.swap[0] != "" {
		main, err := filepath.Abs(filepath.Join(dir, "main.go"))
		if err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(main)
		if err != nil || !strings.Contains(string(text), x.swap[0]) {
			t.Fatalf("main.go of %s has no %s: %v", x.name, x.swap[0], err)
		}
		other := filepath.Join(tmp, "main.go")
		overlay, _ := json.Marshal(map[string]map[string]string{"Replace": {main: other}})
		swapped := strings.Replace(string(text), x.swap[0], x.swap[1], 1)
		if err := errors.Join(os.WriteFile(other, []byte(swapped), 0o600), os.WriteFile(filepath.Join(tmp, "overlay.json"), overlay, 0o600)); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-overlay", filepath.Join(tmp, "overlay.json"))
	}
	cmd := exec.Command("go", append(args, ".")...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return program
}
