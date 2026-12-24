package commandgen

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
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

type aboutFlag struct {
	Flag     string           `json:"flag"`
	Short    string           `json:"short,omitempty"`
	Arg      string           `json:"arg,omitempty"`
	Type     string           `json:"type,omitempty"`
	Kind     string           `json:"kind"`
	Doc      string           `json:"doc"`
	Secret   bool             `json:"secret,omitempty"`
	Required bool             `json:"required,omitempty"`
	Repeat   bool             `json:"repeat,omitempty"`
	File     bool             `json:"file,omitempty"`
	Sends    *ordered[any]    `json:"sends,omitempty"`
	Choices  []string         `json:"choices,omitempty"`
	Default  *json.RawMessage `json:"default,omitempty"`

	stdin bool
	word  string
}

type aboutConfirm struct {
	Message string `json:"message"`
	Asks    string `json:"asks"`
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

// runnerDocs is what each runner flag does.
var runnerDocs = map[string]string{
	commandspec.FlagOutput:      "output format",
	commandspec.FlagJQ:          "jq expression over the answer",
	commandspec.FlagSelect:      "GraphQL selection that replaces the default",
	commandspec.FlagAll:         "follow every page",
	commandspec.FlagLimit:       "the first N items, following the pages",
	commandspec.FlagYes:         "answer yes to confirmations",
	commandspec.FlagDryRun:      "print the request and send nothing",
	commandspec.FlagShowSecrets: "print secret fields unmasked",
	commandspec.FlagNoHeaders:   "tables without a header row",
}

func (p *plan) describe() *about {
	g, l := p.g, p.g.list
	d := &about{
		App: p.app, Summary: commandspec.LineText(l.App.Summary), Groups: []aboutGroup{}, Commands: []aboutCommand{},
		raw: commandspec.On(l.Agents.RawAPI), describes: commandspec.On(l.Agents.Describe),
	}
	for _, key := range commandspec.GlobalFlagValues {
		name, short, on := commandspec.FlagFor(g.cfg.Flags, key)
		if !on || key == commandspec.FlagShowSecrets && len(l.Secrets.Fields) == 0 {
			continue
		}
		doc := runnerDocs[key]
		if key == commandspec.FlagJSON {
			doc = "compact JSON on one line"
			if out, letter, on := commandspec.FlagFor(g.cfg.Flags, commandspec.FlagOutput); on && letter != "" {
				doc = "compact JSON (-" + letter + " json on one line)"
			} else if on {
				doc = "compact JSON (--" + out + " json on one line)"
			}
		}
		d.RunnerFlags = append(d.RunnerFlags, aboutRunner{key, name, short, doc, g.cfg.Flags[key].Everywhere})
	}
	for _, path := range l.GroupPaths() {
		group := aboutGroup{Name: path, Aliases: l.Groups[path], Summary: l.GroupSummary(path)}
		if c := g.runs(path); c != nil {
			group.Runs = c.Name
		}
		d.Groups = append(d.Groups, group)
	}
	for _, c := range l.Commands {
		if !c.Hidden {
			d.Commands = append(d.Commands, p.aboutCommand(c))
		}
	}
	p.aboutTypes(d)
	exits := map[int]string{}
	for code, name := range commandspec.ExitNames {
		exits[code] = name
	}
	for code, name := range l.Errors.Exits {
		n, _ := strconv.Atoi(code)
		exits[n] = name
	}
	for code := range 256 {
		if name, has := exits[code]; has {
			d.ExitCodes = append(d.ExitCodes, aboutExit{code, name, commandspec.ExitSubCodes[code]})
		}
	}
	return d
}

// aboutTypes adds the input types and enums the arguments of the visible
// commands use.
func (p *plan) aboutTypes(d *about) {
	g := p.g
	used := map[string]bool{}
	for _, in := range p.objects {
		var f fields
		for _, x := range in.Fields {
			text := x.Type.String()
			if x.DefaultValue != nil {
				text += " = " + x.DefaultValue.String()
			}
			f.set(x.Name, text)
			used[x.Type.Name()] = true
		}
		d.Inputs.set(in.Name, f)
	}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			used[commandspec.NamedType(a.Type)] = true
		}
	}
	for _, name := range sortedKeys(used) {
		if g.kindOf(name) == commandspec.ArgEnum {
			d.Enums.set(name, enumValues(g.schema.Types[name]))
		}
	}
}

