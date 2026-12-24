package commandspec

import (
	"maps"
	"slices"
)

// Defaults that are not a closed set of choices.
const (
	DefaultQueryList  = "list"
	DefaultQueryGet   = "get"
	DefaultMaxColumns = 8
	DefaultFileRef    = "@"
	DefaultMask       = "••••••"
	DefaultPageSize   = 100
	DefaultMaxItems   = 10000
	DefaultCodePath   = ".extensions.code"
	// HTTP5xx is the List.Errors.HTTP key that matches every 5xx status.
	HTTP5xx = "5xx"
)

// DefaultVerbs are the words commandgen.GroupVerb reads as a command's
// verb.
var DefaultVerbs = []string{"create", "update", "delete", "set", "add", "remove", "get", "list", "import", "export", "restore", "reveal", "roll", "revoke", "enable", "disable", "send", "start", "stop", "cancel", "move", "copy"}

// HintSecretWords are the last words of argument and field names the
// generator points out as maybe secret in its hints (adminPassword,
// apiToken, pin). Nothing is secret unless a hook says so.
var HintSecretWords = []string{"password", "passphrase", "passcode", "secret", "token", "pin", "apikey", "credential", "credentials"}

// HintSecretKeys are the words before a last word "key" that make a name
// look secret in the hints (apiKey, privateKey, signingKey); "key" alone
// does too, while sortKey or idempotencyKey does not.
var HintSecretKeys = []string{"api", "access", "private", "secret", "signing", "license", "encryption", "master", "client", "auth"}

// HintConfirmVerbs are the mutation verbs, the first or last word of the
// field (deleteWidget, widgetPurge), the generator points out as maybe
// destructive in its hints. Nothing asks for confirmation unless a hook
// says so.
var HintConfirmVerbs = []string{"delete", "remove", "revoke", "purge", "archive", "cancel", "destroy", "drop", "erase", "wipe", "truncate", "terminate", "reset"}

// SecretName reports whether a name's words (CamelWords) read like a
// secret for the hints: its last word is one of HintSecretWords, or it is
// "key" alone or after one of HintSecretKeys.
func SecretName(words []string) bool {
	if len(words) == 0 {
		return false
	}
	last := words[len(words)-1]
	switch {
	case slices.Contains(HintSecretWords, last):
		return true
	case last != "key":
		return false
	}
	return len(words) == 1 || slices.Contains(HintSecretKeys, words[len(words)-2])
}

// DestructiveVerb is the word of a mutation's field name that reads as
// destructive for the hints (one of HintConfirmVerbs, first or last), or
// "".
func DestructiveVerb(words []string) string {
	if len(words) == 0 {
		return ""
	}
	for _, w := range []string{words[0], words[len(words)-1]} {
		if slices.Contains(HintConfirmVerbs, w) {
			return w
		}
	}
	return ""
}

// DefaultHTTPExits maps non-GraphQL HTTP answers to exit codes.
var DefaultHTTPExits = map[string]int{"401": ExitUnauthenticated, "403": ExitForbidden, "404": ExitNotFound, "409": ExitConflict, "429": ExitRateLimited, HTTP5xx: ExitUnavailable}

// FillList sets every default of the list's settings, values, resolvers
// and commands, in place, and drops nil entries: setting one to nil is how
// a hook removes it. It is idempotent.
func FillList(l *List) {
	dropNil(l)
	fillValues(l)
	fillFlags(&l.Flags)
	fillOutput(&l.Output)
	fillSecrets(&l.Secrets)
	fillPaging(&l.Paging)
	fillErrors(&l.Errors)
	fillHooks(&l.Hooks)
	fillAgents(&l.Agents)
	for _, c := range l.Commands {
		fillCommand(c)
	}
}

func dropNil(l *List) {
	dropNilEntries(l.Values)
	dropNilEntries(l.Arguments)
	dropNilEntries(l.Output.Formats)
	l.Commands = slices.DeleteFunc(l.Commands, func(c *Command) bool { return c == nil })
	for _, c := range l.Commands {
		c.Args = slices.DeleteFunc(c.Args, func(a *Arg) bool { return a == nil })
		if c.Custom != nil {
			dropNilEntries(c.Custom.Flags)
		}
		if c.Output != nil {
			dropNilEntries(c.Output.Define)
		}
	}
}

