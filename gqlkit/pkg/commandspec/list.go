package commandspec

import (
	"maps"
	"slices"
	"strings"
)

// List is what hooks change: the list-wide settings and the commands.
type List struct {
	App     App
	Flags   Flags
	Output  Output
	Secrets Secrets
	Paging  Paging
	Errors  Errors
	Agents  Agents
	// Groups are the other names of a group, by its path ("var": {"vars"}).
	Groups map[string][]string
	// GroupSummaries is a group's line in help, describe and llms.txt, by
	// path; a group without one says "Commands for <word>".
	GroupSummaries map[string]string
	// ListVerb is the verb a bare group runs ("projects" is "projects
	// list"); "" is DefaultQueryList, "-" runs nothing.
	ListVerb string
	// RootFlags are the flags of the app's root command its Go code reads
	// with Ctx.RootFlag. One a person types and the run does not read is
	// refused, so a scope is never dropped without a word.
	RootFlags []string
	Commands  []*Command
}

// App is the name and the one-line summary describe and llms.txt show.
type App struct{ Name, Summary string }

// Flags is how arguments become flags.
type Flags struct{ Lists Lists }

// Lists says how the items of a list flag are given.
type Lists struct {
	// Comma is CommaEnums (the default: only a list of enum values splits at
	// commas) or CommaAll.
	Comma string
}

// Output is how every command prints.
type Output struct{ Table TableConfig }

// TableConfig is Output.Table.
type TableConfig struct {
	// MaxColumns caps the default columns; 0 is DefaultMaxColumns.
	MaxColumns int
}

// Secrets says which answer fields are masked.
type Secrets struct {
	// Fields are "Type.field".
	Fields []string
	// When makes a field conditional, keyed like Fields: the value is a
	// Boolean field of the same object, and the field is masked only where
	// that one is not false.
	When map[string]string
	// Public are the fields that have the name of a secret one and hold
	// nothing secret: "Type.field", or "*.field" for every type that Fields
	// does not name. A field of such a name in neither list fails the
	// generation.
	Public []string
	// Mask is what stands in a secret's place; "" is DefaultMask.
	Mask string
}

// Paging holds the two numbers every paged command shares.
type Paging struct {
	// PageSize is asked for with --all and --limit; 0 is DefaultPageSize.
	PageSize int
	// MaxItems stops a run without --limit; 0 is DefaultMaxItems.
	MaxItems int
}

// Errors maps an API error to an exit code. The first that matches wins:
// Exact, Segment (a part of a dotted code), Prefix (the longest), HTTP.
type Errors struct {
	Exact, Prefix, Segment map[string]int
	// HTTP is by status ("401") or HTTP5xx.
	HTTP map[string]int
	// Exits names the app's own exit codes, "64" to "113".
	Exits map[string]string
}

// Agents turns off what is written for programs; nil is on.
type Agents struct {
	// Describe is `describe`, RawAPI `api graphql`, LlmsTxt the page.
	Describe, RawAPI, LlmsTxt *bool
}

// Command is one command.
type Command struct {
	Name    string
	Aliases []string
	// Kind is KindQuery, KindMutation or KindCustom.
	Kind string
	// Field is the root field a generated command calls.
	Field string
	// Custom makes the command run the app's Go.
	Custom   *CustomSpec
	Summary  string
	Doc      string
	Examples []string
	Hidden   bool
	// Sensitive marks a command that prints secrets on purpose, in describe
	// and llms.txt, and its request (Request.Sensitive), as a secret field does.
	Sensitive bool
	Args      []*Arg
	Confirm   *Confirm
	Output    *CommandOutput
	// Secrets is SecretsMask (the default) or SecretsShow.
	Secrets string
	// NoFlags are runner flags, by their default names, this command does
	// not take.
	NoFlags []string

	// What follows is written by the generator, for hooks and tests to read.

	// Returns is the root field's type and List whether it answers a list.
	Returns string
	List    bool
	// Document is the request and Selection the fields it asks for, of one
	// item where the command is paged: set with Model.Select.
	Document, Selection string
	// Paging is set with Model.Page.
	Paging *PagingSpec
}

// Arg returns the argument of that name (a GraphQL argument or a field of
// one, "input.title"), or nil. The JSON flag of an input object is Whole's.
func (c *Command) Arg(name string) *Arg {
	return c.find(name, func(a *Arg) bool { return a.Kind != ArgObject })
}

// Whole returns the argument that takes a whole input object as JSON
// (--input-json), or nil.
func (c *Command) Whole(name string) *Arg {
	return c.find(name, func(a *Arg) bool { return a.Kind == ArgObject })
}

func (c *Command) find(name string, is func(*Arg) bool) *Arg {
	for _, a := range c.Args {
		if a != nil && a.Name == name && is(a) {
			return a
		}
	}
	return nil
}

