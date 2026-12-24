package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Result is the answer of a generated command: the unwrapped root field.
// Values are real (never masked). A wrapper or a handler may set Raw, or
// make a Result of its own (&Result{Raw: ...}, also what a test's next
// gives a wrapper): what Raw holds is what prints, through the format,
// --jq and the masks of a value of the app's (Ctx.Print).
type Result struct {
	// Raw is the unwrapped answer as JSON.
	Raw json.RawMessage
	// sum is the hash of Raw as the runner made it (0: the app made the
	// Result), so a change of Raw, in place too, is seen (changed).
	sum     uint64
	data    any
	command *commandspec.Command
	partial *Error
	// held is partial as the run keeps it for the app's Go code (hand); a
	// copy of the Result shares it. nil: the runner's own Result.
	held *notWhole
	// items marks the items of every page a paged run collected: printed
	// as a list, never put back under the command's field; pages are the
	// pages they came from (the output stage masks a page).
	items bool
	pages []keptPage
	// doc is the document that was sent: the output stage checks the
	// format against it.
	doc string
}

// Decode unmarshals the answer into v, as encoding/json does but for a
// number in an any (map[string]any, []any): it is a json.Number, with the
// digits the server sent. A float64 would round an id past 2^53, and the next
// Ctx.Call would act on another one. Decode into a float64 or an int64, or
// ask the json.Number for one (Float64, Int64), to count with it.
func (r *Result) Decode(v any) error {
	if r == nil || len(r.Raw) == 0 {
		return fmt.Errorf("no answer")
	}
	return decodeInto(r.Raw, v)
}

// decodeInto is json.Unmarshal with a json.Number for each number in an any.
func decodeInto(b []byte, v any) error {
	if !json.Valid(b) {
		return json.Unmarshal(b, v) // its own error, of more than one value too
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}

// Partial is the exit-11 error of an answer that is not whole (nil when
// it is): an answer with data and errors, or a paged run (Ctx.CallAll)
// whose pages the server said go on but could not be followed (code
// paging_cut or paging_loop; an answer with errors has the server's code,
// or partial when it gave none). c.Print of the Result returns it
// after printing. A handler that stops for it (a change that failed must not
// be told as done) returns it; one that asks and goes on has decided that the
// run is fine without. An answer whose handler did neither ends the run with
// this error, after what the handler printed.
func (r *Result) Partial() error {
	if r == nil || r.partial == nil {
		return nil
	}
	if r.held != nil {
		return r.held.give()
	}
	return r.partial
}

// newResult builds a Result from an ordered value.
func newResult(c *commandspec.Command, doc string, data any, partial *Error) (*Result, error) {
	raw, err := output.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &Result{Raw: raw, sum: rawSum(raw), data: data, command: c, partial: partial, doc: doc}, nil
}

// rawSeed is the seed of Result.sum.
var rawSeed = maphash.MakeSeed()

// rawSum is the hash of a Result's Raw, never 0.
func rawSum(raw []byte) uint64 { return max(maphash.Bytes(rawSeed, raw), 1) }

// changed reports whether Raw is the app's: not what the runner put there.
func (r *Result) changed() bool { return r.sum != rawSum(r.Raw) }

// runEntry runs one list entry: a custom handler, a wrapped command, or a
// generated command, and prints the answer. The flags a custom command
// declares are checked whatever its mode (admitCustom). A replaced or wrapped
// command is the generated one under Go code, so its arguments go through the
// same checks and its confirmation is asked, in the same order, before
// the handler or the wrapper runs (admitGenerated): the Go code never
// sees a run the generated command would refuse.
func (inv *invocation) runEntry(cc *cobra.Command, c *commandspec.Command, args []string) error {
	inv.flags = inv.flagsOf(cc, c)
	inv.cmd, inv.handled = cc, c.Custom != nil
	if err := inv.admitValueFlags(c); err != nil {
		return err
	}
	if _, err := inv.stageFor(c, c.List); err != nil {
		return err
	}
	ctx := inv.newCtx(cc, c, args)
	if c.Custom != nil {
		if err := inv.admitCustom(cc, c, ctx); err != nil {
			return err
		}
	}
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		if err := inv.confirm(c, &call{command: c.Name, secretVars: map[string]bool{}}); err != nil {
			return err
		}
		inv.asked = true
		return inv.codeEnded(inv.app.handlers[c.Name](ctx))
	}
	replaced := c.Custom != nil && c.Custom.Mode == commandspec.ModeReplace
	p, err := inv.admitGenerated(cc, c, ctx.Args, replaced)
	if err != nil {
		return err
	}
	inv.asked = true
	inv.paged = p.paged
	if replaced {
		ctx.Args = p.words
		inv.replaced = p
		return inv.codeEnded(inv.app.handlers[c.Name](ctx))
	}
	if w, ok := inv.app.wrappers[c.Name]; ok {
		ctx.Args = p.words
		res, err := w(ctx, func() (*Result, error) { return inv.hand(inv.sendGenerated(p, false)) })
		if err == nil && res != nil {
			err = inv.printResult(c, res)
		}
		return inv.codeEnded(err)
	}
	res, err := inv.sendGenerated(p, true)
	if err != nil || res == nil {
		return err
	}
	return inv.printResult(c, res)
}