func dropNilEntries[T any](m map[string]*T) {
	maps.DeleteFunc(m, func(_ string, v *T) bool { return v == nil })
}

// fillValues fills Values and Arguments.
func fillValues(l *List) {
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
		if b.Resolve != nil {
			setDefault(&b.Resolve.Cache, CacheRun)
		}
	}
}

func fillFlags(f *Flags) {
	setDefault(&f.Lists.Comma, CommaEnums)
	setOptional(&f.Enums.CaseInsensitive, true)
	setOptional(&f.Time.Relative, true)
	setOptional(&f.FileRef, DefaultFileRef)
}

func fillOutput(o *Output) {
	setDefault(&o.Default.Pipe, FormatJSON)
	setDefault(&o.Pretty, PrettyTTY)
	setOptional(&o.Unwrap, true)
	setOptional(&o.ListStream, true)
	setDefault(&o.Table.MaxColumns, DefaultMaxColumns)
	setDefault(&o.Table.Time, TimeRelative)
	setOptional(&o.YAML, true)
	for name, f := range o.Formats {
		fillFormat(name, f)
	}
}

func fillSecrets(s *Secrets) {
	if s.Fields == nil {
		s.Fields = []string{}
	}
	setDefault(&s.Mask, DefaultMask)
}

func fillPaging(p *Paging) {
	if p.Relay == nil {
		p.Relay = &RelayPaging{First: "first", After: "after", PageInfo: "pageInfo", HasNext: "hasNextPage", End: "endCursor", Items: []string{"nodes", "edges.node"}}
	}
	if p.Cursor == nil {
		p.Cursor = &CursorPaging{Limit: []string{"limit", "first"}, Cursor: []string{"after", "before", "cursor"}, Next: []string{"next", "nextCursor"}}
	}
	if p.Offset == nil {
		p.Offset = &OffsetPaging{Limit: []string{"limit"}, Offset: []string{"offset", "skip"}}
	}
	setDefault(&p.PageSize, DefaultPageSize)
	setDefault(&p.MaxItems, DefaultMaxItems)
}

func fillErrors(e *Errors) {
	setDefault(&e.CodePath, DefaultCodePath)
	if e.HTTP == nil {
		// A copy: a hook that changes the list must not change the default.
		e.HTTP = maps.Clone(DefaultHTTPExits)
	}
}

func fillHooks(h *Hooks) {
	if h.Before == nil {
		h.Before = []HookRef{}
	}
	if h.After == nil {
		h.After = []HookRef{}
	}
}

func fillAgents(a *Agents) {
	setOptional(&a.Describe, true)
	setOptional(&a.LlmsTxt, LlmsFile)
	setOptional(&a.RawAPI, true)
}

func fillCommand(c *Command) {
	if c.Aliases == nil {
		c.Aliases = []string{}
	}
	if c.Args == nil {
		c.Args = []*Arg{}
	}
	setDefault(&c.Secrets, SecretsMask)
	for _, a := range c.Args {
		if a.Default == nil {
			a.SendDefault = false // there is none to send, and null is a value
		}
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
	if c.Paging != nil && c.Paging.Style == PagingPage {
		setOptional(&c.Paging.Start, DefaultPageStart)
	}
}

// fillFormat fills a format's defaults; name is its key.
func fillFormat(name string, f *Format) {
	if f.Kind == FormatKeyValue {
		setDefault(&f.Style, KVDotenv)
	}
	if f.Kind == FormatGo {
		setDefault(&f.Name, name)
	}
}

// setDefault sets a field left at its zero value.
func setDefault[T comparable](field *T, def T) {
	var zero T
	if *field == zero {
		*field = def
	}
}

// setOptional sets an optional field left unset; an explicit zero ("" for
// no flag, false for off) stays.
func setOptional[T any](field **T, def T) {
	if *field == nil {
		*field = &def
	}
}

// Ptr returns a pointer to v: for the optional fields of the list
// (Value.Flag, Agents.Describe) in hooks and generated code.
func Ptr[T any](v T) *T { return &v }

// OrDefault is the value of an optional string, or def when unset.
func OrDefault(s *string, def string) string {
	if s == nil {
		return def
	}
	return *s
}

// IsTrue reports whether an optional bool is set and true.
func IsTrue(b *bool) bool { return b != nil && *b }
