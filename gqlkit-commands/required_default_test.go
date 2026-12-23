package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// importSDL has a required Boolean that a hook gives a default and an
// inverted flag (apply: true unless --preview), beside a plain required
// argument and a required secret one.
const importSDL = `
type Result { added: Int! }
type Query { ping: String! }
type Mutation {
  importText(text: String!, apply: Boolean!, mode: String): Result!
  importQuiet(text: String!, apply: Boolean!): Result!
  rotate(name: String!, code: String!): Result!
}
`

// importHooks: import sends its default as the hook says (SendDefault);
// import-quiet's hook sets only Default, as a hook may; rotate's code
// is a required secret with a default.
func importHooks(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Acme"}
	imp := m.Field("importText")
	imp.Name = "import"
	apply := imp.Arg("apply")
	apply.Invert, apply.Flag, apply.Default, apply.SendDefault = &commandspec.Invert{Flag: "preview"}, "preview", true, true
	apply.Doc = "Show what would change and write nothing"

	quiet := m.Field("importQuiet")
	quiet.Name = "import-quiet"
	qa := quiet.Arg("apply")
	qa.Invert, qa.Flag, qa.Default = &commandspec.Invert{Flag: "preview"}, "preview", true

	rot := m.Field("rotate")
	rot.Name = "rotate"
	pw := rot.Arg("code")
	pw.Secret, pw.Default = true, "generated"
	return nil
}

// TestRequiredWithDefaultIsNotRequired: a schema-required argument that a
// hook gives a default (an import's apply: Boolean!, true unless
// --preview) showed "(required)" in help, "required" in describe and
// llms.txt; with only Default set (no SendDefault) the runner refused the
// call. It is required only when nothing covers it.
func TestRequiredWithDefaultIsNotRequired(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, importSDL, commandgen.Hook(importHooks)))
	e.fake.on("importText", `{"added":1}`)
	e.fake.on("importQuiet", `{"added":1}`)
	e.fake.on("rotate", `{"added":1}`)

	for _, cmd := range []string{"import", "import-quiet"} {
		r := e.run("", cmd, "--help")
		if r.code != 0 {
			t.Fatalf("%s --help: exit %d %s", cmd, r.code, r.stderr)
		}
		for _, line := range strings.Split(r.stdout, "\n") {
			if strings.Contains(line, "--preview") && strings.Contains(line, "required") {
				t.Errorf("%s --help marks --preview required: %q", cmd, line)
			}
		}
	}

	r := e.run("", "describe", "import", "--json")
	if r.code != 0 {
		t.Fatalf("describe: exit %d %s", r.code, r.stderr)
	}
	var d struct {
		Command struct {
			Flags []map[string]any `json:"flags"`
		} `json:"command"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
		t.Fatal(err)
	}
	for _, f := range d.Command.Flags {
		if f["flag"] == "preview" && f["required"] == true {
			t.Errorf("describe import: --preview required: %v", f)
		}
	}

	r = e.run("", "describe", "--llms")
	for _, line := range strings.Split(r.stdout, "\n") {
		if strings.HasPrefix(line, "- `--preview`") && strings.Contains(line, "required") {
			t.Errorf("llms.txt marks --preview required: %q", line)
		}
	}

	// Both run without --preview and send apply: true; --preview sends false.
	for _, tc := range []struct {
		args  []string
		field string
		apply bool
	}{
		{[]string{"import", "--text", "A=1"}, "importText", true},
		{[]string{"import", "--text", "A=1", "--preview"}, "importText", false},
		{[]string{"import-quiet", "--text", "A=1"}, "importQuiet", true},
	} {
		before := len(e.fake.requests())
		r := e.run("", tc.args...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d %s", tc.args, r.code, r.stderr)
		}
		reqs := e.fake.requests()
		if len(reqs) != before+1 {
			t.Fatalf("%v: sent %d requests", tc.args, len(reqs)-before)
		}
		if got := reqs[len(reqs)-1].Variables["apply"]; got != tc.apply {
			t.Errorf("%v: apply = %v, want %v", tc.args, got, tc.apply)
		}
	}

	// A required secret with a default is sent with it, never prompted for.
	r = e.run("", "rotate", "--name", "db")
	if r.code != 0 {
		t.Fatalf("rotate: exit %d %s", r.code, r.stderr)
	}

	// An argument nothing covers stays required: help says so, a call
	// without it is refused and sends nothing.
	r = e.run("", "import", "--help")
	if !strings.Contains(r.stdout, "(required)") {
		t.Errorf("import --help: --text lost (required):\n%s", r.stdout)
	}
	before := len(e.fake.requests())
	r = e.run("", "import")
	if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "--text is required") {
		t.Errorf("import without --text: exit %d %s", r.code, r.stderr)
	}
	if len(e.fake.requests()) != before {
		t.Error("import without --text sent a request")
	}
}
