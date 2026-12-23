package commandgen

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEmptyValueDefault (blind test 7, I19): a value's Default "" is
// checked as any other default is: where the argument it fills refuses an
// empty text, each run without the flag was exit 2.
func TestEmptyValueDefault(t *testing.T) {
	t.Parallel()
	const sdl = `enum E { A } type Query { t(id: ID!, opt: ID, n: Int, f: Float, e: E, s: String!, tags: [String!]): Int }`
	var cases []fitCase
	for arg, refused := range map[string]string{
		"id": `Values["v"].Default`, "n": `Values["v"].Default`, "f": `Values["v"].Default`, "e": `Values["v"].Default`,
		"opt": "", "s": "", "tags": "",
	} {
		cases = append(cases, fitCase{name: arg, want: refused, set: func(m *Model) error {
			m.Values["v"] = &commandspec.Value{Default: commandspec.Ptr("")}
			return m.Fill(m.Field("t"), arg, "v")
		}})
	}
	runFits(t, sdl, cases)
}

// Blind test 8 (J27, follow-up): a default that is a path, for a file
// argument, was read by an earlier version where a value had it; now that a
// default is the text itself, the path would be sent without a word. Each
// spelling of a file's name × each place such a default can be written fails
// generation; a text that only holds a slash or an @ is a text.
func TestADefaultOfAFileArgumentIsNoPath(t *testing.T) {
	t.Parallel()
	const sdl = `input In { body: String parts: [String!] deep: Deep } input Deep { body: String } type Query { a: Int }
type Mutation { put(body: String, parts: [String!], in: In): Int }`
	texts := map[string]bool{ // whether each is refused
		"-": true, "@notes.txt": true, "/etc/hosts": true, "./notes.txt": true, "../notes.txt": true, "~/notes.txt": true, "/a b/c.txt": true,
		"": false, "hello": false, "a/b": false, "alice@example.com": false, "- item": false, "see /etc/hosts": false, "...": false, "~": false, "/first\nline": false, "@media print {\n}": false, "notes.txt": false,
	}
	value := func(arg string, as func(s string) string) func(m *Model, c *commandspec.Command, s string) error {
		return func(m *Model, c *commandspec.Command, s string) error {
			m.Values["v"] = &commandspec.Value{Flag: commandspec.Ptr(""), Default: commandspec.Ptr(as(s))}
			if whole := c.Whole(arg); whole != nil {
				whole.Source, whole.Flag = &commandspec.ArgSource{Value: "v"}, ""
				c.Values = append(c.Values, "v")
				return nil
			}
			return m.Fill(c, arg, "v")
		}
	}
	itself := func(s string) string { return s }
	object := func(s string) string { return `{"deep":{"body":` + strconv.Quote(s) + `}}` }
	arg := func(name string, as func(s string) any) func(m *Model, c *commandspec.Command, s string) error {
		return func(_ *Model, c *commandspec.Command, s string) error {
			a := c.Arg(name)
			if a == nil {
				a = c.Whole(name)
			}
			a.Default = as(s)
			return nil
		}
	}
	text := func(s string) any { return s }
	places := map[string]func(m *Model, c *commandspec.Command, s string) error{
		"an argument": arg("body", text), "a field": arg("in.body", text), "a deep field": arg("in.deep.body", text),
		"a list":            arg("parts", func(s string) any { return []any{"ok", s} }),
		"a list's one":      arg("parts", text),
		"a list in a field": arg("in.parts", func(s string) any { return []string{s} }),
		"an object":         arg("in", func(s string) any { return map[string]any{"body": s} }),
		"an object's list":  arg("in", func(s string) any { return map[string]any{"parts": []any{s}} }),
		"a deep object":     arg("in", func(s string) any { return map[string]any{"deep": map[string]any{"body": s}} }),
		"an object's JSON":  arg("in", func(s string) any { return object(s) }),
		"a value":           value("body", itself), "a value for a field": value("in.body", itself), "a value for a list": value("parts", itself),
		"a value for an object": value("in", object),
	}
	var cases []fitCase
	for place, put := range places {
		for s, refused := range texts {
			c := fitCase{name: place + " " + strconv.Quote(s), set: func(m *Model) error {
				c := m.Field("put")
				for _, a := range c.Args {
					a.File = a.Kind == commandspec.ArgString
				}
				return put(m, c, s)
			}}
			if refused {
				c.want = "names a file or stdin, and a default is the text itself"
			}
			cases = append(cases, c)
		}
	}
	two := 2
	for _, tc := range cases {
		_, err := genWith(t, sdl, Config{InputObjects: InputObjects{Flatten: &two}}, Hook(named), Hook(tc.set))
		if refused := err != nil; refused != (tc.want != "") || refused && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	// The sign before a file's name is the list's own.
	runFits(t, sdl, []fitCase{{"another sign", func(m *Model) error {
		m.Flags.FileRef = commandspec.Ptr("%")
		a := m.Field("put").Arg("body")
		a.File, a.Default = true, "%notes.txt"
		return nil
	}, "names a file or stdin", ""}, {"no sign", func(m *Model) error {
		m.Flags.FileRef = commandspec.Ptr("")
		a := m.Field("put").Arg("body")
		a.File, a.Default = true, "@alice"
		return nil
	}, "", ""}})
}
