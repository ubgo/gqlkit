package commandspec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Defaults that are not a closed set of choices.
const (
	DefaultQueryList  = "list"
	DefaultQueryGet   = "get"
	DefaultFlatten    = 1
	DefaultMaxColumns = 8
	DefaultFileRef    = "@"
	DefaultMask       = "••••••"
	DefaultPageSize   = 100
	DefaultMaxItems   = 10000
	DefaultCodePath   = ".extensions.code"
	DefaultWholeFlag  = "<arg>-json"
	// HTTP5xx is the List.Errors.HTTP key that matches every 5xx status.
	HTTP5xx = "5xx"
)

// DefaultVerbs are the words commandgen.GroupVerb reads as a command's
// verb.
var DefaultVerbs = []string{"create", "update", "delete", "set", "add", "remove", "get", "list", "import", "export", "restore", "reveal", "roll", "revoke", "enable", "disable", "send", "start", "stop", "cancel", "move", "copy"}

// HintSecretWords are argument names the generator points out as maybe
// secret in its hints. Nothing is secret unless a hook says so.
var HintSecretWords = []string{"password", "secret", "token"}

// HintConfirmVerbs are the mutation verbs the generator points out as maybe
// destructive in its hints. Nothing asks for confirmation unless a hook
// says so.
var HintConfirmVerbs = []string{"delete", "remove", "revoke"}

// DefaultHTTPExits maps non-GraphQL HTTP answers to exit codes.
var DefaultHTTPExits = map[string]int{"401": ExitUnauthenticated, "403": ExitForbidden, "404": ExitNotFound, "409": ExitConflict, "429": ExitRateLimited, HTTP5xx: ExitUnavailable}

// appNamePattern is the allowed shape of app.name.
var appNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Ptr returns a pointer to v: for the optional fields of the list
// (Value.Flag, Agents.Describe) in hooks and generated code.
func Ptr[T any](v T) *T { return &v }

func orStr(s *string, def string) string {
	if s == nil {
		return def
	}
	return *s
}

