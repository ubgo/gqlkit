// Package commandspec holds the types shared by the command generator
// (gqlkit generate-commands) and the runner (module gqlkit-commands): the
// config file commands.config.jsonc and the command list commands.gen.json.
//
// The config is read strictly: a key this package does not know fails the
// load, so a typo never goes unnoticed. Defaults are filled by Fill, so a
// command list always carries every setting the runner needs.
package commandspec

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Duration is a time.Duration written as a Go duration string ("30s").
type Duration struct{ time.Duration }

// MarshalJSON writes the duration as its string form.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads a Go duration string.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string such as \"30s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duration %q: %w", s, err)
	}
	d.Duration = v
	return nil
}

// Config is commands.config.jsonc: every option of the generator and the
// runner. See the field types for each section.
type Config struct {
	Schema      Schema                 `json:"schema"`
	App         App                    `json:"app"`
	Server      Server                 `json:"server"`
	Auth        Auth                   `json:"auth"`
	Profiles    Profiles               `json:"profiles"`
	ProjectFile ProjectFile            `json:"projectFile"`
	Values      map[string]*Value      `json:"values,omitempty"`
	Arguments   map[string]*ArgBinding `json:"arguments,omitempty"`
	Operations  Operations             `json:"operations"`
	Naming      Naming                 `json:"naming"`
	Commands    Commands               `json:"commands,omitempty"`
	Flags       Flags                  `json:"flags"`
	Output      Output                 `json:"output"`
	Secrets     Secrets                `json:"secrets"`
	Paging      Paging                 `json:"paging"`
	Errors      Errors                 `json:"errors"`
	Custom      map[string]*Custom     `json:"custom,omitempty"`
	Hooks       Hooks                  `json:"hooks"`
	Agents      Agents                 `json:"agents"`
}

// Schema is the "schema" section: where the SDL is and how custom scalars
// become flags.
type Schema struct {
	Files   []string          `json:"files,omitempty"`
	Scalars map[string]string `json:"scalars,omitempty"`
}

// App is the "app" section: the binary's name and identity.
type App struct {
	Name      string   `json:"name"`
	Summary   string   `json:"summary,omitempty"`
	Version   string   `json:"version,omitempty"`
	EnvPrefix string   `json:"envPrefix,omitempty"`
	ConfigDir string   `json:"configDir,omitempty"`
	UserAgent string   `json:"userAgent,omitempty"`
	Builtins  []string `json:"builtins"`
}

// Server is the "server" section: where requests go and how they are retried.
type Server struct {
	Host           string            `json:"host,omitempty"`
	Path           string            `json:"path,omitempty"`
	Timeout        *Duration         `json:"timeout,omitempty"`
	ConnectTimeout *Duration         `json:"connectTimeout,omitempty"`
	Retries        Retries           `json:"retries"`
	Headers        map[string]string `json:"headers,omitempty"`
	InsecureHosts  []string          `json:"insecureHosts"`
}

// Retries is server.retries.
type Retries struct {
	Max        *int      `json:"max,omitempty"`
	Backoff    *Duration `json:"backoff,omitempty"`
	MaxBackoff *Duration `json:"maxBackoff,omitempty"`
	MaxWait    *Duration `json:"maxWait,omitempty"`
	On         []string  `json:"on"`
	Mutations  string    `json:"mutations,omitempty"`
}

// Auth is the "auth" section: token sources, the store and sign-in.
type Auth struct {
	// Sources: nil means the default list; an empty list sends no token.
	Sources         []string `json:"sources"`
	Env             string   `json:"env,omitempty"`
	Header          string   `json:"header,omitempty"`
	Scheme          *string  `json:"scheme,omitempty"`
	Store           string   `json:"store,omitempty"`
	KeychainService string   `json:"keychainService,omitempty"`
	Login           Login    `json:"login"`
	Device          Device   `json:"device"`
	Whoami          *OpRef   `json:"whoami,omitempty"`
	Logout          Logout   `json:"logout"`
	Legacy          *Legacy  `json:"legacy,omitempty"`
}

