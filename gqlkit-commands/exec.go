package commands

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// Result is the answer of a generated command: the unwrapped root field.
// Values are real (never masked).
type Result struct {
	// Raw is the unwrapped answer as JSON.
	Raw     json.RawMessage
	data    any
	command *commandspec.Command
	partial *Error
	// items marks the items of every page a paged run collected: printed
	// as a list, never put back under the command's field.
	items bool
}

// Decode unmarshals the answer into v.
func (r *Result) Decode(v any) error {
	if r == nil || len(r.Raw) == 0 {
		return fmt.Errorf("no answer")
	}
	return json.Unmarshal(r.Raw, v)
}

// newResult builds a Result from an ordered value.
func newResult(c *commandspec.Command, data any, partial *Error) (*Result, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &Result{Raw: raw, data: data, command: c, partial: partial}, nil
}

// runEntry runs one list entry: a custom handler, a wrapped command, or a
// generated command, and prints the answer.
func (inv *invocation) runEntry(cc *cobra.Command, c *commandspec.Command, args []string) error {
	inv.flags = inv.flagsOf(cc, c)
	inv.cmd = cc
	if err := inv.checkOutput(c); err != nil {
		return err
	}
	if c.Custom != nil && c.Custom.Mode != commandspec.ModeWrap {
		h := inv.app.handlers[c.Name]
		ctx := inv.newCtx(cc, c, args)
		if err := inv.admitCustom(cc, c, ctx); err != nil {
			return err
		}
		return h(ctx)
	}
	if w, ok := inv.app.wrappers[c.Name]; ok {
		ctx := inv.newCtx(cc, c, args)
		res, err := w(ctx, func() (*Result, error) { return inv.execGenerated(cc, c, args, false) })
		if err != nil {
			return err
		}
		if res == nil {
			return nil
		}
		return inv.printResult(c, res, false)
	}
	res, err := inv.execGenerated(cc, c, args, true)
	if err != nil || res == nil {
		return err
	}
	return inv.printResult(c, res, false)
}

// execGenerated builds and sends a generated command. With --dry-run it
// prints the request (a paged run's first page) and returns nil, nil; with
// --all (and streaming allowed) it prints the pages itself and returns
// nil, nil. Without streaming (a wrapper's next) the pages' items come back
// as the Result.
func (inv *invocation) execGenerated(cc *cobra.Command, c *commandspec.Command, args []string, mayStream bool) (*Result, error) {
	cl, err := inv.prepare(cc, c, args)
	if err != nil {
		return nil, err
	}
	paged, err := inv.pages(c, cl)
	if err != nil {
		return nil, err
	}
	if err := inv.checkPrintable(c, cl.doc); err != nil {
		return nil, err
	}
	if inv.g.dryRun {
		return nil, inv.dryRunCall(c, cl, paged)
	}
	if err := inv.confirm(c, cl); err != nil {
		return nil, err
	}
	if paged && mayStream {
		return nil, inv.runPaged(c, cl)
	}
	return inv.fetch(c, cl, paged)
}

// pages reports whether a run of c pages (--all, or a --limit one request
// cannot hold); --all on a command that is not paged is a usage error.
// A --limit one request holds goes into the page-size argument.
func (inv *invocation) pages(c *commandspec.Command, cl *call) (bool, error) {
	if inv.g.all {
		if c.Paging == nil {
			return false, usage("%s is not paged; %s applies to paged list commands", c.Name, inv.flagName(commandspec.FlagAll))
		}
		return true, nil
	}
	if inv.needsPager(c, cl.vars) {
		return true, nil
	}
	if inv.g.limit > 0 && c.Paging != nil && c.Paging.Limit != "" {
		if a := c.Arg(c.Paging.Limit); a != nil {
			setVar(cl.vars, a, inv.g.limit)
		}
	}
	return false, nil
}

// dryRunCall prints the request a run sends first: for a paged run the
// first page's, with its size and position.
func (inv *invocation) dryRunCall(c *commandspec.Command, cl *call, paged bool) error {
	if !paged {
		return inv.printDryRun(c, cl)
	}
	f, err := inv.formatFor(c, true)
	if err != nil {
		return err
	}
	first := *cl
	first.vars = inv.newPager(c, cl, f, false).firstVars()
	return inv.printDryRun(c, &first)
}

// fetch sends a prepared call without printing: paged, every page's items
// (as many as --limit or the run's stop allow) as one list Result.
func (inv *invocation) fetch(c *commandspec.Command, cl *call, paged bool) (*Result, error) {
	if !paged {
		return inv.callResult(c, cl)
	}
	f, err := inv.formatFor(c, true)
	if err != nil {
		return nil, err
	}
	return inv.collect(c, inv.newPager(c, cl, f, false))
}

// collect runs a pager to its stop and makes one list Result of the items.
func (inv *invocation) collect(c *commandspec.Command, p *pager) (*Result, error) {
	if err := p.run(); err != nil {
		return nil, err
	}
	res, err := newResult(c, p.items, p.partial)
	if err != nil {
		return nil, err
	}
	res.items = true
	return res, nil
}