// FillList sets every default of the list's settings, values, resolvers
// and commands, in place. It is idempotent.
func FillList(l *List) {
	if l.Values == nil {
		l.Values = map[string]*Value{}
	}
	for name, v := range l.Values {
		if v.Flag == nil {
			v.Flag = Ptr(Kebab(name))
		}
	}
	if l.Arguments == nil {
		l.Arguments = map[string]*ListBinding{}
	}
	for _, b := range l.Arguments {
		if b.Resolve != nil && b.Resolve.Cache == "" {
			b.Resolve.Cache = CacheRun
		}
	}

	f := &l.Flags
	if f.Case == "" {
		f.Case = CaseKebab
	}
	if f.InputObjects.Flatten == nil {
		f.InputObjects.Flatten = Ptr(DefaultFlatten)
	}
	if f.InputObjects.Prefix == "" {
		f.InputObjects.Prefix = PrefixNone
	}
	if f.InputObjects.WholeFlag == "" {
		f.InputObjects.WholeFlag = DefaultWholeFlag
	}
	if f.Lists.Repeat == nil {
		f.Lists.Repeat = Ptr(true)
	}
	if f.Lists.Comma == "" {
		f.Lists.Comma = CommaEnums
	}
	if f.Enums.CaseInsensitive == nil {
		f.Enums.CaseInsensitive = Ptr(true)
	}
	if f.Time.Relative == nil {
		f.Time.Relative = Ptr(true)
	}
	if f.FileRef == nil {
		f.FileRef = Ptr(DefaultFileRef)
	}

	out := &l.Output
	if out.Default.Pipe == "" {
		out.Default.Pipe = FormatJSON
	}
	if out.Pretty == "" {
		out.Pretty = PrettyTTY
	}
	if out.Unwrap == nil {
		out.Unwrap = Ptr(true)
	}
	if out.ListStream == nil {
		out.ListStream = Ptr(true)
	}
	if out.Table.MaxColumns == 0 {
		out.Table.MaxColumns = DefaultMaxColumns
	}
	if out.Table.Time == "" {
		out.Table.Time = TimeRelative
	}
	if out.YAML == nil {
		out.YAML = Ptr(true)
	}
	for name, f := range out.Formats {
		fillFormat(name, f)
	}

	sec := &l.Secrets
	if sec.Fields == nil {
		sec.Fields = []string{}
	}
	if sec.Mask == "" {
		sec.Mask = DefaultMask
	}

	pg := &l.Paging
	if pg.Relay == nil {
		pg.Relay = &RelayPaging{First: "first", After: "after", PageInfo: "pageInfo", HasNext: "hasNextPage", End: "endCursor", Items: []string{"nodes", "edges.node"}}
	}
	if pg.Cursor == nil {
		pg.Cursor = &CursorPaging{Limit: []string{"limit", "first"}, Cursor: []string{"after", "before", "cursor"}, Next: []string{"next", "nextCursor"}}
	}
	if pg.Offset == nil {
		pg.Offset = &OffsetPaging{Limit: []string{"limit"}, Offset: []string{"offset", "skip"}}
	}
	if pg.PageSize == 0 {
		pg.PageSize = DefaultPageSize
	}
	if pg.MaxItems == 0 {
		pg.MaxItems = DefaultMaxItems
	}

	e := &l.Errors
	if e.CodePath == "" {
		e.CodePath = DefaultCodePath
	}
	if e.HTTP == nil {
		e.HTTP = map[string]int{}
		for k, v := range DefaultHTTPExits {
			e.HTTP[k] = v
		}
	}

	if l.Hooks.Before == nil {
		l.Hooks.Before = []HookRef{}
	}
	if l.Hooks.After == nil {
		l.Hooks.After = []HookRef{}
	}

	ag := &l.Agents
	if ag.Describe == nil {
		ag.Describe = Ptr(true)
	}
	if ag.LlmsTxt == nil {
		ag.LlmsTxt = Ptr(LlmsFile)
	}
	if ag.RawAPI == nil {
		ag.RawAPI = Ptr(true)
	}

	for _, c := range l.Commands {
		if c.Aliases == nil {
			c.Aliases = []string{}
		}
		if c.Args == nil {
			c.Args = []*Arg{}
		}
		if c.Secrets == "" {
			c.Secrets = SecretsMask
		}
		for _, a := range c.Args {
			// The schema requires it, so the server has no default for it:
			// a default a hook gave is sent, else the call is refused.
			if a.Required && a.Default != nil {
				a.SendDefault = true
			}
		}
		if c.Output != nil {
			for name, f := range c.Output.Define {
				fillFormat(name, f)
			}
		}
		if c.Paging != nil && c.Paging.Style == PagingPage && c.Paging.Start == 0 {
			c.Paging.Start = DefaultPageStart
		}
	}
}

