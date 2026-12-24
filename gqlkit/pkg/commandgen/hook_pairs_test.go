package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const pairSDL = `
type Query {
  bolts(limit: Int, offset: Int, name: String, open: Boolean, tone: Tone, tags: [String!], in: In): [Bolt!]
  boltId(slug: String): ID
}
enum Tone { WARM COLD }
input In { note: String }
type Bolt { id: ID name: String }`

// argStep is one thing a hook asks of an argument, and how the generated
// argument shows that it holds.
type argStep struct {
	name string
	do   func(m *Model, c *commandspec.Command, a *commandspec.Arg) error
	kept func(c *commandspec.Command, a *commandspec.Arg) bool
}

// setStep is a step that sets fields of the argument.
func setStep(name string, do func(a *commandspec.Arg), kept func(a *commandspec.Arg) bool) argStep {
	return argStep{name,
		func(_ *Model, _ *commandspec.Command, a *commandspec.Arg) error { do(a); return nil },
		func(_ *commandspec.Command, a *commandspec.Arg) bool { return kept(a) }}
}

// argSteps is every step that says something about argument arg.
func argSteps(arg string) []argStep {
	type A = commandspec.Arg
	filledBy := func(_ *commandspec.Command, a *A) bool { return a.Source != nil && a.Source.Value == "v" }
	sample := map[string]string{"limit": "2", "offset": "2", "tone": "COLD", "open": "true"}[arg]
	if sample == "" {
		sample = "w1"
	}
	return []argStep{
		{"Fill", func(m *Model, c *commandspec.Command, _ *A) error { return m.Fill(c, arg, "v") }, filledBy},
		{"FillAll", func(m *Model, _ *commandspec.Command, _ *A) error { return m.FillAll(arg, "v") }, filledBy},
		{"Positional", func(m *Model, c *commandspec.Command, _ *A) error { return m.Positional(c, arg) }, func(_ *commandspec.Command, a *A) bool { return a.Positional == 1 }},
		{"Page", func(m *Model, c *commandspec.Command, _ *A) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset})
		}, func(c *commandspec.Command, _ *A) bool { return c.Paging != nil && c.Paging.Limit == "limit" }},
		setStep("Source value", func(a *A) { a.Source = &commandspec.ArgSource{Value: "v"} }, func(a *A) bool { return a.Source != nil && a.Source.Value == "v" }),
		setStep("Source lookup", func(a *A) { a.Source = &commandspec.ArgSource{Resolve: "boltId"} }, func(a *A) bool { return a.Source != nil && a.Source.Resolve == "boltId" }),
		setStep("Flag", func(a *A) { a.Flag = "other" }, func(a *A) bool { return a.Flag == "other" }),
		setStep("Short", func(a *A) { a.Short = "x" }, func(a *A) bool { return a.Short == "x" && a.Flag != "" }),
		setStep("HiddenFlag", func(a *A) { a.HiddenFlag = true }, func(a *A) bool { return a.HiddenFlag || a.Flag == "" && a.Global == "" }),
		setStep("Secret", func(a *A) { a.Secret = true }, func(a *A) bool { return a.Secret }),
		setStep("Default", func(a *A) { a.Default = sample }, func(a *A) bool { return a.Default != nil && a.SendDefault }),
		setStep("Required", func(a *A) { a.Required = true }, func(a *A) bool { return a.Required }),
		setStep("Choices", func(a *A) { a.Choices = []string{sample} }, func(a *A) bool { return len(a.Choices) == 1 }),
		setStep("File", func(a *A) { a.File = true }, func(a *A) bool { return a.File }),
		setStep("Bool", func(a *A) { a.Bool = &commandspec.BoolMap{Flag: "warm", True: "WARM", False: "COLD"} }, func(a *A) bool { return a.Bool != nil && a.Flag == "warm" }),
		setStep("Invert", func(a *A) { a.Invert = &commandspec.Invert{Flag: "shut"} }, func(a *A) bool { return a.Invert != nil && a.Flag == "shut" }),
		setStep("Doc", func(a *A) { a.Doc = "The text." }, func(a *A) bool { return a.Doc == "The text." }),
	}
}

// runPair generates the list with the steps in this order; text is what
// came of it, the error or every file and the summary.
func runPair(t *testing.T, arg string, steps ...argStep) (text string, c *commandspec.Command) {
	t.Helper()
	res, err := gen(t, pairSDL, Hook(named), Hook(func(m *Model) error {
		m.Values = map[string]*commandspec.Value{"v": {Flag: commandspec.Ptr("")}, "slug": {Flag: commandspec.Ptr("slug")}, "w": {Flag: commandspec.Ptr("")}}
		m.Arguments = map[string]*commandspec.ListBinding{"boltId": {Resolve: &commandspec.Resolve{Uses: []string{"slug"}, Query: "query($slug: String) { boltId(slug: $slug) }", Pick: ".boltId"}}}
		c := m.Field("bolts")
		for _, s := range steps {
			if err := s.do(m, c, c.Arg(arg)); err != nil {
				return err
			}
		}
		return nil
	}))
	if err != nil {
		return "error: " + err.Error(), nil
	}
	var b strings.Builder
	for _, name := range sortedKeys(res.Files) {
		b.Write(res.Files[name])
	}
	return b.String() + res.Summary.Text(), res.Model.Field("bolts")
}

// overrides are the pairs of which the later step is meant to replace the
// earlier one: a whole Source set after a helper filled the argument. The
// other way round the helper would undo the Source, and is refused.
func overrides(first, last string) bool {
	return strings.HasPrefix(first, "Fill") && last == "Source lookup"
}

