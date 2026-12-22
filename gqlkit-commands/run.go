package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Result is the answer of a generated command: the unwrapped root field.
// Values are real (never masked).
type Result struct {
	// Raw is the unwrapped answer as JSON.
	Raw     json.RawMessage
	data    any
	command *commandspec.Command
	partial *Error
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
	inv.flags = pflagSource{cc.Flags()}
	inv.cmd = cc
	if c.Custom != nil && c.Custom.Mode != commandspec.ModeWrap {
		h := inv.app.handlers[c.Name]
		ctx := inv.newCtx(cc, c, args)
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
		return inv.printResult(c, res)
	}
	res, err := inv.execGenerated(cc, c, args, true)
	if err != nil || res == nil {
		return err
	}
	return inv.printResult(c, res)
}

// execGenerated builds and sends a generated command. With --dry-run it
// prints the request and returns nil, nil; with --all (and streaming
// allowed) it prints the pages itself and returns nil, nil.
func (inv *invocation) execGenerated(cc *cobra.Command, c *commandspec.Command, args []string, mayStream bool) (*Result, error) {
	cl, err := inv.prepare(cc, c, args)
	if err != nil {
		return nil, err
	}
	if inv.g.dryRun {
		return nil, inv.printDryRun(c, cl)
	}
	if err := inv.confirm(c, cl.vars); err != nil {
		return nil, err
	}
	if inv.g.all {
		if c.Paging == nil {
			return nil, usage("%s is not paged; --all applies to paged list commands", c.Name)
		}
		return inv.runPaged(c, cl, mayStream)
	}
	if c.Paging != nil && c.Paging.Max > 0 && inv.g.limit > c.Paging.Max {
		// More items than one page may hold: follow pages up to --limit.
		return inv.runPaged(c, cl, mayStream)
	}
	if inv.g.limit > 0 && c.Paging != nil && c.Paging.Limit != "" {
		if a := c.Arg(c.Paging.Limit); a != nil {
			setVar(cl.vars, a, inv.g.limit)
		}
	}
	data, partial, err := inv.call(cl)
	if err != nil {
		return nil, err
	}
	if data == nil && partial == nil && foundNothing(c) {
		// A get that answers null found nothing: exit 5, as a not-found
		// error would, not an empty success a script cannot tell apart.
		// The arguments are not echoed (a pasted secret stays out of logs).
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
	doc := c.Document
	if inv.g.selectSet != "" {
		if c.SelectPlaceholder == "" {
			return nil, usage("%s returns a scalar; --select does not apply", c.Name)
		}
		doc = strings.Replace(doc, "{ "+c.SelectPlaceholder+" }", "{ "+inv.g.selectSet+" }", 1)
	}
	return &call{command: c.Name, field: c.Field, kind: commandKind(c), doc: doc, vars: vars, secretVars: secret, sensitive: c.Sensitive}, nil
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

// secretInArgv refuses a secret argument given as a flag value: argv is
// visible to other users and shell history.
func secretInArgv(a *commandspec.Arg) error {
	return usage("--%s is secret and cannot be given on the command line; use --%s-stdin or run on a terminal to be asked.", a.Flag, a.Flag)
}

// buildVars turns flags, positionals, values and resolvers into variables.
// given (from Ctx.Call) wins over everything for the arguments it names.
func (inv *invocation) buildVars(cc *cobra.Command, c *commandspec.Command, args []string, given ...map[string]any) (map[string]any, map[string]bool, error) {
	vars := map[string]any{}
	secret := map[string]bool{}
	var preset map[string]any
	if len(given) > 0 {
		preset = given[0]
	}
	var fs flagLookup = noFlags{}
	if cc != nil {
		fs = cobraFlags{cc}
	}

	// Positionals.
	var positional []*commandspec.Arg
	for _, a := range c.Args {
		if a.Positional > 0 {
			positional = append(positional, a)
		}
	}
	slices.SortFunc(positional, func(x, y *commandspec.Arg) int { return x.Positional - y.Positional })
	variadic := len(positional) > 0 && positional[len(positional)-1].Variadic
	if cc != nil && !variadic && len(args) > len(positional) {
		return nil, nil, usage("%s takes %d argument(s), got %d", c.Name, len(positional), len(args))
	}

	// A secret given in argv is refused before anything else runs
	// (resolver lookups included), so a refused call sends nothing.
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; !ok && a.Secret && a.Positional == 0 && fs.changed(a.Flag) {
			return nil, nil, secretInArgv(a)
		}
	}

	// Whole-object flags first, so field flags override their fields.
	ordered := slices.Clone(c.Args)
	slices.SortStableFunc(ordered, func(x, y *commandspec.Arg) int {
		return boolInt(y.Kind == commandspec.ArgObject) - boolInt(x.Kind == commandspec.ArgObject)
	})
	for _, a := range ordered {
		if a.Secret {
			secret[a.Name] = true
		}
		if x, ok := preset[a.Name]; ok {
			setVar(vars, a, x)
			continue
		}
		val, has, err := inv.argValue(fs, a, positional, args)
		if err != nil {
			return nil, nil, err
		}
		if !has && a.SendDefault {
			val, has = a.Default, true
		}
		if has {
			setVar(vars, a, val)
		}
	}
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if _, ok := getVar(vars, a); ok {
			continue
		}
		return nil, nil, usage("%s: %s is required", c.Name, argLabel(a))
	}
	return vars, secret, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// argLabel names an argument the way the person gives it.
func argLabel(a *commandspec.Arg) string {
	switch {
	case a.Positional > 0:
		return commandspec.EnvName(a.Name)
	case a.Secret:
		return "--" + a.Flag + "-stdin"
	case a.Flag != "":
		return "--" + a.Flag
	case a.Source != nil && a.Source.Value != "":
		return "value " + a.Source.Value
	}
	return a.Name
}

// flagLookup reads a command's local flags.
type flagLookup interface {
	changed(name string) bool
	str(name string) string
	strs(name string) []string
	boolean(name string) bool
}

type cobraFlags struct{ cc *cobra.Command }

func (f cobraFlags) changed(n string) bool {
	fl := f.cc.Flags().Lookup(n)
	return fl != nil && fl.Changed
}
func (f cobraFlags) str(n string) string    { return flagText(f.cc.Flags(), n) }
func (f cobraFlags) strs(n string) []string { v, _ := f.cc.Flags().GetStringArray(n); return v }
func (f cobraFlags) boolean(n string) bool  { v, _ := f.cc.Flags().GetBool(n); return v }

type noFlags struct{}

func (noFlags) changed(string) bool  { return false }
func (noFlags) str(string) string    { return "" }
func (noFlags) strs(string) []string { return nil }
func (noFlags) boolean(string) bool  { return false }

// argValue reads one argument from its source.
func (inv *invocation) argValue(fs flagLookup, a *commandspec.Arg, positional []*commandspec.Arg, args []string) (any, bool, error) {
	switch {
	case a.Source != nil && a.Source.Value != "":
		rv, err := inv.value(a.Source.Value, a.Required)
		if err != nil || !rv.set {
			return nil, false, err
		}
		return inv.parse(a, rv.str())
	case a.Source != nil && a.Source.Resolve != "":
		if a.HiddenFlag && fs.changed(a.Flag) {
			return inv.parse(a, fs.str(a.Flag))
		}
		if !a.Required && !inv.canResolve(a.Source.Resolve) {
			return nil, false, nil
		}
		x, err := inv.resolve(a.Source.Resolve)
		return x, err == nil, err
	case a.Global == commandspec.FlagLimit:
		if inv.g.limit > 0 {
			return inv.g.limit, true, nil
		}
		return nil, false, nil
	case a.Positional > 0:
		i := slices.Index(positional, a)
		if i >= len(args) {
			return nil, false, nil
		}
		if a.Variadic {
			var out []any
			for _, s := range args[i:] {
				v, _, err := inv.parse(a, s)
				if err != nil {
					return nil, false, err
				}
				out = append(out, v)
			}
			return out, true, nil
		}
		return inv.parse(a, args[i])
	case a.Secret:
		if fs.changed(a.Flag) {
			return nil, false, secretInArgv(a)
		}
		if fs.boolean(a.Flag + "-stdin") {
			s, err := inv.readStdin(a.Flag + "-stdin")
			if err != nil {
				return nil, false, err
			}
			return trimNewline(s), true, nil
		}
		if !a.Needed() {
			return nil, false, nil
		}
		s, err := inv.readSecretPrompt(a.Name, a.Name+":", a.Flag+"-stdin")
		return s, err == nil, err
	case a.Bool != nil:
		if !fs.changed(a.Flag) {
			return nil, false, nil
		}
		if fs.boolean(a.Flag) {
			return a.Bool.True, true, nil
		}
		return a.Bool.False, true, nil
	case a.Invert != nil:
		if !fs.changed(a.Flag) {
			return nil, false, nil
		}
		return !fs.boolean(a.Flag), true, nil
	case a.Flag == "":
		return nil, false, nil
	case a.Kind == commandspec.ArgBool && !a.List:
		if !fs.changed(a.Flag) {
			return nil, false, nil
		}
		return fs.boolean(a.Flag), true, nil
	case a.List:
		if !fs.changed(a.Flag) {
			return nil, false, nil
		}
		var out []any
		for _, raw := range fs.strs(a.Flag) {
			for _, s := range inv.splitList(a, raw) {
				v, _, err := inv.parse(a, s)
				if err != nil {
					return nil, false, err
				}
				out = append(out, v)
			}
		}
		return out, true, nil
	default:
		if !fs.changed(a.Flag) {
			return nil, false, nil
		}
		return inv.parse(a, fs.str(a.Flag))
	}
}

// canResolve reports whether every value a resolver uses can be found
// without failing (for an optional resolved argument).
func (inv *invocation) canResolve(key string) bool {
	b := inv.list.Arguments[key]
	if b == nil || b.Resolve == nil {
		return false
	}
	for _, u := range b.Resolve.Uses {
		rv, err := inv.value(u, false)
		if err != nil || !rv.set {
			return false
		}
	}
	return true
}

// splitList applies List.Flags.Lists.Comma.
func (inv *invocation) splitList(a *commandspec.Arg, raw string) []string {
	switch inv.list.Flags.Lists.Comma {
	case commandspec.CommaAll:
	case commandspec.CommaEnums:
		if a.Kind != commandspec.ArgEnum {
			return []string{raw}
		}
	default:
		return []string{raw}
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parse converts one flag text to the argument's kind.
func (inv *invocation) parse(a *commandspec.Arg, s string) (any, bool, error) {
	label := argLabel(a)
	if a.File {
		text, err := inv.readFileArg(a, s)
		return text, err == nil, err
	}
	switch a.Kind {
	case commandspec.ArgInt:
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return nil, false, usage("%s takes a whole number", label)
		}
		return n, true, nil
	case commandspec.ArgFloat:
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return nil, false, usage("%s takes a number", label)
		}
		return f, true, nil
	case commandspec.ArgBool:
		b, err := strconv.ParseBool(strings.TrimSpace(s))
		if err != nil {
			return nil, false, usage("%s takes true or false", label)
		}
		return b, true, nil
	case commandspec.ArgEnum:
		for _, ch := range a.Choices {
			if ch == s || (commandspec.IsTrue(inv.list.Flags.Enums.CaseInsensitive) && strings.EqualFold(ch, s)) {
				return ch, true, nil
			}
		}
		return nil, false, usage("%s must be one of %s", label, strings.Join(a.Choices, ", "))
	case commandspec.ArgTime:
		return inv.parseTime(label, s)
	case commandspec.ArgJSON, commandspec.ArgObject:
		text, err := inv.readRef(a, s)
		if err != nil {
			return nil, false, err
		}
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return nil, false, usage("%s takes JSON: %v", label, err)
		}
		return v, true, nil
	}
	if len(a.Choices) > 0 && !slices.Contains(a.Choices, s) {
		return nil, false, usage("%s must be one of %s", label, strings.Join(a.Choices, ", "))
	}
	return s, true, nil
}

