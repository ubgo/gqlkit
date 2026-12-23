package commands

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// stageSDL has a list of rows with a secret field, a page of the same
// rows and a mutation, so every kind of command prints the same shape.
const stageSDL = `
type Owner { name: String! }
type Thing { id: ID! name: String! token: String owner: Owner! }
type ThingPage { items: [Thing!]! total: Int! }
type Query {
  "Every thing" many: [Thing!]!
  "A page" page(limit: Int, offset: Int): ThingPage!
}
type Mutation { "Make some" makeMany: [Thing!]! }`

// stageFormats are list-wide formats of every kind: some read the rows'
// fields, some read one object, so most runs print and some are refused.
var stageFormats = map[string]*commandspec.Format{
	"names": {Kind: commandspec.FormatLines, Path: ".name"},
	"self":  {Kind: commandspec.FormatLines, Path: "."},
	"each":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}} {{.token}}\n{{end}}"},
	"card":  {Kind: commandspec.FormatTemplate, Text: "{{.name}} {{.token}}\n"},
	"env":   {Kind: commandspec.FormatKeyValue, Key: "id", Value: "token", Style: commandspec.KVDotenv},
	"gofmt": {Kind: commandspec.FormatGo},
}

// stageRows is what `many` answers, as a raw Go value.
func stageRows() []any {
	var out []any
	for i := 1; i <= 2; i++ {
		out = append(out, map[string]any{
			"id": fmt.Sprint("id-", i), "name": fmt.Sprint("name-", i), "token": fmt.Sprint(answerSecret, i),
			"owner": map[string]any{"name": fmt.Sprint("name-", i)},
		})
	}
	return out
}

func stageList(t *testing.T) *commandspec.List {
	t.Helper()
	custom := func(name string) *commandspec.Command {
		return &commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Print " + name, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}}
	}
	return decodeList(t, genListWith(t, stageSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Paging.PageSize = "acme", 2
		m.Output.Formats = stageFormats
		m.Secrets.Fields = []string{"Thing.token"}
		for _, n := range []string{"show-call", "show-callall", "show-raw", "show-nested"} {
			m.Add(custom(n))
		}
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
	})))
}

