package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// putPath sets a needs path ("f1[].f2", "f1.v") inside obj: v is a leaf
// text, anything else an object, with one item per list level.
func putPath(obj map[string]any, path string) {
	parts := strings.Split(path, ".")
	for i, p := range parts {
		name := strings.TrimRight(p, "[]")
		if name == "v" {
			obj["v"] = "x"
			return
		}
		next, lists := map[string]any(nil), strings.Count(p, "[]")
		if have, ok := obj[name]; ok {
			for {
				l, isList := have.([]any)
				if !isList {
					break
				}
				if len(l) == 0 {
					// The object was given as an empty list: now an item.
					have = nil
					break
				}
				have = l[0]
			}
			next, _ = have.(map[string]any)
		}
		if next == nil {
			next = map[string]any{}
			if i == len(parts)-1 {
				lists = 0
			}
			var v any = next
			for range lists {
				v = []any{v}
			}
			obj[name] = v
		}
		obj = next
	}
}

// TestNeedsConditionsFollowed (blind test 5, F13): every shape of nested
// input objects (required and optional objects, lists, lists of lists, up
// to three deep) under a required and an optional argument at every
// Flatten level, given as describe --json says: what "needs" and
// "required" name is enough to send the call; the object a "needsWhen" or
// "requiredWhen" names, given empty, is refused, and holding the fields
// named with it is enough again. Help and llms.txt say the same words.
//
// Before, a required field of an optional object (auth.tls.privateKey) was
// in the same "must hold" list as the fields of every call.
func TestNeedsConditionsFollowed(t *testing.T) {
	matrix(t)
	t.Parallel()
	all := append([]shape{nil}, shapes()...)
	for _, levels := range []int{0, 1, 2, 4} {
		// Small apps: every run mounts its whole list.
		for some := range slices.Chunk(all, 12) {
			t.Run(fmt.Sprintf("flatten %d %s", levels, some[0].name()), func(t *testing.T) {
				t.Parallel()
				followNeeds(t, levels, some)
			})
		}
	}
}

