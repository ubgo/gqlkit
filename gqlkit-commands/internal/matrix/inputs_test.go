package matrix

import "strings"

// input is one way to call a command: the command line and what it means.
type input struct {
	name  string
	args  []string
	stdin string
	gifts []gift
	// refused says that this way in is not open here, whatever it gives.
	refused bool
}

const (
	other     = "k" // an argument that has nothing to do with the one tested
	otherWord = "z"
	fileName  = "value.txt" // holds fileText, in the folder of the run
	fileText  = "tv"
)

// and is both inputs on one command line. Two of them cannot read stdin.
func (i input) and(j input) input {
	return input{
		name: i.name + " and " + j.name, args: append(append([]string{}, i.args...), j.args...), stdin: i.stdin + j.stdin,
		gifts: append(append([]gift{}, i.gifts...), j.gifts...), refused: i.refused || j.refused || i.stdin != "" && j.stdin != "",
	}
}

func (c combo) flag() string {
	if c.settings.has(flagName) {
		return "--given"
	}
	return "--v"
}

// reachable says whether a person has a flag for the argument.
func (c combo) reachable() bool {
	s := c.settings
	return !s.has(noFlag) && (!s.has(fill|whenGiven|set) || s.has(flagName))
}

// typed are the ways to give the argument by its own flag, the plain one
// first.
func (c combo) typed() []input {
	k, s, path := c.kind, c.settings, c.place.path
	one := func(name string, v any, args ...string) input {
		return input{name: name, args: args, gifts: []gift{{path: path, value: v}}, refused: !c.reachable()}
	}
	empty := one("an empty text", "", c.flag(), "")
	empty.refused = empty.refused || !k.emptyWord && k.name != "o" || s.has(choices|file)
	switch {
	case s.has(secret):
		open := one("the flag", value(k.typed), c.flag(), k.word)
		open.refused = true
		hidden := one("stdin", value(k.typed), c.flag()+"-stdin")
		hidden.stdin = k.word + "\n"
		return []input{hidden, open}
	case s.has(boolMap):
		return []input{one("the flag", "PRIVATE", c.flag()), one("the flag off", "PUBLIC", c.flag()+"=false")}
	case s.has(invert):
		return []input{one("the flag", false, c.flag()), one("the flag off", true, c.flag()+"=false")}
	case k.word == "":
		return []input{one("the flag", true, c.flag()), one("the flag off", false, c.flag()+"=false")}
	case s.has(file):
		return []input{one("the flag", fileText, c.flag(), fileName), empty}
	case s.has(marked | markedElsewhere):
		open := one("the flag", value(k.typed), c.flag(), k.word)
		open.refused = true
		hidden := one("stdin", value(k.typed), c.flag(), "-")
		hidden.stdin = k.word
		return []input{hidden, open, empty}
	}
	if strings.HasPrefix(k.typ, "[") && k.emptyWord {
		empty.gifts[0].value = []any{""}
	}
	out := []input{one("the flag", value(k.typed), c.flag(), k.word), empty}
	if k.name == "j" {
		out = append(out, one("the flag with null", nil, c.flag(), "null"))
	}
	if s.has(choices) {
		word := map[bool]string{true: "team", false: "neither"}[strings.Contains(k.typ, "Level")]
		beside := one("a value outside the choices", nil, c.flag(), word)
		beside.refused = true
		out = append(out, beside)
	}
	return out
}

// word is the argument as a word, or nothing.
func (c combo) word() []input {
	if !c.settings.has(positional) {
		return nil
	}
	w := input{name: "the word", args: []string{c.kind.word}, gifts: []gift{{path: c.place.path, value: value(c.kind.typed)}}}
	if c.settings.has(file) {
		w.args, w.gifts[0].value = []string{fileName}, fileText
	}
	return []input{w}
}

// json is an object given whole. Where a field of its type is secret it is
// taken from stdin only.
func (c combo) json(flag, path, text string) []input {
	in := input{name: flag + " " + text, args: []string{flag, text}, gifts: []gift{{path, value(text), true}}}
	if !c.settings.has(secret | marked | markedElsewhere) {
		return []input{in}
	}
	hidden := input{name: in.name + " on stdin", args: []string{flag, "-"}, stdin: text, gifts: in.gifts}
	in.refused = true
	return []input{hidden, in}
}

// inputs are all the ways to call the command.
func (c combo) inputs() []input {
	k := input{name: "another argument", args: []string{"--" + other, otherWord}, gifts: []gift{{path: other, value: otherWord}}}
	typed, word := c.typed(), c.word()
	out := append([]input{{name: "nothing"}, k, k.and(typed[0])}, typed...)
	for _, w := range word {
		out = append(out, w, w.and(typed[0]))
	}
	if !c.place.object() {
		return out
	}
	inner := c.place.path[:len(c.place.path)-len(".v")]
	n := input{name: "--n", args: []string{"--n", "1"}, gifts: []gift{{path: inner + ".n", value: value("1")}}}
	out = append(out, n, n.and(typed[0]))
	v := c.kind.inJSON
	objects := []string{`null`, `{}`, `{"v":` + v + `}`, `{"v":null}`, `{"n":1}`, `{"n":null}`}
	flag := "--x-json"
	if c.place.deep() {
		flag = "--d-json"
		m := input{name: "--m", args: []string{"--m", "1"}, gifts: []gift{{path: "x.m", value: value("1")}}}
		out = append(out, m, m.and(typed[0]))
		whole := []string{`null`, `{}`, `{"m":1}`}
		for _, o := range objects {
			whole = append(whole, `{"d":`+o+`}`)
		}
		for _, text := range whole {
			for _, in := range c.json("--x-json", "x", text) {
				out = append(out, in, in.and(typed[0]), in.and(m))
			}
		}
	}
	for _, text := range objects {
		for _, in := range c.json(flag, inner, text) {
			out = append(out, in, in.and(typed[0]), in.and(n))
			for _, w := range word {
				out = append(out, in.and(w))
			}
		}
	}
	return out
}
