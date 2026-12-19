package commandspec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/jsonc"
)

// Defaults that are not a closed set of choices.
const (
	DefaultPath           = "/graphql"
	DefaultTimeout        = 30 * time.Second
	DefaultConnectTimeout = 10 * time.Second
	DefaultRetryMax       = 2
	DefaultBackoff        = 500 * time.Millisecond
	DefaultMaxBackoff     = 10 * time.Second
	DefaultMaxWait        = 60 * time.Second
	DefaultAuthHeader     = "Authorization"
	DefaultAuthScheme     = "Bearer"
	DefaultProfile        = "default"
	DefaultVersion        = "dev"
	DefaultQueryList      = "list"
	DefaultQueryGet       = "get"
	DefaultFlatten        = 1
	DefaultSelectDepth    = 2
	DefaultMaxColumns     = 8
	DefaultTableColumns   = "scalars"
	DefaultFileRef        = "@"
	DefaultMask           = "••••••"
	DefaultShowFlag       = "show-secrets"
	DefaultPageSize       = 100
	DefaultMaxItems       = 10000
	DefaultCodePath       = ".extensions.code"
	DefaultWholeFlag      = "<arg>-json"
	// HTTP5xx is the errors.http key that matches every 5xx status.
	HTTP5xx = "5xx"
)

// DefaultVerbs are the words read as a command's verb (naming.verbs).
var DefaultVerbs = []string{"create", "update", "delete", "set", "add", "remove", "get", "list", "import", "export", "restore", "reveal", "roll", "revoke", "enable", "disable", "send", "start", "stop", "cancel", "move", "copy"}

// DefaultInsecureHosts may be reached over plain http.
var DefaultInsecureHosts = []string{"localhost", "127.0.0.1", "::1"}

// DefaultRetryOn is what is retried by default.
var DefaultRetryOn = []string{RetryNetwork, "429", "502", "503", "504"}

// DefaultDenyKeys are refused in a project file.
var DefaultDenyKeys = []string{"token", "secret", "password", "apiKey", "key"}

// DefaultSecretArgs are field.arg globs for secret arguments.
var DefaultSecretArgs = []string{"*.password", "*.secret", "*.token"}

// DefaultConfirmVerbs are the mutation verbs that ask before running.
var DefaultConfirmVerbs = []string{"delete", "remove", "revoke"}

// DefaultHTTPExits maps non-GraphQL HTTP answers to exit codes.
var DefaultHTTPExits = map[string]int{"401": ExitUnauthenticated, "403": ExitForbidden, "404": ExitNotFound, "409": ExitConflict, "429": ExitRateLimited, HTTP5xx: ExitUnavailable}

// DefaultShort are the default one-letter aliases of global flags.
var DefaultShort = map[string]string{FlagOutput: "o", FlagYes: "y", FlagProfile: "", FlagHelp: "h"}

// appNamePattern is the allowed shape of app.name.
var appNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// LoadConfig reads and checks a config file. Defaults are not filled; call
// Fill for that.
func LoadConfig(path string) (*Config, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		return nil, raw, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, raw, nil
}

