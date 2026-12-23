package commands

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// describedOwn is a flag of describe --json's "flags" (the command's own).
type describedOwn struct {
	Flag     string   `json:"flag"`
	Short    string   `json:"short"`
	Arg      string   `json:"arg"`
	Choices  []string `json:"choices"`
	Needs    []string `json:"needs"`
	Required bool     `json:"required"`
	Hidden   bool     `json:"hidden"`
}

// sampleWord is a value the runner takes for an argument of its kind, in
// a dry run.
func sampleWord(a *commandspec.Arg) string {
	switch {
	case len(a.Choices) > 0:
		return a.Choices[len(a.Choices)-1]
	case a.Kind == commandspec.ArgInt:
		return "7"
	case a.Kind == commandspec.ArgFloat:
		return "1.5"
	case a.Kind == commandspec.ArgDate:
		return "2026-01-02"
	case a.Kind == commandspec.ArgTime:
		return "2026-01-02T03:04:05Z"
	}
	return "w-" + strings.ToLower(commandspec.EnvName(a.Name))
}

// llmsUnder is the part of llms.txt under the heading that starts with
// head, up to the next heading.
func llmsUnder(page, head string) (string, bool) {
	i := strings.Index(page, head)
	if i < 0 {
		return "", false
	}
	rest := page[i+len(head):]
	if j := strings.Index(rest, "\n#"); j >= 0 {
		rest = rest[:j]
	}
	return rest, true
}

// For every list command, under every flag setting, help, describe and
// llms.txt show what the mounted command takes, read from one source:
//
//   - The positional words in the order the runner takes them: words
//     given in the help usage line's order bind to the arguments the line
//     names (a dry run shows the variables), describe's positional list is
//     that order, and llms.txt's heading is the usage line.
//   - Every flag describe names as the command's own (arguments, the
//     command's own format flag, custom flags) is named in its llms.txt
//     section with its short form, and a flag with choices completes to
//     exactly them (the format flag to its formats).
//   - A field a "needs" note names is one only the JSON gives: no required
//     field flag below it, which would make the runner send it anyway.
//
// Blind test 3 (D4, D5, D6): positionals named in another order than the
// schema's were shown in schema order; a command's own format flag had no
// short form in describe, no line in llms.txt and no completion; an object
// whose required fields all had flags was listed as only --input-json
// giving it.
func TestDescribeHelpLlmsShowWhatIsTaken(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, list := mountedBuild(t, tc.flags, tc.prefix)
			a, page := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--llms")
			reordered, formatFlags, needs := 0, 0, 0
			for _, c := range a.list.Commands {
				if c.Hidden {
					continue
				}
				path := strings.Fields(c.Name)
				cc := a.inv.app.root
				if found, rest, err := cc.Find(path); err == nil && len(rest) == 0 {
					cc = found
				}
				if cc == a.inv.app.root {
					t.Fatalf("%s: not mounted", c.Name)
				}
				parent := strings.Join(path[:len(path)-1], " ")
				head := "### `acme " + strings.TrimSpace(parent+" "+cc.Use) + "`"
				section, ok := llmsUnder(page, head)
				if !ok {
					t.Errorf("%s: llms.txt has no heading %s (the usage line)", c.Name, head)
				}
				_, out := mountedApp(t, list, tc.flags, tc.prefix, append([]string{"describe", "--json"}, path...)...)
				var d struct {
					Command struct {
						Positional []string       `json:"positional"`
						Flags      []describedOwn `json:"flags"`
						Output     struct {
							FormatFlag  string `json:"formatFlag"`
							FormatShort string `json:"formatShort"`
						} `json:"output"`
					} `json:"command"`
				}
				if err := json.Unmarshal([]byte(out), &d); err != nil {
					t.Fatal(err)
				}
				checkWordOrder(t, a, list, tc.flags, tc.prefix, c, cc.Use, d.Command.Positional, &reordered)
				for _, f := range d.Command.Flags {
					if f.Hidden {
						continue
					}
					if !strings.Contains(section, "`--"+f.Flag+"`") {
						t.Errorf("%s: llms.txt does not name --%s", c.Name, f.Flag)
					}
					if f.Short != "" && !strings.Contains(section, "`--"+f.Flag+"` (-"+f.Short+")") {
						t.Errorf("%s: llms.txt does not give --%s its short -%s", c.Name, f.Flag, f.Short)
					}
					if len(f.Choices) > 0 {
						got := complete(t, list, tc.flags, tc.prefix, append(slices.Clone(path), "--"+f.Flag, "")...)
						if !sameSet(got.words, f.Choices) {
							t.Errorf("%s --%s: completion %v, its choices %v", c.Name, f.Flag, got.words, f.Choices)
						}
					}
					if f.Flag == d.Command.Output.FormatFlag {
						formatFlags++
						if f.Short != d.Command.Output.FormatShort {
							t.Errorf("%s: format flag short %q in flags, %q in output", c.Name, f.Short, d.Command.Output.FormatShort)
						}
					}
					whole := cmp.Or(c.Whole(f.Arg), c.Arg(f.Arg))
					for _, n := range f.Needs {
						needs++
						for _, b := range c.Args {
							if b.Var == whole.Var && b.Required && b.Flag != "" && strings.HasPrefix(b.Field, n+".") {
								t.Errorf("%s: --%s needs %s, which the required --%s already sends", c.Name, f.Flag, n, b.Flag)
							}
						}
					}
				}
				if ff, ok := commandspec.CommandFormatFlag(a.list, c); ok && !slices.ContainsFunc(d.Command.Flags, func(f describedOwn) bool { return f.Flag == ff.Name }) {
					t.Errorf("%s: describe's flags do not name the format flag --%s", c.Name, ff.Name)
				}
			}
			if reordered == 0 || formatFlags == 0 || needs == 0 {
				t.Fatalf("walked %d reordered positionals, %d format flags, %d needs", reordered, formatFlags, needs)
			}
		})
	}
	// The required objects whose fields all have flags are not needs.
	_, list := mountedBuild(t, nil, "")
	l := decodeList(t, list)
	if got := l.Command("widget ship").Whole("input").Needs; !slices.Equal(got, []string{"parcels", "parcels[].label", "spot", "spot.geo", "spot.geo.lat", "spot.geo.lng"}) {
		t.Errorf("widget ship needs %v", got)
	}
}

