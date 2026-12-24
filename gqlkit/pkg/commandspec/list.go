// Package commandspec holds the command list shared by the command
// generator (package commandgen) and the runner (module gqlkit-commands):
// the settings and commands the generated Go code builds and hands to
// commands.Mount. FillList sets every default, so a list always carries
// every setting the runner needs; ValidateList checks the closed sets.
package commandspec

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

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
	// GroupSummaries is a group's line in help, describe and llms.txt, by
	// group path ("var": "Read and set variables"); a group without one
	// says "Commands for var".
	GroupSummaries map[string]string `json:"groupSummaries,omitempty"`
	// ListVerb is the verb a bare group command runs when it is not
	// "list".
	ListVerb string `json:"listVerb,omitempty"`
	// Inputs are the input object types the commands' arguments take, by
	// GraphQL type name, with every field: the runner checks an input
	// object's JSON (inline, a file, stdin, a Ctx.Call variable) against
	// them at every depth, before anything is sent: an unknown field, a
	// value of the wrong kind, an enum value outside its type, a required
	// field left out and null where the type takes none are exit 2.
	// The generator fills it after the hooks, from the schema; a type it
	// does not hold is checked only at the fields that have flags.
	Inputs map[string]*InputType `json:"inputs,omitempty"`
	// Types are the enums and custom scalars of the commands' documents
	// whose Kind or Choices no argument and no field of Inputs says any
	// more, since a hook changed or removed those that did, and the scalars
	// that Config.Scalars says are text (IsText). A scalar with no kind
	// there has none here: its value may be anything. The generator fills it
	// after the hooks; TypeNamed reads it.
	Types map[string]*InputField `json:"types,omitempty"`
	// Outputs are the GraphQL types of the fields the commands' documents
	// ask for, by object type and field ("Boat": {"label": "String!"}); an
	// enum they answer has no fields.
	// The generator fills it after the hooks and reads it at the next
	// generation, to say in Summary.Changes which answers changed their
	// type. The runner reads it before it sends a request, to tell a --jq
	// that no answer of those types can satisfy.
	Outputs map[string]map[string]string `json:"outputs,omitempty"`
	// AppFlags are the flag settings the list was generated for. The
	// generator writes them and reads them at the next generation, to say
	// in Summary.Changes which of the runner's flags a script knows by
	// another name; the runner does not read them (it has Options.Flags).
	AppFlags *FlagSettings `json:"appFlags,omitempty"`
	Commands []*Command    `json:"commands"`
}

// FlagSettings are an app's settings of the runner's flags, as
// commandgen.Config has them.
type FlagSettings struct {
	Flags       map[string]FlagSetting `json:"flags,omitempty"`
	ClashPrefix string                 `json:"clashPrefix,omitempty"`
}

// InputType is one input object type of List.Inputs: its fields in the
// schema's order.
type InputType struct {
	Fields []*InputField `json:"fields"`
}

// InputField is one field of an input object type: its GraphQL type
// ("String!", "[ShelfInput!]"), how a value of it is read (an argument's
// Kind; ArgObject for an input object, whose type List.Inputs holds), an
// enum's values, and whether the schema gives it a default (a required
// field with one may be left out).
type InputField struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Kind    string   `json:"kind"`
	Choices []string `json:"choices,omitempty"`
	// HasDefault says the schema gives the field a default, and Default is
	// it, a plain JSON value (nil for null): the server applies it wherever
	// the object is sent without the field, and a confirmation's condition
	// reads it there.
	HasDefault bool `json:"hasDefault,omitempty"`
	Default    any  `json:"default,omitempty"`
}

// Needed reports whether an input object must hold the field: its type is
// non-null and it has no default.
func (f *InputField) Needed() bool { return strings.HasSuffix(f.Type, "!") && !f.HasDefault }

