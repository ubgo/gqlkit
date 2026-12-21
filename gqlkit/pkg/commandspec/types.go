// Package commandspec holds the command list shared by the command
// generator (package commandgen) and the runner (module gqlkit-commands):
// the settings and commands the generated Go code builds and hands to
// commands.Mount. FillList sets every default, so a list always carries
// every setting the runner needs; ValidateList checks the closed sets.
package commandspec

import "strings"

// App is List.App: the name and one-line summary describe and
// llms.txt show. The app itself (its root command, flags, sign-in and how
// it sends requests) is the program's own; the runner only mounts the
// generated commands on it.
type App struct {
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
}

// Value is one entry of List.Values: a named setting shared by many commands. It is
// taken from its flag, else from the app (Options.Value: its own config,
// env vars, a project file), else its default, else its fallback lookup.
type Value struct {
	// Flag: nil means kebab-case of the name; "" means no flag.
	Flag     *string   `json:"flag,omitempty"`
	Short    string    `json:"short,omitempty"`
	Default  *string   `json:"default,omitempty"`
	Fallback *Fallback `json:"fallback,omitempty"`
	Doc      string    `json:"doc,omitempty"`
}

// Fallback is a query run when nothing else gave a value.
type Fallback struct {
	Query string `json:"query"`
	Pick  string `json:"pick"`
}

// Resolve is a lookup that turns values into an argument (an id from slugs).
type Resolve struct {
	Uses     []string `json:"uses"`
	Query    string   `json:"query"`
	Pick     string   `json:"pick"`
	NotFound string   `json:"notFound,omitempty"`
	Cache    string   `json:"cache,omitempty"`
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
	// output.formats and the built-ins of the same name (an export whose
	// "json" is one object of its values, while every other command keeps
	// plain json).
	Define  map[string]*Format `json:"define,omitempty"`
	Columns []Column           `json:"columns,omitempty"`
	From    string             `json:"from,omitempty"`
}

// Column is one table column: a title and either a jq path into each item
// (ColumnFromPath builds one from a field name) or a Go function that
// computes the cell from the item.
type Column struct {
	Title string `json:"title"`
	Path  string `json:"path,omitempty"`
	// Func computes the cell from the item (the row as plain JSON values:
	// objects are map[string]any, numbers float64). It wins over Path. It
	// must be a top-level function of an importable package: the
	// generator writes a reference to it into the command list.
	Func  ColumnFunc `json:"-"`
	Width int        `json:"width,omitempty"`
}

// ColumnFunc computes one table cell from a row.
type ColumnFunc func(row map[string]any) string

// Columns builds columns from field names or jq paths (ColumnFromPath each).
func Columns(paths ...string) []Column {
	out := make([]Column, len(paths))
	for i, p := range paths {
		out[i] = ColumnFromPath(p)
	}
	return out
}

// ColumnFromFunc builds a computed column.
func ColumnFromFunc(title string, f ColumnFunc) Column {
	return Column{Title: title, Func: f}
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

// PagingOverride is what a hook hands Model.Page to page a command.
//
// With a style alone (and max) the parts are found by that style's names
// (List.Paging); naming any part (limit, cursor, offset, page, next,
// hasNext, totalPages, items) states them all instead.
type PagingOverride struct {
	Style  string `json:"style,omitempty"`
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
	// Start is the number of the first page (style page; default 1).
	Start *int   `json:"start,omitempty"`
	Items string `json:"items,omitempty"`
	Max   int    `json:"max,omitempty"`
}

// NamesParts reports whether the override names any part of the paging
// (else the parts are found by the style's names).
func (p *PagingOverride) NamesParts() bool {
	return p.Limit != "" || p.Cursor != "" || p.Offset != "" || p.Page != "" || p.Next != "" || p.HasNext != "" || p.TotalPages != "" || p.Items != ""
}

// Flags is List.Flags: how arguments become flags.
type Flags struct {
	Case         string       `json:"case,omitempty"`
	InputObjects InputObjects `json:"inputObjects"`
	Lists        Lists        `json:"lists"`
	Enums        Enums        `json:"enums"`
	Time         TimeFlags    `json:"time"`
	FileRef      *string      `json:"fileRef,omitempty"`
}

// InputObjects is List.Flags.InputObjects.
type InputObjects struct {
	Flatten   *int   `json:"flatten,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	WholeFlag string `json:"wholeFlag,omitempty"`
}

// Lists is List.Flags.Lists.
type Lists struct {
	Repeat *bool  `json:"repeat,omitempty"`
	Comma  string `json:"comma,omitempty"`
}

// Enums is List.Flags.Enums.
type Enums struct {
	CaseInsensitive *bool `json:"caseInsensitive,omitempty"`
}

// TimeFlags is List.Flags.Time.
type TimeFlags struct {
	Relative *bool `json:"relative,omitempty"`
}

// Output is List.Output: formats and how answers print.
type Output struct {
	Default    OutputDefault      `json:"default"`
	Pretty     string             `json:"pretty,omitempty"`
	Unwrap     *bool              `json:"unwrap,omitempty"`
	ListStream *bool              `json:"listStream,omitempty"`
	Table      TableConfig        `json:"table"`
	Formats    map[string]*Format `json:"formats,omitempty"`
	YAML       *bool              `json:"yaml,omitempty"`
}

// OutputDefault is List.Output.Default.
type OutputDefault struct {
	TTY  string `json:"tty,omitempty"`
	Pipe string `json:"pipe,omitempty"`
}

// TableConfig is List.Output.Table.
type TableConfig struct {
	MaxColumns int    `json:"maxColumns,omitempty"`
	Time       string `json:"time,omitempty"`
}

// Format is one entry of List.Output.Formats: a named output format.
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

// Secrets is List.Secrets: which answer fields are masked.
type Secrets struct {
	Fields []string `json:"fields"`
	Mask   string   `json:"mask,omitempty"`
	// When makes a secret field conditional, keyed like Fields
	// ("RevealedValue.value"): the value is the name of a Boolean field of
	// the same object ("secret"), and the field is masked only where that
	// field is true or missing. A row whose flag is false prints as it is.
	When map[string]string `json:"when,omitempty"`
}

// Paging is List.Paging: page size, the stop and the parts each style reads.
type Paging struct {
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

// Errors is List.Errors: how errors map to exit codes.
type Errors struct {
	CodePath string            `json:"codePath,omitempty"`
	Exact    map[string]int    `json:"exact,omitempty"`
	Prefix   map[string]int    `json:"prefix,omitempty"`
	Segment  map[string]int    `json:"segment,omitempty"`
	HTTP     map[string]int    `json:"http,omitempty"`
	Exits    map[string]string `json:"exits,omitempty"`
	Messages map[string]string `json:"messages,omitempty"`
}

// CustomFlag is one declared flag of a custom command, for help and
// describe.
type CustomFlag struct {
	Type  string `json:"type"`
	Doc   string `json:"doc,omitempty"`
	Short string `json:"short,omitempty"`
}

// Hooks is List.Hooks: which registered hooks run on which commands.
type Hooks struct {
	Before []HookRef `json:"before"`
	After  []HookRef `json:"after"`
}

// HookRef switches a named hook on for command-name globs ("!" excludes).
type HookRef struct {
	Hook     string   `json:"hook"`
	Commands []string `json:"commands"`
}

// Agents is List.Agents: describe, llms.txt and the raw api command.
type Agents struct {
	Describe *bool   `json:"describe,omitempty"`
	LlmsTxt  *string `json:"llmsTxt,omitempty"`
	RawAPI   *bool   `json:"rawApi,omitempty"`
}