// Login is auth.login.
type Login struct {
	Mode       string            `json:"mode,omitempty"`
	Verify     *OpRef            `json:"verify,omitempty"`
	Save       map[string]string `json:"save,omitempty"`
	HostPrompt *bool             `json:"hostPrompt,omitempty"`
}

// Device is auth.device: OAuth 2.0 device authorization (RFC 8628).
type Device struct {
	Start       string   `json:"start,omitempty"`
	Poll        string   `json:"poll,omitempty"`
	ClientID    string   `json:"clientId,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	OpenBrowser *bool    `json:"openBrowser,omitempty"`
}

// OpRef names an operation and a selection: auth.whoami, auth.login.verify.
type OpRef struct {
	Operation string `json:"operation"`
	Select    string `json:"select,omitempty"`
	// Document is filled by the generator: the full operation, validated.
	Document string `json:"document,omitempty"`
	// Kind is filled by the generator: query or mutation.
	Kind string `json:"kind,omitempty"`
}

// Logout is auth.logout.
type Logout struct {
	Revoke *OpRef `json:"revoke,omitempty"`
}

// Legacy is auth.legacy: a one-time import of an older app's saved login.
type Legacy struct {
	File  string `json:"file"`
	Token string `json:"token"`
	Host  string `json:"host,omitempty"`
}

// Profiles is the "profiles" section.
type Profiles struct {
	Default string                   `json:"default,omitempty"`
	Env     string                   `json:"env,omitempty"`
	Fields  map[string]*ProfileField `json:"fields,omitempty"`
}

// ProfileField is profiles.fields.<name>.
type ProfileField struct {
	Doc string `json:"doc,omitempty"`
	Set string `json:"set,omitempty"`
}

// ProjectFile is the "projectFile" section: a committed per-folder file
// that names values (a project slug, an environment).
type ProjectFile struct {
	Name     string   `json:"name,omitempty"`
	WalkUp   *bool    `json:"walkUp,omitempty"`
	StopAt   string   `json:"stopAt,omitempty"`
	DenyKeys []string `json:"denyKeys"`
}

// Value is values.<name>: a named setting shared by many commands.
type Value struct {
	// Flag: nil means kebab-case of the name; "" means no flag.
	Flag  *string `json:"flag,omitempty"`
	Short string  `json:"short,omitempty"`
	// Env: nil means <PREFIX>_<NAME>; "" means none.
	Env         *string   `json:"env,omitempty"`
	ProjectFile string    `json:"projectFile,omitempty"`
	Profile     string    `json:"profile,omitempty"`
	Default     *string   `json:"default,omitempty"`
	Fallback    *Fallback `json:"fallback,omitempty"`
	Doc         string    `json:"doc,omitempty"`
}

// Fallback is a query run when nothing else gave a value.
type Fallback struct {
	Query string `json:"query"`
	Pick  string `json:"pick"`
}

// ArgBinding is arguments.<argName> and the value/resolve part of
// commands.<field>.args.<arg>.
type ArgBinding struct {
	Value        string   `json:"value,omitempty"`
	Resolve      *Resolve `json:"resolve,omitempty"`
	FlagOverride *bool    `json:"flagOverride,omitempty"`
}

// Resolve is a lookup that turns values into an argument (an id from slugs).
type Resolve struct {
	Uses     []string `json:"uses"`
	Query    string   `json:"query"`
	Pick     string   `json:"pick"`
	NotFound string   `json:"notFound,omitempty"`
	Cache    string   `json:"cache,omitempty"`
}

// Operations is the "operations" section.
type Operations struct {
	Include       []string `json:"include"`
	Exclude       []string `json:"exclude,omitempty"`
	Subscriptions bool     `json:"subscriptions,omitempty"`
}

// Naming is the "naming" section: how a root field becomes "group verb".
type Naming struct {
	Style     string            `json:"style,omitempty"`
	Verbs     []string          `json:"verbs"`
	QueryList string            `json:"queryList,omitempty"`
	QueryGet  string            `json:"queryGet,omitempty"`
	Singular  map[string]string `json:"singular,omitempty"`
	Case      string            `json:"case,omitempty"`
}

// Commands is the "commands" section: per-field settings plus group aliases
// under the "$groups" key.
type Commands struct {
	Groups map[string][]string
	Fields map[string]*CommandConfig
}

// MarshalJSON writes the fields and "$groups" as one object.
func (c Commands) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	for k, v := range c.Fields {
		m[k] = v
	}
	if len(c.Groups) > 0 {
		m[GroupsKey] = c.Groups
	}
	return json.Marshal(m)
}

// UnmarshalJSON reads per-field settings strictly and "$groups".
func (c *Commands) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	c.Fields = map[string]*CommandConfig{}
	for k, v := range raw {
		if k == GroupsKey {
			if err := strictUnmarshal(v, &c.Groups); err != nil {
				return fmt.Errorf("commands.%s: %w", GroupsKey, err)
			}
			continue
		}
		if strings.HasPrefix(k, "$") {
			return fmt.Errorf("commands.%s: unknown key", k)
		}
		var cc CommandConfig
		if err := strictUnmarshal(v, &cc); err != nil {
			return fmt.Errorf("commands.%s: %w", k, err)
		}
		c.Fields[k] = &cc
	}
	return nil
}

// CommandConfig is commands.<field>.
type CommandConfig struct {
	Name       string                `json:"name,omitempty"`
	Aliases    []string              `json:"aliases,omitempty"`
	Summary    string                `json:"summary,omitempty"`
	Doc        string                `json:"doc,omitempty"`
	Examples   []string              `json:"examples,omitempty"`
	Positional []string              `json:"positional,omitempty"`
	Hidden     bool                  `json:"hidden,omitempty"`
	Args       map[string]*ArgConfig `json:"args,omitempty"`
	Select     string                `json:"select,omitempty"`
	Confirm    *Confirm              `json:"confirm,omitempty"`
	Output     *CommandOutput        `json:"output,omitempty"`
	Paging     *PagingOverride       `json:"paging,omitempty"`
	Secrets    string                `json:"secrets,omitempty"`
	Sensitive  bool                  `json:"sensitive,omitempty"`
}

// ArgConfig is commands.<field>.args.<arg>.
type ArgConfig struct {
	Secret       bool     `json:"secret,omitempty"`
	File         bool     `json:"file,omitempty"`
	Flag         string   `json:"flag,omitempty"`
	Short        string   `json:"short,omitempty"`
	Default      any      `json:"default,omitempty"`
	Choices      []string `json:"choices,omitempty"`
	Bool         *BoolMap `json:"bool,omitempty"`
	Invert       *Invert  `json:"invert,omitempty"`
	Value        string   `json:"value,omitempty"`
	Resolve      *Resolve `json:"resolve,omitempty"`
	FlagOverride *bool    `json:"flagOverride,omitempty"`
	Doc          string   `json:"doc,omitempty"`
}

// BoolMap maps a bool flag to two string values of an argument.
type BoolMap struct {
	Flag  string `json:"flag"`
	True  string `json:"true"`
	False string `json:"false"`
}

// Invert is a bool flag that sends the opposite of its value.
type Invert struct {
	Flag string `json:"flag"`
}

// Confirm asks before a command runs.
type Confirm struct {
	Message string `json:"message,omitempty"`
	When    string `json:"when,omitempty"`
}

// CommandOutput is commands.<field>.output (and the resolved output of a
// command in the list).
type CommandOutput struct {
	Default    string `json:"default,omitempty"`
	FormatFlag string `json:"formatFlag,omitempty"`
	// FormatShort is a one-letter alias of FormatFlag ("f" gives -f).
	FormatShort string   `json:"formatShort,omitempty"`
	Formats     []string `json:"formats,omitempty"`
	// Define holds formats for this command only; they win over
	// output.formats and the built-ins of the same name (an export whose
	// "json" is one object of its values, while every other command keeps
	// plain json).
	Define  map[string]*Format `json:"define,omitempty"`
	Columns []Column           `json:"columns,omitempty"`
	From    string             `json:"from,omitempty"`
}

// Column is one table column: a bare jq path in the config ("key") or an
// object with a title.
type Column struct {
	Title string `json:"title"`
	Path  string `json:"path"`
	Width int    `json:"width,omitempty"`
}

// UnmarshalJSON accepts "field", ".path" or {title, path, width}.
func (c *Column) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*c = ColumnFromPath(s)
		return nil
	}
	type plain Column
	var p plain
	if err := strictUnmarshal(b, &p); err != nil {
		return err
	}
	*c = Column(p)
	if c.Path == "" {
		return fmt.Errorf("column needs a path")
	}
	if c.Title == "" {
		c.Title = ColumnFromPath(c.Path).Title
	}
	return nil
}

// ColumnFromPath builds a column from a bare field name or jq path: "updatedAt"
// becomes {UPDATED, .updatedAt}. A trailing "At" is dropped from the title.
func ColumnFromPath(s string) Column {
	path := s
	if !strings.HasPrefix(path, ".") {
		path = "." + path
	}
	name := path[strings.LastIndex(path, ".")+1:]
	words := CamelWords(name)
	if len(words) > 1 && words[len(words)-1] == "at" {
		words = words[:len(words)-1]
	}
	return Column{Title: strings.ToUpper(strings.Join(words, " ")), Path: path}
}

// PagingOverride is commands.<field>.paging: an object, or false to turn
// paging off for the command.
type PagingOverride struct {
	Off    bool   `json:"-"`
	Style  string `json:"style,omitempty"`
	Limit  string `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Offset string `json:"offset,omitempty"`
	Next   string `json:"next,omitempty"`
	Items  string `json:"items,omitempty"`
	Max    int    `json:"max,omitempty"`
}