// Field is the field of the type with the given name, or nil.
func (t *InputType) Field(name string) *InputField {
	for _, f := range t.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// fieldAt is the input field at a dotted path of the input object type typ,
// nil where List.Inputs does not say.
func (l *List) fieldAt(typ, path string) *InputField {
	var f *InputField
	for _, name := range strings.Split(path, ".") {
		t := l.Inputs[NamedType(typ)]
		if t == nil {
			return nil
		}
		if f = t.Field(name); f == nil {
			return nil
		}
		typ = f.Type
	}
	return f
}

// unflagged is the input object argument and the path in it that name, a
// field's path with or without the argument ("spec.ports", "ports"), means
// for a field the command has no flag for; "" when it means none.
func (l *List) unflagged(c *Command, name string) (arg, field string) {
	for _, a := range c.Args {
		if a.Kind != ArgObject || a.Field != "" {
			continue
		}
		if path := strings.TrimPrefix(name, a.Var+"."); l.fieldAt(a.Type, path) != nil {
			return a.Var, path
		}
	}
	return "", ""
}

// NamedType is the type name of a GraphQL type: "ShelfInput" of
// "[ShelfInput!]!".
func NamedType(typ string) string { return strings.Trim(typ, "[]!") }

// Command returns the entry with the given name, or nil.
func (l *List) Command(name string) *Command {
	for _, c := range l.Commands {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// GroupPaths lists the groups of the list's visible commands ("var",
// "org member"), sorted. A group of only hidden commands is hidden, so it
// is not listed.
func (l *List) GroupPaths() []string {
	seen := map[string]bool{}
	for _, c := range l.Commands {
		if c == nil || c.Hidden {
			continue
		}
		words := strings.Fields(c.Name)
		for i := 1; i < len(words); i++ {
			seen[strings.Join(words[:i], " ")] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// GroupSummary is a group's line: its GroupSummaries entry, or "Commands
// for <word>".
func (l *List) GroupSummary(path string) string {
	if s := strings.TrimSpace(l.GroupSummaries[path]); s != "" {
		return s
	}
	return "Commands for " + path[strings.LastIndex(path, " ")+1:]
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
	SelectSecrets []string `json:"selectSecrets,omitempty"`
	// Answer says what the fields of Document's answer hold, below the root
	// field (whose type is Returns). nil: not known, not checked (a root
	// field with no selection, a list generated before this field). Go code
	// that changes Document at run time sets it nil.
	Answer *AnswerTypes `json:"answer,omitempty"`
	Paging *PagingSpec  `json:"paging,omitempty"`
	// NoFlags are translation flags (by their default names:
	// commandspec.FlagJQ, FlagDryRun...) the runner does not add to this
	// command, beside the ones that do not fit it.
	NoFlags []string `json:"noFlags,omitempty"`
}

// AnswerTypes names the fields of a command's selection that are not what
// a selection says alone (a field with a selection is one object, one
// without is one plain value), so the runner can refuse an answer of
// another shape. A path is the response keys below the root field.
type AnswerTypes struct {
	// Lists are the list fields, with [] for each level: "tags[]",
	// "team.keys[]", "grid[][]".
	Lists []string `json:"lists,omitempty"`
	// Any are the fields of a custom scalar, which may hold anything:
	// "meta", and "metas" (in Lists too) for a list of them.
	Any []string `json:"any,omitempty"`
	// Scalars are the number and boolean fields, by their GraphQL type
	// (Int, Float, Boolean), and ScalarEnum under "" for a root field that
	// is an enum value. Any other plain field is a text, an ID or an enum
	// value. A list of them is in Lists too.
	Scalars map[string]string `json:"scalars,omitempty"`
}

// ScalarEnum is an enum value in AnswerTypes.Scalars.
const ScalarEnum = "Enum"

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

// maxArgsNamed caps the argument names NoArg lists; the rest are counted.
const maxArgsNamed = 10

// NoArg is the text of a hook helper or setting that names an argument
// the command does not have (renamed in the schema, say): "no argument
// id; the command has widgetId, verbose", the names Arg finds, in order.
func (c *Command) NoArg(name string) string {
	var names []string
	for _, a := range c.Args {
		if a.Kind != ArgObject {
			names = append(names, a.Name)
		}
	}
	if len(names) == 0 {
		return "no argument " + name + "; the command has no arguments"
	}
	more := ""
	if len(names) > maxArgsNamed {
		more = fmt.Sprintf(" and %d more", len(names)-maxArgsNamed)
		names = names[:maxArgsNamed]
	}
	return "no argument " + name + "; the command has " + strings.Join(names, ", ") + more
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
	Mode        string `json:"mode"`
	Passthrough bool   `json:"passthrough,omitempty"`
	// Positional names the words a new command (ModeAdd) takes, in order.
	// More words than it names are a usage error (exit 2) unless MoreArgs
	// or Passthrough is set.
	Positional []string `json:"positional,omitempty"`
	// MoreArgs lets a new command take any number of words after its
	// Positional ones (a list of ids, of files).
	MoreArgs bool                   `json:"moreArgs,omitempty"`
	Flags    map[string]*CustomFlag `json:"flags,omitempty"`
}

// CustomFlag is one declared flag of a custom command: the runner mounts
// it, checks it before the handler runs, and help, describe and llms.txt
// show it.
type CustomFlag struct {
	// Type is one of CustomFlagValues; a CustomFlagList value is split at
	// commas as List.Flags.Lists.Comma says (CommaEnums: when it has
	// Choices).
	Type  string `json:"type"`
	Doc   string `json:"doc,omitempty"`
	Short string `json:"short,omitempty"`
	// Required refuses a run without the flag (exit 2).
	Required bool `json:"required,omitempty"`
	// Choices are the values a string or strings flag takes; any other is
	// a usage error, and shell completion offers them.
	Choices []string `json:"choices,omitempty"`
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
	// Needs are the required fields of an input-object argument (or a list
	// of them) that no flag of their own gives, as paths from the argument,
	// dotted, with [] for each list level ("parts", "owner.name",
	// "phones[].number", "[].sku" in each item of a list argument):
	// objects, lists of objects, fields deeper than
	// Config.InputObjects.Flatten, fields of list items and of optional
	// objects. Help, describe and llms.txt name them. The runner checks
	// every required field against List.Inputs, wherever its parent is
	// sent, and refuses a call that lacks one (exit 2).
	Needs []string `json:"needs,omitempty"`
	// Items says how the innermost value of a list of lists is read (its
	// GraphQL type without the lists, Kind and Choices), where that is not
	// an input object: each use of the flag gives one inner list as JSON,
	// so Kind is json and does not say it. The generator fills it on an
	// argument and on a field of an input object alike.
	Items *InputField `json:"items,omitempty"`
	// Default is a plain JSON value: string, float64, bool, []any,
	// map[string]any, or int64 for a whole number a float64 would round.
	Default any `json:"default,omitempty"`
	// SendDefault makes the runner send Default when the argument is not
	// given, read as the flag's text would be: an age ("7d") at each run,
	// an enum in any case. The generator sets it on every default a hook
	// changed; a schema default is shown only, since the server applies
	// it. One the flag would refuse is refused by ValidateList. The
	// generator has read a hook's texts already: a JSON argument's is the
	// JSON value it spells, and a text here is that text.
	SendDefault bool `json:"sendDefault,omitempty"`
	// Choices are the only values the argument takes: an enum's values, or
	// what a hook sets on a text, number, time or date argument.
	Choices []string `json:"choices,omitempty"`
	Flag    string   `json:"flag,omitempty"`
	// FlagYields says Flag is only the second way in of a positional
	// argument, under the name the generator gave it: where the command,
	// the runner or the app has another flag of that name, the argument has
	// no flag and is given by its word alone (YieldFlags). The generator
	// sets it after the hooks; a name a hook gave yields to nothing.
	FlagYields bool       `json:"flagYields,omitempty"`
	Short      string     `json:"short,omitempty"`
	Positional int        `json:"positional,omitempty"`
	Variadic   bool       `json:"variadic,omitempty"`
	Secret     bool       `json:"secret,omitempty"`
	File       bool       `json:"file,omitempty"`
	Bool       *BoolMap   `json:"bool,omitempty"`
	Invert     *Invert    `json:"invert,omitempty"`
	Source     *ArgSource `json:"source,omitempty"`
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

// Confirm asks before a command runs. An added command (ModeAdd) has no
// request to read, so it takes only Message, asked before its handler.
type Confirm struct {
	Message string `json:"message,omitempty"`
	// When is a jq expression over the request's variables: the question is
	// asked when any of its results is true as jq says it (neither false
	// nor null), so `.roles[] == "owner"` asks when one role is owner. No
	// result is no; one that fails refuses the run (exit 1). A variable, an
	// input field or a field of a list's item left out is there with its
	// default, as the server acts on it.
	When string `json:"when,omitempty"`
	// If is When as a Go function over the request's variables (the
	// argument names as keys): the question is asked only when it returns
	// true. It wins over When. It must be a top-level function of an
	// importable package: the generator writes a reference to it.
	If ConfirmFunc `json:"-"`
	// Match names an argument (Arg.Name) whose value the person types
	// back to confirm, for a change risky enough that a plain yes is not
	// enough. --yes does not skip it: without a terminal the run needs
	// --confirm with the same value (FlagConfirm), else exit 10; another
	// --confirm value is exit 10 also when the condition does not ask. What
	// is typed is read as the argument's flag is (prod is PROD), and an
	// argument left out has its default to type back. The
	// argument is a string, int or enum, not secret, not a list and not
	// read from a file.
	Match string `json:"match,omitempty"`
}

// Placeholder is a {name} in a message: Confirm.Message, a lookup's
// NotFound.
var Placeholder = regexp.MustCompile(`\{[A-Za-z0-9_:.-]+\}`)

// ConfirmNames are the names Confirm.Message may hold as {name}, each with
// the one argument whose value it shows, or nil for a value of the list: an
// argument's name (Arg.Name, a field's in full: ticket.id) or variable
// (Arg.Var), else an input-object field's path in its object (Arg.Field:
// id), else a value. A path that fields of two objects have, or a field
// and a value of the command that does not fill it, is in twice instead,
// with what it may be. The question shows the value sent, else the schema
// default, else NoValue.
func ConfirmNames(l *List, c *Command) (names map[string]*Arg, twice map[string][]string) {
	names, twice = map[string]*Arg{}, map[string][]string{}
	add := func(name string, a *Arg) {
		if names[name] == nil {
			names[name] = a
		}
	}
	for _, a := range c.Args {
		add(a.Name, a)
	}
	for _, a := range c.Args {
		if a.Field == "" {
			add(a.Var, a)
		}
	}
	fields := map[string]*Arg{}
	for _, a := range c.Args {
		if a.Field == "" || names[a.Field] != nil {
			continue
		}
		if was := fields[a.Field]; was == nil {
			fields[a.Field] = a
		} else if was.Var != a.Var {
			if twice[a.Field] == nil {
				twice[a.Field] = []string{was.Name}
			}
			twice[a.Field] = append(twice[a.Field], a.Name)
		}
	}
	for path, a := range fields {
		if slices.Contains(c.Values, path) && (a.Source == nil || a.Source.Value != path) {
			if twice[path] == nil {
				twice[path] = []string{a.Name}
			}
			twice[path] = append(twice[path], "the value "+path)
		}
		if twice[path] == nil {
			names[path] = a
		}
	}
	for v := range l.Values {
		if _, ok := names[v]; !ok && twice[v] == nil {
			names[v] = nil
		}
	}
	return names, twice
}

// NoValue is what a confirmation question shows for a placeholder whose
// argument or value is not given and has no default.
const NoValue = "(none)"

// MatchLabel is how a confirmation with Match names its argument to the
// person: "ID (or --id)" for a positional with a flag, "ID" for a
// positional, "--id" for a flag, else its name.
func MatchLabel(a *Arg) string {
	switch {
	case a.Positional > 0 && a.Flag != "":
		return EnvName(a.Name) + " (or --" + a.Flag + ")"
	case a.Positional > 0:
		return EnvName(a.Name)
	case a.Flag != "":
		return "--" + a.Flag
	}
	return a.Name
}

// PageSizeArg is the page-size argument the runner's --limit fills
// (Arg.Global), or nil.
func (c *Command) PageSizeArg() *Arg {
	for _, a := range c.Args {
		if a.Global == FlagLimit {
			return a
		}
	}
	return nil
}

// PageSizeHelp is the help of the runner's --limit where it fills a paged
// command's page-size argument (PageSizeArg): one flag, the page size and
// the stop, with the argument's name, default and own text, in help,
// describe and llms.txt alike.
func PageSizeHelp(l *List, c *Command, a *Arg) string {
	return pageSizeNote(l, c, a) + docSuffix(a.Doc)
}

// pageSizeNote is PageSizeHelp without the argument's own text.
func pageSizeNote(l *List, c *Command, a *Arg) string {
	s := "page size and stop: API argument " + a.Name
	if text := DefaultText(LeftOut(l, c, a)); text != "" {
		s += ", " + text
	}
	return s
}

// MatchArg is the argument a confirmation with Match asks to be typed
// back, or nil.
func (c *Command) MatchArg() *Arg {
	if c.Confirm == nil || c.Confirm.Match == "" {
		return nil
	}
	for _, a := range c.Args {
		if a.Name == c.Confirm.Match {
			return a
		}
	}
	return nil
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
