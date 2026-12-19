package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Ctx is what a custom command's handler gets: its input, the app's
// values, calls with the same auth, retries, hooks and error mapping as
// generated commands, and output through the selected format.
type Ctx struct {
	context.Context
	// Args are the positional arguments (before --).
	Args []string
	// Passthrough is everything after -- for a passthrough command.
	Passthrough []string
	// Flags reads the command's flags.
	Flags Flags
	// Stdin, Stdout and Stderr are the app's streams (named as in os/exec).
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	inv     *invocation
	command *commandspec.Command
	cobra   *cobra.Command
}

// Flags reads a command's flags by name; unknown names give zero values.
type Flags struct{ cc *cobra.Command }

// String is a string flag's value.
func (f Flags) String(name string) string {
	if f.cc == nil {
		return ""
	}
	return flagText(f.cc.Flags(), name)
}

// Bool is a bool flag's value.
func (f Flags) Bool(name string) bool {
	if f.cc == nil {
		return false
	}
	v, _ := f.cc.Flags().GetBool(name)
	return v
}

// Int is an int flag's value.
func (f Flags) Int(name string) int {
	if f.cc == nil {
		return 0
	}
	v, _ := f.cc.Flags().GetInt(name)
	return v
}

// Strings is a list flag's values.
func (f Flags) Strings(name string) []string {
	if f.cc == nil {
		return nil
	}
	v, _ := f.cc.Flags().GetStringArray(name)
	return v
}

// Changed reports whether a flag was given.
func (f Flags) Changed(name string) bool {
	if f.cc == nil {
		return false
	}
	fl := f.cc.Flags().Lookup(name)
	return fl != nil && fl.Changed
}

func (inv *invocation) newCtx(cc *cobra.Command, c *commandspec.Command, args []string) *Ctx {
	ctx := &Ctx{
		Context: inv.ctx,
		Flags:   Flags{cc},
		Stdin:   inv.app.in,
		Stdout:  inv.app.out,
		Stderr:  inv.app.errOut,
		inv:     inv,
		command: c,
		cobra:   cc,
	}
	if cc != nil && cc.ArgsLenAtDash() >= 0 {
		ctx.Args, ctx.Passthrough = args[:cc.ArgsLenAtDash()], args[cc.ArgsLenAtDash():]
	} else {
		ctx.Args = args
	}
	if c != nil && c.Custom != nil && !c.Custom.Passthrough && len(ctx.Passthrough) > 0 {
		ctx.Args = append(ctx.Args, ctx.Passthrough...)
		ctx.Passthrough = nil
	}
	return ctx
}

// Value resolves a named value (section values of the config) and says
// where it came from; "" when it is not set. Fallback lookups run.
func (c *Ctx) Value(name string) (string, string) {
	rv, err := c.inv.value(name, c.inv.list.Values[name] != nil && c.inv.list.Values[name].Fallback != nil)
	if err != nil || !rv.set {
		return "", ""
	}
	return rv.str(), rv.source
}

// RequireValue resolves a value or fails with exit 2 naming its sources.
func (c *Ctx) RequireValue(name string) (string, error) {
	rv, err := c.inv.value(name, true)
	if err != nil {
		return "", err
	}
	return rv.str(), nil
}

// Call runs a generated command by name with the same auth, values,
// resolvers, retries, hooks and error mapping. vars are keyed by argument
// name and may leave out bound and resolved arguments. No confirmation is
// asked: the custom command decides that (Confirm).
func (c *Ctx) Call(name string, vars map[string]any) (*Result, error) {
	cmd := c.inv.list.Command(name)
	if cmd == nil || cmd.Kind == commandspec.KindCustom && cmd.Field == "" {
		return nil, fmt.Errorf("Call: %q is not a generated command", name)
	}
	v, secret, err := c.inv.buildVars(nil, cmd, nil, vars)
	if err != nil {
		return nil, err
	}
	cl := &call{command: cmd.Name, field: cmd.Field, kind: kindOf(cmd), doc: cmd.Document, vars: v, secretVars: secret, sensitive: cmd.Sensitive}
	if c.inv.g.dryRun {
		return nil, c.inv.printDryRun(cmd, cl)
	}
	ans, err := c.inv.send(cl)
	var partial *Error
	if err != nil {
		e, ok := err.(*Error)
		if !ok || e.Exit != commandspec.ExitPartial || ans == nil {
			return nil, err
		}
		partial = e
	}
	data, err := c.inv.unwrap(cl, ans)
	if err != nil {
		return nil, err
	}
	return newResult(cmd, data, partial)
}

