package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEveryValueFlagOfAHelpPageIsRead (class guard; K64 and K20 of blind test
// 9): what the help of a command offers, that command reads. Every way a value
// stops filling an argument, in a hook that runs after m.FillAll × the value's
// flag with the argument's name or another × a query and a mutation: help,
// describe and llms.txt list the same flags, each flag typed alone or with
// all the others is sent or refused, in the run and in the dry run, never
// dropped, and describe lists no value that nothing reads.
func TestEveryValueFlagOfAHelpPageIsRead(t *testing.T) {
	t.Parallel()
	set := func(edit func(m *commandgen.Model, a *commandspec.Arg)) commandgen.Option {
		return hook(func(m *commandgen.Model) error {
			for _, f := range []string{"ls", "del"} {
				edit(m, m.Field(f).Arg("org"))
			}
			return nil
		})
	}
	source := func(s *commandspec.ArgSource, flag string) commandgen.Option {
		return set(func(_ *commandgen.Model, a *commandspec.Arg) {
			if a.Source = s; flag != "" {
				a.Flag = flag
			}
		})
	}
	ways := map[string]commandgen.Option{
		"stays":       hook(func(*commandgen.Model) error { return nil }),
		"nil":         source(nil, ""),
		"nil, a flag": source(nil, "org2"),
		"another":     source(&commandspec.ArgSource{Value: "slug"}, ""),
		"looked up":   source(&commandspec.ArgSource{Resolve: "find"}, ""),
		"refilled":    hook(func(m *commandgen.Model) error { return m.FillAll("org", "slug") }),
		"filled again": hook(func(m *commandgen.Model) error {
			return errors.Join(m.Fill(m.Field("ls"), "org", "slug"), m.Fill(m.Field("del"), "org", "slug"))
		}),
		"hidden flag": set(func(_ *commandgen.Model, a *commandspec.Arg) { a.Source, a.HiddenFlag = nil, true }),
		"hidden":      hook(func(m *commandgen.Model) error { m.Field("ls").Hidden, m.Field("del").Hidden = true, true; return nil }),
		"one is nil":  hook(func(m *commandgen.Model) error { m.Field("del").Arg("org").Source = nil; return nil }),
	}
	for _, way := range sortedKeys(ways) {
		for _, name := range []string{"org", "space"} {
			t.Run(way+" "+name, func(t *testing.T) {
				t.Parallel()
				res, err := buildWith(t, `
type P { id: ID }
type Query { me: P find(slug: ID!): P ls(org: ID): [P!] }
type Mutation { del(org: ID, name: String!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Values = map[string]*commandspec.Value{
						name:   {Flag: commandspec.Ptr(name), Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}},
						"slug": {Flag: commandspec.Ptr("slug"), Default: commandspec.Ptr("main")},
					}
					if way == "looked up" {
						m.Arguments = map[string]*commandspec.ListBinding{"find": {Resolve: &commandspec.Resolve{Uses: []string{"slug"}, Query: "query($slug: ID!) { find(slug: $slug) { id } }", Pick: ".find.id"}}}
					}
					if err := m.Rename("ls", "ls"); err != nil {
						return err
					}
					if err := m.Rename("del", "del"); err != nil {
						return err
					}
					return m.FillAll("org", name)
				}), ways[way])
				if err != nil {
					t.Fatal(err)
				}
				list, notes := listJSON(t, res.Model.List), fmt.Sprint(res.Summary)
				if note := "has its own flag --org back"; strings.HasPrefix(way, "nil") && way != "nil, a flag" && !strings.Contains(notes, note) {
					t.Errorf("no note says it %s: %s", note, notes)
				}
				for _, command := range []string{"ls", "del"} {
					checkValueFlags(t, list, command, way, name)
				}
			})
		}
	}
}

// helpFlag is a flag in a help page's own section.
var helpFlag = regexp.MustCompile(`(?m)^\s+(?:-\w, )?--([a-z][a-z0-9-]*)`)

func checkValueFlags(t *testing.T, list []byte, command, way, name string) {
	t.Helper()
	run := func(args ...string) (result, []string) {
		e := newEnv(t, list)
		e.fake.on("me", `{"id":"m-1"}`)
		e.fake.on("find", `{"id":"f-1"}`)
		e.fake.on("ls", "[]")
		e.fake.on("del", "true")
		r := e.run("", args...)
		var sent []string
		for _, q := range e.fake.requests() {
			sent = append(sent, sentJSON(q.Variables))
		}
		return r, sent
	}
	help, _ := run(command, "--help")
	var flags []string
	for _, m := range helpFlag.FindAllStringSubmatch(help.stdout, -1) {
		if slices.Contains([]string{"org", "org2", "space", "slug"}, m[1]) {
			flags = append(flags, m[1])
		}
	}
	described, _ := run("describe", "--json", command)
	var d struct {
		Command struct {
			Flags  []struct{ Flag string }
			Values []struct{ Flag, Name string }
		}
		Values []struct{ Flag, Name string }
	}
	if err := json.Unmarshal([]byte(described.stdout), &d); err != nil {
		t.Fatal(err)
	}
	var says []string
	for _, f := range d.Command.Flags {
		if f.Flag != "name" && !slices.Contains(says, f.Flag) {
			says = append(says, f.Flag)
		}
	}
	for _, v := range d.Command.Values {
		if v.Flag != "" && !slices.Contains(says, v.Flag) {
			says = append(says, v.Flag)
		}
	}
	slices.Sort(flags)
	slices.Sort(says)
	if way != "hidden flag" && !slices.Equal(flags, says) {
		t.Errorf("%s: help has %v, describe %v", command, flags, says)
	}
	if want := map[string]string{"nil": "[org]", "nil, a flag": "[org2]", "stays": "[" + name + "]", "looked up": "[slug]", "another": "[slug]", "refilled": "[slug]", "filled again": "[slug]"}[way]; want != "" && fmt.Sprint(flags) != want {
		t.Errorf("%s: help has %v, want %s", command, flags, want)
	}
	page, _ := run("describe", "--llms")
	if _, section, ok := strings.Cut(page.stdout, "\n### `acme "+command); ok {
		section, _, _ = strings.Cut(section, "\n### ")
		for _, f := range []string{"org", "org2", "space", "slug"} {
			if strings.Contains(section, "`--"+f+"`") != slices.Contains(flags, f) && way != "hidden flag" {
				t.Errorf("%s: llms.txt and help (%v) differ about --%s", command, flags, f)
			}
		}
	} else if way != "hidden" {
		t.Errorf("%s: no section in llms.txt", command)
	}
	for _, f := range []string{"org", "org2", "space", "slug"} {
		for _, dry := range []bool{false, true} {
			args := []string{command, "--" + f, "typed-" + f}
			if command == "del" {
				args = append(args, "--name", "n")
			}
			if dry {
				args = append(args, "--dry-run")
			}
			r, sent := run(args...)
			seen := strings.Contains(strings.Join(sent, " ")+r.stdout, "typed-"+f)
			switch {
			case slices.Contains(flags, f) && (r.code != 0 || !seen):
				t.Errorf("%v: help offers --%s, and it is exit %d, sent %v: %s", args, f, r.code, sent, r.stderr)
			case r.code == 0 && !seen, r.code != 0 && r.code != commandspec.ExitUsage:
				t.Errorf("%v: --%s is dropped: exit %d, sent %v: %s", args, f, r.code, sent, r.stderr)
			}
		}
	}
}
