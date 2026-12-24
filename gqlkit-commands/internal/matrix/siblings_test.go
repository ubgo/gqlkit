package matrix

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const siblingSDL = scalars + `
input Both { v: String w: String n: Int = 3 }
input Must { v: String! w: String n: Int = 3 }
input FreeBoth { v: String w: String n: Int }
input FreeMust { v: String! w: String n: Int }
input InBoth { d: Both m: Int }
input InMust { d: Must m: Int }
input One { v: String n: Int = 3 }
input Two { d: One w: String m: Int }
input TwoMust { d: One w: String! m: Int }
input Three { d: Two z: Int }
type Mutation {
  both(x: FreeBoth, k: String): Boolean!
  bothd(x: Both, k: String): Boolean!
  bothr(x: Both!, k: String): Boolean!
  must(x: FreeMust, k: String): Boolean!
  mustr(x: Must!, k: String): Boolean!
  inboth(x: InBoth, k: String): Boolean!
  inmust(x: InMust, k: String): Boolean!
  two(x: Two, k: String): Boolean!
  twomust(x: TwoMust, k: String): Boolean!
  three(x: Three, k: String): Boolean!
}
`

// family is an object with two fields, v and w, that a hook sets.
type family struct {
	field string
	v, w  string // their paths
	// required are the paths the schema requires.
	required []string
	// objects are the JSON given to --x-json, flags the other ways in.
	objects []string
	numbers []string // n, and the fields of the objects above
}

// near is the default of n. The families whose object the app may make have none:
// "bothd" is refused there, since the default would come with the object.
func (f family) near() string {
	if f.field == "both" || f.field == "must" {
		return ""
	}
	return "3"
}

var beside = []string{`null`, `{}`, `{"n":1}`, `{"n":null}`, `{"v":null}`, `{"w":null}`, `{"v":"jv"}`, `{"w":"jw"}`, `{"v":"jv","w":"jw"}`}

// below puts each object at d of another.
func below(objects ...string) []string {
	out := []string{`null`, `{}`}
	for _, o := range objects {
		out = append(out, `{"d":`+o+`}`)
	}
	return out
}

var twoObjects = append(below(`null`, `{}`, `{"n":1}`, `{"v":null}`, `{"v":"jv"}`), `{"w":null}`, `{"w":"jw"}`, `{"d":null,"w":"jw"}`, `{"d":{"v":"jv"},"w":"jw"}`)

var families = []family{
	{"both", "x.v", "x.w", nil, beside, []string{"x.n"}},
	{"bothd", "x.v", "x.w", nil, beside, []string{"x.n"}},
	{"bothr", "x.v", "x.w", []string{"x"}, beside, []string{"x.n"}},
	{"must", "x.v", "x.w", []string{"x.v"}, beside, []string{"x.n"}},
	{"mustr", "x.v", "x.w", []string{"x", "x.v"}, beside, []string{"x.n"}},
	{"inboth", "x.d.v", "x.d.w", nil, append(below(beside...), `{"m":1}`), []string{"x.d.n", "x.m"}},
	{"inmust", "x.d.v", "x.d.w", []string{"x.d.v"}, append(below(beside...), `{"m":1}`), []string{"x.d.n", "x.m"}},
	{"two", "x.d.v", "x.w", nil, twoObjects, []string{"x.d.n", "x.m"}},
	{"twomust", "x.d.v", "x.w", []string{"x.w"}, twoObjects, []string{"x.d.n", "x.m"}},
	{"three", "x.d.d.v", "x.d.w", nil, below(twoObjects...), []string{"x.d.d.n", "x.d.m", "x.z"}},
}

// pair is one command: what a hook does to each of the two fields.
type pair struct {
	family family
	v, w   setting
}

var fieldSettings = []setting{0, byDefault, set, fill, whenGiven, set | flagName, fill | flagName, whenGiven | flagName}

func (p pair) String() string {
	return fmt.Sprintf("%s: %s on %s, %s on %s", p.family.field, orNothing(p.v), p.family.v, orNothing(p.w), p.family.w)
}

func orNothing(s setting) string {
	if s == 0 {
		return "nothing"
	}
	return s.String()
}

func (p pair) apply(m *commandgen.Model, c *commandspec.Command) error {
	for _, one := range []struct {
		path string
		do   setting
	}{{p.family.v, p.v}, {p.family.w, p.w}} {
		letter := one.path[len(one.path)-1:]
		var err error
		switch {
		case one.do.has(byDefault):
			c.Arg(one.path).Default = "DEF" + letter
		case one.do.has(set):
			err = m.Set(c, one.path, "SET"+letter)
		case one.do.has(fill):
			err = m.Fill(c, one.path, "Fill"+strings.ToUpper(letter))
		case one.do.has(whenGiven):
			err = m.FillWhenGiven(c, one.path, "Fill"+strings.ToUpper(letter))
		}
		if err != nil {
			return err
		}
		if one.do.has(flagName) {
			c.Arg(one.path).Flag = letter
		}
	}
	c.Confirm = &commandspec.Confirm{Message: "v[{" + p.family.v + "}] w[{" + p.family.w + "}] n[{" + p.family.numbers[0] + "}]"}
	return nil
}