// parseTime takes RFC 3339, a date, or an age ("24h", "7d", "2w") meaning
// that long before now.
func (inv *invocation) parseTime(label, s string) (any, bool, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Format(time.RFC3339Nano), true, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(time.RFC3339), true, nil
	}
	if commandspec.IsTrue(inv.list.Flags.Time.Relative) {
		if d, ok := parseAge(s); ok {
			return inv.app.now().Add(-d).UTC().Format(time.RFC3339), true, nil
		}
	}
	return nil, false, usage("%s takes a time (RFC 3339, YYYY-MM-DD, or an age such as 24h or 7d)", label)
}

// parseAge reads a Go duration or a number of days ("7d") or weeks ("2w").
func parseAge(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	for suffix, unit := range map[string]time.Duration{"d": 24 * time.Hour, "w": 7 * 24 * time.Hour} {
		if n, ok := strings.CutSuffix(s, suffix); ok {
			if v, err := strconv.ParseFloat(n, 64); err == nil {
				return time.Duration(v * float64(unit)), true
			}
		}
	}
	return 0, false
}

// readFileArg reads a file argument: a path, "@path", or "-" for stdin.
func (inv *invocation) readFileArg(a *commandspec.Arg, s string) (string, error) {
	if s == "-" {
		return inv.readStdin(a.Flag)
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" {
		s = strings.TrimPrefix(s, ref)
	}
	b, err := os.ReadFile(s)
	if err != nil {
		return "", usage("%s: cannot read %s", argLabel(a), s)
	}
	return string(b), nil
}