func followNeeds(t *testing.T, levels int, all []shape) {
	var sdl, ops strings.Builder
	for i, s := range all {
		for j, l := range s {
			fmt.Fprintf(&sdl, "input S%dL%d { f%d: %s }\n", i, j, j+1, fmt.Sprintf(l.sdl, fmt.Sprintf("S%dL%d", i, j+1)))
		}
		fmt.Fprintf(&sdl, "input S%dL%d { v: String! }\n", i, len(s))
		fmt.Fprintf(&ops, "  must%03d(input: S%dL0!): Boolean\n  may%03d(input: S%dL0): Boolean\n", i, i, i, i)
	}
	list := genListWith(t, sdl.String()+"type Query { ping: Boolean }\ntype Mutation {\n"+ops.String()+"}\n", commandgen.Config{
		InputObjects: commandgen.InputObjects{Flatten: &levels},
		Naming:       commandgen.Naming{Command: func(op *commandgen.Operation) string { return op.Name }},
	}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	e := newEnv(t, list)
	page := e.run("", "describe", "--llms").stdout
	conditional := 0
	for i, s := range all {
		for _, op := range []string{"must", "may"} {
			name := fmt.Sprintf("%s%03d", op, i)
			id := fmt.Sprintf("flatten %d %s %s", levels, op, s.name())
			var d struct {
				Command struct {
					Flags []struct {
						Flag         string             `json:"flag"`
						Arg          string             `json:"arg"`
						Required     bool               `json:"required"`
						RequiredWhen string             `json:"requiredWhen"`
						Needs        []string           `json:"needs"`
						NeedsWhen    []commandspec.Need `json:"needsWhen"`
					} `json:"flags"`
				} `json:"command"`
			}
			if err := json.Unmarshal([]byte(e.run("", "describe", "--json", name).stdout), &d); err != nil {
				t.Fatal(err)
			}
			var always, texts []string
			when := map[string][]string{}
			whole := ""
			for _, f := range d.Command.Flags {
				field := strings.TrimPrefix(f.Arg, "input.")
				if f.Arg == "input" {
					whole = f.Flag
					always = append(always, f.Needs...)
					groups := map[string][]string{}
					for _, n := range f.NeedsWhen {
						when[n.When] = append(when[n.When], n.Field)
						groups[n.When] = append(groups[n.When], n.Field)
					}
					if f.Needs != nil {
						texts = append(texts, "must hold "+strings.Join(f.Needs, ", "))
					}
					for w, fields := range groups {
						texts = append(texts, "must hold "+strings.Join(fields, ", ")+" when "+w+" is given")
					}
				} else if f.Required {
					always = append(always, field)
				} else if f.RequiredWhen != "" {
					w := strings.TrimPrefix(f.RequiredWhen, "input.")
					when[w] = append(when[w], field)
					texts = append(texts, "required when "+f.RequiredWhen+" is given")
				}
			}
			help := e.run("", name, "--help").stdout
			for _, w := range texts {
				if !strings.Contains(help, w) || !strings.Contains(llmsSection(page, "acme", name), w) {
					t.Errorf("%s: help or llms.txt does not say %q:\n%s", id, w, help)
				}
			}
			run := func(obj map[string]any) result {
				e.sent = 0
				if obj == nil {
					return e.run("", name, "--dry-run")
				}
				js, _ := json.Marshal(obj)
				return e.run("", name, "--dry-run", "--"+whole, string(js))
			}
			enough := func(what string, obj map[string]any) {
				if r := run(obj); r.code != 0 {
					t.Errorf("%s: %s is said to be enough (%v): exit %d %s", id, what, obj, r.code, r.stderr)
				}
			}
			base := func() map[string]any {
				obj := map[string]any{}
				for _, p := range always {
					putPath(obj, p)
				}
				return obj
			}
			if op == "may" {
				enough("nothing", nil)
				if len(always) > 0 {
					t.Errorf("%s: %v is always needed of an optional argument", id, always)
				}
			} else {
				enough("needs", base())
			}
			for w, fields := range when {
				conditional++
				obj := base()
				if w != "input" {
					putPath(obj, w+strings.Repeat("[]", brackets(s, w))+".x")
					drop(obj)
				}
				if r := run(obj); r.code != commandspec.ExitUsage {
					t.Errorf("%s: %v is said to be needed when %s is given; %v: exit %d %s", id, fields, w, obj, r.code, r.stderr)
				}
				for _, p := range fields {
					putPath(obj, p)
				}
				enough(fmt.Sprintf("%v with %s", fields, w), obj)
			}
		}
	}
	if conditional == 0 {
		t.Fatal("no conditional field was walked")
	}
}

// brackets is how many list levels the shape has at a path that ends
// without them.
func brackets(s shape, path string) int {
	n := strings.Count(path, ".")
	if n < len(s) {
		return s[n].lists
	}
	return 0
}

// drop removes the marker field x that made an object appear.
func drop(v any) {
	switch v := v.(type) {
	case map[string]any:
		delete(v, "x")
		for _, x := range v {
			drop(x)
		}
	case []any:
		for _, x := range v {
			drop(x)
		}
	}
}

// TestConfirmConditionsDescribed (blind test 5, F10): always, When, If and
// both × plain and typed back × --yes and --confirm on and off × a run
// whose condition is true and one where it is false. The page says "Asks"
// only where every run asks and "May ask" with the condition elsewhere,
// and describe has it as asks, when and if.
//
// Before, llms.txt said "Asks before running" of a command that ran at
// once below its threshold, and describe left Confirm.If out.
func TestConfirmConditionsDescribed(t *testing.T) {
	t.Parallel()
	big := func(vars map[string]any) bool { return vars["id"] == "big" }
	const when = `.id == "big"`
	for _, tc := range []struct {
		name string
		c    commandspec.Confirm
		if_  bool
		line string
		desc string
	}{
		{"always", commandspec.Confirm{}, false, "Asks before running", `"asks":"always"`},
		{"when", commandspec.Confirm{When: when}, false, "May ask before running (only when the jq expression `" + when + "` is true of the variables, defaults included)", `"asks":"sometimes","when":".id == \"big\""`},
		{"if", commandspec.Confirm{}, true, "May ask before running (a condition in the app's code decides)", `"asks":"sometimes","if":"a condition in the app's code"`},
		{"if over when", commandspec.Confirm{When: "false"}, true, "May ask before running (a condition in the app's code decides)", `"asks":"sometimes","if":"a condition in the app's code"`},
	} {
		for _, match := range []string{"", "id"} {
			for _, off := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s match=%s off=%v", tc.name, match, off), func(t *testing.T) {
					t.Parallel()
					list := genListWith(t, `type Query { ping: Boolean } type Mutation { drop(id: ID!): Boolean! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
						m.App.Name = "acme"
						c := tc.c
						c.Match = match
						m.Field("drop").Confirm = &c
						return nil
					}))
					e := newEnv(t, list)
					e.fake.on("drop", "true")
					e.edit = func(l *commandspec.List) {
						if tc.if_ {
							l.Command("drop").Confirm.If = big
						}
					}
					if off {
						e.flags = map[string]FlagName{commandspec.FlagYes: {Off: true}, commandspec.FlagConfirm: {Off: true}}
					}
					section := llmsSection(e.run("", "describe", "--llms").stdout, "acme", "drop")
					next := map[bool]string{true: ": type the value", false: map[bool]string{true: "; without a terminal", false: "; pass --yes"}[off]}[match != ""]
					if !strings.Contains(section, tc.line+next) {
						t.Errorf("llms.txt does not say %q:\n%s", tc.line+next, section)
					}
					if d := e.run("", "describe", "--json", "drop").stdout; !strings.Contains(d, tc.desc+"}") {
						t.Errorf("describe does not hold %s: %s", tc.desc, d)
					}
					sometimes := tc.name != "always"
					silent := "When it does not ask, it runs at once"
					if match != "" && !off {
						silent += " unless --confirm has another value (exit 10)"
					}
					if got := strings.Contains(section, silent+". --dry-run shows the question"); got != sometimes {
						t.Errorf("the page says a run may not ask: %v, want %v:\n%s", got, sometimes, section)
					}
					for id, asks := range map[string]bool{"big": true, "small": !sometimes} {
						r := e.run("", "drop", "--id", id)
						if got := r.code == commandspec.ExitConfirmationRequired; got != asks || !asks && r.code != 0 {
							t.Errorf("--id %s: exit %d, asks %v, want %v: %s", id, r.code, got, asks, r.stderr)
						}
						if dry := e.run("", "drop", "--id", id, "--dry-run").stdout; strings.Contains(dry, `"confirm":`) != asks {
							t.Errorf("--id %s: the dry run shows the question: %v, want %v: %s", id, !asks, asks, dry)
						}
					}
				})
			}
		}
	}
}

// TestLlmsSaysWhenItemsAreLines (blind test 5, F12): pipe and terminal ×
// --json or not × --all, --limit × --jq × ListStream × the pipe's default
// format and --json on or off: the items print one per line exactly where
// the page says so, else as one array.
//
// Before, the page promised one object per line with --json, and a run on
// a terminal (which many agent tools give) printed one array.
func TestLlmsSaysWhenItemsAreLines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		stream, yaml bool
		noJSON       bool
		want         string
	}{
		{"default", true, false, false, "--all or --limit N, the items: in a pipe, with or without --json, one JSON item per line (NDJSON); on a terminal, or with --jq, JSON is one array."},
		{"no --json", true, false, true, "the items: in a pipe, one JSON item per line (NDJSON); on a terminal, or with --jq, JSON is one array."},
		{"yaml pipe", true, true, false, "the items: in a pipe with --json, one JSON item per line (NDJSON); on a terminal, or with --jq, JSON is one array."},
		{"no stream", false, false, false, "the items, in JSON one array."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := outputEnv(t, func(m *commandgen.Model) {
				m.Output.ListStream = commandspec.Ptr(tc.stream)
				if tc.yaml {
					m.Output.Default.Pipe = commandspec.FormatYAML
				}
			})
			if tc.noJSON {
				e.flags = map[string]FlagName{commandspec.FlagJSON: {Off: true}}
			}
			if page := e.run("", "describe", "--llms").stdout; !strings.Contains(page, tc.want) || strings.Contains(page, "per line") != tc.stream {
				t.Errorf("llms.txt does not say %q:\n%s", tc.want, page[strings.Index(page, "\n## Output"):])
			}
			for _, tty := range []bool{false, true} {
				for _, jq := range []bool{false, true} {
					for _, stop := range [][]string{{"--all"}, {"--limit", "2"}} {
						for _, js := range [][]string{nil, {"--json"}, {"-o", "json"}} {
							if tc.noJSON && slices.Equal(js, []string{"--json"}) || js == nil && (tty || tc.yaml) {
								continue // no such flag; not JSON
							}
							args := append(append([]string{"item", "list"}, stop...), js...)
							if jq {
								args = append(args, "--jq", ".")
							}
							e.tty = [3]bool{false, tty, false}
							r := e.run("", args...)
							var v any
							if err := json.NewDecoder(strings.NewReader(r.stdout)).Decode(&v); err != nil || r.code != 0 {
								t.Fatalf("%v: exit %d %v %s", args, r.code, err, r.stderr)
							}
							_, array := v.([]any)
							if want := tty || jq || !tc.stream; array != want {
								t.Errorf("tty=%v %v: one array: %v, want %v:\n%s", tty, args, array, want, r.stdout)
							}
						}
					}
				}
			}
		})
	}
}

// TestWholeFlagNamesAgree (blind test 5, F66): Flatten 0, 1, 2 and more ×
// WholeFlag × input shapes: help, describe and llms.txt name the same
// whole-object flag, the one WholeFlag gives, and it takes the object.
func TestWholeFlagNamesAgree(t *testing.T) {
	t.Parallel()
	const sdl = `
input Leaf { v: String }
input Flat { v: String }
input Deep { v: String leaf: Leaf }
input Only { leaf: Leaf }
type Query { ping: Boolean }
type Mutation { flat(in: Flat!): Boolean deep(in: Deep!): Boolean only(in: Only!): Boolean maybe(in: Deep): Boolean }
`
	for _, levels := range []int{0, 1, 2, 9} {
		for wf, flag := range map[string]string{"": "in-json", "<arg>-obj": "in-obj", "body": "body"} {
			t.Run(fmt.Sprintf("flatten %d %s", levels, flag), func(t *testing.T) {
				t.Parallel()
				e := newEnv(t, genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &levels, WholeFlag: wf}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					return nil
				})))
				page := e.run("", "describe", "--llms").stdout
				for _, op := range []string{"flat", "deep", "only", "maybe"} {
					if h := e.run("", op, "--help").stdout; !strings.Contains(h, "--"+flag+" ") || strings.Contains(h, "--in ") {
						t.Errorf("%s: help does not name --%s:\n%s", op, flag, h)
					}
					if d := e.run("", "describe", "--json", op).stdout; !strings.Contains(d, `{"flag":"`+flag+`","arg":"in",`) || strings.Contains(d, `"flag":"in"`) {
						t.Errorf("%s: describe does not name --%s: %s", op, flag, d)
					}
					if s := llmsSection(page, "acme", op); !strings.Contains(s, "- `--"+flag+"` ") || strings.Contains(s, "`--in`") {
						t.Errorf("%s: llms.txt does not name --%s:\n%s", op, flag, s)
					}
					if v, _ := dryVar(t, e.run("", op, "--dry-run", "--"+flag, `{}`), "in").(map[string]any); v == nil {
						t.Errorf("%s: --%s does not give the object", op, flag)
					}
				}
			})
		}
	}
}