// ParseConfig decodes JSONC strictly: an unknown key fails.
func ParseConfig(raw []byte) (*Config, error) {
	var cfg Config
	if err := strictUnmarshal(jsonc.ToJSON(raw), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// strictUnmarshal decodes JSON and refuses unknown keys and trailing data.
func strictUnmarshal(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return friendlyJSONError(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected data after the config object")
	}
	return nil
}

// friendlyJSONError rewords the decoder's unknown-field error.
func friendlyJSONError(err error) error {
	msg := err.Error()
	if strings.HasPrefix(msg, "json: unknown field ") {
		return fmt.Errorf("unknown key %s (not in the commands config spec)", strings.TrimPrefix(msg, "json: unknown field "))
	}
	return err
}

func ptr[T any](v T) *T { return &v }

func orStr(s *string, def string) string {
	if s == nil {
		return def
	}
	return *s
}

// Fill sets every default the spec gives, in place. It is idempotent.
func Fill(c *Config) {
	a := &c.App
	if a.Version == "" {
		a.Version = DefaultVersion
	}
	if a.EnvPrefix == "" {
		a.EnvPrefix = EnvName(a.Name)
	}
	if a.Builtins == nil {
		a.Builtins = slices.Clone(BuiltinValues)
	}

	s := &c.Server
	if s.Path == "" {
		s.Path = DefaultPath
	}
	if s.Timeout == nil {
		s.Timeout = &Duration{DefaultTimeout}
	}
	if s.ConnectTimeout == nil {
		s.ConnectTimeout = &Duration{DefaultConnectTimeout}
	}
	r := &s.Retries
	if r.Max == nil {
		r.Max = ptr(DefaultRetryMax)
	}
	if r.Backoff == nil {
		r.Backoff = &Duration{DefaultBackoff}
	}
	if r.MaxBackoff == nil {
		r.MaxBackoff = &Duration{DefaultMaxBackoff}
	}
	if r.MaxWait == nil {
		r.MaxWait = &Duration{DefaultMaxWait}
	}
	if r.On == nil {
		r.On = slices.Clone(DefaultRetryOn)
	}
	if r.Mutations == "" {
		r.Mutations = MutationRetryUnsent
	}
	if s.InsecureHosts == nil {
		s.InsecureHosts = slices.Clone(DefaultInsecureHosts)
	}

	au := &c.Auth
	if au.Sources == nil {
		au.Sources = slices.Clone(SourceValues)
	}
	if au.Env == "" {
		au.Env = a.EnvPrefix + "_" + EnvToken
	}
	if au.Header == "" {
		au.Header = DefaultAuthHeader
	}
	if au.Scheme == nil {
		au.Scheme = ptr(DefaultAuthScheme)
	}
	if au.Store == "" {
		au.Store = StoreAuto
	}
	if au.KeychainService == "" {
		au.KeychainService = a.Name
	}
	if au.Login.Mode == "" {
		au.Login.Mode = LoginPaste
	}
	if au.Login.HostPrompt == nil {
		au.Login.HostPrompt = ptr(s.Host == "")
	}
	if au.Device.ClientID == "" {
		au.Device.ClientID = a.Name
	}
	if au.Device.OpenBrowser == nil {
		au.Device.OpenBrowser = ptr(true)
	}

	p := &c.Profiles
	if p.Default == "" {
		p.Default = DefaultProfile
	}
	if p.Env == "" {
		p.Env = a.EnvPrefix + "_" + EnvProfile
	}

	pf := &c.ProjectFile
	if pf.WalkUp == nil {
		pf.WalkUp = ptr(true)
	}
	if pf.StopAt == "" {
		pf.StopAt = StopHome
	}
	if pf.DenyKeys == nil {
		pf.DenyKeys = slices.Clone(DefaultDenyKeys)
	}

	for name, v := range c.Values {
		if v.Flag == nil {
			v.Flag = ptr(Kebab(name))
		}
		if v.Env == nil {
			v.Env = ptr(a.EnvPrefix + "_" + EnvName(name))
		}
	}
	for _, b := range c.Arguments {
		fillBinding(b)
	}

	o := &c.Operations
	if o.Include == nil {
		o.Include = []string{"*"}
	}

	n := &c.Naming
	if n.Style == "" {
		n.Style = StyleNounVerb
	}
	if n.Verbs == nil {
		n.Verbs = slices.Clone(DefaultVerbs)
	}
	if n.QueryList == "" {
		n.QueryList = DefaultQueryList
	}
	if n.QueryGet == "" {
		n.QueryGet = DefaultQueryGet
	}
	if n.Case == "" {
		n.Case = CaseKebab
	}

	f := &c.Flags
	if f.Case == "" {
		f.Case = CaseKebab
	}
	short := map[string]string{}
	for k, v := range DefaultShort {
		short[k] = v
	}
	for k, v := range f.Short {
		short[k] = v
	}
	f.Short = short
	if f.InputObjects.Flatten == nil {
		f.InputObjects.Flatten = ptr(DefaultFlatten)
	}
	if f.InputObjects.Prefix == "" {
		f.InputObjects.Prefix = PrefixNone
	}
	if f.InputObjects.WholeFlag == "" {
		f.InputObjects.WholeFlag = DefaultWholeFlag
	}
	if f.Lists.Repeat == nil {
		f.Lists.Repeat = ptr(true)
	}
	if f.Lists.Comma == "" {
		f.Lists.Comma = CommaEnums
	}
	if f.Enums.CaseInsensitive == nil {
		f.Enums.CaseInsensitive = ptr(true)
	}
	if f.Time.Relative == nil {
		f.Time.Relative = ptr(true)
	}
	if f.FileRef == nil {
		f.FileRef = ptr(DefaultFileRef)
	}
	global := map[string]bool{}
	for _, g := range GlobalFlagValues {
		global[g] = true
	}
	for k, v := range f.Global {
		global[k] = v
	}
	f.Global = global

	out := &c.Output
	if out.Default.Pipe == "" {
		out.Default.Pipe = FormatJSON
	}
	if out.Pretty == "" {
		out.Pretty = PrettyTTY
	}
	if out.Unwrap == nil {
		out.Unwrap = ptr(true)
	}
	if out.ListStream == nil {
		out.ListStream = ptr(true)
	}
	if out.Select.Depth == nil {
		out.Select.Depth = ptr(DefaultSelectDepth)
	}
	if out.Table.Columns == "" {
		out.Table.Columns = DefaultTableColumns
	}
	if out.Table.MaxColumns == 0 {
		out.Table.MaxColumns = DefaultMaxColumns
	}
	if out.Table.Time == "" {
		out.Table.Time = TimeRelative
	}
	if out.YAML == nil {
		out.YAML = ptr(true)
	}
	for name, f := range out.Formats {
		fillFormat(name, f)
	}
	for _, cc := range c.Commands.Fields {
		if cc.Output != nil {
			for name, f := range cc.Output.Define {
				fillFormat(name, f)
			}
		}
	}

	sec := &c.Secrets
	if sec.Fields == nil {
		sec.Fields = []string{}
	}
	if sec.Args == nil {
		sec.Args = slices.Clone(DefaultSecretArgs)
	}
	if sec.Mask == "" {
		sec.Mask = DefaultMask
	}
	if sec.ShowFlag == "" {
		sec.ShowFlag = DefaultShowFlag
	}

	pg := &c.Paging
	if pg.Styles == nil {
		pg.Styles = slices.Clone(PagingValues)
	}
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

	e := &c.Errors
	if e.CodePath == "" {
		e.CodePath = DefaultCodePath
	}
	if e.HTTP == nil {
		e.HTTP = map[string]int{}
		for k, v := range DefaultHTTPExits {
			e.HTTP[k] = v
		}
	}

	if c.Hooks.Before == nil {
		c.Hooks.Before = []HookRef{}
	}
	if c.Hooks.After == nil {
		c.Hooks.After = []HookRef{}
	}

	ag := &c.Agents
	if ag.Describe == nil {
		ag.Describe = ptr(true)
	}
	if ag.LlmsTxt == nil {
		ag.LlmsTxt = ptr(LlmsFile)
	}
	if ag.DryRun == nil {
		ag.DryRun = ptr(true)
	}
	if ag.RawAPI == nil {
		ag.RawAPI = ptr(true)
	}
}

func fillBinding(b *ArgBinding) {
	if b.FlagOverride == nil {
		b.FlagOverride = ptr(true)
	}
	if b.Resolve != nil && b.Resolve.Cache == "" {
		b.Resolve.Cache = CacheRun
	}
}

// Validate checks the config against the spec's closed sets and rules. It
// expects Fill to have run.
func Validate(c *Config) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	oneOf := func(key, v string, set []string) {
		if !slices.Contains(set, v) {
			bad("%s: %q is not one of %s", key, v, strings.Join(set, ", "))
		}
	}

	if c.App.Name == "" {
		bad("app.name is required")
	} else if !appNamePattern.MatchString(c.App.Name) {
		bad("app.name %q must be lower case, [a-z][a-z0-9-]*", c.App.Name)
	}
	for _, b := range c.App.Builtins {
		oneOf("app.builtins", b, BuiltinValues)
	}
	for k, kind := range c.Schema.Scalars {
		oneOf("schema.scalars."+k, kind, ScalarKinds)
	}
	for _, o := range c.Server.Retries.On {
		if o == RetryNetwork {
			continue
		}
		if n, err := strconv.Atoi(o); err != nil || n < 100 || n > 599 {
			bad("server.retries.on: %q is neither \"network\" nor an HTTP status", o)
		}
	}
	oneOf("server.retries.mutations", c.Server.Retries.Mutations, []string{MutationRetryUnsent, MutationRetryAlways, MutationRetryNever})
	for h := range c.Server.Headers {
		if strings.EqualFold(h, c.Auth.Header) {
			bad("server.headers.%s: the auth header is set from the token, never in server.headers", h)
		}
	}
	for _, s := range c.Auth.Sources {
		oneOf("auth.sources", s, SourceValues)
	}
	oneOf("auth.store", c.Auth.Store, StoreValues)
	oneOf("auth.login.mode", c.Auth.Login.Mode, LoginValues)
	if c.Auth.Login.Mode == LoginDevice && (c.Auth.Device.Start == "" || c.Auth.Device.Poll == "") {
		bad("auth.device.start and auth.device.poll are required with auth.login.mode \"device\"")
	}
	if l := c.Auth.Legacy; l != nil && (l.File == "" || l.Token == "") {
		bad("auth.legacy needs file and token")
	}
	for k, f := range c.Profiles.Fields {
		if f.Set != "" {
			oneOf("profiles.fields."+k+".set", f.Set, []string{FieldSetLogin, FieldSetUser})
		}
	}
	oneOf("projectFile.stopAt", c.ProjectFile.StopAt, StopValues)
	for name, v := range c.Values {
		if v.Fallback != nil && (v.Fallback.Query == "" || v.Fallback.Pick == "") {
			bad("values.%s.fallback needs query and pick", name)
		}
		if len(v.Short) > 1 {
			bad("values.%s.short %q must be one letter", name, v.Short)
		}
		if v.ProjectFile != "" && c.ProjectFile.Name == "" {
			bad("values.%s.projectFile is set but projectFile.name is not", name)
		}
	}
	checkBinding := func(key string, value string, r *Resolve) {
		if value != "" && r != nil {
			bad("%s: value and resolve are exclusive", key)
		}
		if value != "" {
			if _, ok := c.Values[value]; !ok {
				bad("%s.value: no value named %q in values", key, value)
			}
		}
		if r != nil {
			if r.Query == "" || r.Pick == "" {
				bad("%s.resolve needs query and pick", key)
			}
			for _, u := range r.Uses {
				if _, ok := c.Values[u]; !ok {
					bad("%s.resolve.uses: no value named %q in values", key, u)
				}
			}
			if r.Cache != "" {
				oneOf(key+".resolve.cache", r.Cache, []string{CacheRun, CacheNone})
			}
		}
	}
	for name, b := range c.Arguments {
		checkBinding("arguments."+name, b.Value, b.Resolve)
	}
	oneOf("naming.style", c.Naming.Style, []string{StyleNounVerb, StyleFlat})
	oneOf("naming.case", c.Naming.Case, []string{CaseKebab})
	for field, cc := range c.Commands.Fields {
		key := "commands." + field
		for an, ac := range cc.Args {
			checkBinding(key+".args."+an, ac.Value, ac.Resolve)
			if len(ac.Short) > 1 {
				bad("%s.args.%s.short %q must be one letter", key, an, ac.Short)
			}
		}
		if o := cc.Output; o != nil && o.FormatShort != "" {
			if len(o.FormatShort) > 1 {
				bad("%s.output.formatShort %q must be one letter", key, o.FormatShort)
			}
			if o.FormatFlag == "" {
				bad("%s.output.formatShort needs output.formatFlag", key)
			}
		}
		if cc.Secrets != "" {
			oneOf(key+".secrets", cc.Secrets, []string{SecretsMask, SecretsShow})
		}
		if p := cc.Paging; p != nil && !p.Off && p.Style != "" {
			oneOf(key+".paging.style", p.Style, PagingValues)
		}
	}
	oneOf("flags.case", c.Flags.Case, []string{CaseKebab, CaseCamel})
	for k := range c.Flags.Short {
		if k != FlagHelp && !slices.Contains(GlobalFlagValues, k) {
			bad("flags.short.%s: not a global flag", k)
		}
	}
	for k := range c.Flags.Global {
		if !slices.Contains(GlobalFlagValues, k) {
			bad("flags.global.%s: not a global flag", k)
		}
	}
	if *c.Flags.InputObjects.Flatten < 0 {
		bad("flags.inputObjects.flatten must be 0 or more")
	}
	oneOf("flags.inputObjects.prefix", c.Flags.InputObjects.Prefix, []string{PrefixArg, PrefixNone})
	oneOf("flags.lists.comma", c.Flags.Lists.Comma, []string{CommaEnums, CommaAll, CommaNone})
	oneOf("output.pretty", c.Output.Pretty, []string{PrettyTTY, PrettyAlways, PrettyNever})
	oneOf("output.table.time", c.Output.Table.Time, []string{TimeRelative, TimeLocal, TimeRFC3339})
	for name, f := range c.Output.Formats {
		key := "output.formats." + name
		if slices.Contains(BuiltinFormatNames, name) {
			bad("%s would replace the built-in %s format for every command; define it for one command with commands.<field>.output.define", key, name)
		}
		checkFormat(key, f, oneOf, bad)
	}
	for field, cc := range c.Commands.Fields {
		if cc.Output != nil {
			for name, f := range cc.Output.Define {
				checkFormat("commands."+field+".output.define."+name, f, oneOf, bad)
			}
		}
	}
	for _, s := range c.Paging.Styles {
		oneOf("paging.styles", s, PagingValues)
	}
	for code, exit := range c.Errors.Exact {
		checkExit("errors.exact."+code, exit, c.Errors.Exits, bad)
	}
	for code, exit := range c.Errors.Prefix {
		checkExit("errors.prefix."+code, exit, c.Errors.Exits, bad)
	}
	for code, exit := range c.Errors.Segment {
		checkExit("errors.segment."+code, exit, c.Errors.Exits, bad)
	}
	for status, exit := range c.Errors.HTTP {
		if status != HTTP5xx {
			if n, err := strconv.Atoi(status); err != nil || n < 100 || n > 599 {
				bad("errors.http.%s: not an HTTP status or \"5xx\"", status)
			}
		}
		checkExit("errors.http."+status, exit, c.Errors.Exits, bad)
	}
	for code := range c.Errors.Exits {
		n, err := strconv.Atoi(code)
		if err != nil || n < ExitAppMin || n > ExitAppMax {
			bad("errors.exits.%s: app exit codes are %d to %d", code, ExitAppMin, ExitAppMax)
		}
	}
	for name, cu := range c.Custom {
		key := "custom." + name
		oneOf(key+".mode", cu.Mode, ModeValues)
		if cu.Mode == ModeReplace && cu.Replaces == "" {
			bad("%s: mode replace needs replaces", key)
		}
		if cu.Mode == ModeWrap && cu.Wraps == "" {
			bad("%s: mode wrap needs wraps", key)
		}
		for _, u := range cu.Uses {
			if _, ok := c.Values[u]; !ok {
				bad("%s.uses: no value named %q in values", key, u)
			}
		}
		for fl, d := range cu.Args.Flags {
			oneOf(key+".args.flags."+fl+".type", d.Type, CustomFlagValues)
		}
	}
	for i, h := range append(slices.Clone(c.Hooks.Before), c.Hooks.After...) {
		if h.Hook == "" {
			bad("hooks entry %d: hook name is required", i)
		}
	}
	return errors.Join(errs...)
}

func checkExit(key string, exit int, exits map[string]string, bad func(string, ...any)) {
	if exit >= ExitOK && exit <= ExitPartial {
		return
	}
	if _, ok := exits[strconv.Itoa(exit)]; ok {
		return
	}
	bad("%s: exit %d is neither a base exit code nor named in errors.exits", key, exit)
}

// orDefault is the value of an optional string, or def when unset.
func OrDefault(s *string, def string) string { return orStr(s, def) }

// IsTrue reports whether an optional bool is set and true.
func IsTrue(b *bool) bool { return b != nil && *b }

// BuiltinFormatNames are the formats every app has; output.formats may not
// reuse them (commands.<field>.output.define may, for one command).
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
	oneOf(key+".kind", f.Kind, FormatKindValues)
	switch f.Kind {
	case FormatKeyValue:
		if f.Key == "" || f.Value == "" {
			bad("%s: keyvalue needs key and value", key)
		}
		oneOf(key+".style", f.Style, KVStyleValues)
	case FormatLines:
		if f.Path == "" {
			bad("%s: lines needs path", key)
		}
	case FormatTemplate:
		if f.Text == "" {
			bad("%s: template needs text", key)
		}
	}
}
