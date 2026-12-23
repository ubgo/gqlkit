package commands

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// secretInArgv refuses a secret argument given as a flag value: argv is
// visible to other users and shell history.
func secretInArgv(a *commandspec.Arg) error {
	return usage("--%s is secret and cannot be given on the command line; use --%s-stdin or run on a terminal to be asked.", a.Flag, a.Flag)
}

// secretFieldInArgv refuses the JSON of an input object with a secret
// field given inline: the secret would be in argv.
func secretFieldInArgv(whole, field *commandspec.Arg) error {
	return usage("--%s holds the secret %s and cannot be given inline on the command line; use --%s - (stdin) or a file, or --%s-stdin for the field.", whole.Flag, field.Name, whole.Flag, field.Flag)
}

// heldSecret is the secret field argument of a whole-object argument that
// the object's JSON text holds (null included), or nil. JSON that is not
// an object cannot be read for it, so any secret field counts.
func heldSecret(c *commandspec.Command, whole *commandspec.Arg, text string) *commandspec.Arg {
	if whole.Kind != commandspec.ArgObject || whole.Field != "" || whole.Secret {
		return nil
	}
	var obj map[string]any
	parsed := json.Unmarshal([]byte(text), &obj) == nil
	for _, a := range c.Args {
		if a.Var != whole.Var || a.Field == "" || !a.Secret {
			continue
		}
		if !parsed || holdsPath(obj, a.Field) {
			return a
		}
	}
	return nil
}

// holdsPath says whether a JSON object has a value, null included, at a
// dotted path.
func holdsPath(obj map[string]any, path string) bool {
	head, rest, nested := strings.Cut(path, ".")
	v, ok := obj[head]
	if !ok || !nested {
		return ok
	}
	inner, isObj := v.(map[string]any)
	return isObj && holdsPath(inner, rest)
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
	fs := Flags{cc: cc}
	positional := positionals(c)
	variadic := len(positional) > 0 && positional[len(positional)-1].Variadic
	if cc != nil && !variadic && len(args) > len(positional) {
		return nil, nil, usage("%s takes %d argument(s), got %d", c.Name, len(positional), len(args))
	}

	// A secret given in argv is refused before anything else runs
	// (resolver lookups included), so a refused call sends nothing.
	if err := inv.refuseSecretsInArgv(fs, c, preset); err != nil {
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
		if !has && a.SendDefault {
			val, has = a.Default, true
		}
		if has {
			setVar(vars, a, val)
		}
	}
	if err := checkRequired(c, vars); err != nil {
		return nil, nil, err
	}
	return vars, secret, nil
}

// refuseSecretsInArgv fails when a secret argument, or the JSON of an
// object that holds a secret field, was given on the command line.
func (inv *invocation) refuseSecretsInArgv(fs Flags, c *commandspec.Command, preset map[string]any) error {
	for _, a := range c.Args {
		if _, ok := preset[a.Name]; ok || a.Positional > 0 || a.Flag == "" || !fs.Changed(a.Flag) {
			continue
		}
		if a.Secret {
			return secretInArgv(a)
		}
		if text := fs.String(a.Flag); inv.inlineJSON(a, text) {
			if f := heldSecret(c, a, text); f != nil {
				return secretFieldInArgv(a, f)
			}
		}
	}
	return nil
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

// checkRequired refuses a call that leaves out a required argument, a
// required input object no flag gave, or a required field only the
// object's JSON gives (Arg.Needs), naming the flag that gives it.
func checkRequired(c *commandspec.Command, vars map[string]any) error {
	for _, a := range c.Args {
		if !a.Required || a.Kind == commandspec.ArgObject {
			continue
		}
		if _, ok := getVar(vars, a); !ok {
			return usage("%s: %s is required", c.Name, argLabel(a))
		}
	}
	for _, a := range c.Args {
		if a.Field != "" || a.Kind != commandspec.ArgObject && len(a.Needs) == 0 {
			continue
		}
		obj, sent := vars[a.Var]
		if !sent {
			if a.Kind == commandspec.ArgObject && a.Needed() {
				return usage("%s: %s is required: give %s or its field flags", c.Name, a.Name, argLabel(a))
			}
			continue
		}
		var missing []string
		for _, p := range a.Needs {
			// A field of a missing object is not named again.
			under := slices.ContainsFunc(missing, func(m string) bool { return strings.HasPrefix(a.Name+"."+p, m+".") })
			if !under && !hasPath(obj, p) {
				missing = append(missing, a.Name+"."+p)
			}
		}
		switch {
		case len(missing) == 1:
			return usage("%s: needs %s: give it in %s", c.Name, missing[0], argLabel(a))
		case len(missing) > 1:
			return usage("%s: needs %s: give them in %s", c.Name, strings.Join(missing, ", "), argLabel(a))
		}
	}
	return nil
}

// hasPath reports whether a dotted path holds a value that is not null.
func hasPath(v any, path string) bool {
	for _, p := range strings.Split(path, ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return false
		}
		if v, ok = obj[p]; !ok || v == nil {
			return false
		}
	}
	return true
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

// argValue reads one argument from where it comes from; false means it was
// not given.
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
		return inv.parse(a, rv.v)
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
			return nil, false, usage("%s is given twice, as a word and as --%s; give it one way", commandspec.EnvName(a.Name), a.Flag)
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
		return inv.parse(a, fs.String(a.Flag))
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
		return inv.parseAll(a, args[i:])
	}
	return inv.parse(a, args[i])
}

