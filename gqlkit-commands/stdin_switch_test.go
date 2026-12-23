package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// switchSDL has a secret argument of every kind: a required and an
// optional string, a JSON value, a whole input object and a field of one.
const switchSDL = `
scalar JSON
input Login { user: String! password: String! }
type Query { ping: Boolean }
type Mutation {
  setKey(key: String!): Boolean!
  setNote(note: String): Boolean!
  configure(settings: JSON!): Boolean!
  signIn(input: Login!): Boolean!
  connect(input: Login!): Boolean!
}
`

// TestStdinSwitchDescribed (B8): a secret's --<flag>-stdin is a switch
// with no value whose value comes on stdin. describe --json gives it kind
// bool with the value's kind as valueKind, and never says plain
// "required": a required one is required without a terminal (a terminal
// asks for it). llms.txt and help say the same in words. The blind test
// read `--key-stdin string, required` in llms.txt and kind string in
// describe, so an agent wrote `--key-stdin VALUE`.
func TestStdinSwitchDescribed(t *testing.T) {
	t.Parallel()
	cfg := commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, Scalars: map[string]string{"JSON": commandspec.ArgJSON}}
	e := newEnv(t, genListWith(t, switchSDL, cfg, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		for f, n := range map[string]string{"setKey": "set-key", "setNote": "set-note", "configure": "configure", "signIn": "sign-in", "connect": "connect"} {
			if err := m.Rename(f, n); err != nil {
				return err
			}
		}
		m.Field("setKey").Arg("key").Secret = true
		m.Field("setNote").Arg("note").Secret = true
		m.Field("configure").Arg("settings").Secret = true
		m.Field("signIn").Whole("input").Secret = true
		m.Field("connect").Arg("input.password").Secret = true
		return nil
	})))
	llms := e.run("", "describe", "--llms").stdout
	for _, c := range []struct {
		command, flag, valueKind string
		required                 bool
	}{
		{"set-key", "key-stdin", commandspec.ArgString, true},
		{"set-note", "note-stdin", commandspec.ArgString, false},
		{"configure", "settings-stdin", commandspec.ArgJSON, true},
		{"sign-in", "input-json-stdin", commandspec.ArgObject, true},
		{"connect", "password-stdin", commandspec.ArgString, true},
	} {
		var d struct {
			Command struct {
				Flags []map[string]any `json:"flags"`
			} `json:"command"`
		}
		r := e.run("", "describe", "--json", c.command)
		if err := json.Unmarshal([]byte(r.stdout), &d); err != nil {
			t.Fatalf("%s: %v %s", c.command, err, r.stderr)
		}
		var f map[string]any
		for _, x := range d.Command.Flags {
			if x["flag"] == c.flag {
				f = x
			}
		}
		if f == nil {
			t.Fatalf("%s: no --%s in %s", c.command, c.flag, r.stdout)
		}
		if f["kind"] != commandspec.ArgBool || f["valueKind"] != c.valueKind || f["secret"] != true || f["required"] != nil {
			t.Errorf("%s --%s: %v", c.command, c.flag, f)
		}
		if got, _ := f["requiredWithoutTerminal"].(bool); got != c.required {
			t.Errorf("%s --%s: requiredWithoutTerminal %v, want %v", c.command, c.flag, f["requiredWithoutTerminal"], c.required)
		}

		line := lineWith(llms, "`--"+c.flag+"`")
		help := lineWith(e.run("", c.command, "--help").stdout, "--"+c.flag+" ")
		for name, text := range map[string]string{"llms.txt": line, "help": help} {
			if !strings.Contains(text, "no value: pipe the") {
				t.Errorf("%s --%s: %s does not say it takes no value: %q", c.command, c.flag, name, text)
			}
			if strings.Contains(text, "required without a terminal") != c.required || strings.Contains(strings.ReplaceAll(text, "required without a terminal", ""), "required") {
				t.Errorf("%s --%s: %s says required wrongly: %q", c.command, c.flag, name, text)
			}
		}
		if strings.Contains(line, "`--"+c.flag+"` "+c.valueKind) {
			t.Errorf("%s: llms.txt gives the switch the value's kind: %q", c.command, line)
		}
	}
	// The generated page is the same renderer.
	if commandspec.Llms(decodeList(t, e.list)) != llms {
		t.Error("llms.txt and describe --llms differ")
	}
}

// lineWith is the first line of text that holds s ("" when none).
func lineWith(text, s string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}
