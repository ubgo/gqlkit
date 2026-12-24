package commands

import (
	"context"
	"io"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Ctx is what a custom command's handler gets: its input, the app's
// values, calls with the same sender (auth), hooks and error mapping as
// generated commands, and output through the selected format. It is not
// itself a context.Context (its Value resolves a value of the list): give
// code that takes one c.Context.
//
// A Ctx may be used from several goroutines at once, every method with
// every other. Calls run in parallel; a lookup several of them need is sent
// once; a Print, and a question with its answer, is whole before the next
// one starts, and so is each Write to Stdout or Stderr. The app's own
// functions (Send, hooks, Options.Value) then run at once too and guard
// what they share; one that asks for the value it is asked for, by any way
// round, gets an internal error. The handler waits for its goroutines before it returns.
// Not covered: reading Stdin directly beside ReadSecret or Confirm, and
// changing a Result another goroutine prints.
type Ctx struct {
	// Context is the run's, cancelled on Ctrl-C.
	context.Context
	// Args are the positional arguments (before --). On a replaced or
	// wrapped command, each positional argument is at its place, given as
	// the word or as its flag ("" for an optional one left out before a
	// given one).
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

func (inv *invocation) newCtx(cc *cobra.Command, c *commandspec.Command, args []string) *Ctx {
	ctx := &Ctx{
		Context: inv.ctx,
		Flags:   inv.flagsOf(cc, c),
		Stdin:   inv.app.in,
		Stdout:  inv.app.out,
		Stderr:  inv.app.handlerStderr(),
		inv:     inv,
		command: c,
		cobra:   cc,
	}
	if cc != nil && cc.ArgsLenAtDash() >= 0 {
		ctx.Args, ctx.Passthrough = args[:cc.ArgsLenAtDash()], args[cc.ArgsLenAtDash():]
	} else {
		ctx.Args = args
	}
	if (c == nil || c.Custom == nil || !c.Custom.Passthrough) && len(ctx.Passthrough) > 0 {
		ctx.Args = append(ctx.Args, ctx.Passthrough...)
		ctx.Passthrough = nil
	}
	return ctx
}

// flagsOf reads cc's flags; a custom command's declared list flags are
// split at commas as the list says.
func (inv *invocation) flagsOf(cc *cobra.Command, c *commandspec.Command) Flags {
	f := Flags{cc: cc, comma: inv.list.Flags.Lists.Comma, command: c}
	if c != nil && c.Custom != nil {
		f.custom = c.Custom.Flags
	}
	return f
}

// Value resolves a named value (List.Values) and says where it came from
// (ValueFromFlag, ValueFromApp, ValueFromDefault, ValueFromFallback); both
// are "" when no source gives it. The fallback lookup runs. err is a real
// failure, never "not set": the app's Options.Value failed, the lookup
// failed, or the list has no such value (code internal).
func (c *Ctx) Value(name string) (value, source string, err error) {
	rv, _, err := c.inv.values().findValue(name, true)
	if err != nil || !rv.set {
		return "", "", err
	}
	return rv.v, rv.source, nil
}

// RequireValue resolves a value or fails with exit 2 naming its sources.
func (c *Ctx) RequireValue(name string) (string, error) {
	rv, err := c.inv.values().value(name, true)
	if err != nil {
		return "", err
	}
	return rv.v, nil
}

// Call runs a generated command by name with the same sender (auth),
// values, resolvers, hooks and error mapping; the runner never retries.
// vars are keyed by argument name and may leave out bound and resolved
// arguments. Each var is checked and normalised as its flag would be (an
// enum in any case where the list allows it, choices, kinds, times, a
// string read as the flag's text), input-object fields too; a wrong value
// is an exit-2 usage error. A var is any Go value, read as the JSON
// encoding/json writes for it: a struct, a pointer, a named type, a
// json.RawMessage such as another Result's Raw. A []byte is refused where
// text goes, and a nil slice is an empty list. It sends one request: a paged command answers with the
// page the variables ask for (use CallAll for every item). The command
// the handler replaces starts from the run's own arguments, which the
// runner checked and confirmed before the handler ran (vars win over
// them), and --all and --limit page it as the generated command, the
// items coming back as one list. No confirmation is asked: the custom
// command decides that (Confirm). A query for one
// object that answers null returns the exit-5 not_found error, as the
// generated command does (errors.As to an *Error with Code
// commandspec.CodeNotFound tells it apart). A command or an argument the
// list does not have is an "internal" error.
//
// An answer with data and errors is a Result, with no error here: a Print of
// the Result returns its exit-11 error, Result.Partial gives it. When the
// handler did neither and returns no error of its own, the run still ends with
// it: the first such answer's, whichever goroutine asked.
func (c *Ctx) Call(name string, vars map[string]any) (*Result, error) {
	cmd, cl, err := c.prepareCall("Ctx.Call", name, vars, nil)
	if err != nil {
		return nil, err
	}
	paged := false
	if cmd == c.command {
		// The command this handler replaces: its --all and --limit are
		// about this call, as on the generated command.
		if paged, err = c.inv.pages(cmd, cl.doc); err != nil {
			return nil, err
		}
	}
	if c.inv.g.dryRun {
		return nil, c.inv.dryRunCall(cmd, cl, paged)
	}
	return c.inv.hand(c.inv.fetch(cmd, cl, paged))
}

// CallAll runs a paged generated command as Call does and follows every
// page through the command's own paging (as --all does), from the place
// vars give (an offset, a cursor) and up to the list's Paging.MaxItems
// stop; the items come back as one list. The run's --limit does not
// apply: CallAll is for a handler that needs every item (a count, a
// report). Under --dry-run it prints the first page's request and
// returns a nil Result. A command that is not paged is an "internal"
// error. Pages the server said go on but that could not be followed (no
// next cursor, a page the server calls not the last though it is empty, a
// cursor given twice, 100 pages in a row without an item) keep the items read:
// the Result is not whole, which ends the run with exit 11 as in Call.
func (c *Ctx) CallAll(name string, vars map[string]any) (*Result, error) {
	cmd, cl, err := c.prepareCall("Ctx.CallAll", name, vars, &pageRun{})
	if err != nil {
		return nil, err
	}
	if cmd.Paging == nil {
		return nil, internal("Ctx.CallAll: %s is not paged; use Call", codeName(name))
	}
	if err := c.inv.admitSelectPaged(cmd, cl.doc); err != nil {
		return nil, err
	}
	p := c.inv.newPagerTo(cmd, cl, nil, 0)
	if c.inv.g.dryRun {
		first := *cl
		first.vars = p.firstVars()
		return nil, c.inv.printDryRun(cmd, &first)
	}
	return c.inv.hand(collect(p))
}

// prepareCall finds a generated command by name and builds its call from
// vars, for Call and CallAll (what names the caller in errors). pages is set
// where every page is asked for.
func (c *Ctx) prepareCall(what specText, name string, vars map[string]any, pages *pageRun) (*commandspec.Command, *call, error) {
	cmd := c.inv.list.Command(name)
	if cmd == nil || cmd.Kind == commandspec.KindCustom && cmd.Field == "" {
		return nil, nil, internal(`%s: "%s" is not a generated command`, what, codeName(name))
	}
	for _, k := range sortedKeys(vars) {
		if !slices.ContainsFunc(cmd.Args, func(a *commandspec.Arg) bool { return a.Name == k }) {
			return nil, nil, internal(`%s: %s has no argument "%s"`, what, codeName(name), codeName(k))
		}
	}
	var base *call
	if r := c.inv.replaced; r != nil && r.c == cmd {
		// The command this handler replaces: the run's own arguments,
		// checked before the handler ran, unless vars gives them.
		given := *r.cl
		given.vars = output.Clone(r.vars).(map[string]any)
		base = &given
	}
	if pages == nil && cmd == c.command {
		pages = c.inv.pageRun(cmd)
	}
	doc := cmd.Document
	cl, err := c.inv.buildVars(nil, cmd, nil, vars, base, pages, func() (err error) {
		if cmd == c.command {
			// The command this handler replaces: --select is about its answer.
			doc, err = c.inv.document(cmd)
			return err
		}
		return ownOperation(cmd)
	})
	if err != nil {
		return nil, nil, err
	}
	return cmd, c.inv.asks(cl, cmd, doc), nil
}

// DryRun reports whether --dry-run was given; Call and Query then print the
// request instead of sending it (Call returns a nil Result, Query leaves
// out untouched).
func (c *Ctx) DryRun() bool { return c.inv.g.dryRun }

// Query runs a raw GraphQL document with the app's auth and errors and
// decodes the data object into out (when not nil) as Result.Decode does: a
// number in an any is a json.Number. Under --dry-run it
// prints the request, sends nothing, leaves out untouched and returns nil,
// as Call does: a mutation never runs in a dry run. A document with two
// operations is refused, since a request names none. A variable the
// document passes to a secret argument or input field of the list (at
// any depth), and any value the run knows is secret (what ReadSecret
// read, MarkSecret named or an earlier answer held), is [redacted] in the
// dry run and in hooks without NeedsSecrets, as for a generated command. An
// answer with data and errors is an error and leaves out untouched: exit 11
// for a mutation, which may have run, and for a query, whose data nobody
// gets, the exit the error's code has.
func (c *Ctx) Query(doc string, vars map[string]any, out any) error {
	cl := c.inv.admitRaw(c.Name(), doc, vars)
	// Its answer printed with c.Print is masked by field name: aliases
	// of this document count.
	c.inv.written.add(doc)
	if c.inv.g.dryRun {
		return c.inv.printDryRun(&commandspec.Command{}, cl)
	}
	ans, err := c.inv.send(cl)
	if err != nil && cl.kind == commandspec.KindQuery {
		return withoutData(err)
	}
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return decodeInto(ans.Data, out)
}

// Name is the running command's name.
func (c *Ctx) Name() string {
	if c.command == nil {
		return ""
	}
	return c.command.Name
}

// Print writes v through the selected output format, with --jq and
// masking: a *Result at its command's secret paths, any other value by
// field name in any case (every field named like a List.Secrets field,
// aliases of the c.Query documents followed) and where it is a secret of
// an answer the run got (Result.Raw, a struct decoded from it, one field
// of it, a number in any spelling, also as an object's key), unless
// --show-secrets is given or the command's Secrets is
// SecretsShow; in the app's mask mode always. A secret the handler changed
// (joined into a text, cut, formatted), or one no answer gave
// (ReadSecret, MarkSecret), is not found: print Ctx.Mask
// yourself when Ctx.MaskSecrets says so. A *Result of a partial answer
// prints its data and returns the exit-11 error, as a generated command
// does, so `return c.Print(res)` keeps exit 11.
func (c *Ctx) Print(v any) error {
	if r, ok := v.(*Result); ok {
		return c.inv.printResult(c.command, r)
	}
	return c.inv.printValue(c.command, v)
}

// IsTerminal reports whether stdin is a terminal.
func (c *Ctx) IsTerminal() bool { return c.inv.app.tty(stdin) }

// MaskSecrets reports whether the app's mask mode is on for this run
// (Options.MaskSecrets): a custom command that prints values itself
// prints Mask() for its secret ones.
func (c *Ctx) MaskSecrets() bool { return c.inv.forceMask() }

// Mask is the text a masked value prints as (List.Secrets.Mask).
func (c *Ctx) Mask() string { return c.inv.list.Secrets.Mask }

// ReadSecret reads a secret: from stdin when the flag named stdinFlag is
// set, else from a no-echo prompt on a terminal, else exit 2 naming the
// flag. It never takes a secret from argv. The prompt is asked only when
// it may wait (stdin a terminal, no JSON format named, the mask mode
// off); an empty answer there (Enter, Ctrl-D) is exit 2.
func (c *Ctx) ReadSecret(prompt, stdinFlag string) (string, error) {
	return c.inv.admitReadSecret(c.inv.shownText(prompt), stdinFlag, c.Flags.Bool(stdinFlag))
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

// Confirm asks a question of the handler's own (the list's Confirm is
// asked before the handler runs) [y/N] on a terminal; --yes skips it; without a terminal and
// no --yes it returns the exit-10 error, which names --yes as the app
// mounted it (Options.Flags). A secret the run knows (what ReadSecret read,
// MarkSecret named, a secret argument or answer field) is [redacted] in msg.
func (c *Ctx) Confirm(msg string) error {
	return c.inv.askYes(c.inv.shownText(msg), c.inv.noTerminalYes(specText(c.Name())))
}

// Now is the app's clock.
func (c *Ctx) Now() time.Time { return c.inv.app.now() }

// handlerStderr is the Stderr a handler gets. An app given one writer
// for stdout and stderr hands its handlers one writer too (stdout's
// closedOut): os/exec shares one pipe only when a child's Stdout and
// Stderr are the same writer, and with two it copies each in its own
// goroutine into the one buffer, losing output.
func (a *App) handlerStderr() io.Writer {
	t := reflect.TypeOf(a.errOut)
	if t != nil && t == reflect.TypeOf(a.stdout) && t.Comparable() && a.errOut == a.stdout {
		return a.out
	}
	if _, file := a.errOut.(*os.File); file {
		return a.errOut // a child process gets the terminal itself
	}
	return stderrWriter{a}
}

// stderrWriter is a stderr that is no file, each write whole: goroutines
// of a handler and the runner's own notes share it.
type stderrWriter struct{ app *App }

func (s stderrWriter) Write(p []byte) (n int, err error) {
	s.app.toStderr(func(w io.Writer) { n, err = w.Write(p) })
	return n, err
}