// callResult sends a generated command's call and makes its Result. A get
// that answers null found nothing: exit 5, as a not-found error would, not
// an empty success a script cannot tell apart. The arguments are not
// echoed (a pasted secret stays out of logs). The generated command and
// Ctx.Call share it, so both end the same way.
func (inv *invocation) callResult(c *commandspec.Command, cl *call) (*Result, error) {
	data, partial, err := inv.call(cl)
	if err != nil {
		return nil, err
	}
	if data == nil && partial == nil && foundNothing(c) {
		return nil, &Error{Code: commandspec.CodeNotFound, Message: c.Name + " found nothing", Exit: commandspec.ExitNotFound}
	}
	return newResult(c, data, partial)
}

// foundNothing reports whether a null answer of c means "not found": a
// query (not a list) for one nullable object, such as todo(id: ID): Todo.
func foundNothing(c *commandspec.Command) bool {
	return commandKind(c) == commandspec.KindQuery && !c.List && c.Paging == nil &&
		c.SelectPlaceholder != "" && !strings.HasSuffix(c.Returns, "!")
}

// prepare builds the call of a generated command: the document (with
// --select applied) and the variables.
func (inv *invocation) prepare(cc *cobra.Command, c *commandspec.Command, args []string) (*call, error) {
	vars, secret, err := inv.buildVars(cc, c, args)
	if err != nil {
		return nil, err
	}
	doc, err := inv.document(c)
	if err != nil {
		return nil, err
	}
	return &call{command: c.Name, field: c.Field, kind: commandKind(c), doc: doc, vars: vars, secretVars: secret, sensitive: c.Sensitive}, nil
}

// document is a command's document with --select applied. A selection that
// does not parse is refused here: nothing is sent.
func (inv *invocation) document(c *commandspec.Command) (string, error) {
	if inv.g.selectSet == "" {
		return c.Document, nil
	}
	if c.SelectPlaceholder == "" {
		return "", usage("%s returns a scalar; %s does not apply", c.Name, inv.flagName(commandspec.FlagSelect))
	}
	if _, err := parser.ParseQuery(&ast.Source{Input: "{ " + inv.g.selectSet + " }"}); err != nil {
		return "", usage("%s is not a GraphQL selection: %v", inv.flagName(commandspec.FlagSelect), err)
	}
	if !strings.Contains(c.Document, c.SelectionText()) {
		// Mount refuses such a list (ValidateList); never send the old
		// selection as if --select had applied.
		return "", internal("%s: its document does not contain the selection text; %s cannot apply", c.Name, inv.flagName(commandspec.FlagSelect))
	}
	doc := strings.Replace(c.Document, c.SelectionText(), "{ "+inv.g.selectSet+" }", 1)
	inv.written = append(inv.written, doc)
	return doc, nil
}

// commandKind is a command's operation kind. A custom entry that
// replaces a generated command keeps that command's document, so its kind
// comes from the document.
func commandKind(c *commandspec.Command) string {
	if c.Kind == commandspec.KindQuery || c.Kind == commandspec.KindMutation {
		return c.Kind
	}
	return documentKind(c.Document)
}

// documentKind is the operation kind of a GraphQL document: mutation when
// its first operation is one, else query (shorthand "{ ... }" included).
// Leading blanks and comments are skipped.
func documentKind(doc string) string {
	for {
		doc = strings.TrimLeft(doc, " \t\r\n,\ufeff")
		if !strings.HasPrefix(doc, "#") {
			break
		}
		_, doc, _ = strings.Cut(doc, "\n")
	}
	if rest, ok := strings.CutPrefix(doc, commandspec.KindMutation); ok && (rest == "" || !isNameChar(rest[0])) {
		return commandspec.KindMutation
	}
	return commandspec.KindQuery
}

