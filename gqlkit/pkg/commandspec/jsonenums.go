package commandspec

import (
	"fmt"
	"slices"
	"strings"
)

// Caps of what help and llms.txt say of the enums inside a flag's JSON:
// how many enums of one flag, how many places of each, and how many
// objects the walk enters (types that reach one type twice give 2^depth
// paths). describe --json has every type, each once.
const (
	maxJSONEnums  = 8
	maxEnumPlaces = 3
	maxJSONVisits = 1024
)

// jsonEnum is one enum inside the JSON of an argument.
type jsonEnum struct {
	name    string // its GraphQL type
	choices []string
	places  []string // paths in the JSON, the nearest first
	count   int      // how many places there are
}

// JSONEnumNotes say which values the enum fields inside each input-object
// argument of c take, those no flag of their own gives: "Color at
// style.color, trim.color: one of RED|BLUE". Each enum's values are named
// once per command: where a flag of the command names them, by its own
// note or inside its JSON, a later one says "as --tone". It walks the
// input types, so it is asked for the command shown, not for every
// command of a mounted app.
func JSONEnumNotes(l *List, c *Command) map[*Arg][]string {
	notes := map[*Arg][]string{}
	named := map[string]string{} // enum type: where its values are named
	for _, a := range c.Args {
		if len(a.Choices) > 0 && a.Flag != "" && !a.HiddenFlag && !a.Switch() && named[NamedType(a.Type)] == "" && sameEnum(l, a) {
			named[NamedType(a.Type)] = "--" + a.Flag
		}
	}
	// A word without a flag has no line in help: it is not what the others
	// point to.
	args := slices.Clone(c.Args)
	slices.SortStableFunc(args, func(x, y *Arg) int { return boolInt(x.Flag == "") - boolInt(y.Flag == "") })
	for _, a := range args {
		if a.Flag == "" && a.Positional == 0 || l.Inputs[NamedType(a.Type)] == nil {
			continue
		}
		enums := jsonEnums(l, c, a)
		for i, e := range enums {
			if i == maxJSONEnums {
				notes[a] = append(notes[a], fmt.Sprintf("%d more enums; describe --json lists them all", len(enums)-i))
				break
			}
			values := ChoicesNote(e.choices)
			if at := named[e.name]; at != "" {
				values = "as " + at
			} else if a.Flag != "" && !a.HiddenFlag {
				named[e.name] = "--" + a.Flag
				if a.Secret {
					named[e.name] += "-stdin"
				}
			}
			at := strings.Join(e.places, ", ")
			if more := e.count - len(e.places); more > 0 {
				at += fmt.Sprintf(" and %d more", more)
			}
			notes[a] = append(notes[a], e.name+" at "+at+": "+values)
		}
	}
	return notes
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sameEnum reports whether an argument takes every value of its enum: a
// hook may have left some out.
func sameEnum(l *List, a *Arg) bool {
	for _, t := range l.Inputs {
		if t == nil {
			continue // a list by hand; ValidateList tells it
		}
		for _, f := range t.Fields {
			if len(f.Choices) > 0 && NamedType(f.Type) == NamedType(a.Type) {
				return slices.Equal(f.Choices, a.Choices)
			}
		}
	}
	return false
}

// jsonEnums are the enums inside the JSON of argument a, breadth first,
// so the nearest places come first. A type is not entered again inside
// itself, but for one entered where fields have flags of their own
// (FieldFlagLevels): those deeper down have none. A field found again in such
// a type is not listed twice.
func jsonEnums(l *List, c *Command, a *Arg) []*jsonEnum {
	type object struct {
		name, path string
		on, ends   []string // the types on the way, and those not to enter again
		level      int
		again      bool // a type on the way was entered before
	}
	found := map[string]bool{}
	levels := FieldFlagLevels(c, a)
	var out []*jsonEnum
	byName := map[string]*jsonEnum{}
	queue := []object{{NamedType(a.Type), listBrackets(a.Type), nil, nil, 1, false}}
	for visits := 0; len(queue) > 0 && visits < maxJSONVisits; visits++ {
		o := queue[0]
		queue = queue[1:]
		on, ends := append(slices.Clone(o.on), o.name), slices.Clone(o.ends)
		if o.level > levels {
			ends = append(ends, o.name)
		}
		for _, f := range l.Inputs[o.name].Fields {
			path := strings.TrimPrefix(o.path+"."+f.Name, ".")
			typ := NamedType(f.Type)
			switch {
			case l.Inputs[typ] != nil:
				if !slices.Contains(ends, typ) {
					queue = append(queue, object{typ, path + listBrackets(f.Type), on, ends, o.level + 1, o.again || slices.Contains(on, typ)})
				}
			case len(f.Choices) > 0 && !hasOwnFlag(c, a.Name+"."+path) && (!o.again || !found[o.name+"."+f.Name]):
				found[o.name+"."+f.Name] = true
				e := byName[typ]
				if e == nil {
					e = &jsonEnum{name: typ, choices: f.Choices}
					byName[typ], out = e, append(out, e)
				}
				if e.count++; len(e.places) < maxEnumPlaces {
					e.places = append(e.places, path+listBrackets(f.Type))
				}
			}
		}
	}
	return out
}

// hasOwnFlag reports whether a flag or word of the command gives the field
// and names its values.
func hasOwnFlag(c *Command, name string) bool {
	return slices.ContainsFunc(c.Args, func(a *Arg) bool {
		return a.Name == name && len(a.Choices) > 0 && !a.Switch() && (a.Flag != "" && !a.HiddenFlag || a.Positional > 0)
	})
}

// listBrackets is [] for each list level of a GraphQL type.
func listBrackets(typ string) string { return strings.Repeat("[]", strings.Count(typ, "[")) }

// InputTypesOf are the input object types the JSON of a command's
// arguments may hold, by name, the nearest first.
func InputTypesOf(l *List, c *Command) []string {
	var out []string
	seen := map[string]bool{}
	add := func(typ string) {
		if n := NamedType(typ); l.Inputs[n] != nil && !seen[n] {
			seen[n], out = true, append(out, n)
		}
	}
	for _, a := range c.Args {
		add(a.Type)
	}
	for i := 0; i < len(out); i++ {
		for _, f := range l.Inputs[out[i]].Fields {
			add(f.Type)
		}
	}
	return out
}

// FieldText is what a field of an input object takes, as describe says
// it: its GraphQL type, how a value of a custom scalar is read ("any JSON"
// where the app gave it no kind: the server checks it), and the
// value the server uses when it is left out: "[Size!]!", "Stamp (time)",
// `Color! = "RED"`.
func FieldText(l *List, f *InputField) string {
	s, plain := f.Type, []string{"String", "ID", "Int", "Float", "Boolean"}
	if typ := NamedType(f.Type); l.Inputs[typ] == nil && len(f.Choices) == 0 && !slices.Contains(plain, typ) {
		kind := f.Kind
		if kind == ArgString && !l.IsText(typ) {
			kind = "any JSON"
		}
		s += " (" + kind + ")"
	}
	if f.HasDefault {
		s += " = " + jsonText(f.Default)
	}
	return s
}