// MarshalJSON writes false for Off.
func (p PagingOverride) MarshalJSON() ([]byte, error) {
	if p.Off {
		return []byte("false"), nil
	}
	type plain PagingOverride
	return json.Marshal(plain(p))
}

// UnmarshalJSON accepts false or an object.
func (p *PagingOverride) UnmarshalJSON(b []byte) error {
	if strings.TrimSpace(string(b)) == "false" {
		*p = PagingOverride{Off: true}
		return nil
	}
	type plain PagingOverride
	var v plain
	if err := strictUnmarshal(b, &v); err != nil {
		return err
	}
	*p = PagingOverride(v)
	return nil
}

// Flags is the "flags" section.
type Flags struct {
	Case         string            `json:"case,omitempty"`
	Short        map[string]string `json:"short,omitempty"`
	InputObjects InputObjects      `json:"inputObjects"`
	Lists        Lists             `json:"lists"`
	Enums        Enums             `json:"enums"`
	Time         TimeFlags         `json:"time"`
	FileRef      *string           `json:"fileRef,omitempty"`
	Global       map[string]bool   `json:"global,omitempty"`
}

// InputObjects is flags.inputObjects.
type InputObjects struct {
	Flatten   *int   `json:"flatten,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	WholeFlag string `json:"wholeFlag,omitempty"`
}

// Lists is flags.lists.
type Lists struct {
	Repeat *bool  `json:"repeat,omitempty"`
	Comma  string `json:"comma,omitempty"`
}

// Enums is flags.enums.
type Enums struct {
	CaseInsensitive *bool `json:"caseInsensitive,omitempty"`
}

// TimeFlags is flags.time.
type TimeFlags struct {
	Relative *bool `json:"relative,omitempty"`
}

// Output is the "output" section.
type Output struct {
	Default    OutputDefault      `json:"default"`
	Pretty     string             `json:"pretty,omitempty"`
	Unwrap     *bool              `json:"unwrap,omitempty"`
	ListStream *bool              `json:"listStream,omitempty"`
	Select     SelectConfig       `json:"select"`
	Table      TableConfig        `json:"table"`
	Formats    map[string]*Format `json:"formats,omitempty"`
	YAML       *bool              `json:"yaml,omitempty"`
}

// OutputDefault is output.default.
type OutputDefault struct {
	TTY  string `json:"tty,omitempty"`
	Pipe string `json:"pipe,omitempty"`
}

// SelectConfig is output.select: the generated default selection.
type SelectConfig struct {
	Depth   *int     `json:"depth,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

// TableConfig is output.table.
type TableConfig struct {
	Columns    string `json:"columns,omitempty"`
	MaxColumns int    `json:"maxColumns,omitempty"`
	Time       string `json:"time,omitempty"`
}

// Format is output.formats.<name>: a named output format.
type Format struct {
	Kind    string   `json:"kind"`
	Columns []Column `json:"columns,omitempty"`
	From    string   `json:"from,omitempty"`
	Key     string   `json:"key,omitempty"`
	Value   string   `json:"value,omitempty"`
	Style   string   `json:"style,omitempty"`
	Path    string   `json:"path,omitempty"`
	Text    string   `json:"text,omitempty"`
	Name    string   `json:"name,omitempty"`
}

// Secrets is the "secrets" section.
type Secrets struct {
	Fields   []string `json:"fields"`
	Args     []string `json:"args"`
	Mask     string   `json:"mask,omitempty"`
	ShowFlag string   `json:"showFlag,omitempty"`
}

// Paging is the "paging" section.
type Paging struct {
	Styles   []string      `json:"styles"`
	Relay    *RelayPaging  `json:"relay,omitempty"`
	Cursor   *CursorPaging `json:"cursor,omitempty"`
	Offset   *OffsetPaging `json:"offset,omitempty"`
	PageSize int           `json:"pageSize,omitempty"`
	MaxItems int           `json:"maxItems,omitempty"`
}

// RelayPaging names the parts of a Relay connection.
type RelayPaging struct {
	First    string   `json:"first"`
	After    string   `json:"after"`
	PageInfo string   `json:"pageInfo"`
	HasNext  string   `json:"hasNext"`
	End      string   `json:"end"`
	Items    []string `json:"items"`
}

// CursorPaging names the parts of a cursor page.
type CursorPaging struct {
	Limit  []string `json:"limit"`
	Cursor []string `json:"cursor"`
	Next   []string `json:"next"`
	Items  string   `json:"items,omitempty"`
}

// OffsetPaging names the parts of an offset page.
type OffsetPaging struct {
	Limit  []string `json:"limit"`
	Offset []string `json:"offset"`
	Items  string   `json:"items,omitempty"`
}

// Errors is the "errors" section: how errors map to exit codes.
type Errors struct {
	CodePath string            `json:"codePath,omitempty"`
	Exact    map[string]int    `json:"exact,omitempty"`
	Prefix   map[string]int    `json:"prefix,omitempty"`
	Segment  map[string]int    `json:"segment,omitempty"`
	HTTP     map[string]int    `json:"http,omitempty"`
	Exits    map[string]string `json:"exits,omitempty"`
	Messages map[string]string `json:"messages,omitempty"`
}

// Custom is custom.<name>: a command written in Go, declared here so it
// appears in the list, describe and llms.txt.
type Custom struct {
	Mode        string     `json:"mode"`
	Replaces    string     `json:"replaces,omitempty"`
	Wraps       string     `json:"wraps,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	Doc         string     `json:"doc,omitempty"`
	Examples    []string   `json:"examples,omitempty"`
	Args        CustomArgs `json:"args"`
	Uses        []string   `json:"uses,omitempty"`
	Passthrough bool       `json:"passthrough,omitempty"`
	Hidden      bool       `json:"hidden,omitempty"`
}

// CustomArgs describes a custom command's input for help and describe.
type CustomArgs struct {
	Positional []string               `json:"positional,omitempty"`
	Flags      map[string]*CustomFlag `json:"flags,omitempty"`
}

// CustomFlag is one declared flag of a custom command.
type CustomFlag struct {
	Type  string `json:"type"`
	Doc   string `json:"doc,omitempty"`
	Short string `json:"short,omitempty"`
}

// Hooks is the "hooks" section.
type Hooks struct {
	Before []HookRef `json:"before"`
	After  []HookRef `json:"after"`
}

// HookRef switches a named hook on for command-name globs ("!" excludes).
type HookRef struct {
	Hook     string   `json:"hook"`
	Commands []string `json:"commands"`
}

// Agents is the "agents" section.
type Agents struct {
	Describe *bool   `json:"describe,omitempty"`
	LlmsTxt  *string `json:"llmsTxt,omitempty"`
	DryRun   *bool   `json:"dryRun,omitempty"`
	RawAPI   *bool   `json:"rawApi,omitempty"`
}