func (p *plan) aboutCommand(c *commandspec.Command) aboutCommand {
	g, o := p.g, outputOf(c)
	d := aboutCommand{
		Name: c.Name, Aliases: c.Aliases, Kind: c.Kind, Operation: c.Field, Summary: commandspec.LineText(c.Summary),
		Examples: c.Examples, Flags: []aboutFlag{}, RunnerFlags: []string{}, Returns: c.Returns, usage: p.typed(c),
	}
	if doc := strings.TrimSpace(c.Doc); commandspec.LineText(doc) != d.Summary {
		d.Doc = doc
	}
	for _, f := range g.runnerFlags(c) {
		d.RunnerFlags = append(d.RunnerFlags, g.runnerName(c, f.key))
	}
	if q := c.Confirm; q != nil {
		d.Confirm = &aboutConfirm{q.Message, "always"}
		if q.If != "" {
			d.Confirm.Asks = "sometimes"
		}
	}
	if !added(c) || c.Output != nil {
		d.Output = &aboutOutput{Formats: g.formatsOf(c), Default: o.Default, FormatFlag: o.FormatFlag, FormatShort: o.FormatShort}
		if g.hasTable(c) {
			if o.Default == "" && c.List {
				d.Output.Terminal = commandspec.FormatTable
			}
			for _, col := range g.columnsOf(c) {
				d.Output.Columns = append(d.Output.Columns, col.Title)
			}
		}
	}
	if x := c.Paging; x != nil {
		d.Paging = &aboutPaging{x.Style, x.Items, g.pageSize(x), x.Max, g.list.Paging.MaxItems}
	}
	if added(c) {
		p.aboutAdded(c, &d)
		return d
	}
	for _, a := range c.PositionalArgs() {
		w := aboutWord{Word: commandspec.EnvName(a.Name), Flag: a.Flag, Arg: a.Name, Type: a.Type, Required: a.Required, List: a.Variadic, doc: g.flagDoc(c, a), kind: a.Kind}
		d.Positional = append(d.Positional, w)
		d.usage += " " + usageWord(w.Word, w.Required, w.List)
	}
	for _, a := range c.Args {
		if a.Fill != nil {
			d.Filled = append(d.Filled, a.Name)
		}
		if a.Flag != "" && !g.isRunnerLimit(c, a) {
			d.Flags = append(d.Flags, p.aboutFlag(c, a))
		}
	}
	return d
}

// usageWord is a word in a usage line: KEY, [KEY], KEY..., [KEY...].
func usageWord(word string, required, list bool) string {
	if list {
		word += "..."
	}
	if !required {
		word = "[" + word + "]"
	}
	return word
}

func (p *plan) aboutFlag(c *commandspec.Command, a *commandspec.Arg) aboutFlag {
	g := p.g
	f := aboutFlag{
		Flag: typedFlag(a), Short: a.Short, Arg: a.Name, Type: a.Type, Kind: a.Kind, Doc: g.flagDoc(c, a),
		Secret: a.Secret || len(g.secretsIn(c, a)) > 0, File: a.File, Choices: a.Choices, stdin: a.Secret,
		Required: a.Required && a.Kind != commandspec.ArgObject && a.Positional == 0 && g.givenBy(a) == "" && g.pageStart[a] == nil,
		Repeat:   a.List && (plain(a) || g.objectList(c, a)),
	}
	if g.objectList(c, a) {
		f.Kind = commandspec.ArgObject
	}
	if a.Positional > 0 {
		f.word = commandspec.EnvName(a.Name)
	}
	sends := func(on, off any) {
		f.Kind, f.Choices, f.Sends = commandspec.ArgBool, nil, &ordered[any]{}
		f.Sends.set("true", on)
		f.Sends.set("false", off)
	}
	switch {
	case a.Bool != nil:
		sends(a.Bool.True, a.Bool.False)
	case a.Invert != nil:
		sends(false, true)
	}
	if v := switchDefault(a); v != nil {
		if b, err := plainJSON(v, ""); err == nil {
			raw := json.RawMessage(bytes.TrimSpace(b))
			f.Default = &raw
		}
	}
	return f
}

// switchDefault is an argument's default as its flag gives it: what a switch
// sends the opposite of is the opposite, and one of two words is on or off.
func switchDefault(a *commandspec.Arg) any {
	on, isBool := a.Default.(bool)
	switch {
	case a.Invert != nil && isBool:
		return !on
	case a.Bool != nil && a.Default == a.Bool.True:
		return true
	case a.Bool != nil && a.Default == a.Bool.False:
		return false
	case a.Bool != nil:
		return nil
	}
	return a.Default
}

func (p *plan) aboutAdded(c *commandspec.Command, d *aboutCommand) {
	x := c.Custom
	words, _ := customWords(c) // the command's code told a fault
	for _, w := range words {
		d.Positional = append(d.Positional, aboutWord{Word: w.name, Required: !w.optional, List: w.list})
		d.usage += " " + usageWord(w.name, !w.optional, w.list)
	}
	if d.Passthrough = x.Passthrough; x.Passthrough {
		d.usage += " -- COMMAND..."
	}
	for _, name := range sortedKeys(x.Flags) {
		f := x.Flags[name]
		kind := f.Type
		if kind == commandspec.CustomFlagList {
			kind = commandspec.CustomFlagString
		}
		d.Flags = append(d.Flags, aboutFlag{
			Flag: name, Short: f.Short, Kind: kind, Doc: p.g.customDoc(f), Required: f.Required,
			Repeat: f.Type == commandspec.CustomFlagList, Choices: f.Choices,
		})
	}
}
