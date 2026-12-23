package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// isForced is the confirm If of the suite.
func isForced(vars map[string]any) bool { force, _ := vars["force"].(bool); return force }

// H12, H61: what describe says of a confirmation is what happens, for every
// way a command runs (generated, replaced, wrapped, added) and every
// setting of it. An added command's Confirm asked nothing while describe
// said it always asks, and a --confirm with another value was taken when
// the condition did not ask, and by --dry-run.
func TestConfirmHappensAsDescribed(t *testing.T) {
	const sdl = `type Query { a: Int } type Mutation { wipe(id: ID!, force: Boolean): Boolean }`
	modes := []string{"generated", commandspec.ModeReplace, commandspec.ModeWrap, commandspec.ModeAdd}
	settings := map[string]*commandspec.Confirm{
		"always":     {},
		"message":    {Message: "Sure?"},
		"when":       {When: ".force"},
		"if":         {If: isForced},
		"match":      {Match: "id"},
		"match when": {Match: "id", When: ".force"},
		"match if":   {Match: "id", If: isForced},
	}
	for _, mode := range modes {
		for name, set := range settings {
			hooked := hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				c := m.Field("wipe")
				if mode == commandspec.ModeAdd {
					c = &commandspec.Command{Name: "clean", Kind: commandspec.KindCustom, Summary: "Clean", Custom: &commandspec.CustomSpec{Mode: mode, Positional: []string{"id"}, Flags: map[string]*commandspec.CustomFlag{"force": {Type: commandspec.CustomFlagBool, Doc: "force"}}}}
					m.Add(c)
				} else if mode != "generated" {
					c.Custom = &commandspec.CustomSpec{Mode: mode}
				}
				own := *set
				if mode != commandspec.ModeAdd {
					own.If = nil // no function of a test is one a list can name: set below
				}
				c.Confirm = &own
				return nil
			})
			// An added command has no request whose variables a condition
			// or Match could read.
			if mode == commandspec.ModeAdd && (set.When != "" || set.If != nil || set.Match != "") {
				if _, err := buildWith(t, sdl, commandgen.Config{}, hooked); err == nil || !strings.Contains(err.Error(), "Ctx.Confirm") {
					t.Errorf("%s/%s: generated: %v", mode, name, err)
				}
				continue
			}
			list := decodeList(t, genListWith(t, sdl, commandgen.Config{}, hooked))
			command := "wipe"
			if mode == commandspec.ModeAdd {
				command = "clean"
			}
			if set.If != nil {
				list.Command(command).Confirm.If = set.If
			}
			ran := false
			setup := func(a *App) {
				switch mode {
				case commandspec.ModeAdd, commandspec.ModeReplace:
					a.Handle(command, func(c *Ctx) error { ran = !c.DryRun(); return nil })
				case commandspec.ModeWrap:
					a.Wrap(command, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
				}
			}
			run := func(answer string, args ...string) (result, bool) {
				s := &modelServer{schema: modelSchema(t, sdl)}
				ran = false
				r := runModelApp(t, list, s, setup, func(o *Options) {
					if answer != "" {
						o.Stdin, o.Terminal = strings.NewReader(answer), &Terminal{In: true, Err: true}
					}
				}, args...)
				return r, ran || len(s.requests) > 0
			}
			var d struct {
				Command struct {
					Confirm struct{ Asks, Match string }
				}
			}
			if r, _ := run("", "describe", "--json", command); json.Unmarshal([]byte(r.stdout), &d) != nil || d.Command.Confirm.Asks == "" {
				t.Fatalf("%s/%s: describe says %q", mode, name, r.stdout)
			}
			for _, force := range []bool{false, true} {
				for _, given := range []string{"", "yes", "right", "wrong"} {
					for _, dry := range []bool{false, true} {
						for _, answer := range []string{"", "no\n", "y\n", "w1\n"} {
							args := []string{command, "--id=w1"}
							if mode == commandspec.ModeAdd {
								args[1] = "w1"
							}
							if force {
								args = append(args, "--force")
							}
							if dry {
								args = append(args, "--dry-run")
							}
							switch given {
							case "yes":
								args = append(args, "--yes")
							case "right", "wrong":
								if d.Command.Confirm.Match == "" {
									continue // takes no --confirm
								}
								args = append(args, "--confirm", map[string]string{"right": "w1", "wrong": "w2"}[given])
							}
							asks := d.Command.Confirm.Asks == confirmAlways || force
							typed := map[bool]string{false: "y\n", true: "w1\n"}[d.Command.Confirm.Match != ""]
							want := given != "wrong" && (dry || !asks || given == "right" || given == "yes" && d.Command.Confirm.Match == "" || answer == typed)
							r, ran := run(answer, args...)
							at := fmt.Sprintf("%s/%s %q answering %q", mode, name, args, answer)
							if ran != (want && !dry) {
								t.Errorf("%s: ran %v, want %v; exit %d %s", at, ran, want && !dry, r.code, r.stderr)
							}
							if exit := map[bool]int{true: 0, false: commandspec.ExitConfirmationRequired}[want]; r.code != exit {
								t.Errorf("%s: exit %d, want %d: %s", at, r.code, exit, r.stderr)
							}
						}
					}
				}
			}
		}
	}
}