// DryRun reports whether --dry-run was given; Call then prints the request
// instead of sending it and returns a nil Result.
func (c *Ctx) DryRun() bool { return c.inv.g.dryRun }

// Query runs a raw GraphQL document with the app's auth and errors and
// decodes the data object into out (when not nil).
func (c *Ctx) Query(doc string, vars map[string]any, out any) error {
	ans, err := c.inv.send(&call{command: c.Name(), kind: kindOfDoc(doc), doc: doc, vars: vars})
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(ans.data, out)
}

func kindOfDoc(doc string) string {
	if len(doc) >= len(commandspec.KindMutation) && doc[:len(commandspec.KindMutation)] == commandspec.KindMutation {
		return commandspec.KindMutation
	}
	return commandspec.KindQuery
}

// Name is the running command's name.
func (c *Ctx) Name() string {
	if c.command == nil {
		return ""
	}
	return c.command.Name
}

// Print writes v through the selected output format, with --jq and
// masking of the command's secret fields.
func (c *Ctx) Print(v any) error {
	var data any
	switch t := v.(type) {
	case *Result:
		data = output.Clone(t.data)
		return c.inv.print(t.command, data, t.command != nil && t.command.List)
	case json.RawMessage:
		d, err := output.Decode(t)
		if err != nil {
			return err
		}
		data = d
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		d, err := output.Decode(b)
		if err != nil {
			return err
		}
		data = d
	}
	_, isList := data.([]any)
	return c.inv.print(c.command, data, isList)
}

// IsTerminal reports whether stdin is a terminal.
func (c *Ctx) IsTerminal() bool { return c.inv.app.stdinTTY() }

// NoInput reports whether prompting is off.
func (c *Ctx) NoInput() bool { return c.inv.noInput() }

// ReadSecret reads a secret: from stdin when the flag named stdinFlag is
// set, else from a no-echo prompt on a terminal, else exit 2 naming the
// flag. It never takes a secret from argv.
func (c *Ctx) ReadSecret(prompt, stdinFlag string) (string, error) {
	if c.Flags.Bool(stdinFlag) {
		s, err := c.inv.readStdin(stdinFlag)
		return trimNewline(s), err
	}
	return c.inv.readSecretPrompt(strings.TrimSuffix(strings.TrimSpace(prompt), ":"), prompt, stdinFlag)
}

func trimNewline(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '\r' {
		s = s[:len(s)-1]
	}
	return s
}

// Confirm asks [y/N] on a terminal; --yes skips it; without a terminal and
// no --yes it returns the exit-10 error.
func (c *Ctx) Confirm(msg string) error {
	return c.inv.askYes(msg, c.Name()+" changes data; pass --yes to run it without a terminal.")
}

// SignedIn reports whether a token source (stdin, env, a profile's or the
// saved login) gives a token, without sending a request. A command that
// works offline but checks its input when it can uses it.
func (c *Ctx) SignedIn() bool {
	tok, err := c.inv.resolveToken()
	return err == nil && tok != ""
}

// Profile is the current profile's name and fields (never the token).
func (c *Ctx) Profile() Profile {
	f, _ := c.inv.profileFields()
	name, _, _ := c.inv.resolveProfile()
	return Profile{Name: name, fields: f}
}

// SaveProfileField writes one field of the current profile.
func (c *Ctx) SaveProfileField(k, v string) error {
	name, _, err := c.inv.resolveProfile()
	if err != nil {
		return err
	}
	return c.inv.saveProfile(name, map[string]string{k: v})
}

// Now is the app's clock.
func (c *Ctx) Now() time.Time { return c.inv.app.now() }
