package commandspec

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
// Only the flag's text may name a file or stdin, for an argument that takes
// one; any other source gives the value itself.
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

// Flags is List.Flags: how arguments become flags.
type Flags struct {
	Lists   Lists     `json:"lists"`
	Enums   Enums     `json:"enums"`
	Time    TimeFlags `json:"time"`
	FileRef *string   `json:"fileRef,omitempty"`
}

// Lists is List.Flags.Lists.
type Lists struct {
	Comma string `json:"comma,omitempty"`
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
//
// Columns of a go format are the fields its renderer reads of each row, by
// path (Columns("key", "secret")): an answer without one is refused, before
// the request where the document says so, as for the other kinds.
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
	// AlwaysMask is computed by the generator: the field names whose
	// condition cannot be read from an answer alone, because another
	// secret field of that name has no such condition while its type has a
	// field called like it. Selections written by hand mask them always.
	AlwaysMask []string `json:"alwaysMask,omitempty"`
	// Types is computed by the generator: by object, interface and field,
	// the secret fields, the public ones with the name of a secret one, and
	// the fields that lead on to either. --select masks by it, so a public
	// value prints as it does without --select.
	Types map[string]map[string]SecretField `json:"types,omitempty"`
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

// Hooks is List.Hooks: which registered hooks run on which commands.
type Hooks struct {
	Before []HookRef `json:"before"`
	After  []HookRef `json:"after"`
}

// HookRef switches a named hook on for command-name globs ("!" excludes).
// A lookup's request goes by LookupCommand or ResolveCommand and its key.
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
