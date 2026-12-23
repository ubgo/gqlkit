package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// switchWordsSDL has a command with a fixed positional and one with a list of
// them, each with a switch of every kind (a Boolean, one mapped to two
// strings, an inverted one), each in the forms a command is run by:
// generated, wrapped, replaced, a bare group, and custom ones beside them.
const switchWordsSDL = `
type Out { id: ID! }
type Query { tags(ids: [ID!], plain: Boolean, mode: String, draft: Boolean): [Out!]! }
type Mutation {
  one(id: ID!, plain: Boolean, mode: String, draft: Boolean): Out!
  many(ids: [ID!]!, plain: Boolean, mode: String, draft: Boolean): Out!
  wrapOne(id: ID!, plain: Boolean, mode: String, draft: Boolean): Out!
  wrapMany(ids: [ID!]!, plain: Boolean, mode: String, draft: Boolean): Out!
  swapOne(id: ID!, plain: Boolean, mode: String, draft: Boolean): Out!
  swapMany(ids: [ID!]!, plain: Boolean, mode: String, draft: Boolean): Out!
}
`

func switchList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, switchWordsSDL, commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("tags").Name = "tag list"
		for _, c := range m.Commands {
			c.Arg("plain").Short = "p"
			c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "mode", True: "replace", False: "merge"}
			c.Arg("mode").Short = "m"
			c.Arg("draft").Invert = &commandspec.Invert{Flag: "publish"}
			c.Arg("draft").Short = "u"
			word := "id"
			if c.Arg("id") == nil {
				word = "ids..."
			}
			if err := m.Positional(c, word); err != nil {
				return err
			}
			switch {
			case strings.HasPrefix(c.Field, "wrap"):
				c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			case strings.HasPrefix(c.Field, "swap"):
				c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
			}
		}
		custom := func(name string, more bool, words ...string) {
			m.Add(&commandspec.Command{Name: name, Kind: commandspec.KindCustom, Summary: "Custom", Custom: &commandspec.CustomSpec{
				Mode: commandspec.ModeAdd, Positional: words, MoreArgs: more,
				Flags: map[string]*commandspec.CustomFlag{"plain": {Type: commandspec.CustomFlagBool, Short: "p", Doc: "a switch"}},
			}})
		}
		custom("own one", false, "id")
		custom("own many", true)
		return nil
	})))
}