// checkWordOrder runs c with a word per positional in the order of its
// usage line (use) and checks, from the dry run's variables, that each
// word went to the argument the line names there; positional is
// describe's list, which must name the same order.
func checkWordOrder(t *testing.T, a *App, list []byte, flags map[string]FlagName, prefix string, c *commandspec.Command, use string, positional []string, reordered *int) {
	t.Helper()
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		return
	}
	byWord := map[string]*commandspec.Arg{}
	var named []string
	for _, a := range c.Args {
		if a.Positional > 0 {
			byWord[commandspec.EnvName(a.Name)] = a
		}
	}
	if len(byWord) == 0 {
		return
	}
	argv := strings.Fields(c.Name)
	want := map[string]any{}
	for _, w := range strings.Fields(use)[1:] {
		arg := byWord[strings.TrimSuffix(w, "...")]
		if arg == nil {
			t.Errorf("%s: usage word %s is no positional argument", c.Name, w)
			return
		}
		named = append(named, arg.Name)
		v := sampleWord(arg)
		if arg.Variadic {
			argv = append(argv, v+"-1", v+"-2")
			want[arg.Name] = []any{v + "-1", v + "-2"}
		} else {
			argv = append(argv, v)
			want[arg.Name] = v
		}
	}
	if !slices.Equal(named, positional) {
		t.Errorf("%s: describe's positional %v, usage line %q", c.Name, positional, use)
	}
	var schema []string
	for _, a := range c.Args {
		if a.Positional > 0 {
			schema = append(schema, a.Name)
		}
	}
	if !slices.Equal(schema, named) {
		*reordered++
	}
	for _, x := range c.Args {
		if x.Positional == 0 && x.Needed() && x.Flag != "" && !x.Secret && x.Kind != commandspec.ArgObject && x.Kind != commandspec.ArgJSON {
			argv = append(argv, "--"+x.Flag, sampleWord(x))
		}
	}
	dry, ok := a.inv.flagMounts[mountedOf(a, c)].Get(commandspec.FlagDryRun)
	if !ok {
		return
	}
	var out bytes.Buffer
	b := mountQuiet(t, treeRoot(), list, flags, prefix, &out)
	mountedHandlers(b)
	if code := b.Run(append(argv, "--"+dry.Name)); code != 0 {
		t.Errorf("%v: exit %d: %s", argv, code, out.String())
		return
	}
	var req struct {
		Variables map[string]any `json:"variables"`
	}
	if err := json.Unmarshal(out.Bytes(), &req); err != nil {
		t.Fatalf("%v: %v: %s", argv, err, out.String())
	}
	for name, v := range want {
		gb, _ := json.Marshal(req.Variables[name])
		wb, _ := json.Marshal(v)
		if !bytes.Equal(gb, wb) {
			t.Errorf("%s: words in usage order %v sent %s=%s, want %s", c.Name, argv, name, gb, wb)
		}
	}
}

// mountedOf is the cobra command a list command is mounted as.
func mountedOf(a *App, c *commandspec.Command) *cobra.Command {
	found, _, _ := a.inv.app.root.Find(strings.Fields(c.Name))
	return found
}