// clashes are C21, and C18: a field that is always sent, in an optional object
// whose other field is required and has no value of its own.
func (p pair) clashes() (must, may []clash) {
	f := p.family
	for path, s := range map[string]setting{f.v: p.v, f.w: p.w} {
		if strings.Count(path, ".") > 1 {
			each(s&sources, func(one setting) { must = append(must, clash{settingNames[one], path}) })
		} else if f.field == "bothd" {
			each(s&(fill|set|byDefault), func(one setting) { must = append(must, clash{settingNames[one], path, "x.n (3)"}) })
		}
	}
	for _, required := range f.required {
		other, its, mine := f.w, p.w, p.v
		if required == f.w {
			other, its, mine = f.v, p.v, p.w
		}
		if required == "x" || f.required[0] == "x" || !its.has(fill|set|byDefault) || mine.has(fill|set|byDefault) {
			continue
		}
		reason := clash{other, "FillWhenGiven"}
		if its.has(fill) && !its.has(flagName) {
			must = append(must, reason)
		} else { // the plan has a row for Fill alone
			each(its&sources, func(one setting) { may = append(may, reason, clash{other, settingNames[one]}) })
		}
	}
	return must, may
}

// inputs are the ways to call the command; brief ones have no JSON.
func (p pair) inputs(brief bool) []input {
	one := func(flag, path, v string) input {
		in := input{name: flag, args: []string{flag, v}, gifts: []gift{{path: path, value: v}}}
		if v == "1" {
			in.gifts[0].value = value(v)
		}
		return in
	}
	v, w := one("--v", p.family.v, "tv"), one("--w", p.family.w, "tw")
	v.refused = p.v.has(fill|whenGiven|set) && !p.v.has(flagName)
	w.refused = p.w.has(fill|whenGiven|set) && !p.w.has(flagName)
	flags := []input{one("--"+other, other, otherWord), v, w}
	for _, path := range p.family.numbers {
		flags = append(flags, one("--"+path[len(path)-1:], path, "1"))
	}
	out := append([]input{{name: "nothing"}, v.and(w)}, flags...)
	if brief && !long {
		return out
	}
	for _, o := range p.family.objects {
		in := input{name: "--x-json " + o, args: []string{"--x-json", o}, gifts: []gift{{"x", value(o), true}}}
		out = append(out, in, in.and(v), in.and(w))
		for _, f := range flags {
			if long {
				out = append(out, in.and(f))
			}
		}
	}
	return out
}

func (p pair) question(sent tree) []string {
	var out []string
	for _, v := range words(sent, p.family.v, "") {
		for _, w := range words(sent, p.family.w, "") {
			for _, n := range words(sent, p.family.numbers[0], p.family.near()) {
				out = append(out, "v["+v+"] w["+w+"] n["+n+"]")
			}
		}
	}
	return out
}

func (p pair) trials(name string) []trial {
	ends := func(s setting) []string {
		if s.has(fill | whenGiven) {
			return []string{"", "notset", "lookup"}
		}
		return []string{""}
	}
	var out []trial
	for _, vEnd := range ends(p.v) {
		for _, wEnd := range ends(p.w) {
			tr := trial{
				hook: p.String(), group: p.family.field + " | " + orNothing(p.v) + ", " + orNothing(p.w), app: "pairs", command: name, required: p.family.required,
				values:    map[string]json.RawMessage{"FillV": json.RawMessage(`"FILLv"`), "FillW": json.RawMessage(`"FILLw"`)},
				functions: map[string]string{p.family.v: "FillV", p.family.w: "FillW"},
				ends:      map[string]string{}, asks: true, question: p.question,
			}
			for _, one := range []struct {
				path, end, function string
				do                  setting
			}{{p.family.v, vEnd, "FillV", p.v}, {p.family.w, wEnd, "FillW", p.w}} {
				if !one.do.has(sources) {
					continue
				}
				letter := one.path[len(one.path)-1:]
				s := source{path: one.path, how: one.do & sources, open: one.do.has(flagName | byDefault)}
				switch s.how {
				case byDefault:
					s.value = "DEF" + letter
				case set:
					s.value = "SET" + letter
				default:
					s.fill(`"FILL`+letter+`"`, one.end)
				}
				if one.end != "" {
					tr.ends[one.function] = one.end
				}
				tr.sources = append(tr.sources, s)
			}
			for _, tr.in = range p.inputs(vEnd != "" && wEnd != "") {
				out = append(out, tr)
			}
		}
	}
	return out
}

// TestSiblings holds pairs of settings on two fields of one object, and of
// two depths.
func TestSiblings(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	schema := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(schema, []byte(siblingSDL), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config(schema)
	cfg.InputObjects.Flatten = commandspec.Ptr(3)
	pairs := app{name: "pairs", sdl: siblingSDL, flatten: 3}
	var trials []trial
	for i, f := range families {
		if raced && !long && i%2 == 1 {
			continue
		}
		for _, v := range fieldSettings {
			for _, w := range fieldSettings {
				p := pair{f, v, w}
				_, err := commandgen.Build(cfg, commandgen.Hook(func(m *commandgen.Model) error { return p.apply(m, m.Field(f.field)) }))
				must, may := p.clashes()
				report.verdict(p.String(), f.field, err, must, may)
				if err == nil {
					name := fmt.Sprint("c", len(pairs.recipes))
					pairs.recipes = append(pairs.recipes, recipe{name, f.field, p.apply})
					trials = append(trials, p.trials(name)...)
				}
			}
		}
	}
	program := compile(t, []app{pairs}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	played := program.play(t, jobs(slices.Values(trials), report))
	t.Logf("%d commands, %d command lines", len(pairs.recipes), played)
}
