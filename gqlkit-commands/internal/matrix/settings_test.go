package matrix

import (
	"encoding/json"
	"math/bits"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// setting is one thing a hook does to an argument; a set of them is a mask.
type setting uint32

const (
	positional setting = 1 << iota
	fill
	flagName
	whenGiven
	set
	byDefault
	sameDefault
	choices
	boolMap
	invert
	file
	secret
	ask
	noFlag
	marked
	markedElsewhere
	settingEnd
)

// settingNames are the names a person writes in a hook, which a refusal must
// use.
var settingNames = map[setting]string{
	positional: "Positional", fill: "Fill", flagName: "Flag", whenGiven: "FillWhenGiven", set: "Set", byDefault: "Default",
	sameDefault: "Default", choices: "Choices", boolMap: "Bool", invert: "Invert", file: "File", secret: "Secret",
	ask: "Confirm", noFlag: "Flag", marked: "SecretFields", markedElsewhere: "SecretFields",
}

// order is the order in which a hook makes them: a name for a filled
// argument's flag comes after the fill.
var order = []setting{positional, fill, whenGiven, set, byDefault, sameDefault, flagName, choices, boolMap, invert, file, secret, noFlag, marked, markedElsewhere, ask}

func (s setting) has(any setting) bool { return s&any != 0 }
func (s setting) all(of setting) bool  { return s&of == of }
func (s setting) size() int            { return bits.OnesCount32(uint32(s)) }

func (s setting) String() string {
	var names []string
	for _, one := range order {
		if s.has(one) {
			names = append(names, map[setting]string{sameDefault: "Default(the schema's)", noFlag: `Flag=""`, markedElsewhere: "SecretFields(another command)"}[one])
			if names[len(names)-1] == "" {
				names[len(names)-1] = settingNames[one]
			}
		}
	}
	return strings.Join(names, " + ")
}

// combo is one command: an argument of one kind at one place with settings.
type combo struct {
	kind     kind
	place    place
	settings setting
}

func (c combo) String() string { return field(c.kind, c.place) + ": " + c.settings.String() }

// makes says whether the settings can stand on this kind at all, so that a
// combination is not two ways to write one field of the hook.
func (c combo) makes() bool {
	s := c.settings
	return !s.all(flagName|noFlag) && !s.all(byDefault|sameDefault) && !s.all(marked|markedElsewhere) &&
		(!s.has(sameDefault) || c.kind.schema != "") && (!s.has(marked|markedElsewhere) || c.kind.name == "p")
}

// risky says whether the command that asks needs --force beside --yes: some do.
func (c combo) risky() bool {
	return c.settings.has(ask) && (c.kind.name == "s" || c.kind.name == "er")
}

func plain(text string) any {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		panic(err)
	}
	return v
}

// fillName is the function that gives the kind; one name has one Go type.
func fillName(k kind, p place) string {
	name := "Fill" + strings.ToUpper(k.name)
	if p.object() {
		name += "In" // a scalar without a kind has another type in an object
	}
	return name
}

// question names the argument, and the field beside it.
func question(p place) string {
	switch {
	case p.deep():
		return "v[{x.d.v}] n[{x.d.n}]"
	case p.object():
		return "v[{x.v}] n[{x.n}]"
	}
	return "v[{v}]"
}

// apply is the hook.
func (c combo) apply(m *commandgen.Model, cmd *commandspec.Command) error {
	path, arg := c.place.path, cmd.Arg(c.place.path)
	for _, one := range order {
		if !c.settings.has(one) {
			continue
		}
		var err error
		switch one {
		case positional:
			err = m.Positional(cmd, path)
		case fill:
			err = m.Fill(cmd, path, fillName(c.kind, c.place))
		case whenGiven:
			err = m.FillWhenGiven(cmd, path, fillName(c.kind, c.place))
		case set:
			err = m.Set(cmd, path, plain(c.kind.fixed))
		case byDefault:
			arg.Default = plain(c.kind.fixed)
		case sameDefault:
			arg.Default = plain(c.kind.schema)
		case flagName:
			arg.Flag = "given"
		case noFlag:
			arg.Flag = ""
		case choices:
			arg.Choices = slices.Clone(c.kind.choices) // the generator writes into it
			if arg.Choices == nil {
				arg.Choices = []string{"sv", "tv"}
			}
		case boolMap:
			arg.Bool = &commandspec.BoolMap{True: "PRIVATE", False: "PUBLIC"}
		case invert:
			arg.Invert = &commandspec.Invert{}
		case file:
			arg.File = true
		case secret:
			arg.Secret = true
		case marked:
			arg.SecretFields = []string{"code"}
		case markedElsewhere:
			m.Field("mark").Arg("p").SecretFields = []string{"code"}
		case ask:
			cmd.Confirm = &commandspec.Confirm{Message: question(c.place), Risky: c.risky()}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func config(schema string) commandgen.Config {
	return commandgen.Config{
		Schema: []string{schema}, Package: "cmdlist", InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
		Scalars: map[string]string{"DateTime": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "Zip": commandspec.ArgString},
	}
}

// combos are every set of settings up to a size, for every kind and place.
func combos(most int, keep func(combo) bool) []combo {
	var out []combo
	for s := setting(0); s < settingEnd; s++ {
		if s.size() > most {
			continue
		}
		for _, k := range kinds {
			for _, p := range places {
				if c := (combo{k, p, s}); c.makes() && keep(c) {
					out = append(out, c)
				}
			}
		}
	}
	return out
}