// switchRun runs the app of switchList and returns its exit, stderr and
// the words a handler or the request got ("sent": anything ran).
func switchRun(t *testing.T, l *commandspec.List, args ...string) (code int, stderr string, words []string, sent bool) {
	t.Helper()
	var errOut bytes.Buffer
	root := appRoot()
	root.PersistentFlags().BoolP("trace", "T", false, "the app's own switch")
	a, err := Mount(root, l, Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			sent = true
			b, _ := json.Marshal(req.Variables)
			var v struct {
				ID  string
				IDs []string
			}
			_ = json.Unmarshal(b, &v)
			words = v.IDs
			if v.ID != "" {
				words = []string{v.ID}
			}
			data := `{"` + req.Operation + `":{"id":"1"}}`
			if req.Operation == "tags" || req.Operation == "" {
				data = `{"tags":[]}`
			}
			return &Response{Data: json.RawMessage(data)}, nil
		},
		Stdin: strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &errOut, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	own := func(c *Ctx) error { sent, words = true, slices.Clone(c.Args); return nil }
	a.Handle("own one", own)
	a.Handle("own many", own)
	for _, n := range []string{"swap-one", "swap-many"} {
		a.Handle(n, own)
	}
	for _, n := range []string{"wrap-one", "wrap-many"} {
		a.Wrap(n, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
	}
	code = a.Run(args)
	return code, errOut.String(), words, sent
}

// TestWordAfterASwitchIsRefused (blind test 5, F5): a switch takes its
// value with "=" only, so `--mode merge x1` ran with the switch on and
// "merge" as an id. A word right after a switch that is true, false or one
// of its two values is exit 2, nothing sent, naming the form that says it
// (--mode=false), for every kind of switch, long and short, on fixed and
// list positionals, on generated, wrapped, replaced and custom commands, a
// bare group and the built-ins. After -- the word is a word, and any other
// word stays one.
func TestWordAfterASwitchIsRefused(t *testing.T) {
	t.Parallel()
	l := switchList(t)
	generated := []string{"--plain", "-p", "--mode", "-m", "--publish", "-u", "--json", "--dry-run", "--trace", "-T"}
	own := []string{"--plain", "-p", "--json", "--trace", "-T"}
	for _, cmd := range []struct {
		path     string
		switches []string
		list     bool
		bare     bool // takes no words of its own
	}{
		{"one", generated, false, false}, {"many", generated, true, false},
		{"wrap-one", generated, false, false}, {"wrap-many", generated, true, false},
		{"swap-one", generated, false, false}, {"swap-many", generated, true, false},
		{"own one", own, false, false}, {"own many", own, true, false},
		{"tag list", []string{"--plain", "-p", "--mode", "-m", "--publish", "-u", "--json"}, true, false},
		{"tag", []string{"--plain", "-p", "--mode", "-m", "--publish", "-u", "--json"}, false, true},
		{"api graphql", []string{"--json", "--dry-run", "--trace"}, false, true},
		{"describe", []string{"--json", "--llms", "--trace"}, false, true},
	} {
		path := strings.Fields(cmd.path)
		run := func(args ...string) (int, string, []string, bool) {
			return switchRun(t, l, append(slices.Clone(path), args...)...)
		}
		long := map[string]string{"-p": "--plain", "-m": "--mode", "-u": "--publish", "-T": "--trace"}
		for _, sw := range cmd.switches {
			name := sw
			if long[sw] != "" {
				name = long[sw]
			}
			says := map[string]string{"true": name + "=true", "false": name + "=false", "False": name + "=false"}
			if name == "--mode" {
				says["replace"], says["merge"], says["MERGE"] = name+"=true", name+"=false", name+"=false"
			}
			for word, form := range says {
				for _, args := range [][]string{{sw, word}, {sw, word, "x1"}, {"x1", sw, word}} {
					code, stderr, _, sent := run(args...)
					if code != commandspec.ExitUsage || sent || !strings.Contains(stderr, form) {
						t.Errorf("%s %q: exit %d, sent %v; want exit 2 saying %s: %s", cmd.path, args, code, sent, form, stderr)
					}
				}
			}
			if cmd.bare {
				continue
			}
			for _, tc := range []struct {
				args []string
				want string
			}{
				{[]string{sw, "x1"}, "x1"},
				{[]string{sw, "--", "true"}, "true"},
				{[]string{sw, "--", "merge"}, "merge"},
				{[]string{"true", sw}, "true"},
				{[]string{sw + "=true", "false"}, "false"},
			} {
				if strings.HasPrefix(tc.args[0], "-") && !strings.HasPrefix(tc.args[0], "--") && strings.Contains(tc.args[0], "=") && sw == "-T" {
					continue // cobra reads the root's short form itself
				}
				code, stderr, words, sent := run(tc.args...)
				dry := strings.Contains(fmt.Sprint(tc.args), "dry-run") && !strings.HasPrefix(cmd.path, "swap") && !strings.HasPrefix(cmd.path, "own")
				if code != 0 || !dry && (!sent || !slices.Equal(words, []string{tc.want})) {
					t.Errorf("%s %q: exit %d, words %q; want %q: %s", cmd.path, tc.args, code, words, tc.want, stderr)
				}
			}
		}
	}
	// A group of short switches ends in the one the word follows; a word
	// that is another flag's value is not after a switch.
	if code, stderr, _, sent := switchRun(t, l, "many", "-pm", "merge", "x1"); code != commandspec.ExitUsage || sent || !strings.Contains(stderr, "--mode=false") {
		t.Errorf("-pm merge: exit %d, sent %v: %s", code, sent, stderr)
	}
	for _, args := range [][]string{{"many", "--plain", "--ids", "true"}, {"many", "--plain", "-o", "json", "true"}} {
		if code, stderr, words, _ := switchRun(t, l, args...); code != 0 || !slices.Equal(words, []string{"true"}) {
			t.Errorf("%q: exit %d, words %q: %s", args, code, words, stderr)
		}
	}
}