// readRef reads JSON flag text: inline, "@path", a path to an existing
// file (whole-object flags), or "-" for stdin.
func (inv *invocation) readRef(a *commandspec.Arg, s string) (string, error) {
	if s == "-" {
		return inv.readStdin(a.Flag)
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" && strings.HasPrefix(s, ref) {
		b, err := os.ReadFile(strings.TrimPrefix(s, ref))
		if err != nil {
			return "", usage("%s: cannot read %s", argLabel(a), strings.TrimPrefix(s, ref))
		}
		return string(b), nil
	}
	t := strings.TrimSpace(s)
	if a.Kind == commandspec.ArgObject && t != "" && !strings.HasPrefix(t, "{") {
		if b, err := os.ReadFile(s); err == nil {
			return string(b), nil
		}
	}
	return s, nil
}

// setVar puts a value at its variable, or inside an input-object variable.
func setVar(vars map[string]any, a *commandspec.Arg, v any) {
	if a.Field == "" {
		vars[a.Var] = v
		return
	}
	obj, ok := vars[a.Var].(map[string]any)
	if !ok {
		obj = map[string]any{}
		vars[a.Var] = obj
	}
	parts := strings.Split(a.Field, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := obj[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			obj[p] = next
		}
		obj = next
	}
	obj[parts[len(parts)-1]] = v
}