// admitted is a generated command's run once its checks passed and its
// confirmation was answered: the call, whether it pages, its output stage
// and the positional words (a positional argument given as its flag at
// its place).
type admitted struct {
	c     *commandspec.Command
	cl    *call
	paged bool
	out   *stage
	words []string
	// vars are the call's variables before --limit filled the page size:
	// Ctx.Call of the replaced command starts from them.
	vars map[string]any
}

// admitGenerated runs a generated command's checks in their order: the
// words (no more than its positional arguments, and a replaced command's
// own Positional words), the variables (the input stage: kinds, one way
// per argument, required ones), --select, paging, the output format the
// answer must fill (not for a replaced command, whose handler prints its
// own value) and the confirmation. All but the last run before anything is
// looked up (gatherInTurns).
func (inv *invocation) admitGenerated(cc *cobra.Command, c *commandspec.Command, words []string, replaced bool) (*admitted, error) {
	positional := positionals(c)
	own := 0
	if c.Custom != nil {
		own = len(c.Custom.Positional)
	}
	if len(positional) > 0 && positional[len(positional)-1].Variadic {
		own = len(words) // a variadic argument takes the rest
	}
	if n := len(positional) + own; len(words) > n {
		return nil, usage("%s takes %s argument(s), got %s", specText(c.Name), figure(n), figure(len(words)))
	}
	gen := words
	if len(gen) > len(positional) && (len(positional) == 0 || !positional[len(positional)-1].Variadic) {
		gen = gen[:len(positional)]
	}
	p := &admitted{c: c, words: inv.positionalWords(cc, c, words)}
	doc := ""
	cl, err := inv.buildVars(cc, c, gen, nil, nil, inv.pageRun(c), func() (err error) {
		if doc, err = inv.document(c); err != nil {
			return err
		}
		if p.paged, err = inv.pages(c, doc); err != nil || replaced {
			return err
		}
		if p.out, err = inv.stageFor(c, c.List || p.paged); err != nil {
			return err
		}
		return p.out.beforeSend(doc)
	})
	if err != nil {
		return nil, err
	}
	p.cl, p.vars = inv.asks(cl, c, doc), output.Clone(cl.vars).(map[string]any)
	return p, inv.confirm(c, p.cl)
}

// sendGenerated sends an admitted run. With --dry-run it prints the
// request (a paged run's first page) and returns nil, nil; with --all (and
// streaming allowed) it prints the pages itself and returns nil, nil.
// Without streaming (a wrapper's next) the pages' items come back as the
// Result.
func (inv *invocation) sendGenerated(p *admitted, mayStream bool) (*Result, error) {
	if inv.g.dryRun {
		return nil, inv.dryRunCall(p.c, p.cl, p.paged)
	}
	if p.paged && mayStream {
		return nil, inv.runPaged(p.c, p.cl, p.out)
	}
	return inv.fetch(p.c, p.cl, p.paged)
}

