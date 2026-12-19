package commandspec

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// List is commands.gen.json: the run-time settings (every default filled)
// and one entry per command. An app embeds it and hands it to the runner.
type List struct {
	Format      int                     `json:"format"`
	Generator   string                  `json:"generator"`
	SchemaHash  string                  `json:"schemaHash"`
	ConfigHash  string                  `json:"configHash"`
	App         App                     `json:"app"`
	Server      Server                  `json:"server"`
	Auth        Auth                    `json:"auth"`
	Profiles    Profiles                `json:"profiles"`
	ProjectFile ProjectFile             `json:"projectFile"`
	Values      map[string]*Value       `json:"values"`
	Arguments   map[string]*ListBinding `json:"arguments"`
	Flags       Flags                   `json:"flags"`
	Output      Output                  `json:"output"`
	Secrets     Secrets                 `json:"secrets"`
	Paging      Paging                  `json:"paging"`
	Errors      Errors                  `json:"errors"`
	Hooks       Hooks                   `json:"hooks"`
	Agents      Agents                  `json:"agents"`
	Groups      map[string][]string     `json:"groups,omitempty"`
	// ListVerb is naming.queryList when it is not "list": the verb a bare
	// group command runs.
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
	Paging            *PagingSpec    `json:"paging,omitempty"`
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
	// SendDefault is true when Default comes from the config: the runner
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

// ArgSource says where a flag-less argument gets its value.
type ArgSource struct {
	Value   string `json:"value,omitempty"`
	Resolve string `json:"resolve,omitempty"`
}

// PagingSpec is a command's resolved paging: which arguments carry the page
// size and position, and jq paths into the answer.
type PagingSpec struct {
	Style   string `json:"style"`
	Limit   string `json:"limit,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
	Offset  string `json:"offset,omitempty"`
	Next    string `json:"next,omitempty"`
	HasNext string `json:"hasNext,omitempty"`
	Items   string `json:"items"`
	Max     int    `json:"max,omitempty"`
}

// ParseList decodes a command list and checks its format version.
func ParseList(b []byte) (*List, error) {
	var l List
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&l); err != nil {
		return nil, fmt.Errorf("command list: %w", err)
	}
	if l.Format == 0 {
		return nil, fmt.Errorf("command list: no format version")
	}
	if l.Format > FormatVersion {
		return nil, fmt.Errorf("command list: format %d is newer than this runner knows (%d); update the runner", l.Format, FormatVersion)
	}
	return &l, nil
}

// Encode writes a list pretty-printed with sorted map keys and a trailing
// newline, so changes are small, reviewable diffs.
func (l *List) Encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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