// getVar reads an argument's value back from the variables.
func getVar(vars map[string]any, a *commandspec.Arg) (any, bool) {
	v, ok := vars[a.Var]
	if !ok || a.Field == "" {
		return v, ok
	}
	for _, p := range strings.Split(a.Field, ".") {
		obj, isObj := v.(map[string]any)
		if !isObj {
			return nil, false
		}
		if v, ok = obj[p]; !ok {
			return nil, false
		}
	}
	return v, true
}

// confirm asks before a command that has a confirmation; without a
// terminal and no --yes it stops with exit 10.
func (inv *invocation) confirm(c *commandspec.Command, vars map[string]any) error {
	msg, need, err := inv.confirmMessage(c, vars)
	if err != nil || !need || inv.g.yes {
		return err
	}
	return inv.askYes(msg, c.Name+" changes data; pass --yes to run it without a terminal.")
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
func (inv *invocation) confirmMessage(c *commandspec.Command, vars map[string]any) (string, bool, error) {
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
	out := &output.Object{Values: map[string]any{}}
	if len(inv.lookups) > 0 {
		out.Set("lookups", inv.lookups)
	}
	out.Set("operation", c.Field)
	out.Set("kind", cl.kind)
	out.Set("document", cl.doc)
	out.Set("variables", redactVars(cl.vars, cl.secretVars))
	if msg, need, err := inv.confirmMessage(c, cl.vars); err == nil && need {
		out.Set("confirm", msg)
	}
	return output.WriteJSONLine(inv.app.out, out)
}
