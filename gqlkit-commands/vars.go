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
// secrets and lookups are not read or sent again.
func (inv *invocation) buildVars(cc *cobra.Command, c *commandspec.Command, args []string, preset, base map[string]any) (map[string]any, map[string]bool, error) {
	vars := map[string]any{}
	secret := map[string]bool{}
	flagged := map[*commandspec.Arg]bool{}
	fs := Flags{cc: cc}
	positional := positionals(c)
	variadic := len(positional) > 0 && positional[len(positional)-1].Variadic
	if cc != nil && !variadic && len(args) > len(positional) {
		return nil, nil, usage("%s takes %s argument(s), got %s", specText(c.Name), figure(len(positional)), figure(len(args)))
	}

	// A secret given in argv is refused before anything else runs
	// (resolver lookups included), so a refused call sends nothing.
	if err := inv.admitArgv(fs, c, preset); err != nil {
		return nil, nil, err
	}
	// Two inputs that read stdin are refused before either reads it, so
	// the error never depends on (or shows) what stdin holds.
	if err := refuseTwoStdinReaders(fs, c, positional, args, preset); err != nil {
		return nil, nil, err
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
			// A Call variable follows the flag rules (case-insensitive
			// enums, choices, kinds), as the flag would.
			x, err := inv.admit(a, inValue{way: inData, data: x, label: specText(a.Name)})
			if err != nil {
				return nil, nil, err
			}
			setVar(vars, a, x)
			continue
		}
		if x, ok := baseValue(base, preset, c, a); ok {
			setVar(vars, a, x)
			continue
		}
		if _, given := getVar(vars, a); given && a.Secret && a.Field != "" && !fs.Bool(a.Flag+"-stdin") {
			continue // a secret field the object's JSON (stdin or a file) gave
		}
		val, has, err := inv.argValue(fs, a, positional, args)
		if err != nil {
			return nil, nil, err
		}
		if has && a.Field != "" && a.Flag != "" && fs.Changed(a.Flag) {
			flagged[a] = true
		}
		if !has && a.SendDefault {
			val, has = a.Default, true
		}
		if has {
			setVar(vars, a, val)
		}
	}
	if err := inv.admitCall(c, vars, flagged); err != nil {
		return nil, nil, err
	}
	return vars, secret, nil
}

// baseValue is a's value in base, unless preset gives a's variable (the
// whole object, or one of its fields).
func baseValue(base, preset map[string]any, c *commandspec.Command, a *commandspec.Arg) (any, bool) {
	if base == nil {
		return nil, false
	}
	for _, o := range c.Args {
		if _, ok := preset[o.Name]; ok && o.Var == a.Var {
			return nil, false
		}
	}
	return getVar(base, a)
}

// positionals are a command's positional arguments in order.
func positionals(c *commandspec.Command) []*commandspec.Arg {
	var out []*commandspec.Arg
	for _, a := range c.Args {
		if a.Positional > 0 {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(x, y *commandspec.Arg) int { return x.Positional - y.Positional })
	return out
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

// argValue reads one argument from where it comes from, through the input
// stage (admit); false means it was not given.
func (inv *invocation) argValue(fs Flags, a *commandspec.Arg, positional []*commandspec.Arg, args []string) (any, bool, error) {
	switch {
	case a.Source != nil && a.Source.Value != "":
		rv, err := inv.value(a.Source.Value, a.Required)
		if err != nil || !rv.set {
			return nil, false, err
		}
		if rv.pending {
			return rv.v, true, nil
		}
		return inv.admitted(a, inValue{way: inText, words: []string{rv.v}})
	case a.Source != nil && a.Source.Resolve != "":
		return inv.resolvedValue(fs, a)
	case a.Global == commandspec.FlagLimit:
		return inv.g.limit, inv.g.limit > 0, nil
	case a.Positional > 0:
		v, has, err := inv.positionalValue(a, slices.Index(positional, a), args)
		if a.Flag == "" || !fs.Changed(a.Flag) || err != nil {
			return v, has, err
		}
		if has {
			// Never echo either value (it may be a pasted secret).
			return nil, false, usage("%s is given twice, as a word and as --%s; give it one way", specText(commandspec.EnvName(a.Name)), specText(a.Flag))
		}
		return inv.flagValue(fs, a)
	case a.Secret:
		return inv.secretValue(fs, a)
	case a.Flag == "" || !fs.Changed(a.Flag):
		return nil, false, nil
	}
	return inv.flagValue(fs, a)
}

// resolvedValue is an argument a lookup fills; its hidden flag, when given,
// wins.
func (inv *invocation) resolvedValue(fs Flags, a *commandspec.Arg) (any, bool, error) {
	if a.HiddenFlag && fs.Changed(a.Flag) {
		return inv.admitted(a, inValue{way: inText, words: []string{fs.String(a.Flag)}})
	}
	if !a.Required && !inv.canResolve(a.Source.Resolve) {
		return nil, false, nil
	}
	x, err := inv.resolve(a.Source.Resolve)
	return x, err == nil, err
}

// positionalValue is the positional argument at index i; a variadic one
// takes the rest.
func (inv *invocation) positionalValue(a *commandspec.Arg, i int, args []string) (any, bool, error) {
	if i >= len(args) {
		return nil, false, nil
	}
	if a.Variadic {
		return inv.admitted(a, inValue{way: inText, words: args[i:], items: true})
	}
	return inv.admitted(a, inValue{way: inText, words: []string{args[i]}})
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

// secretValue reads a secret argument from stdin or a prompt, never from
// argv; the input stage takes its text (admit).
func (inv *invocation) secretValue(fs Flags, a *commandspec.Arg) (any, bool, error) {
	stdinFlag := a.Flag + "-stdin"
	switch {
	case fs.Bool(stdinFlag):
		text, err := inv.readStdin(specText("--" + a.Flag + "-stdin"))
		if err != nil {
			return nil, false, err
		}
		return inv.admitted(a, inValue{way: inStdin, words: []string{trimNewline(text)}})
	case !a.Needed():
		return nil, false, nil
	}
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
