package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestArgumentAndFieldSaidAlike (blind test 8, J51): what help, describe
// and llms.txt say of an argument's flag they say of the flag of an input
// object's field of the same type too, one and two levels down: every leaf
// of parityLeaves through every shape of parityShapes, optional, needed
// and with a default. What a list of lists holds was said of an argument
// only.
//
// TestArgumentAndFieldChecksAlike compares what the two take, not what is
// said of them, and TestFactsAgreeEverywhere had arguments only.
func TestArgumentAndFieldSaidAlike(t *testing.T) {
	t.Parallel()
	defaults := map[string]string{"String": `"a"`, "ID": `"a"`, "Int": "5", "Float": "1.5", "Boolean": "true", "Genre": "FICTION", "Big": "5", "Dec": "1.5", "Day": `"2030-01-02"`}
	for _, l := range parityLeaves {
		if l.name == "Size" {
			continue // objects in an input object have no flag: --in-json says its needs
		}
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			var types []string
			for _, s := range parityShapes {
				typ := fmt.Sprintf(s, l.name)
				types = append(types, typ)
				if def := defaults[l.name]; def != "" {
					depth := strings.Count(s, "[")
					types = append(types, typ+" = "+strings.Repeat("[", depth)+def+strings.Repeat("]", depth))
				}
			}
			saidAlike(t, types)
		})
	}
}

// saidAlike compares the flag --v of arg<n>(v: T), one<n>(in: {v: T}) and
// two<n>(in: {at: {v: T}}) for every type T.
func saidAlike(t *testing.T, types []string) {
	t.Helper()
	var sdl, query strings.Builder
	sdl.WriteString("scalar JSON\nscalar Big\nscalar Dec\nscalar When\nscalar Day\nenum Genre { FICTION HISTORY }\n")
	for i, typ := range types {
		v := "\"What it `holds`\" v: " + typ
		fmt.Fprintf(&sdl, "input One%d { %s }\ninput Two%d { at: One%d! }\n", i, v, i, i)
		fmt.Fprintf(&query, "arg%d(%s): String one%d(in: One%d!): String two%d(in: Two%d!): String\n", i, v, i, i, i, i)
	}
	list := genListWith(t, sdl.String()+"type Query {\n"+query.String()+"}", commandgen.Config{
		Scalars:      map[string]string{"JSON": commandspec.ArgJSON, "Big": commandspec.ArgInt, "Dec": commandspec.ArgFloat, "When": commandspec.ArgTime, "Day": commandspec.ArgDate},
		InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
	}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		return nil
	}))
	e := newEnv(t, list)
	page := e.run("", "describe", "--llms").stdout
	said := func(command string) (help, llms, describe string) {
		help = strings.Join(strings.Fields(lineWith(e.run("", command, "--help").stdout, "--v ")), " ")
		llms = lineWith(llmsSection(page, "acme", command), "`--v`")
		var d struct {
			Command struct{ Flags []map[string]any }
		}
		if r := e.run("", "describe", "--json", command); json.Unmarshal([]byte(r.stdout), &d) != nil {
			t.Fatalf("describe %s: %s%s", command, r.stdout, r.stderr)
		}
		for _, f := range d.Command.Flags {
			if f["flag"] == "v" {
				delete(f, "arg") // its path in the call: v, in.v, in.at.v
				b, _ := json.Marshal(f)
				describe = string(b)
			}
		}
		return help, llms, describe
	}
	for i, typ := range types {
		help, llms, describe := said(fmt.Sprintf("arg%d", i))
		if help == "" || llms == "" || describe == "" {
			t.Fatalf("%s: nothing said of --v: %q %q %q", typ, help, llms, describe)
		}
		for _, level := range []string{"one", "two"} {
			h, l, d := said(fmt.Sprintf("%s%d", level, i))
			for _, c := range []struct{ where, got, want string }{{"help", h, help}, {"llms.txt", l, llms}, {"describe", d, describe}} {
				if c.got != c.want {
					t.Errorf("%s, %s level down, %s says\n  %s\nof the argument\n  %s", typ, level, c.where, c.got, c.want)
				}
			}
		}
	}
}
