// Package commandspec holds the command list shared by the command
// generator (package commandgen) and the runner (module gqlkit-commands):
// the settings and commands the generated Go code builds and hands to
// commands.Mount. FillList sets every default, so a list always carries
// every setting the runner needs; ValidateList checks the closed sets.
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

// Command returns the entry with the given name, or nil.
func (l *List) Command(name string) *Command {
	for _, c := range l.Commands {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// ListBinding is a resolver in the list, keyed by its name (the argument
// name it fills, or "<field>.<arg>" for a per-command one).
type ListBinding struct {
	Resolve *Resolve `json:"resolve"`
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
	// SelectSecrets are the secret fields (Secrets.Fields entries) that
	// --select could ask for, at any depth of the answer's type.
	SelectSecrets []string    `json:"selectSecrets,omitempty"`
	Paging        *PagingSpec `json:"paging,omitempty"`
	// NoFlags are translation flags (by their default names:
	// commandspec.FlagJQ, FlagDryRun...) the runner does not add to this
	// command, beside the ones that do not fit it.
	NoFlags []string `json:"noFlags,omitempty"`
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

// Whole returns the whole-object flag of the input-object argument name
// (kind ArgObject: --input-json), or nil. A hook marks the whole object
// secret with c.Whole("input").Secret = true.
func (c *Command) Whole(name string) *Arg {
	for _, a := range c.Args {
		if a.Name == name && a.Kind == ArgObject {
			return a
		}
	}
	return nil
}

// SelectionText is the text of Document that --select replaces:
// "{ " + SelectPlaceholder + " }". A Document a hook writes must contain it
// (ValidateList checks), or --select would change nothing.
func (c *Command) SelectionText() string { return "{ " + c.SelectPlaceholder + " }" }

// CustomSpec is the custom part of a command entry.
type CustomSpec struct {
	Mode        string                 `json:"mode"`
	Passthrough bool                   `json:"passthrough,omitempty"`
	Positional  []string               `json:"positional,omitempty"`
	Flags       map[string]*CustomFlag `json:"flags,omitempty"`
}

// CustomFlag is one declared flag of a custom command, for help and
// describe.
type CustomFlag struct {
	Type  string `json:"type"`
	Doc   string `json:"doc,omitempty"`
	Short string `json:"short,omitempty"`
}

// Arg is one argument of a command: a GraphQL argument, one flattened
// field of an input-object argument, or the whole object as JSON.
type Arg struct {
	Name  string `json:"name"`
	Var   string `json:"var"`
	Field string `json:"field,omitempty"`
	Type  string `json:"type"`
	Kind  string `json:"kind"`
	List  bool   `json:"list,omitempty"`
	// Required is the schema's: the argument must be sent. On a
	// whole-object flag (ArgObject) it means the object must be sent, by
	// this flag or its field flags; the generator sets it only when no
	// required field flag already makes that so.
	Required bool `json:"required,omitempty"`
	// Needs are the required fields of an input-object argument (dotted,
	// from the argument: "parts", "owner.name") that no flag of their own
	// gives: objects, lists of objects, fields deeper than
	// Config.InputObjects.Flatten. Only the JSON of this argument's flag
	// gives them; the runner refuses a call that sends the object without
	// one (exit 2), and help, describe and llms.txt name them.
	Needs []string `json:"needs,omitempty"`
	// Default is a plain JSON value: string, float64, bool, []any,
	// map[string]any, or int64 for a whole number a float64 would round.
	Default any `json:"default,omitempty"`
	// SendDefault makes the runner send Default when the argument is not
	// given. The generator sets it on every default a hook changed; a
	// schema default is shown only, since the server applies it.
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
	// HiddenFlag keeps the flag of a resolved argument but leaves it out
	// of help.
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
	// When is a jq expression over the request's variables; the question
	// is asked only when it is truthy.
	When string `json:"when,omitempty"`
	// If is When as a Go function over the request's variables (the
	// argument names as keys): the question is asked only when it returns
	// true. It wins over When. It must be a top-level function of an
	// importable package: the generator writes a reference to it.
	If ConfirmFunc `json:"-"`
}

// ConfirmFunc decides from a command's variables whether to ask.
type ConfirmFunc func(vars map[string]any) bool

// CommandOutput is how one command prints its answer.
type CommandOutput struct {
	Default    string `json:"default,omitempty"`
	FormatFlag string `json:"formatFlag,omitempty"`
	// FormatShort is a one-letter alias of FormatFlag ("f" gives -f).
	FormatShort string   `json:"formatShort,omitempty"`
	Formats     []string `json:"formats,omitempty"`
	// Define holds formats for this command only; they win over
	// List.Output.Formats and the built-ins of the same name (an export whose
	// "json" is one object of its values, while every other command keeps
	// plain json).
	Define  map[string]*Format `json:"define,omitempty"`
	Columns []Column           `json:"columns,omitempty"`
	From    string             `json:"from,omitempty"`
}