// PositionalArgs are the arguments given as words, in order.
func (c *Command) PositionalArgs() []*Arg {
	var out []*Arg
	for _, a := range c.Args {
		if a.Positional > 0 {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(x, y *Arg) int { return x.Positional - y.Positional })
	return out
}

// Arg is one argument of a command: a GraphQL argument, a field of an input
// object, or a whole input object as JSON (Kind ArgObject).
type Arg struct {
	// Name is "id", or "input.title" for a field of the argument input. Var
	// is the argument, Field the path in it.
	Name, Var, Field string
	Type             string
	Kind             string
	List             bool
	// Required is the schema's: it must be sent (a field of an optional
	// object: never, by itself).
	Required bool
	// Default is a plain Go value. The schema's is only shown, as the server
	// applies it, and stands here once the hooks have run; one a hook sets is
	// sent, the schema's own value too.
	Default any
	// Choices are the only values taken: an enum's, or what a hook sets.
	Choices []string
	// Flag is the flag's name and Short its letter; "" is no flag.
	Flag, Short string
	// Positional is the argument's place among the words, from 1, and
	// Variadic says it takes the rest: set with Model.Positional.
	Positional int
	Variadic   bool
	// Secret is read from stdin or a prompt, never from the command line.
	Secret bool
	// SecretFields are the secret fields inside an argument given as JSON,
	// by their path in it ("value", "parts.key"; a list's items have none of
	// their own): the JSON is then taken from a file or stdin only.
	SecretFields []string
	// File makes the flag name a file whose text is sent.
	File bool
	// Bool is a switch for two values of the argument, Invert one that sends
	// the opposite.
	Bool   *BoolMap
	Invert *Invert
	Doc    string

	// Fill is set with Model.Fill, FillAll and FillWhenGiven; Set with
	// Model.Set.
	Fill *Fill
	Set  any
}

// Filled reports whether the app gives the value: Fill or Set.
func (a *Arg) Filled() bool { return a.Fill != nil || a.Set != nil }

// Fill is where the app's Go gives an argument.
type Fill struct {
	// Code names the field of the generated Code struct.
	Code string
	// WhenGiven leaves the object alone unless the person gives it.
	WhenGiven bool
	// All says Model.FillAll set it.
	All bool
}

// BoolMap makes a switch of two values: --public is PUBLIC, --public=false
// PRIVATE. Flag "" keeps the argument's own.
type BoolMap struct{ Flag, True, False string }

// Invert makes a switch that sends the opposite. Flag "" keeps the
// argument's own.
type Invert struct{ Flag string }

// Confirm asks before a command runs.
type Confirm struct {
	// Message is the question; "" names the command. A {name} in it is an
	// argument of the command or a key of With.
	Message string
	// If names the function of Code that says whether to ask, given the
	// generated struct of what is sent; "" always asks.
	If string
	// With gives words of the message from functions of Code.
	With map[string]string
	// Risky asks for more than --yes: without a terminal the command needs
	// --force beside it, and on one --yes alone does not answer the question.
	Risky bool
}

// CommandOutput is how one command prints.
type CommandOutput struct {
	// Default is the format without a flag; "" is json, or a table for a
	// list on a terminal.
	Default string
	// FormatFlag is a flag of its own for the format, FormatShort its letter.
	FormatFlag, FormatShort string
	// Formats are the formats it takes; nil is json, table, yaml and the
	// ones in Define.
	Formats []string
	// Define are formats of this command, by name.
	Define map[string]*Format
	// Columns are the table's.
	Columns []Column
	// From is where the rows are in the answer, a field path or jq.
	From string
}

// Format is one format of CommandOutput.Define.
type Format struct {
	// Kind is FormatKeyValue, FormatTemplate or FormatGo.
	Kind string
	// Style, Key and Value are of FormatKeyValue: a KV constant and two
	// field paths.
	Style, Key, Value string
	// Text is FormatTemplate's Go template; its "." is the rows.
	Text string
	// Code is FormatGo's: it names the field of the generated Code struct
	// that writes the typed rows, func(io.Writer, []WidgetListRow) error.
	Code string
}

// GroupPaths lists the groups of the visible commands, sorted.
func (l *List) GroupPaths() []string {
	seen := map[string]bool{}
	for _, c := range l.Commands {
		if c.Hidden {
			continue
		}
		for p := ParentPath(c.Name); p != ""; p = ParentPath(p) {
			seen[p] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// GroupSummary is a group's line.
func (l *List) GroupSummary(path string) string {
	if s := strings.TrimSpace(l.GroupSummaries[path]); s != "" {
		return s
	}
	return "Commands for " + path[strings.LastIndex(path, " ")+1:]
}

// ParentPath is the group a path is in, "" at the top.
func ParentPath(p string) string { return p[:max(strings.LastIndex(p, " "), 0)] }

// NamedType is the type name of a GraphQL type: "Shelf" of "[Shelf!]!".
func NamedType(typ string) string { return strings.Trim(typ, "[]!") }

// On reads a switch whose nil means on.
func On(b *bool) bool { return b == nil || *b }

// Ptr is a pointer to a value, for the settings that take one.
func Ptr[T any](v T) *T { return &v }