// pages reports whether a run of c pages: --all, or --limit N, which
// follows the pages until N items as --all --limit N does (its pages never
// ask for more than N). --all on a command that is not paged is a usage
// error, and so is a --select the pages cannot be read by.
func (inv *invocation) pages(c *commandspec.Command, doc string) (bool, error) {
	if inv.g.all {
		if c.Paging == nil {
			return false, usage("%s is not paged; %s applies to paged list commands", specText(c.Name), specText(inv.flagName(commandspec.FlagAll)))
		}
		return true, inv.admitSelectPaged(c, doc)
	}
	if inv.g.limit > 0 && c.Paging != nil {
		return true, inv.admitSelectPaged(c, doc)
	}
	return false, nil
}

// dryRunCall prints the request a run sends first: for a paged run the
// first page's, with its size and position.
func (inv *invocation) dryRunCall(c *commandspec.Command, cl *call, paged bool) error {
	if !paged {
		return inv.printDryRun(c, cl)
	}
	first := *cl
	first.vars = inv.newPagerTo(c, cl, nil, inv.g.limit).firstVars()
	return inv.printDryRun(c, &first)
}

// fetch sends a prepared call without printing: paged, every page's items
// (as many as --limit or the run's stop allow) as one list Result.
func (inv *invocation) fetch(c *commandspec.Command, cl *call, paged bool) (*Result, error) {
	if !paged {
		return inv.callResult(c, cl)
	}
	return collect(inv.newPagerTo(c, cl, nil, inv.g.limit))
}

// collect runs a pager to its stop and makes one list Result of the items.
func collect(p *pager) (*Result, error) {
	if err := p.run(); err != nil {
		return nil, err
	}
	r, err := p.result()
	if err == nil {
		p.inv.answers.collect(r)
	}
	return r, err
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
		return nil, foundNone(c)
	}
	return newResult(c, cl.doc, data, partial)
}

// foundNone is the error of a query that found nothing.
func foundNone(c *commandspec.Command) *Error {
	return failure(commandspec.CodeNotFound, commandspec.ExitNotFound, "%s found nothing", specText(c.Name))
}

// foundNothing reports whether a null answer of c means "not found": a
// query (not a list) for one nullable object, such as todo(id: ID): Todo, or
// the page of a customer who is not there.
func foundNothing(c *commandspec.Command) bool {
	return commandspec.CommandKind(c) == commandspec.KindQuery && c.SelectPlaceholder != "" && !strings.HasPrefix(c.Returns, "[") && !strings.HasSuffix(c.Returns, "!")
}

// asks gives the call of a generated command its document. The types below
// the answer's root field go with the command's own document only: a
// selection a person wrote (--select) has none, but its secret fields are
// known (picked).
func (inv *invocation) asks(cl *call, c *commandspec.Command, doc string) *call {
	cl.asked = c
	cl.doc, cl.returns, cl.leaf = doc, c.Returns, c.SelectPlaceholder == ""
	at := secretsAsked(inv.list, c, doc)
	cl.own, cl.secretPaths, cl.secretWhen = at.known, at.paths, at.when
	if doc == c.Document {
		cl.types = c.Answer
	}
	return cl
}

// document is a command's document with --select applied. A selection that
// does not parse is refused here: nothing is sent.
func (inv *invocation) document(c *commandspec.Command) (string, error) {
	if inv.g.selectSet == "" && !inv.flagGiven(commandspec.FlagSelect) {
		return c.Document, ownOperation(c)
	}
	if c.SelectPlaceholder == "" {
		return "", usage("%s returns a scalar; %s does not apply", specText(c.Name), specText(inv.flagName(commandspec.FlagSelect)))
	}
	if strings.TrimSpace(inv.g.selectSet) == "" {
		return "", emptyFlag(specText(inv.flagName(commandspec.FlagSelect)))
	}
	if err := admitSelect(specText(inv.flagName(commandspec.FlagSelect)), inv.g.selectSet); err != nil {
		return "", err
	}
	if !strings.Contains(c.Document, c.SelectionText()) {
		// Mount refuses such a list (ValidateList); never send the old
		// selection as if --select had applied.
		return "", internal("%s: its document does not contain the selection text; %s cannot apply", specText(c.Name), specText(inv.flagName(commandspec.FlagSelect)))
	}
	doc := strings.Replace(c.Document, c.SelectionText(), "{ "+inv.g.selectSet+" }", 1)
	inv.written.add(doc)
	at := secretsAsked(inv.list, c, doc)
	inv.picked.Store(&at)
	return doc, ownOperation(c)
}