func isNameChar(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// confirm asks before a command that has a confirmation; without a
// terminal and no --yes it stops with exit 10. A confirmation with Match
// asks for its argument's value typed back (confirmMatch).
func (inv *invocation) confirm(c *commandspec.Command, cl *call) error {
	msg, need, err := inv.confirmMessage(c, cl)
	if err != nil || !need {
		return err
	}
	if a := c.MatchArg(); a != nil {
		return inv.confirmMatch(c, a, cl, msg)
	}
	if inv.g.yes {
		return nil
	}
	return inv.askYes(msg, inv.noTerminalYes(c.Name))
}

// confirmMatch is a confirmation --yes does not skip: --confirm with the
// argument's value runs the command; else a terminal asks for the value
// typed back; without one it stops with exit 10. Nothing is sent unless
// the value matches.
func (inv *invocation) confirmMatch(c *commandspec.Command, a *commandspec.Arg, cl *call, msg string) error {
	label := commandspec.MatchLabel(a)
	v, ok := getVar(cl.vars, a)
	if !ok || v == nil {
		return usage("%s asks for the value of %s typed back to confirm, and it has none", c.Name, label)
	}
	want := fmt.Sprint(v)
	refused := func(m string) error {
		return &Error{Code: commandspec.CodeConfirmationRequired, Message: m, Exit: commandspec.ExitConfirmationRequired}
	}
	flag, mounted := inv.flagText(commandspec.FlagConfirm)
	if f := inv.cmd.Flags().Lookup(strings.TrimPrefix(flag, "--")); mounted && f != nil && f.Changed {
		if inv.g.confirm == want {
			return nil
		}
		return refused("the " + flag + " value does not match " + label + "; nothing was sent")
	}
	if inv.noInput() {
		m := c.Name + " asks for the value of " + label + " typed back; "
		if mounted {
			m += "pass " + flag + " with that value to run it without a terminal."
		} else {
			m += "run it on a terminal."
		}
		if inv.g.yes {
			m = inv.flagName(commandspec.FlagYes) + " does not skip this confirmation: " + m
		}
		return refused(m)
	}
	// The typed line loses the spaces around it, so the value does too;
	// a value of two lines cannot be typed on one.
	typed := strings.TrimSpace(want)
	if strings.ContainsAny(typed, "\r\n") {
		m := label + " cannot be typed on one line; pass " + flag + " with its value"
		if !mounted {
			m = label + " cannot be typed on one line, and the confirm flag is off"
		}
		return refused(m + "; nothing was sent")
	}
	ans, err := inv.promptLine(msg + "\nType " + typed + " to confirm:")
	if err != nil {
		return err
	}
	if ans != typed {
		return refused("not confirmed: what was typed is not the value of " + label + "; nothing was sent")
	}
	return nil
}

// noTerminalYes is the exit-10 message of a confirmation with no terminal
// to ask on: it names the flag that answers yes as this command mounted it
// (renamed in Options.Flags, or --cli-yes after a clash), or, with the
// flag turned off, says a terminal is needed.
func (inv *invocation) noTerminalYes(name string) string {
	if flag, ok := inv.flagText(commandspec.FlagYes); ok {
		return name + " changes data; pass " + flag + " to run it without a terminal."
	}
	return name + " changes data and asks first; run it on a terminal."
}

// askYes asks [y/N] on a terminal; exit 10 without one or on "no".
func (inv *invocation) askYes(msg, noTTY string) error {
	if inv.g.yes {
		return nil
	}
	if inv.noInput() {
		return &Error{Code: commandspec.CodeConfirmationRequired, Message: noTTY, Exit: commandspec.ExitConfirmationRequired}
	}
	ans, err := inv.promptLine(msg + " [y/N]")
	if err != nil {
		return err
	}
	if a := strings.ToLower(ans); a == "y" || a == "yes" {
		return nil
	}
	return &Error{Code: commandspec.CodeConfirmationRequired, Message: "not confirmed; nothing was sent", Exit: commandspec.ExitConfirmationRequired}
}

// confirmMessage is the filled confirmation text and whether one is needed.
// The condition reads the real variables; the text shows a secret as
// [redacted], since it goes to the terminal and into a dry run.
func (inv *invocation) confirmMessage(c *commandspec.Command, cl *call) (string, bool, error) {
	vars := cl.vars
	if c.Confirm == nil {
		return "", false, nil
	}
	if c.Confirm.If != nil {
		if !c.Confirm.If(vars) {
			return "", false, nil
		}
	} else if c.Confirm.When != "" {
		v, ok, err := jqx.One(c.Confirm.When, vars, nil)
		if err != nil {
			return "", false, err
		}
		if !ok || !jqx.Truthy(v) {
			return "", false, nil
		}
	}
	msg := c.Confirm.Message
	if msg == "" {
		msg = "Run " + c.Name + "?"
	}
	vars = redactVars(vars, cl.secretVars)
	all := inv.valueVars()
	for k, v := range vars {
		all[k] = v
	}
	for _, a := range c.Args {
		if a.Field != "" {
			if v, ok := getVar(vars, a); ok {
				all[a.Field] = v
			}
		}
	}
	return fill(msg, all), true, nil
}

// printDryRun prints the request a real run would send through the app's
// Send (operation, document, variables with secrets redacted), with the
// lookups it would make first and the confirmation it would ask; nothing
// is sent.
func (inv *invocation) printDryRun(c *commandspec.Command, cl *call) error {
	out := newObject()
	if len(inv.lookups) > 0 {
		out.Set("lookups", inv.lookups)
	}
	out.Set("operation", c.Field)
	out.Set("kind", cl.kind)
	out.Set("document", cl.doc)
	out.Set("variables", redactVars(cl.vars, cl.secretVars))
	if msg, need, err := inv.confirmMessage(c, cl); err == nil && need {
		out.Set("confirm", msg)
	}
	return output.WriteJSONLine(inv.app.out, out)
}