// TestStepPairsOnOneArgument asks every two things of one argument, in both
// orders, for arguments of seven kinds: the outcome is the same, both hold
// or generation fails, and a failure of two that would hold alone names both.
func TestStepPairsOnOneArgument(t *testing.T) {
	t.Parallel()
	for _, arg := range []string{"limit", "offset", "name", "open", "tone", "tags", "in.note"} {
		steps := argSteps(arg)
		for i, a := range steps {
			t.Run(arg+" "+a.name, func(t *testing.T) {
				t.Parallel()
				for _, b := range steps[i+1:] {
					if a.name == "Source value" && b.name == "Source lookup" {
						continue // one field set twice: Go keeps the last
					}
					at := fmt.Sprintf("%s: %s and %s", arg, a.name, b.name)
					ab, c := runPair(t, arg, a, b)
					ba, _ := runPair(t, arg, b, a)
					if overrides(a.name, b.name) {
						if c == nil || !b.kept(c, c.Arg(arg)) || !strings.Contains(ba, "is filled by the resolver boltId, which a hook set (Arg.Source), and by the value v") {
							t.Errorf("%s: %.300s\n%.300s", at, ab, ba)
						}
						continue
					}
					if ab != ba {
						t.Errorf("%s differ by order:\n%.300s\n%.300s", at, ab, ba)
					}
					if c != nil && (!a.kept(c, c.Arg(arg)) || !b.kept(c, c.Arg(arg))) {
						t.Errorf("%s: one is undone without a word: %+v", at, *c.Arg(arg))
					}
				}
			})
		}
	}
}

// TestStepTriplesOnAFilledArgument asks three things of a text argument, in
// all six orders.
func TestStepTriplesOnAFilledArgument(t *testing.T) {
	t.Parallel()
	var steps []argStep
	for _, s := range argSteps("name") {
		if strings.Contains(" Fill Positional Flag Short HiddenFlag Secret ", " "+s.name+" ") {
			steps = append(steps, s)
		}
	}
	for i := range steps {
		for j := i + 1; j < len(steps); j++ {
			for k := j + 1; k < len(steps); k++ {
				a, b, c := steps[i], steps[j], steps[k]
				want, cmd := runPair(t, "name", a, b, c)
				for _, order := range [][]argStep{{a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}} {
					if got, _ := runPair(t, "name", order...); got != want {
						t.Errorf("%s, %s, %s: another order gives\n%.300s\nnot\n%.300s", a.name, b.name, c.name, got, want)
					}
				}
				for _, s := range []argStep{a, b, c} {
					if cmd != nil && !s.kept(cmd, cmd.Arg("name")) {
						t.Errorf("%s, %s, %s: %s is undone without a word", a.name, b.name, c.name, s.name)
					}
				}
			}
		}
	}
}

// TestPairsNameBothSteps holds the messages of the pairs that cannot both
// be, and of the fills that would replace one another.
func TestPairsNameBothSteps(t *testing.T) {
	t.Parallel()
	step := map[string]argStep{}
	for _, s := range argSteps("name") {
		step[s.name] = s
	}
	limit := map[string]argStep{}
	for _, s := range argSteps("limit") {
		limit[s.name] = s
	}
	other := func(name string, f func(m *Model, c *commandspec.Command) error) argStep {
		return argStep{name: name, do: func(m *Model, c *commandspec.Command, _ *commandspec.Arg) error { return f(m, c) }}
	}
	fillW := other("Fill w", func(m *Model, c *commandspec.Command) error { return m.Fill(c, "name", "w") })
	allW := other("FillAll w", func(m *Model, _ *commandspec.Command) error { return m.FillAll("name", "w") })
	for _, tc := range []struct {
		arg         string
		first, last argStep
		want        string // "" generates
	}{
		{"name", step["Positional"], step["Fill"], "argument name: m.Positional takes it as a word, and m.Fill fills it from the value v: keep one"},
		{"name", step["Positional"], step["FillAll"], "argument name: m.Positional takes it as a word, and m.FillAll fills it from the value v: keep one"},
		{"name", step["Short"], step["Fill"], "argument name: Short gives it -x, and m.Fill fills it from the value v and takes its flag away: set Flag too, or drop Short"},
		{"open", step["Flag"], step["Invert"], "argument open: Flag names its flag --other, and Invert.Flag names it --shut: keep one"},
		{"tone", step["Flag"], step["Bool"], "argument tone: Flag names its flag --other, and Bool.Flag names it --warm: keep one"},
		{"limit", limit["Short"], limit["Page"], "argument limit: Short gives it -x, and m.Page gives its --limit to the runner's own flag"},
		{"limit", limit["HiddenFlag"], limit["Page"], "argument limit: HiddenFlag hides it, and m.Page gives its --limit to the runner's own flag"},
		{"name", step["Source value"], fillW, "Fill bolt list: argument name is filled by the value v, which a hook set (Arg.Source), and by the value w: keep one"},
		{"name", step["Fill"], allW, "FillAll: argument name of bolt list is filled by the value v (m.Fill), and by the value w: keep one, or call m.Fill after m.FillAll"},
		{"name", step["FillAll"], fillW, ""},
		{"name", step["Fill"], fillW, ""},
		{"name", step["Positional"], step["Source lookup"], ""},
		{"name", step["Source lookup"], step["Positional"], ""},
	} {
		got, _ := runPair(t, tc.arg, tc.first, tc.last)
		if failed := strings.HasPrefix(got, "error: "); failed != (tc.want != "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %s then %s: %.400s, want %q", tc.arg, tc.first.name, tc.last.name, got, tc.want)
		}
	}
}
