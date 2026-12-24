package commandgen

import (
	"bytes"
	"encoding/json"
)

// about is what `describe` prints and what llms.txt is written from. A field
// that is not exported is for llms.txt alone.
type about struct {
	App       string             `json:"app"`
	Summary   string             `json:"summary"`
	Flags     []aboutListed      `json:"flags"`
	Groups    []aboutGroup       `json:"groups"`
	Commands  []aboutCommand     `json:"commands"`
	Inputs    *ordered[fields]   `json:"inputs,omitempty"`
	Enums     *ordered[[]string] `json:"enums,omitempty"`
	ExitCodes ordered[string]    `json:"exitCodes"`
	SubCodes  ordered[[]string]  `json:"subCodes"`

	runner         map[string]aboutRunner
	raw, describes bool
}

// aboutListed is a runner flag of the app, and aboutRunner one on a command.
type aboutListed struct {
	Flag string `json:"flag"`
	Doc  string `json:"doc"`
}

type aboutRunner struct {
	Key   string `json:"key"`
	Flag  string `json:"flag"`
	Short string `json:"short,omitempty"`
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
	Custom      *aboutCustom  `json:"custom,omitempty"`
	Operation   string        `json:"operation,omitempty"`
	Hidden      bool          `json:"hidden,omitempty"`
	Summary     string        `json:"summary"`
	Doc         string        `json:"doc,omitempty"`
	Examples    []string      `json:"examples,omitempty"`
	Positional  []string      `json:"positional,omitempty"`
	Flags       []aboutFlag   `json:"flags"`
	Filled      []string      `json:"filled,omitempty"`
	RunnerFlags []aboutRunner `json:"runnerFlags"`
	Confirm     *aboutConfirm `json:"confirm"`
	Output      *aboutOutput  `json:"output,omitempty"`
	Paging      *aboutPaging  `json:"paging,omitempty"`
	Returns     string        `json:"returns,omitempty"`

	usage string
	words []aboutWord
}

// aboutCustom says that a command runs the app's Go.
type aboutCustom struct {
	Mode        string `json:"mode"`
	Passthrough bool   `json:"passthrough,omitempty"`
}

// aboutWord is a word without a flag, for llms.txt.
type aboutWord struct {
	word, doc, kind string
	list            bool
}

type defaultWhen struct {
	When    string           `json:"when"`
	Default *json.RawMessage `json:"default"`
}

// aboutItems is what a list of lists holds in the end.
type aboutItems struct {
	Type    string   `json:"type"`
	Kind    string   `json:"kind"`
	Choices []string `json:"choices,omitempty"`
}

type aboutFlag struct {
	Flag      string           `json:"flag"`
	Short     string           `json:"short,omitempty"`
	Arg       string           `json:"arg,omitempty"`
	Type      string           `json:"type,omitempty"`
	Kind      string           `json:"kind"`
	ValueKind string           `json:"valueKind,omitempty"`
	List      bool             `json:"list,omitempty"`
	Required  bool             `json:"required,omitempty"`
	Asked     bool             `json:"requiredWithoutTerminal,omitempty"`
	ListForm  string           `json:"listForm,omitempty"`
	Choices   []string         `json:"choices,omitempty"`
	Items     *aboutItems      `json:"items,omitempty"`
	File      bool             `json:"file,omitempty"`
	FalseForm string           `json:"falseForm,omitempty"`
	Sends     *ordered[any]    `json:"sends,omitempty"`
	Default   *json.RawMessage `json:"default,omitempty"`
	// DefaultWhen is the default once another field of an object is given.
	DefaultWhen []defaultWhen `json:"defaultWhen,omitempty"`
	Secret      bool          `json:"secret,omitempty"`
	Doc         string        `json:"doc,omitempty"`
	Positional  int           `json:"positional,omitempty"`

	word string
	// runner says that a flag of the runner gives it, which llms.txt names
	// elsewhere.
	runner bool
}

type aboutConfirm struct {
	Message string `json:"message"`
	Asks    string `json:"asks"`
	If      string `json:"if,omitempty"`
}

type aboutOutput struct {
	Formats     []string      `json:"formats"`
	Default     string        `json:"default,omitempty"`
	Terminal    string        `json:"terminal,omitempty"`
	Columns     []aboutColumn `json:"columns,omitempty"`
	FormatFlag  string        `json:"formatFlag,omitempty"`
	FormatShort string        `json:"formatShort,omitempty"`
	SecretPaths []string      `json:"secretPaths,omitempty"`
	Secrets     string        `json:"secrets,omitempty"`
}

type aboutColumn struct {
	Title string `json:"title"`
	Path  string `json:"path,omitempty"`
}

// aboutPaging names arguments, and fields of the answer as jq.
type aboutPaging struct {
	Style      string `json:"style"`
	Limit      string `json:"limit,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	Offset     string `json:"offset,omitempty"`
	Page       string `json:"page,omitempty"`
	Next       string `json:"next,omitempty"`
	HasNext    string `json:"hasNext,omitempty"`
	Total      string `json:"total,omitempty"`
	TotalPages string `json:"totalPages,omitempty"`
	Start      *int   `json:"start,omitempty"`
	Items      string `json:"items"`
	Max        int    `json:"max,omitempty"`
	PageSize   int    `json:"pageSize"`
	MaxItems   int    `json:"maxItems"`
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
