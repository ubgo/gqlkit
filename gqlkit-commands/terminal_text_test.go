package commands

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// onTerminal are the characters that act on a terminal, or turn or break the
// text around them: C0, DEL, C1, the direction marks, the line separators.
func onTerminal() []rune {
	out := []rune{0x7f, 0x2028, 0x2029}
	for r := rune(0); r < 0x20; r++ {
		out = append(out, r)
	}
	for r := rune(0x80); r < 0xa0; r++ {
		out = append(out, r)
	}
	for r := rune(0x202a); r <= 0x202e; r++ {
		out = append(out, r, r-0x202a+0x2066)
	}
	return slices.DeleteFunc(out, func(r rune) bool { return r == 0x206a })
}

// TestTerminalTextShowsNoControlCharacter (blind test 7, I78): an id with an
// escape code in it wiped the question and wrote another one in its place,
// so a yes deleted what the person never saw. Every character that acts on
// a terminal × every text the runner writes there (the question with a
// text, a list, an object, a named value or a looked-up one in it, the value
// to type back, a handler's own question and its secret prompt, an error of
// the server, of the app and of the runner, a dry run) never reaches the
// terminal as it is, and a question shows that it is there.
func TestTerminalTextShowsNoControlCharacter(t *testing.T) {
	t.Parallel()
	matrix(t)
	const sdl = `
input In { title: String }
type Query { ok: Int own: String }
type Mutation { drop(id: ID!): Int many(ids: [ID!]!): Int save(in: In!): Int put(ws: String!): Int look(ws: String!): Int typed(id: ID!): Int broken(id: ID!): Int }
`
	list := genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"ws": {Flag: commandspec.Ptr("ws")}, "own": {Fallback: &commandspec.Fallback{Query: "query { own }", Pick: ".own"}}}
		for f, msg := range map[string]string{"drop": "Drop {id}?", "many": "Drop {ids}?", "save": "Save {in}?", "put": "Put into {ws}?", "look": "Put into {ws}?", "typed": "Drop {id}?"} {
			m.Field(f).Confirm = &commandspec.Confirm{Message: msg}
		}
		m.Field("typed").Confirm.Match = "id"
		m.Add(runCommand(map[string]*commandspec.CustomFlag{"how": {Type: commandspec.CustomFlagString}, "v": {Type: commandspec.CustomFlagString}}))
		return do(m.Fill(m.Field("put"), "ws", "ws"), m.Fill(m.Field("look"), "ws", "own"))
	}))
	for _, r := range onTerminal() {
		v := "h1" + string(r) + "[2K" + string(r) + "demo"
		q := strconv.QuoteRuneToASCII(r)
		shown := "h1" + q[1:len(q)-1] + "[2K"
		in, _ := json.Marshal(map[string]string{"title": v})
		for _, tc := range []struct {
			name string
			args []string
			says string // what the terminal shows of the value
		}{
			{"a text", []string{"drop", "--id=" + v}, "Drop " + shown},
			{"a list", []string{"many", "--ids=" + v}, "[2K"},
			{"an object", []string{"save", "--in-json", string(in)}, "[2K"},
			{"a value", []string{"put", "--ws=" + v}, "Put into " + shown},
			{"a lookup", []string{"look"}, "Put into " + shown},
			{"typed back", []string{"typed", "--id=" + v}, "cannot be typed"},
			{"a handler's question", []string{"run", "--how=confirm", "--v=" + v}, "[2K"},
			{"a handler's prompt", []string{"run", "--how=secret", "--v=" + v}, "[2K"},
			{"a handler's error", []string{"run", "--how=error", "--v=" + v}, ""},
			{"the server's error", []string{"broken", "--id=1"}, "[2K"},
			{"a dry run", []string{"drop", "--id=" + v, "--dry-run"}, "[2K"},
		} {
			if r == 0 && tc.name == "a lookup" {
				continue // no server text holds it
			}
			e := newEnv(t, list)
			e.tty = [3]bool{true, true, true}
			e.setup = func(a *App) {
				a.Handle("run", func(c *Ctx) error {
					switch v := c.Flags.String("v"); c.Flags.String("how") {
					case "confirm":
						return c.Confirm("Delete " + v + "?")
					case "secret":
						_, err := c.ReadSecret("Password of "+v, "")
						return err
					default:
						return errors.New("no " + v)
					}
				})
			}
			e.fake.on("own", mustJSON(t, v))
			e.sendErrFor = func(req Request) error {
				if strings.Contains(req.Document, "broken") {
					return Exit(commandspec.ExitAPIError, "broken", "no such id: "+v)
				}
				return nil
			}
			got := e.run("no\n", tc.args...)
			text := got.stderr + got.stdout
			// Lines and tabs are the runner's own; a direction mark acts on
			// no terminal, and matters where a person decides.
			for _, x := range strings.NewReplacer("\n", "", "\t", "").Replace(text) {
				if unicode.IsControl(x) || x == r && !strings.Contains(tc.name, "error") && tc.name != "a dry run" {
					t.Errorf("%s with %U: the terminal gets %q", tc.name, r, text)
					break
				}
			}
			if !strings.Contains(text, tc.says) {
				t.Errorf("%s with %U: %q does not show %q", tc.name, r, text, tc.says)
			}
			if r != '\n' && strings.Contains(tc.says, shown) && strings.Count(got.stderr, "\n") > 3 {
				t.Errorf("%s with %U: the question has more lines: %q", tc.name, r, got.stderr)
			}
		}
	}
}
