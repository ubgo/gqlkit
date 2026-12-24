package commandgen

import (
	"bytes"
	"encoding/json"
)

// about is what `describe` prints and what llms.txt is written from.
type about struct {
	App         string            `json:"app"`
	Summary     string            `json:"summary,omitempty"`
	RunnerFlags []aboutRunner     `json:"runnerFlags"`
	Groups      []aboutGroup      `json:"groups"`
	Commands    []aboutCommand    `json:"commands"`
	Inputs      ordered[fields]   `json:"inputs"`
	Enums       ordered[[]string] `json:"enums"`
	ExitCodes   []aboutExit       `json:"exitCodes"`

	raw, describes bool
}

type aboutRunner struct {
	Key        string `json:"key"`
	Flag       string `json:"flag"`
	Short      string `json:"short,omitempty"`
	Doc        string `json:"doc"`
	Everywhere bool   `json:"everywhere,omitempty"`
}

type aboutGroup struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Summary string   `json:"summary"`
	Runs    string   `json:"runs,omitempty"`
}

type aboutCommand struct {
	Name        string        `json:"name"`
	Aliases     []string      `json:"aliases,omitempty"`
	Kind        string        `json:"kind"`
	Operation   string        `json:"operation,omitempty"`
	Summary     string        `json:"summary"`
	Doc         string        `json:"doc,omitempty"`
	Examples    []string      `json:"examples,omitempty"`
	Positional  []aboutWord   `json:"positional,omitempty"`
	Passthrough bool          `json:"passthrough,omitempty"`
	Flags       []aboutFlag   `json:"flags"`
	Filled      []string      `json:"filled,omitempty"`
	RunnerFlags []string      `json:"runnerFlags"`
	Confirm     *aboutConfirm `json:"confirm,omitempty"`
	Output      *aboutOutput  `json:"output,omitempty"`
	Paging      *aboutPaging  `json:"paging,omitempty"`
	Returns     string        `json:"returns,omitempty"`

	usage string
}

type aboutWord struct {
	Word     string `json:"word"`
	Flag     string `json:"flag,omitempty"`
	Arg      string `json:"arg,omitempty"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
	List     bool   `json:"list,omitempty"`

	doc, kind string
}

type defaultWhen struct {
	When    string           `json:"when"`
	Default *json.RawMessage `json:"default"`
}

type aboutFlag struct {
	Flag     string `json:"flag"`
	Short    string `json:"short,omitempty"`
	Arg      string `json:"arg,omitempty"`
	Type     string `json:"type,omitempty"`
	Kind     string `json:"kind"`
	Doc      string `json:"doc"`
	Secret   bool   `json:"secret,omitempty"`
	Required bool   `json:"required,omitempty"`
	// RequiredWhen is the object that needs this field once another one of it
	// is given.
	RequiredWhen string `json:"requiredWhen,omitempty"`
	// Stdin is the kind of the text a switch reads from stdin.
	Stdin                   string           `json:"stdin,omitempty"`
	RequiredWithoutTerminal bool             `json:"requiredWithoutTerminal,omitempty"`
	Repeat                  bool             `json:"repeat,omitempty"`
	File                    bool             `json:"file,omitempty"`
	Sends                   *ordered[any]    `json:"sends,omitempty"`
	Choices                 []string         `json:"choices,omitempty"`
	Default                 *json.RawMessage `json:"default,omitempty"`
	// DefaultWhen is the default once another field of an object is given.
	DefaultWhen []defaultWhen `json:"defaultWhen,omitempty"`

	word string
}

type aboutConfirm struct {
	Message string `json:"message"`
	Asks    string `json:"asks"`
	Risky   bool   `json:"risky,omitempty"`
}

type aboutOutput struct {
	Formats     []string `json:"formats"`
	Default     string   `json:"default,omitempty"`
	Terminal    string   `json:"terminal,omitempty"`
	FormatFlag  string   `json:"formatFlag,omitempty"`
	FormatShort string   `json:"formatShort,omitempty"`
	Columns     []string `json:"columns,omitempty"`
}

type aboutPaging struct {
	Style    string `json:"style"`
	Items    string `json:"items,omitempty"`
	PageSize int    `json:"pageSize"`
	Max      int    `json:"max,omitempty"`
	MaxItems int    `json:"maxItems"`
	// Limit is what --limit does here, where that is more than elsewhere.
	Limit string `json:"limit,omitempty"`
}

type aboutExit struct {
	Exit  int      `json:"exit"`
	Name  string   `json:"name"`
	Codes []string `json:"codes,omitempty"`
}

// fields are the fields of an input type with their GraphQL type.
type fields = ordered[string]

// ordered is a JSON object that keeps its order.
type ordered[V any] struct {
	keys   []string
	values map[string]V
}

func (o *ordered[V]) set(key string, v V) {
	if o.values == nil {
		o.values = map[string]V{}
	}
	o.keys, o.values[key] = append(o.keys, key), v
}

// MarshalJSON writes the object.
func (o ordered[V]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		v, err := plainJSON(o.values[k], "")
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(bytes.TrimSpace(v))
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// plainJSON is v as JSON without the escapes for HTML.
func plainJSON(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	err := enc.Encode(v)
	return b.Bytes(), err
}

func (a *about) json() []byte {
	b, err := plainJSON(a, "  ")
	if err != nil {
		panic("commandgen: the description has no JSON form: " + err.Error())
	}
	return b
}
