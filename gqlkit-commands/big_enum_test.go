package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// bigEnumSDL has a 600-value enum as an argument, a list argument, an
// input field (a flattened field flag) and beside a 3-value one.
func bigEnumSDL() string {
	vals := make([]string, 600)
	for i := range vals {
		vals[i] = fmt.Sprintf("SHADE_%03d", i)
	}
	return `enum Shade { ` + strings.Join(vals, " ") + ` }
enum Size { S M L }
type W { id: ID! }
input PaintInput { shade: Shade! size: Size }
type Query { widgets(shade: Shade, shades: [Shade!], size: Size): [W!]! }
type Mutation { paint(input: PaintInput!): W! }`
}

// maxNoteLine is the longest line help, llms.txt or an error line may
// print for a value's choices.
const maxNoteLine = 400

// TestBigEnumIsCappedInline: an enum or a custom flag's choices with
// hundreds of values names the first few inline in help, llms.txt and
// an error line, and counts the rest, pointing at completion and
// describe --json (which lists them all); a short one is named whole.
// Blind test 4, E15.
func TestBigEnumIsCappedInline(t *testing.T) {
	t.Parallel()
	many := make([]string, 600)
	for i := range many {
		many[i] = fmt.Sprintf("c%03d", i)
	}
	list := genListWith(t, bigEnumSDL(), commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(&commandspec.Command{Name: "tint", Kind: commandspec.KindCustom, Summary: "Tint", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"colour": {Type: commandspec.CustomFlagString, Doc: "the colour", Choices: many},
			"tone":   {Type: commandspec.CustomFlagString, Doc: "the tone", Choices: []string{"warm", "cold"}},
		}}})
		return nil
	}))
	e := newEnv(t, list)
	e.setup = func(a *App) { a.Handle("tint", func(*Ctx) error { return nil }) }
	outputs := map[string]string{}
	for _, args := range [][]string{{"widgets", "--help"}, {"paint", "--help"}, {"tint", "--help"}, {"describe", "--llms"}} {
		r := e.run("", args...)
		outputs[strings.Join(args, " ")] = r.stdout
	}
	for _, args := range [][]string{{"widgets", "--shade", "nope"}, {"widgets", "--shades", "nope"}, {"paint", "--shade", "nope"}, {"paint", "--input-json", `{"shade":"nope"}`}, {"tint", "--colour", "nope"}} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage {
			t.Errorf("%v: exit %d, want 2: %s", args, r.code, r.stderr)
		}
		outputs[strings.Join(args, " ")] = r.stderr
	}
	for name, out := range outputs {
		for _, line := range strings.Split(out, "\n") {
			if len(line) > maxNoteLine {
				t.Errorf("%s: a line of %d characters: %.120s...", name, len(line), line)
			}
		}
		if !strings.Contains(out, "SHADE_000") && !strings.Contains(out, "c000") {
			t.Errorf("%s: names none of the first values:\n%s", name, out)
		}
		if !strings.Contains(out, "more") || !strings.Contains(out, "describe --json") {
			t.Errorf("%s: does not count the rest or point at describe --json:\n%s", name, out)
		}
	}
	for _, name := range []string{"widgets --help", "describe --llms"} {
		if !strings.Contains(outputs[name], "one of S|M|L") {
			t.Errorf("%s: a short enum is not named whole:\n%s", name, outputs[name])
		}
	}
	if !strings.Contains(outputs["tint --help"], "one of warm|cold") {
		t.Errorf("a short custom flag's choices are not named whole:\n%s", outputs["tint --help"])
	}
	// describe --json lists every value.
	if r := e.run("", "describe", "--json", "widgets"); !strings.Contains(r.stdout, "SHADE_599") {
		t.Errorf("describe --json widgets does not list every value")
	}
}