// flagGiven reports whether a translation flag was given on the running
// command (as it mounted it): "--select=" is given, and empty.
func (inv *invocation) flagGiven(flag string) bool {
	name, mounted := inv.flagText(flag)
	if !mounted || inv.cmd == nil {
		return false
	}
	f := inv.cmd.Flags().Lookup(strings.TrimPrefix(name, "--"))
	return f != nil && f.Changed
}

// confirm asks before a command that has a confirmation; without a
// terminal and no --yes it stops with exit 10. A confirmation with Match
// asks for its argument's value typed back (confirmMatch). --dry-run asks
// nothing and shows the question with each request (dryConfirm); a value
// given with --confirm is compared all the same, and also where the
// condition does not ask: the caller named what may change.
func (inv *invocation) confirm(c *commandspec.Command, cl *call) error {
	a := c.MatchArg()
	named := a != nil && inv.flagGiven(commandspec.FlagConfirm)
	if named {
		if err := inv.confirmNamed(c, a, cl); err != nil {
			return err
		}
	}
	if inv.g.dryRun {
		return inv.dryConfirm(c, cl, named)
	}
	msg, need, err := inv.confirmMessage(c, cl)
	if err != nil || !need || named {
		return err
	}
	if a != nil {
		return inv.confirmMatch(c, a, cl, msg)
	}
	if inv.g.yes {
		return nil
	}
	return inv.askYes(msg, inv.noTerminalYes(specText(c.Name)))
}

// confirmNamed compares the value given with --confirm with a's; one a dry
// run did not look up cannot be compared.
func (inv *invocation) confirmNamed(c *commandspec.Command, a *commandspec.Arg, cl *call) error {
	if v, _ := getVar(cl.vars, a); inv.isPending(v) {
		return nil
	}
	want, err := inv.matchValue(c, a, cl)
	if err != nil || inv.typedBack(a, inv.g.confirm, want) {
		return err
	}
	return confirmRefused("the %s value does not match %s; %s", specText(inv.flagName(commandspec.FlagConfirm)), specText(commandspec.MatchLabel(a)), inv.unsent())
}

// typedBack reports whether the text given is a's value, want: as it is
// shown, or as a's own flag reads it (prod for PROD, 007 for 7).
func (inv *invocation) typedBack(a *commandspec.Arg, text, want string) bool {
	if text == want {
		return true
	}
	v, ok, _ := inv.admitted(a, inValue{way: inText, words: []string{text}})
	return ok && fmt.Sprint(v) == want
}

// matchValue is a's value as the server acts on it (asServed: its default
// where it is left out), which a confirmation asks to be typed back.
func (inv *invocation) matchValue(c *commandspec.Command, a *commandspec.Arg, cl *call) (string, error) {
	label := specText(commandspec.MatchLabel(a))
	vars, _ := inv.asServed(c, cl)
	v, ok := getVar(vars, a)
	if !ok || v == nil {
		return "", usage("%s asks for the value of %s typed back to confirm, and it has none", specText(c.Name), label)
	}
	want := fmt.Sprint(v)
	if strings.TrimSpace(want) == "" {
		// An empty value would match an empty answer: nothing confirmed.
		return "", usage("%s asks for the value of %s typed back to confirm, and it is empty", specText(c.Name), label)
	}
	return want, nil
}

