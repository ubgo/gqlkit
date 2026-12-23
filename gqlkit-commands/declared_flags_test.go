package commands

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// declaredFlags are the flags an app may declare on a command of its own,
// one per type and rule, with what each refuses.
var declaredFlags = []struct {
	name string
	flag commandspec.CustomFlag
	bad  []string // words that are refused
	want string   // what the refusal says
	good []string
}{
	{"reason", commandspec.CustomFlag{Type: commandspec.CustomFlagString, Required: true}, nil, "--reason is required", []string{"--reason=r"}},
	{"files", commandspec.CustomFlag{Type: commandspec.CustomFlagList, Required: true}, nil, "--files is required", []string{"--files=f"}},
	{"times", commandspec.CustomFlag{Type: commandspec.CustomFlagInt, Required: true}, nil, "--times is required", []string{"--times=3"}},
	{"scope", commandspec.CustomFlag{Type: commandspec.CustomFlagString, Choices: []string{"cache", "all"}}, []string{"--scope=nope"}, "--scope must be one of cache, all", []string{"--scope=ALL"}},
	{"parts", commandspec.CustomFlag{Type: commandspec.CustomFlagList, Choices: []string{"cache", "all"}}, []string{"--parts=all", "--parts=nope"}, "--parts must be one of cache, all", []string{"--parts=all,CACHE"}},
	{"keep", commandspec.CustomFlag{Type: commandspec.CustomFlagInt}, []string{"--keep=abc"}, "--keep takes a whole number", []string{"--keep=4"}},
	{"sure", commandspec.CustomFlag{Type: commandspec.CustomFlagBool}, []string{"--sure=maybe"}, "--sure takes true or false", []string{"--sure"}},
	{"age", commandspec.CustomFlag{Type: commandspec.CustomFlagDuration}, []string{"--age=5x"}, "--age takes a length of time", []string{"--age=7d"}},
}

// TestDeclaredFlagsCheckedInEveryMode (class guard, I29 of blind test 7):
// every type and rule of a flag an app declares × an added, a replaced and a
// wrapped command, a query, a mutation and a list run by its bare group: a
// wrong or missing one is exit 2 before the app's code runs and before
// anything is sent, and a good one reads the same in all of them. A wrapped
// command checked none: a missing required flag ran the mutation.
func TestDeclaredFlagsCheckedInEveryMode(t *testing.T) {
	t.Parallel()
	list := genList(t, `type Row { id: ID! } type Query { rows: [Row!]! boxes: [Row!]! row(id: ID!): Row } type Mutation { purge(id: ID!): Int drop(id: ID!): Int }`, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Flags.Lists.Comma = commandspec.CommaAll
		flags := func() map[string]*commandspec.CustomFlag {
			out := map[string]*commandspec.CustomFlag{}
			for _, d := range declaredFlags {
				f := d.flag
				f.Doc = d.name
				out[d.name] = &f
			}
			return out
		}
		for field, mode := range map[string]string{"rows": commandspec.ModeWrap, "row": commandspec.ModeWrap, "purge": commandspec.ModeWrap, "boxes": commandspec.ModeReplace, "drop": commandspec.ModeReplace} {
			m.Field(field).Custom = &commandspec.CustomSpec{Mode: mode, Flags: flags()}
		}
		m.Add(runCommand(flags()))
		return nil
	}))
	for _, words := range [][]string{{"row", "list"}, {"row"}, {"row", "get", "--id", "1"}, {"purge", "--id", "1"}, {"box", "list"}, {"box"}, {"drop", "--id", "1"}, {"run"}} {
		run := func(flags []string) (r result, ran int, saw string, sent int) {
			e := newEnv(t, list)
			for _, f := range []string{"rows", "boxes"} {
				e.fake.on(f, `[]`)
			}
			e.fake.on("row", `{"id":"1"}`)
			e.fake.on("purge", `1`)
			see := func(c *Ctx) {
				ran++
				f := c.Flags
				saw = fmt.Sprint(f.String("reason"), f.Strings("files"), f.Int("times"), f.String("scope"), f.Strings("parts"), f.Int("keep"), f.Bool("sure"), f.Duration("age"))
			}
			e.setup = func(a *App) {
				for _, name := range []string{"row list", "row get", "purge"} {
					a.Wrap(name, func(c *Ctx, next func() (*Result, error)) (*Result, error) { see(c); return next() })
				}
				for _, name := range []string{"box list", "drop", "run"} {
					a.Handle(name, func(c *Ctx) error { see(c); return nil })
				}
			}
			r = e.run("", append(append([]string{}, words...), flags...)...)
			return r, ran, saw, len(e.fake.requests())
		}
		var good []string
		for _, d := range declaredFlags {
			good = append(good, d.good...)
		}
		r, ran, saw, _ := run(good)
		if want := fmt.Sprint("r", []string{"f"}, 3, "all", []string{"all", "cache"}, 4, true, 7*24*time.Hour); r.code != 0 || ran != 1 || saw != want {
			t.Errorf("%v: exit %d %s, the app's code ran %d times and read %s, want %s", words, r.code, r.stderr, ran, saw, want)
		}
		for i, d := range declaredFlags {
			var flags []string
			for j, other := range declaredFlags {
				if i != j {
					flags = append(flags, other.good...)
				}
			}
			r, ran, _, sent := run(append(flags, d.bad...))
			if r.code != commandspec.ExitUsage || ran != 0 || sent != 0 || !strings.Contains(r.stderr, d.want) {
				t.Errorf("%v, %s: exit %d, the app's code ran %d times, %d requests: %s", words, d.name, r.code, ran, sent, r.stderr)
			}
		}
	}
}