// secretValue reads a secret argument from stdin or a prompt, never from
// argv. A JSON or input-object one is decoded; a text that is not JSON is
// refused without showing it.
func (inv *invocation) secretValue(fs Flags, a *commandspec.Arg) (any, bool, error) {
	stdinFlag := a.Flag + "-stdin"
	var s string
	switch {
	case fs.Bool(stdinFlag):
		text, err := inv.readStdin("--" + stdinFlag)
		if err != nil {
			return nil, false, err
		}
		s = trimNewline(text)
	case !a.Needed():
		return nil, false, nil
	default:
		text, err := inv.readSecretPrompt(a.Name, a.Name+":", stdinFlag)
		if err != nil {
			return nil, false, err
		}
		s = text
	}
	if a.Kind != commandspec.ArgJSON && a.Kind != commandspec.ArgObject {
		return s, true, nil
	}
	v, err := decodeJSON([]byte(s))
	if err != nil {
		return nil, false, usage("%s takes JSON; what it read is not JSON (not shown: it is secret)", argLabel(a))
	}
	return v, true, nil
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

// flagValue is the value of an argument's flag, which was given.
func (inv *invocation) flagValue(fs Flags, a *commandspec.Arg) (any, bool, error) {
	switch {
	case a.Bool != nil:
		if fs.Bool(a.Flag) {
			return a.Bool.True, true, nil
		}
		return a.Bool.False, true, nil
	case a.Invert != nil:
		return !fs.Bool(a.Flag), true, nil
	case a.List:
		var texts []string
		for _, raw := range fs.Strings(a.Flag) {
			texts = append(texts, inv.splitList(a, raw)...)
		}
		return inv.parseAll(a, texts)
	case a.Kind == commandspec.ArgBool:
		return fs.Bool(a.Flag), true, nil
	}
	return inv.parse(a, fs.String(a.Flag))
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

// parseAll parses the items of a list argument.
func (inv *invocation) parseAll(a *commandspec.Arg, texts []string) (any, bool, error) {
	out := []any{} // no items is an empty list, never null
	for _, s := range texts {
		v, _, err := inv.parse(a, s)
		if err != nil {
			return nil, false, err
		}
		out = append(out, v)
	}
	return out, true, nil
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
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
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
	case commandspec.ArgTime, commandspec.ArgDate:
		return inv.parseWhen(label, s, a.Kind)
	case commandspec.ArgJSON, commandspec.ArgObject:
		text, err := inv.readRef(a, s)
		if err != nil {
			return nil, false, err
		}
		v, err := decodeJSON([]byte(text))
		if err != nil {
			return nil, false, usage("%s takes JSON: %v", label, err)
		}
		return v, true, nil
	}
	if len(a.Choices) > 0 && !slices.Contains(a.Choices, s) {
		return nil, false, usage("%s must be one of %s", label, strings.Join(a.Choices, ", "))
	}
	return s, true, nil
}

// parseWhen reads a time or a date flag. A time takes RFC 3339, a date or
// an age: "24h", "7d", "2w" (or "-7d") mean that long before now, "+7d"
// that long after it. A date takes the same and sends the day
// (YYYY-MM-DD).
func (inv *invocation) parseWhen(label, s, kind string) (any, bool, error) {
	layout, noun := time.RFC3339, "time"
	if kind == commandspec.ArgDate {
		layout, noun = time.DateOnly, "date"
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		if kind == commandspec.ArgTime {
			layout = time.RFC3339Nano
		}
		return t.Format(layout), true, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(layout), true, nil
	}
	if t, ok := inv.relativeTime(s); ok {
		return t.Format(layout), true, nil
	}
	return nil, false, usage("%s takes a %s (%s)", label, noun, commandspec.TimeForms(inv.list, kind))
}

// relativeTime reads an age when List.Flags.Time.Relative is on: no sign
// or "-" is that long ago, "+" that long ahead. A negative age is refused,
// so "--24h" cannot mean the future.
func (inv *invocation) relativeTime(s string) (time.Time, bool) {
	if !commandspec.IsTrue(inv.list.Flags.Time.Relative) {
		return time.Time{}, false
	}
	sign := time.Duration(-1)
	switch {
	case strings.HasPrefix(s, "+"):
		sign, s = 1, s[1:]
	case strings.HasPrefix(s, "-"):
		s = s[1:]
	}
	d, ok := parseAge(s)
	if !ok || d < 0 || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		return time.Time{}, false
	}
	return inv.app.now().Add(sign * d).UTC(), true
}

// Units of an age ("7d", "2w") that time.ParseDuration does not know.
const (
	day  = 24 * time.Hour
	week = 7 * day
)

// ageUnits are the suffixes of an age that time.ParseDuration does not know.
var ageUnits = map[string]time.Duration{"d": day, "w": week}

// parseAge reads a Go duration or a number of days ("7d") or weeks ("2w").
// A number of days that is not finite or does not fit a time.Duration is
// refused: converting it would give an arbitrary time.
func parseAge(s string) (time.Duration, bool) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, true
	}
	for suffix, unit := range ageUnits {
		n, ok := strings.CutSuffix(s, suffix)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(n, 64)
		if err != nil || math.IsNaN(v) || math.Abs(v*float64(unit)) > math.MaxInt64 {
			return 0, false
		}
		return time.Duration(v * float64(unit)), true
	}
	return 0, false
}

// readFileArg reads a file argument: a path, "@path", or "-" for stdin.
func (inv *invocation) readFileArg(a *commandspec.Arg, s string) (string, error) {
	if s == stdinPath {
		return inv.readStdin(argLabel(a))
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
	if s == stdinPath {
		return inv.readStdin(argLabel(a))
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