// confirmMatch is a confirmation --yes does not skip, and which no
// --confirm answered: a terminal asks for the value typed back; without
// one it stops with exit 10. Nothing is sent unless the value matches.
func (inv *invocation) confirmMatch(c *commandspec.Command, a *commandspec.Arg, cl *call, msg string) error {
	label := specText(commandspec.MatchLabel(a))
	want, err := inv.matchValue(c, a, cl)
	if err != nil {
		return err
	}
	flag, mounted := inv.flagText(commandspec.FlagConfirm)
	if inv.noInput() {
		yes := specText("")
		if inv.g.yes {
			yes = specText(inv.flagName(commandspec.FlagYes)) + " does not skip this confirmation: "
		}
		if mounted {
			return confirmRefused("%s%s asks for the value of %s typed back; pass %s with that value to run it without a terminal.", yes, specText(c.Name), label, specText(flag))
		}
		return confirmRefused("%s%s asks for the value of %s typed back; run it on a terminal.", yes, specText(c.Name), label)
	}
	// The typed line loses the spaces around it, so the value does too;
	// one with a line break or a control character cannot be typed.
	typed := strings.TrimSpace(want)
	if output.Visible(typed) != typed {
		if !mounted {
			return confirmRefused("%s cannot be typed (it holds a line break or a control character), and the confirm flag is off; %s", label, inv.unsent())
		}
		return confirmRefused("%s cannot be typed (it holds a line break or a control character); pass %s with its value; %s", label, specText(flag), inv.unsent())
	}
	ans, err := inv.promptLine(msg + "\nType " + inv.shownText(typed) + " to confirm:")
	if err != nil {
		return err
	}
	if ans != typed && !inv.typedBack(a, ans, want) {
		return confirmRefused("not confirmed: what was typed is not the value of %s; %s", label, inv.unsent())
	}
	return nil
}

// unsent is what a run that was not confirmed has sent: nothing, or the
// lookups that filled its arguments; a handler that asks (Ctx.Confirm) may
// have sent more.
func (inv *invocation) unsent() specText {
	switch {
	case !inv.did.sent.Load():
		return "nothing was sent"
	case inv.asked:
		return "nothing more was sent"
	}
	return "only lookups were sent"
}

// noTerminalYes is the exit-10 error of a confirmation with no terminal
// to ask on: it names the flag that answers yes as this command mounted it
// (renamed in Options.Flags, or --cli-yes after a clash), or, with the
// flag turned off, says a terminal is needed.
func (inv *invocation) noTerminalYes(name part) *Error {
	if flag, ok := inv.flagText(commandspec.FlagYes); ok {
		return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, "%s changes data; pass %s to run it without a terminal.", name, specText(flag))
	}
	return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, "%s changes data and asks first; run it on a terminal.", name)
}

// askYes asks [y/N] on a terminal; exit 10 (noTTY) without one or on "no".
func (inv *invocation) askYes(msg string, noTTY *Error) error {
	if inv.g.yes {
		return nil
	}
	if inv.noInput() {
		return noTTY
	}
	ans, err := inv.promptLine(msg + " [y/N]")
	if err != nil {
		return err
	}
	if a := strings.ToLower(ans); a == "y" || a == "yes" {
		return nil
	}
	return failure(commandspec.CodeConfirmationRequired, commandspec.ExitConfirmationRequired, "not confirmed; %s", inv.unsent())
}

// confirmMessage is the filled confirmation text and whether one is needed.
// The condition (When or If) reads the real variables as the server acts on
// them, its defaults in place at every depth (asServed; with too many to
// fill in, a condition that is not true asks too); the
// text shows a secret as [redacted], since it goes to the terminal and
// into a dry run, and a placeholder of an argument or value that is null, or
// not given and with no default, as commandspec.NoValue.
func (inv *invocation) confirmMessage(c *commandspec.Command, cl *call) (string, bool, error) {
	if c.Confirm == nil {
		return "", false, nil
	}
	vars, whole := inv.asServed(c, cl)
	if asks, err := confirmAsks(c, vars); err != nil || !asks && whole {
		return "", false, err
	}
	msg, _ := inv.confirmText(c, cl, vars)
	return msg, true, nil
}

// confirmText is the question over the variables as the server acts on them
// (asServed); stand says that a dry run's stand-in shows in it.
func (inv *invocation) confirmText(c *commandspec.Command, cl *call, vars map[string]any) (msg string, stand bool) {
	msg = c.Confirm.Message
	if msg == "" {
		msg = "Run " + c.Name + "?"
	}
	vars = inv.shown(vars, cl.secretVars, nil)
	all, values := map[string]any{}, inv.shown(inv.scopeOf(cl).valueVars(), nil, nil)
	names, _ := commandspec.ConfirmNames(inv.list, c)
	for name, a := range names {
		v := values[name]
		if a != nil {
			v, _ = getVar(vars, a)
		}
		if v == nil {
			v = commandspec.NoValue
		}
		all[name] = v
		stand = stand || inv.isPending(v) && strings.Contains(msg, "{"+name+"}")
	}
	return fill(msg, all), stand
}