// ValidateList checks the list against the closed sets and rules (a
// one-letter short flag, a known format kind, an exit code in range). It
// expects FillList to have run; every problem is reported, by where it is.
func ValidateList(l *List) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	oneOf := func(key, v string, set []string) {
		if !slices.Contains(set, v) {
			bad("%s: %q is not one of %s", key, v, strings.Join(set, ", "))
		}
	}

	// An empty App.Name is the app's root command's name (commands.Mount).
	if l.App.Name != "" && !appNamePattern.MatchString(l.App.Name) {
		bad("App.Name %q must be lower case, [a-z][a-z0-9-]*", l.App.Name)
	}
	for name, v := range l.Values {
		if v.Fallback != nil && (v.Fallback.Query == "" || v.Fallback.Pick == "") {
			bad("Values[%q].Fallback needs Query and Pick", name)
		}
		if len(v.Short) > 1 {
			bad("Values[%q].Short %q must be one letter", name, v.Short)
		}
	}
	for _, k := range sortedMapKeys(l.Secrets.When) {
		if !slices.Contains(l.Secrets.Fields, k) {
			bad("Secrets.When[%q]: not in Secrets.Fields", k)
		} else if l.Secrets.When[k] == "" {
			bad("Secrets.When[%q]: names no field", k)
		}
	}
	value := func(key, name string) {
		if _, ok := l.Values[name]; !ok {
			bad("%s: no value named %q in Values", key, name)
		}
	}
	for name, b := range l.Arguments {
		key := fmt.Sprintf("Arguments[%q]", name)
		r := b.Resolve
		if r == nil || r.Query == "" || r.Pick == "" {
			bad("%s.Resolve needs Query and Pick", key)
			continue
		}
		for _, u := range r.Uses {
			value(key+".Resolve.Uses", u)
		}
		oneOf(key+".Resolve.Cache", r.Cache, []string{CacheRun, CacheNone})
	}
	for _, c := range l.Commands {
		key := "command " + c.Name
		if c.Kind != KindQuery && c.Kind != KindMutation && c.Kind != KindCustom {
			bad("%s: kind %q is not one of query, mutation, custom", key, c.Kind)
		}
		if c.Kind == KindCustom && c.Custom == nil {
			bad("%s: a custom command needs Custom", key)
		}
		if cu := c.Custom; cu != nil {
			oneOf(key+": Custom.Mode", cu.Mode, ModeValues)
			if cu.Mode == ModeWrap && cu.Wraps == "" {
				bad("%s: mode wrap needs Wraps", key)
			}
			for fl, d := range cu.Flags {
				oneOf(key+": Custom.Flags."+fl+".Type", d.Type, CustomFlagValues)
			}
		}
		for _, v := range c.Values {
			value(key+": Values", v)
		}
		oneOf(key+": Secrets", c.Secrets, []string{SecretsMask, SecretsShow})
		for _, f := range c.NoFlags {
			oneOf(key+": NoFlags", f, GlobalFlagValues)
		}
		for _, a := range c.Args {
			akey := key + ": argument " + a.Name
			if len(a.Short) > 1 {
				bad("%s: Short %q must be one letter", akey, a.Short)
			}
			if a.Secret && a.Positional > 0 {
				bad("%s: a secret cannot be positional (a secret never comes from argv)", akey)
			}
			if a.Secret && (a.Kind != ArgString || a.List) {
				bad("%s: only a single string argument can be secret", akey)
			}
			if s := a.Source; s != nil {
				switch {
				case s.Value != "" && s.Resolve != "":
					bad("%s: Source.Value and Source.Resolve are exclusive", akey)
				case s.Value != "":
					value(akey+": Source.Value", s.Value)
				case s.Resolve != "":
					if _, ok := l.Arguments[s.Resolve]; !ok {
						bad("%s: Source.Resolve %q is not in Arguments", akey, s.Resolve)
					}
				}
			}
		}
		if o := c.Output; o != nil {
			if o.FormatShort != "" && len(o.FormatShort) > 1 {
				bad("%s: Output.FormatShort %q must be one letter", key, o.FormatShort)
			}
			if o.FormatShort != "" && o.FormatFlag == "" {
				bad("%s: Output.FormatShort needs Output.FormatFlag", key)
			}
			for name, f := range o.Define {
				checkFormat(key+": Output.Define."+name, f, oneOf, bad)
			}
		}
		if p := c.Paging; p != nil {
			oneOf(key+": Paging.Style", p.Style, PagingStyleValues)
			if p.Items == "" {
				bad("%s: Paging.Items is required (a jq path, \".\" for the answer itself)", key)
			}
		}
	}
	oneOf("Flags.Case", l.Flags.Case, []string{CaseKebab, CaseCamel})
	if *l.Flags.InputObjects.Flatten < 0 {
		bad("Flags.InputObjects.Flatten must be 0 or more")
	}
	oneOf("Flags.InputObjects.Prefix", l.Flags.InputObjects.Prefix, []string{PrefixArg, PrefixNone})
	oneOf("Flags.Lists.Comma", l.Flags.Lists.Comma, []string{CommaEnums, CommaAll, CommaNone})
	oneOf("Output.Pretty", l.Output.Pretty, []string{PrettyTTY, PrettyAlways, PrettyNever})
	oneOf("Output.Table.Time", l.Output.Table.Time, []string{TimeRelative, TimeLocal, TimeRFC3339})
	for name, f := range l.Output.Formats {
		key := "Output.Formats." + name
		if slices.Contains(BuiltinFormatNames, name) {
			bad("%s would replace the built-in %s format for every command; define it for one command in its Output.Define", key, name)
		}
		checkFormat(key, f, oneOf, bad)
	}
	for code, exit := range l.Errors.Exact {
		checkExit("Errors.Exact."+code, exit, l.Errors.Exits, bad)
	}
	for code, exit := range l.Errors.Prefix {
		checkExit("Errors.Prefix."+code, exit, l.Errors.Exits, bad)
	}
	for code, exit := range l.Errors.Segment {
		checkExit("Errors.Segment."+code, exit, l.Errors.Exits, bad)
	}
	for status, exit := range l.Errors.HTTP {
		if status != HTTP5xx {
			if n, err := strconv.Atoi(status); err != nil || n < 100 || n > 599 {
				bad("Errors.HTTP.%s: not an HTTP status or \"5xx\"", status)
			}
		}
		checkExit("Errors.HTTP."+status, exit, l.Errors.Exits, bad)
	}
	for code := range l.Errors.Exits {
		n, err := strconv.Atoi(code)
		if err != nil || n < ExitAppMin || n > ExitAppMax {
			bad("Errors.Exits.%s: app exit codes are %d to %d", code, ExitAppMin, ExitAppMax)
		}
	}
	for i, h := range append(slices.Clone(l.Hooks.Before), l.Hooks.After...) {
		if h.Hook == "" {
			bad("Hooks entry %d: hook name is required", i)
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

func checkExit(key string, exit int, exits map[string]string, bad func(string, ...any)) {
	if exit >= ExitOK && exit <= ExitPartial {
		return
	}
	if _, ok := exits[strconv.Itoa(exit)]; ok {
		return
	}
	bad("%s: exit %d is neither a base exit code nor named in Errors.Exits", key, exit)
}

// OrDefault is the value of an optional string, or def when unset.
func OrDefault(s *string, def string) string { return orStr(s, def) }

// IsTrue reports whether an optional bool is set and true.
func IsTrue(b *bool) bool { return b != nil && *b }

// BuiltinFormatNames are the formats every app has; Output.Formats may not
// reuse them (a command's Output.Define may, for that command).
var BuiltinFormatNames = []string{FormatJSON, FormatYAML, FormatTable}

// fillFormat fills a format's defaults.
func fillFormat(name string, f *Format) {
	if f.Kind == FormatKeyValue && f.Style == "" {
		f.Style = KVDotenv
	}
	if f.Kind == FormatGo && f.Name == "" {
		f.Name = name
	}
}

// checkFormat validates one format definition.
func checkFormat(key string, f *Format, oneOf func(string, string, []string), bad func(string, ...any)) {
	oneOf(key+".Kind", f.Kind, FormatKindValues)
	switch f.Kind {
	case FormatKeyValue:
		if f.Key == "" || f.Value == "" {
			bad("%s: keyvalue needs Key and Value", key)
		}
		oneOf(key+".Style", f.Style, KVStyleValues)
	case FormatLines:
		if f.Path == "" {
			bad("%s: lines needs Path", key)
		}
	case FormatTemplate:
		if f.Text == "" {
			bad("%s: template needs Text", key)
		}
	}
}

// sortedMapKeys is a map's keys in order (stable error lists).
func sortedMapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