// stageSetup registers the custom commands: c.Print of a Call's *Result,
// of a CallAll's *Result, of a raw value, and of rows with no plain field.
func stageSetup(a *App) {
	a.Handle("show-call", func(c *Ctx) error {
		res, err := c.Call("many", nil)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("show-callall", func(c *Ctx) error {
		res, err := c.CallAll("page", nil)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("show-raw", func(c *Ctx) error { return c.Print(stageRows()) })
	a.Handle("show-nested", func(c *Ctx) error {
		return c.Print([]any{map[string]any{"owner": map[string]any{"name": "name-1"}}})
	})
	a.Format("gofmt", func(w io.Writer, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", b)
		return err
	})
}

// stageRun is one run of the walk and what it printed.
type stageRun struct {
	r    result
	sent int
}

func runStage(t *testing.T, l *commandspec.List, tty bool, args ...string) stageRun {
	t.Helper()
	s := &modelServer{schema: modelSchema(t, stageSDL), total: 5}
	r := runModelApp(t, l, s, stageSetup, func(o *Options) { o.Terminal = &Terminal{Out: tty} }, args...)
	return stageRun{r: r, sent: len(s.requests)}
}

// TestEveryKindPrintsThroughOneStage: every command kind (a generated
// list query, a mutation, a page, --all collected and streamed, a custom
// command's c.Print of a Call's and a CallAll's *Result and of a raw
// value, api graphql) × every format kind and the default × --jq or not ×
// terminal or pipe goes through the one output stage, so:
//   - a run prints something with exit 0, or is refused with exit 2 before
//     anything is sent, or with exit 12 after the request ran and with
//     nothing printed; never "<no value>";
//   - no secret is printed (none of these runs passes --show-secrets), and
//     no answer value is in an error line;
//   - c.Print of a Call's *Result prints exactly what the generated command
//     prints, and c.Print of a CallAll's *Result exactly what --all prints
//     (in a pipe --all streams JSON lines: the same items);
//   - a raw value with the same rows ends with the same exit code;
//   - --jq gives the same values on a terminal and in a pipe.
func TestEveryKindPrintsThroughOneStage(t *testing.T) {
	t.Parallel()
	l := stageList(t)
	formats := []string{"", "json", "yaml", "table", "names", "self", "each", "card", "env", "gofmt"}
	jqs := []string{"", ".", "map(.name)", ".[0]"}
	kinds := [][]string{
		{"many"}, {"make-many"}, {"page"}, {"page", "--all"}, {"show-call"}, {"show-callall"}, {"show-raw"},
		{"api", "graphql", "--query", "{ many { id name token owner { name } } }"},
	}
	for _, tty := range []bool{false, true} {
		for _, f := range formats {
			for _, jq := range jqs {
				runs := map[string]stageRun{}
				for _, kind := range kinds {
					args := append([]string{}, kind...)
					if f != "" {
						args = append(args, "-o", f)
					}
					if jq != "" {
						if kind[0] == "api" {
							args = append(args, "--jq", ".many | "+jq)
						} else {
							args = append(args, "--jq", jq)
						}
					}
					name := fmt.Sprintf("tty=%v %q", tty, args)
					got := runStage(t, l, tty, args...)
					runs[kind[0]+" "+strings.Join(kind[1:], " ")] = got
					r := got.r
					switch {
					case r.code == 0 && strings.Contains(r.stdout, "<no value>"):
						t.Errorf("%s: printed <no value>: %q", name, r.stdout)
					case r.code == 0 && strings.TrimSpace(r.stdout) == "":
						t.Errorf("%s: exit 0 with nothing printed", name)
					case r.code == 0:
					case r.code == commandspec.ExitUsage && got.sent > 0 && kind[0] != "show-call" && kind[0] != "show-callall":
						t.Errorf("%s: exit 2 after the request was sent: %s", name, r.stderr)
					case r.code == commandspec.ExitOutputFailed && r.stdout != "":
						t.Errorf("%s: exit 12 after printing %q", name, r.stdout)
					case r.code != commandspec.ExitUsage && r.code != commandspec.ExitOutputFailed:
						t.Errorf("%s: exit %d: %s", name, r.code, r.stderr)
					}
					if strings.Contains(r.stdout, answerSecret) {
						t.Errorf("%s: printed a secret: %q", name, r.stdout)
					}
					if strings.Contains(r.stderr, answerSecret) || strings.Contains(r.stderr, "name-1") {
						t.Errorf("%s: an error line holds an answer value: %s", name, r.stderr)
					}
				}
				label := fmt.Sprintf("tty=%v -o %q --jq %q", tty, f, jq)
				// same compares two runs: how they ended, and what they
				// printed byte for byte ("bytes") or as JSON values ("json").
				// A format refused is exit 2 where a document said so before
				// sending, and exit 12 where only the value in hand did (a
				// handler's requests ran first): the same refusal.
				same := func(a, b, how string) {
					ra, rb := runs[a], runs[b]
					switch {
					case refusedOrCode(ra.r.code) != refusedOrCode(rb.r.code):
						t.Errorf("%s: %s exit %d, %s exit %d: %s | %s", label, a, ra.r.code, b, rb.r.code, ra.r.stderr, rb.r.stderr)
					case how == "bytes" && ra.r.stdout != rb.r.stdout:
						t.Errorf("%s: %s printed %q, %s printed %q", label, a, ra.r.stdout, b, rb.r.stdout)
					case how == "json" && ra.r.code == 0 && !slices.Equal(jqMeaningTokens(t, "json", ra.r.stdout), jqMeaningTokens(t, "json", rb.r.stdout)):
						t.Errorf("%s: %s printed %q, %s printed %q", label, a, ra.r.stdout, b, rb.r.stdout)
					}
				}
				same("many ", "show-call ", "bytes")
				streamed := !tty && jq == "" && (f == "" || f == "json")
				if streamed {
					same("page --all", "show-callall ", "json")
				} else {
					same("page --all", "show-callall ", "bytes")
				}
				// A raw value's keys print in their own order, and it has no
				// columns of the command's for a --jq result to fit.
				switch {
				case f == "json" || f == "gofmt" || f == "" && !tty:
					same("many ", "show-raw ", "json")
				case f != "table" || jq == "":
					same("many ", "show-raw ", "code")
				}
			}
		}
	}
	// --jq has one meaning on a terminal and in a pipe, in every kind.
	for _, kind := range kinds {
		for _, jq := range jqs[1:] {
			args := append(append([]string{}, kind...), "-o", "json", "--jq", jq)
			if kind[0] == "api" {
				args[len(args)-1] = ".many | " + jq
			}
			pipe, term := runStage(t, l, false, args...), runStage(t, l, true, args...)
			if pipe.r.code != term.r.code || !slices.Equal(jqMeaningTokens(t, "json", pipe.r.stdout), jqMeaningTokens(t, "json", term.r.stdout)) {
				t.Errorf("%q: the pipe printed %q (exit %d), the terminal %q (exit %d)", args, pipe.r.stdout, pipe.r.code, term.r.stdout, term.r.code)
			}
		}
	}
}

// refusedOrCode is an exit code, with exit 2 and 12 (a format refused
// before or after sending) as one.
func refusedOrCode(code int) int {
	if code == commandspec.ExitOutputFailed {
		return commandspec.ExitUsage
	}
	return code
}

// TestDefaultTableGivesWayEverywhere: rows with no plain field print as
// JSON when the table is only the default, whichever kind printed them (a
// single page, --all, a list, a mutation, c.Print); a table named with -o
// is refused, before sending where the document says so.
func TestDefaultTableGivesWayEverywhere(t *testing.T) {
	t.Parallel()
	l := stageList(t)
	sel := []string{"--select", "owner { name }"}
	for _, kind := range [][]string{
		append([]string{"many"}, sel...), append([]string{"make-many"}, sel...), append([]string{"page"}, sel...),
		append([]string{"page", "--all"}, sel...), {"show-nested"},
	} {
		got := runStage(t, l, true, kind...)
		var v any
		if got.r.code != 0 || json.Unmarshal([]byte(got.r.stdout), &v) != nil {
			t.Errorf("%q on a terminal: exit %d %q %s, want JSON", kind, got.r.code, got.r.stdout, got.r.stderr)
		}
		named := runStage(t, l, true, append(append([]string{}, kind...), "-o", "table")...)
		want := commandspec.ExitUsage
		if kind[0] == "show-nested" {
			want = commandspec.ExitOutputFailed
		}
		if named.r.code != want || want == commandspec.ExitUsage && named.sent > 0 {
			t.Errorf("%q -o table: exit %d, sent %d: %s", kind, named.r.code, named.sent, named.r.stderr)
		}
	}
}

// TestCallResultsHoldRealValues: a *Result from c.Call and from c.CallAll
// holds the answer's real values (runner.md: Raw, real values); only
// printing masks.
func TestCallResultsHoldRealValues(t *testing.T) {
	t.Parallel()
	l := stageList(t)
	for _, call := range []string{"Call", "CallAll"} {
		var raw string
		s := &modelServer{schema: modelSchema(t, stageSDL), total: 5}
		r := runModelApp(t, l, s, func(a *App) {
			stageSetup(a)
			a.Handle("show-raw", func(c *Ctx) error {
				var res *Result
				var err error
				if call == "Call" {
					res, err = c.Call("page", nil)
				} else {
					res, err = c.CallAll("page", nil)
				}
				if err != nil {
					return err
				}
				raw = string(res.Raw)
				return c.Print(res)
			})
		}, nil, "show-raw", "-o", "json")
		if r.code != 0 || !strings.Contains(raw, answerSecret) || strings.Contains(r.stdout, answerSecret) {
			t.Errorf("%s: exit %d, Raw %q, printed %q: %s", call, r.code, raw, r.stdout, r.stderr)
		}
	}
}

// stageOnly names the calls only the output stage (stage.go, stage_print.go) may make,
// and the other files allowed one with why.
var stageOnly = map[string][]string{
	// The writers: describe and error lines print documents of their own.
	"output.Write":         {"describe.go"},
	"output.WriteJSONLine": {"describe.go", "errors.go"},
	// --jq over an answer; a resolver's pick reads a lookup's answer, which
	// is never printed.
	"jqx.Run":        {"resolve.go"},
	"jqx.RunContext": nil,
	// The page-to-items extraction and the table's own fit.
	// (stage_fit.go is the stage's check of the format).
	"output.Items":       {"stage_fit.go"},
	"output.MaskedItems": {"stage_fit.go"},
	"output.TableFits":   {"stage_fit.go"},
	"output.WriteText":   nil,
	// The masks: mask.go holds the rules, the stage applies them.
	"output.MaskWhen":     {"mask.go"},
	"output.MaskKeysWhen": {"mask.go"},
	"inv.mask":            nil,
	"inv.showSecrets":     nil,
	// Exit 12 is decided where the answer is printed.
	"inv.outputFailed": {"mount.go"}, // a failed write to stdout, whoever returned it
}

// TestOutputStageIsTheOnlyPrinter: no file but the stage writes an answer,
// runs --jq over one, masks one, takes a page's items or decides exit 12;
// a new path that does so directly fails here.
func TestOutputStageIsTheOnlyPrinter(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, file, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok {
					name = x.Name + "." + fn.Sel.Name
				} else if x, ok := fn.X.(*ast.SelectorExpr); ok {
					// p.inv.mask, s.inv.showSecrets
					name = x.Sel.Name + "." + fn.Sel.Name
				}
			}
			allowed, guarded := stageOnly[name]
			if !guarded {
				return true
			}
			found[name] = true
			if file != "stage.go" && file != "stage_print.go" && !slices.Contains(allowed, file) {
				t.Errorf("%s: %s calls %s; only the output stage (stage.go) may", fset.Position(call.Pos()), file, name)
			}
			return true
		})
	}
	for name := range stageOnly {
		if !found[name] {
			t.Errorf("nothing calls %s: the guard's list is out of date", name)
		}
	}
}
