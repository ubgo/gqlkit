package commands

import (
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// buildVars turns flags, positionals, values and resolvers into variables.
// preset (Ctx.Call's vars) wins over everything for the arguments it
// names; base (the variables of the run of the command a handler
// replaces) gives the others it holds, as they were checked, so its
// secrets and lookups are not read or sent again. The call it returns
// lacks only its document. pages is how the caller pages it, nil for one
// request. ready holds the caller's own checks of the run
// (--select, the output format): they run before anything is looked up.
func (inv *invocation) buildVars(cc *cobra.Command, c *commandspec.Command, args []string, preset map[string]any, base *call, pages *pageRun, ready func() error) (*call, error) {
	defer inv.now.hold(inv.app.now)()
	vars := map[string]any{}
	secret := map[string]bool{}
	fs := Flags{cc: cc}
	positional := positionals(c)
	variadic := len(positional) > 0 && positional[len(positional)-1].Variadic
	if cc != nil && !variadic && len(args) > len(positional) {
		return nil, usage("%s takes %s argument(s), got %s", specText(c.Name), figure(len(positional)), figure(len(args)))
	}

	// A secret given in argv is refused before anything else runs
	// (resolver lookups included), so a refused call sends nothing.
	facts := commandspec.FactsOf(inv.list, c)
	if err := inv.admitArgv(fs, facts, preset); err != nil {
		return nil, err
	}
	// Two inputs that read stdin are refused before either reads it, so
	// the error never depends on (or shows) what stdin holds.
	if err := inv.refuseTwoStdinReaders(fs, c, positional, args, preset); err != nil {
		return nil, err
	}

	// Whole-object flags first, so field flags override their fields.
	ordered := slices.Clone(c.Args)
	slices.SortStableFunc(ordered, func(x, y *commandspec.Arg) int {
		return boolInt(y.Kind == commandspec.ArgObject) - boolInt(x.Kind == commandspec.ArgObject)
	})
	g := &gathered{facts: facts, called: map[string]bool{}, pages: pages, secret: secret, fs: fs, positional: positional, args: args, preset: preset, base: base, vars: vars, gave: map[string]bool{}, flagged: map[*commandspec.Arg]bool{}, typed: map[*commandspec.Arg]bool{}, filled: map[*commandspec.Arg]bool{}, sourced: map[*commandspec.Arg]bool{}, left: map[*commandspec.Arg]bool{}}
	for _, a := range ordered {
		if a.Secret {
			secret[a.Name] = true
		}
		if _, ok := preset[a.Name]; ok && a.Field == "" {
			g.called[a.Var] = true
		}
	}
	if err := inv.gatherInTurns(g, c, ordered, secret, ready); err != nil {
		return nil, err
	}
	return &call{command: c.Name, field: c.Field, kind: commandspec.CommandKind(c), vars: vars, secretVars: secret, sensitive: c.Sensitive, sized: g.sized, typed: g.typed, filled: g.filled, sourced: g.sourced, scope: g.scope.ofQuestion(g)}, nil
}

// gathered is a call's variables as buildVars gathers them, with where
// they may come from.
type gathered struct {
	facts      *commandspec.CommandFacts
	fs         Flags
	positional []*commandspec.Arg
	args       []string
	preset     map[string]any
	called     map[string]bool // the variables that preset gives whole
	base       *call
	vars       map[string]any
	sized      bool // call.sized
	pages      *pageRun
	secret     map[string]bool // call.secretVars
	// gave are the input-object variables the person (or a Ctx.Call) gave
	// whole: what the object holds wins over a field's Source and default.
	gave map[string]bool
	// flagged are the arguments the person gave themselves, by flag or word.
	flagged map[*commandspec.Arg]bool
	// typed are the arguments somebody gave (the person by any way, a
	// Ctx.Call variable), and filled those a value, a lookup or a default
	// did, the fields that an object given whole holds among them. A field
	// in neither, that the call has all the same, came with its object's
	// default (byDefault).
	typed, filled map[*commandspec.Arg]bool
	// paged are those the first page of a paged run gives, while the call is
	// checked with them (admitGathered).
	paged map[*commandspec.Arg]bool
	// sourced are the arguments their Source filled, and left the optional
	// ones whose source has nothing to give (planLookups).
	sourced, left map[*commandspec.Arg]bool
	// open are the arguments planLookups found to be looked up.
	open []*commandspec.Arg
	// turn is what may be asked now, and later the arguments left for a
	// later turn (gatherInTurns).
	turn  turn
	later []*commandspec.Arg
	// scope is the call's values, once turnTyped found what it gives itself.
	scope *valueScope
}

// gather puts argument a's value into the call's variables, from the first
// that has one: a Ctx.Call variable, the run it stands in for (base), what
// the person gave, what the object given whole says, where the list says it
// comes from, its default.
func (inv *invocation) gather(g *gathered, c *commandspec.Command, a *commandspec.Arg) error {
	if done, err := inv.gatherCalled(g, c, a); done || err != nil {
		return err
	}
	val, has, err := inv.givenValue(g.fs, a, g.positional, g.args)
	typed := has
	if has {
		g.flagged[a] = true
	}
	if !has && err == nil {
		if a.Field != "" && g.gave[a.Var] && objectSays(g.vars, a) {
			g.sized = g.sized || a.Global != ""
			return nil // the object's JSON gave it: no lookup, no prompt, no default
		}
		if t, err := g.turnFor(a); err != nil || t > g.turn {
			g.later = append(g.later, a)
			return err
		}
		val, has, err = g.scope.filledValue(g, a)
		err = g.scope.orItself(g, c, a, err)
		typed = has && (a.Secret && a.Source == nil || a.Field == "" && g.scope.typedFor(a)) // at the prompt, or an object by its value's flag
	}
	if err != nil {
		return err
	}
	if !has {
		if val, has, err = inv.defaultValue(a); err != nil || !has {
			return err
		}
	}
	g.put(inv, a, val, typed)
	return nil
}

// put puts one argument of a call in its variables. What somebody typed is on
// top: a whole input object may come from its source in a later turn than its
// fields, and what those were given stays. A field nobody typed goes over its
// object's default (FillField). A dry run's stand-in for the object stands for
// its fields too.
func (g *gathered) put(inv *invocation, a *commandspec.Arg, val any, typed bool) {
	of := g.filled
	if typed {
		of = g.typed
	}
	of[a] = true
	if a.Field != "" {
		switch {
		case inv.isPending(g.vars[a.Var]):
		case typed:
			setVar(g.vars, a, val)
		default:
			g.facts.FillField(g.vars, a, val)
		}
		return
	}
	fields := g.facts.FieldsOf(a.Var)
	given := map[*commandspec.Arg]any{}
	for _, f := range fields {
		if v, ok := g.given(f); ok && !inv.isPending(val) {
			given[f] = v
		}
	}
	g.vars[a.Var] = val
	g.gave[a.Var] = g.gave[a.Var] || typed
	for _, f := range fields {
		if _, held := getVar(g.vars, f); held {
			of[f] = true
		}
	}
	for f, v := range given {
		setVar(g.vars, f, v)
	}
}

// given is the value the call has for argument a, but for one that only came
// with the default of the object it is in.
func (g *gathered) given(a *commandspec.Arg) (any, bool) {
	v, ok := getVar(g.vars, a)
	return v, ok && !g.byDefault(a)
}

// byDefault reports whether what the call has for argument a came with the
// default of the object it is in: nobody, and nothing in the list, gave it.
func (g *gathered) byDefault(a *commandspec.Arg) bool {
	return a.Field != "" && !g.typed[a] && !g.filled[a] && !g.paged[a]
}

// openTyped starts, empty, the objects a field of which the person is still
// to type at the prompt, as its --<flag>-stdin does: a value that comes first
// does not go over their default.
func (g *gathered) openTyped(args []*commandspec.Arg) {
	for _, a := range args {
		if a.Field == "" || !a.Secret || !a.Required || a.Source != nil || hasDefault(a) || g.gave[a.Var] {
			continue
		}
		if w := g.facts.WholeOf(a.Var); w != nil && (w.Source != nil || hasDefault(w)) {
			continue // the object itself is to come
		}
		// Its value is put in at the prompt: until then only the objects are.
		if _, given := getVar(g.vars, a); !given {
			setVar(g.vars, a, nil)
			dropVar(g.vars, a)
		}
	}
}

// defaultValue is the default the app sends for argument a, if any. It is
// read as the flag's text would be, at each run: an age ends today, not on
// the day of the generation.
func (inv *invocation) defaultValue(a *commandspec.Arg) (any, bool, error) {
	if !a.SendDefault {
		return nil, false, nil
	}
	return inv.admitted(a, inValue{way: inData, data: a.Default, label: "the default of " + specText(argLabel(a))})
}

// gatherCalled puts in the value a Ctx.Call variable, or the run it stands
// in for (base), gives argument a; done says there was one.
func (inv *invocation) gatherCalled(g *gathered, c *commandspec.Command, a *commandspec.Arg) (done bool, err error) {
	if x, ok := g.preset[a.Name]; ok {
		// A Call variable follows the flag rules (case-insensitive enums,
		// choices, kinds), as the flag would.
		x, err := inv.admit(a, inValue{way: inData, data: x, label: specText(a.Name)})
		if err != nil {
			return false, err
		}
		g.put(inv, a, x, true)
		g.sized = g.sized || a.Global != ""
		return true, nil
	}
	return g.fromBase(inv, c, a), nil
}

// baseValue is a's value in base, unless preset gives a, or the whole object
// that a is a field of. An object is there where it was given whole; one that
// its fields started is started by them again.
func (g *gathered) baseValue(a *commandspec.Arg) (any, bool) {
	if g.base == nil || g.called[a.Var] || !g.base.typed[a] && !g.base.filled[a] {
		return nil, false
	}
	if _, ok := g.preset[a.Name]; ok {
		return nil, false
	}
	return getVar(g.base.vars, a)
}

// positionals are a command's positional arguments in the order taken
// (commandspec.PositionalArgs, which help and describe read too).
func positionals(c *commandspec.Command) []*commandspec.Arg {
	return commandspec.PositionalArgs(c)
}

// positionalWords are a replaced or wrapped command's words as its Go
// code reads them (Ctx.Args): each positional argument at its place, from
// its word or, when it came as its flag, from the flag's text (a list
// flag's items for a variadic one); an optional one left out before a
// given one is "". A replaced command's own words follow.
func (inv *invocation) positionalWords(cc *cobra.Command, c *commandspec.Command, words []string) []string {
	positional := positionals(c)
	fs := Flags{cc: cc}
	var out []string
	given := 0
	for i, a := range positional {
		switch {
		case i < len(words) && a.Variadic:
			return append(out, words[i:]...)
		case i < len(words):
			out = append(out, words[i])
		case a.Flag != "" && fs.Changed(a.Flag) && a.List:
			out = append(out, fs.Strings(a.Flag)...)
		case a.Flag != "" && fs.Changed(a.Flag):
			out = append(out, fs.String(a.Flag))
		default:
			out = append(out, "")
			continue
		}
		given = len(out)
	}
	out = out[:given]
	if len(words) > len(positional) {
		out = append(out, words[len(positional):]...)
	}
	return out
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
	case a.Positional > 0 && a.Flag != "":
		return commandspec.EnvName(a.Name) + " (or --" + a.Flag + ")"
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

// givenValue reads one argument the person gave, by its word, its flag (a
// HiddenFlag one included) or a secret's --<flag>-stdin, through the
// input stage (admit); false means it was not given. It is asked before
// filledValue for every kind of argument, so what the person gives always
// wins over what the app fills in, and no lookup is sent for it.
func (inv *invocation) givenValue(fs Flags, a *commandspec.Arg, positional []*commandspec.Arg, args []string) (any, bool, error) {
	byFlag := a.Flag != "" && fs.Changed(a.Flag)
	switch {
	case a.Positional > 0:
		v, has, err := inv.positionalValue(a, slices.Index(positional, a), args)
		if !byFlag || err != nil {
			return v, has, err
		}
		if has {
			// Never echo either value (it may be a pasted secret).
			return nil, false, usage("%s is given twice, as a word and as --%s; give it one way", specText(commandspec.EnvName(a.Name)), specText(a.Flag))
		}
	case a.Secret:
		return inv.pipedSecret(fs, a)
	}
	if !byFlag {
		return nil, false, nil
	}
	return inv.flagValue(fs, a)
}

// filledValue is an argument the person did not give, from where the list
// says it comes from: a named value, a lookup, the runner's --limit, or,
// for a secret nothing fills, the prompt; false means nothing gave it.
func (sc *valueScope) filledValue(g *gathered, a *commandspec.Arg) (any, bool, error) {
	if g.left[a] {
		return nil, false, nil
	}
	if empty, err := sc.lookedUpEmpty(g, a); empty || err != nil {
		return nil, false, err
	}
	switch {
	case a.Source != nil && a.Source.Value != "":
		rv, ways, err := sc.forArg(a).findValue(a.Source.Value, true)
		if err == nil && !rv.set && mustFill(a) {
			return nil, false, sc.lacksValue(a.Source.Value, ways)
		}
		if err == nil && !rv.set {
			err = sc.foundNothing(g, a, a.Source.Value)
		}
		if err != nil || !rv.set {
			return nil, false, err
		}
		sc.forArg(a).uses(a.Source.Value)
		if g.sourced[a] = true; rv.pending {
			return rv.v, true, nil
		}
		words := rv.words
		if words == nil {
			words = []string{rv.v}
		}
		way := inValueText
		if rv.source == ValueFromFlag {
			way = inText
			if rv.read {
				way = inReadText
			}
		}
		// A list's items follow the rules of its own flag; a list of JSON
		// is given whole.
		return sc.admitted(a.AsValue(), inValue{way: way, words: words, items: a.PlainList(), label: sc.labelOf(a)})
	case a.Source != nil && a.Source.Resolve != "":
		key := a.Source.Resolve
		x, err := sc.resolve(key)
		g.sourced[a] = err == nil
		if err != nil || sc.isPending(x) {
			return x, err == nil, err
		}
		return sc.admitted(a, inValue{way: inPicked, data: x, label: specText(a.Name) + " (from the lookup " + specText(key) + ")"})
	case a.Global == commandspec.FlagLimit:
		if sc.g.limit == 0 {
			return nil, false, nil
		}
		return sc.admitted(a, inValue{way: inData, data: sc.g.limit, label: specText(sc.flagName(commandspec.FlagLimit))})
	case a.Secret && commandspec.AlwaysNeeded(g.facts, a):
		return sc.askedSecret(a)
	}
	return nil, false, nil
}

// objectSays reports whether an input object given whole says what field
// argument a is: it holds the field (null included), or an object on the
// way to it is null or no object, which a field filled in would replace.
func objectSays(vars map[string]any, a *commandspec.Arg) bool {
	v, ok := vars[a.Var]
	for _, p := range strings.Split(a.Field, ".") {
		if !ok {
			return false
		}
		obj, isObj := v.(map[string]any)
		if !isObj {
			return true
		}
		v, ok = obj[p]
	}
	return ok
}

// positionalValue is the positional argument at index i; a variadic one
// takes the rest. A list's word is an item, as each use of its flag is.
func (inv *invocation) positionalValue(a *commandspec.Arg, i int, args []string) (any, bool, error) {
	if i >= len(args) {
		return nil, false, nil
	}
	if a.Variadic {
		return inv.admitted(a, inValue{way: inText, words: args[i:], items: true})
	}
	return inv.admitted(a, inValue{way: inText, words: []string{args[i]}, items: a.List})
}

// secretLabel names a secret argument for a prompt and its errors in
// words, from its flag ("admin-token" gives "admin token"), never by its
// internal path (input.adminToken).
func secretLabel(a *commandspec.Arg) string {
	if a.Flag == "" {
		return a.Name
	}
	return strings.ReplaceAll(a.Flag, "-", " ")
}

// pipedSecret reads a secret argument from stdin (--<flag>-stdin), never
// from argv; the input stage takes its text (admit).
func (inv *invocation) pipedSecret(fs Flags, a *commandspec.Arg) (any, bool, error) {
	if a.Flag == "" || !fs.Bool(a.Flag+"-stdin") {
		return nil, false, nil
	}
	if err := inv.admitStart(a, specText(argLabel(a))); err != nil {
		return nil, false, err
	}
	text, err := inv.readStdin(specText("--"+a.Flag+"-stdin"), inv.app.limits.secret(a))
	inv.seen.secret(text)
	if err != nil {
		return nil, false, err
	}
	return inv.admitted(a, inValue{way: inStdin, words: []string{trimNewline(text)}})
}

// askedSecret asks for a secret argument at the no-echo prompt.
func (inv *invocation) askedSecret(a *commandspec.Arg) (any, bool, error) {
	text, err := inv.readSecretPrompt(specText(secretLabel(a)), secretLabel(a)+":", specText(a.Flag+"-stdin"))
	if err != nil {
		return nil, false, err
	}
	return inv.admitted(a, inValue{way: inPrompt, words: []string{text}})
}

// admitted is admit for a value that was given.
func (inv *invocation) admitted(a *commandspec.Arg, in inValue) (any, bool, error) {
	v, err := inv.admit(a, in)
	return v, err == nil, err
}

// inlineJSON reports whether JSON flag text is the JSON itself, not "-"
// (stdin), a file reference or a whole-object flag's path to a file
// (readRef).
func (inv *invocation) inlineJSON(a *commandspec.Arg, s string) bool {
	if s == stdinPath {
		return false
	}
	if ref := commandspec.OrDefault(inv.list.Flags.FileRef, ""); ref != "" && strings.HasPrefix(s, ref) {
		return false
	}
	t := strings.TrimSpace(s)
	if a.Kind == commandspec.ArgObject && t != "" && !strings.HasPrefix(t, "{") {
		if st, err := os.Stat(s); err == nil && !st.IsDir() {
			return false
		}
	}
	return true
}

// flagValue is the value of an argument's flag, which was given: its text
// (a list's items), taken by the input stage (admit).
func (inv *invocation) flagValue(fs Flags, a *commandspec.Arg) (any, bool, error) {
	if a.List {
		return inv.admitted(a, inValue{way: inText, words: fs.Strings(a.Flag), items: true})
	}
	return inv.admitted(a, inValue{way: inText, words: []string{fs.String(a.Flag)}})
}

// setVar puts a value at its variable, or inside an input-object variable.
func setVar(vars map[string]any, a *commandspec.Arg, v any) {
	if a.Field == "" {
		vars[a.Var] = v
		return
	}
	obj, ok := vars[a.Var].(map[string]any)
	if !ok || obj == nil {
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
