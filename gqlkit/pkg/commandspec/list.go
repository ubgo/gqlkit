package commandspec

// List is the command list: the run-time settings (every default filled)
// and one entry per command. The code commandgen generates builds it, and
// the app hands it to commands.Mount. Hooks (commandgen.Hook) read and
// change every field before the code is written.
type List struct {
	App       App                     `json:"app"`
	Values    map[string]*Value       `json:"values"`
	Arguments map[string]*ListBinding `json:"arguments"`
	Flags     Flags                   `json:"flags"`
	Output    Output                  `json:"output"`
	Secrets   Secrets                 `json:"secrets"`
	Paging    Paging                  `json:"paging"`
	Errors    Errors                  `json:"errors"`
	Hooks     Hooks                   `json:"hooks"`
	Agents    Agents                  `json:"agents"`
	Groups    map[string][]string     `json:"groups,omitempty"`
	// ListVerb is the verb a bare group command runs when it is not
	// "list".
	ListVerb string     `json:"listVerb,omitempty"`
	Commands []*Command `json:"commands"`
}

// ListBinding is a resolver in the list, keyed by its name (the argument
// name it fills, or "<field>.<arg>" for a per-command one).
type ListBinding struct {
	Resolve      *Resolve `json:"resolve"`
	FlagOverride bool     `json:"flagOverride"`
}

// Command is one entry of the list.
type Command struct {
	Name              string         `json:"name"`
	Aliases           []string       `json:"aliases"`
	Kind              string         `json:"kind"`
	Field             string         `json:"field,omitempty"`
	Custom            *CustomSpec    `json:"custom,omitempty"`
	Summary           string         `json:"summary,omitempty"`
	Doc               string         `json:"doc,omitempty"`
	Examples          []string       `json:"examples,omitempty"`
	Hidden            bool           `json:"hidden,omitempty"`
	Sensitive         bool           `json:"sensitive,omitempty"`
	Returns           string         `json:"returns,omitempty"`
	List              bool           `json:"list,omitempty"`
	Document          string         `json:"document,omitempty"`
	SelectPlaceholder string         `json:"selectPlaceholder,omitempty"`
	Args              []*Arg         `json:"args"`
	Values            []string       `json:"values,omitempty"`
	Confirm           *Confirm       `json:"confirm,omitempty"`
	Output            *CommandOutput `json:"output,omitempty"`
	Secrets           string         `json:"secrets,omitempty"`
	SecretPaths       []string       `json:"secretPaths,omitempty"`
	// SecretWhen maps a secret path to the Boolean field beside it that
	// decides it (Secrets.When): masked only where that field is not false.
	SecretWhen map[string]string `json:"secretWhen,omitempty"`
	Paging     *PagingSpec       `json:"paging,omitempty"`
	// NoFlags are translation flags (by their default names:
	// commandspec.FlagJQ, FlagDryRun...) the runner does not add to this
	// command, beside the ones that do not fit it.
	NoFlags []string `json:"noFlags,omitempty"`
}

// CustomSpec is the custom part of a command entry.
type CustomSpec struct {
	Mode        string                 `json:"mode"`
	Replaces    string                 `json:"replaces,omitempty"`
	Wraps       string                 `json:"wraps,omitempty"`
	Passthrough bool                   `json:"passthrough,omitempty"`
	Positional  []string               `json:"positional,omitempty"`
	Flags       map[string]*CustomFlag `json:"flags,omitempty"`
}

// Arg is one argument of a command: a GraphQL argument, one flattened
// field of an input-object argument, or the whole object as JSON.
type Arg struct {
	Name     string `json:"name"`
	Var      string `json:"var"`
	Field    string `json:"field,omitempty"`
	Type     string `json:"type"`
	Kind     string `json:"kind"`
	List     bool   `json:"list,omitempty"`
	Required bool   `json:"required,omitempty"`
	Default  any    `json:"default,omitempty"`
	// SendDefault is true when Default was set by a hook: the runner
	// sends it. A schema default is shown only; the server applies it.
	SendDefault bool       `json:"sendDefault,omitempty"`
	Choices     []string   `json:"choices,omitempty"`
	Flag        string     `json:"flag,omitempty"`
	Short       string     `json:"short,omitempty"`
	Positional  int        `json:"positional,omitempty"`
	Variadic    bool       `json:"variadic,omitempty"`
	Secret      bool       `json:"secret,omitempty"`
	File        bool       `json:"file,omitempty"`
	Bool        *BoolMap   `json:"bool,omitempty"`
	Invert      *Invert    `json:"invert,omitempty"`
	Source      *ArgSource `json:"source,omitempty"`
	// Global names the global flag that fills this argument: an int
	// argument named like the global --limit takes its value from it.
	Global string `json:"global,omitempty"`
	// HiddenFlag is set for a resolved argument whose flag still exists
	// (flagOverride) but is left out of help.
	HiddenFlag bool   `json:"hiddenFlag,omitempty"`
	Doc        string `json:"doc,omitempty"`
}

// Needed reports whether the person must give the argument: the schema
// requires it and nothing else covers it (no default, no value or
// resolver that fills it). Help, describe and llms.txt mark only these
// "required"; a required argument with a default is sent with it.
func (a *Arg) Needed() bool {
	return a.Required && a.Default == nil && a.Source == nil
}

// ArgSource says where a flag-less argument gets its value.
type ArgSource struct {
	Value   string `json:"value,omitempty"`
	Resolve string `json:"resolve,omitempty"`
}

// PagingSpec is how a command is paged: which arguments carry the page
// size and position, and jq paths into the answer. A hook hands one to
// Model.Page and the runner reads the finished one.
//
// With a Style alone (and Max), Model.Page finds the parts by that style's
// names (List.Paging); naming any part (Limit, Cursor, Offset, Page, Next,
// HasNext, TotalPages, Items) states them all instead.
type PagingSpec struct {
	Style  string `json:"style"`
	Limit  string `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Offset string `json:"offset,omitempty"`
	// Page is the argument that takes the page number (style page).
	Page string `json:"page,omitempty"`
	Next string `json:"next,omitempty"`
	// HasNext is a jq path to a boolean that says another page follows.
	HasNext string `json:"hasNext,omitempty"`
	// TotalPages is a jq path to the number of pages (style page).
	TotalPages string `json:"totalPages,omitempty"`
	// Start is the number of the first page (style page); nil means
	// DefaultPageStart. A pointer, because an API may count from 0.
	Start *int   `json:"start,omitempty"`
	Items string `json:"items"`
	// Max is the largest page the server allows (0: no known limit).
	Max int `json:"max,omitempty"`
}

// NamesParts reports whether the spec names any part of the paging (else
// Model.Page finds the parts by the style's names).
func (p *PagingSpec) NamesParts() bool {
	return p.Limit != "" || p.Cursor != "" || p.Offset != "" || p.Page != "" || p.Next != "" || p.HasNext != "" || p.TotalPages != "" || p.Items != ""
}

// FirstPage is the number of the first page (style page).
func (p *PagingSpec) FirstPage() int {
	if p.Start == nil {
		return DefaultPageStart
	}
	return *p.Start
}

// Command returns the entry with the given name, or nil.
func (l *List) Command(name string) *Command {
	for _, c := range l.Commands {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Arg returns the command's argument with the given name (a GraphQL
// argument, or a flattened input field such as "input.title"), or nil.
// The whole-object flag of an input argument is not returned.
func (c *Command) Arg(name string) *Arg {
	for _, a := range c.Args {
		if a.Name == name && a.Kind != ArgObject {
			return a
		}
	}
	return nil
}
