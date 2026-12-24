package commands

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const planValues = 4

// planSDL has a query for each value's fallback, one for a list lookup, and
// commands that take one argument or two, needed or not, or an object.
const planSDL = `
type P { id: ID }
input In { a: ID b: ID }
type Query {
  f0(v0: ID, v1: ID, v2: ID, v3: ID): P
  f1(v0: ID, v1: ID, v2: ID, v3: ID): P
  f2(v0: ID, v1: ID, v2: ID, v3: ID): P
  f3(v0: ID, v1: ID, v2: ID, v3: ID): P
  look(v0: ID, v1: ID, v2: ID, v3: ID): P
  readOne(a: ID!): P
  readTwo(a: ID!, b: ID): P
  readMay(a: ID, b: ID): P
  readIn(in: In): P
}
type Mutation {
  makeOne(a: ID!): P
  makeTwo(a: ID!, b: ID): P
  makeMay(a: ID, b: ID): P
  makeIn(in: In): P
}`

// planGraph is a random app over planSDL: what each value's fallback reads,
// what the lookup reads, and what fills the arguments a and b.
type planGraph struct {
	list     []byte
	says     string // the graph, for a failure
	noAnswer [planValues]bool
}

// planDocument is a random query of field that reads values: !, or nullable,
// and its Pick, which may read one more. A value below is one it may need, so
// that no fallbacks need each other in a circle.
func planDocument(r *rand.Rand, field string, below int) (query, pick string) {
	var vars, args []string
	pick = "." + field + ".id"
	for i := range planValues {
		typ := ""
		switch r.IntN(5) {
		case 0:
			typ = "ID"
		case 1:
			if typ = "ID"; i < below {
				typ = "ID!"
			}
		case 2:
			if r.IntN(4) == 0 {
				pick += fmt.Sprintf(` + ($v%d // "none")`, i)
			}
		}
		if typ != "" {
			vars, args = append(vars, fmt.Sprintf("$v%d: %s", i, typ)), append(args, fmt.Sprintf("v%d: $v%d", i, i))
		}
	}
	if vars == nil {
		return "query { " + field + " { id } }", pick
	}
	return "query(" + strings.Join(vars, ", ") + ") { " + field + "(" + strings.Join(args, ", ") + ") { id } }", pick
}

func newPlanGraph(t *testing.T, r *rand.Rand) *planGraph {
	t.Helper()
	g := &planGraph{}
	values, lookup := map[string]*commandspec.Value{}, &commandspec.Resolve{}
	for i := range planValues {
		name := fmt.Sprint("v", i)
		v := &commandspec.Value{Flag: commandspec.Ptr(name)}
		if r.IntN(4) > 0 {
			v.Fallback = &commandspec.Fallback{}
			v.Fallback.Query, v.Fallback.Pick = planDocument(r, fmt.Sprint("f", i), i)
			g.noAnswer[i] = r.IntN(6) == 0
			g.says += fmt.Sprintf("%s: %s pick %s, answers %v\n", name, v.Fallback.Query, v.Fallback.Pick, !g.noAnswer[i])
		}
		if r.IntN(8) == 0 {
			v.Default = commandspec.Ptr("default-" + name)
			g.says += name + " has a default\n"
		}
		values[name] = v
	}
	lookup.Query, _ = planDocument(r, "look", planValues)
	lookup.Pick = ".look.id"
	if r.IntN(3) == 0 {
		lookup.Uses = []string{fmt.Sprint("v", r.IntN(planValues))}
		lookup.Pick += " + $" + lookup.Uses[0]
	}
	g.says += fmt.Sprintf("look: %s uses %v\n", lookup.Query, lookup.Uses)
	sources := map[string]*commandspec.ArgSource{}
	for _, arg := range []string{"a", "b"} {
		sources[arg] = &commandspec.ArgSource{Value: fmt.Sprint("v", r.IntN(planValues))}
		if r.IntN(3) == 0 {
			sources[arg] = &commandspec.ArgSource{Resolve: "look"}
		}
		g.says += fmt.Sprintf("%s: %+v\n", arg, *sources[arg])
	}
	g.list = genListWith(t, planSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = values
		m.Arguments = map[string]*commandspec.ListBinding{"look": {Resolve: lookup}}
		for _, c := range m.Commands {
			if !strings.HasPrefix(c.Field, "read") && !strings.HasPrefix(c.Field, "make") {
				continue
			}
			for _, a := range c.Args {
				if s := sources[a.Name[strings.LastIndex(a.Name, ".")+1:]]; s != nil {
					a.Source, a.Flag = s, a.Name[len(a.Name)-1:]+"-id"
				}
			}
			if err := m.Rename(c.Field, c.Field); err != nil {
				return err
			}
		}
		m.Add(runCommand(nil))
		m.Command("run").Values = []string{"v0", "v1", "v2", "v3"}
		return nil
	}))
	return g
}

// planRequest is one request: its field and variables, and its answer.
type planRequest struct {
	field, doc string
	vars       map[string]any
	answer     string
}

func (q planRequest) String() string { return q.field + sentJSON(q.vars) }

// run is one run of the graph's app; each answer names what it was asked.
func (g *planGraph) run(t *testing.T, app map[string]string, handle Handler, args ...string) (result, []planRequest) {
	t.Helper()
	e := newEnv(t, g.list)
	for k, v := range app {
		e.appValues[k] = v
	}
	e.setup = func(a *App) {
		if handle == nil {
			handle = func(*Ctx) error { return nil }
		}
		a.Handle("run", handle)
	}
	answer := func(field string, vars map[string]any) string {
		h := fnv.New32a()
		_, _ = h.Write([]byte(field + sentJSON(vars)))
		return fmt.Sprintf("%s-%x", field, h.Sum32())
	}
	for _, field := range []string{"f0", "f1", "f2", "f3", "look", "readOne", "readTwo", "readMay", "readIn", "makeOne", "makeTwo", "makeMay", "makeIn"} {
		e.fake.handlers[field] = func(q gqlReq) (int, string, map[string]string) {
			id := `"` + answer(field, q.Variables) + `"`
			if field[0] == 'f' && g.noAnswer[field[1]-'0'] {
				id = "null"
			}
			return 200, `{"data":{"` + field + `":{"id":` + id + `}}}`, nil
		}
	}
	r := e.run("", args...)
	var out []planRequest
	for _, q := range e.fake.requests() {
		field := rootFieldRe.FindStringSubmatch(q.Query)[1]
		out = append(out, planRequest{field, q.Query, q.Variables, answer(field, q.Variables)})
	}
	return r, out
}

// TestARunFollowsItsPlan (blind test 9, K11, K12, K13) walks random graphs of
// values: chains and circles of fallbacks (a needed, a nullable variable, a
// $value in Pick), lookups over them, defaults, fallbacks that find nothing ×
// the app's settings × flags typed, one or two × arguments given themselves ×
// queries and mutations, needed and optional arguments, fields of an object.
// Nothing here knows the plan; what has to hold of any is checked:
//   - a typed flag changes what is sent, or the run is exit 2, nothing sent;
//   - one refused as having nothing to fill is one the run does not need: without
//     it neither the value's lookup nor its other sources are used;
//   - a dry run ends as the run and lists its lookups, in order, with the same
//     variables once the stand-ins are replaced by what the run found;
//   - each value's fallback is asked the same question by every command and
//     every order of Ctx.Value.
func TestARunFollowsItsPlan(t *testing.T) {
	t.Parallel()
	matrix(t)
	const graphs, parts = 160, 8
	refused, ran := make([]int, parts), make([]int, parts)
	t.Run("graphs", func(t *testing.T) {
		for part := range parts {
			t.Run(fmt.Sprint(part), func(t *testing.T) {
				t.Parallel()
				for n := part; n < graphs; n += parts {
					r := rand.New(rand.NewPCG(9, uint64(n)))
					g := newPlanGraph(t, r)
					w := &planWalk{t: t, g: g, app: map[string]string{}, asked: map[string]string{}}
					for i := range planValues {
						if r.IntN(4) == 0 {
							name := fmt.Sprint("v", i)
							w.app[name] = "app-" + name
						}
					}
					w.orders(r)
					for _, command := range []string{"readOne", "readTwo", "readMay", "readIn", "makeOne", "makeTwo", "makeMay", "makeIn"} {
						w.command(command, nil, nil)
						for range 4 {
							var typed []int
							for i := range planValues {
								if r.IntN(3) == 0 {
									typed = append(typed, i)
								}
							}
							var own []string
							if r.IntN(3) == 0 {
								own = []string{"--a-id", "A"}
							}
							w.command(command, typed, own)
						}
					}
					refused[part], ran[part] = refused[part]+w.refused, ran[part]+w.ran
					if t.Failed() {
						t.Fatalf("graph %d, the app gives %v:\n%s", n, w.app, g.says)
					}
				}
			})
		}
	})
	total := func(of []int) (sum int) {
		for _, n := range of {
			sum += n
		}
		return sum
	}
	if total(refused) < 200 || total(ran) < 1000 {
		t.Errorf("%d flags refused, %d runs: the graphs say little", total(refused), total(ran))
	}
}

// planWalk is the runs of one graph with one set of app settings.
type planWalk struct {
	t            *testing.T
	g            *planGraph
	app          map[string]string
	asked        map[string]string // the question each value's fallback was asked
	refused, ran int
}

// same checks that a value's fallback is always asked the same question.
func (w *planWalk) same(what string, reqs []planRequest) {
	w.t.Helper()
	for _, q := range reqs {
		if q.field[0] != 'f' {
			continue
		}
		if was, ok := w.asked[q.field]; ok && was != q.String() {
			w.t.Errorf("%s asks %s, and another run or order %s", what, q, was)
		}
		w.asked[q.field] = q.String()
	}
}

// orders asks for every value in Go, in several orders.
func (w *planWalk) orders(r *rand.Rand) {
	w.t.Helper()
	found := map[int]string{}
	for range 6 {
		order := r.Perm(planValues)
		res, reqs := w.g.run(w.t, w.app, func(c *Ctx) error {
			for _, i := range order {
				v, source, err := c.Value(fmt.Sprint("v", i))
				got := fmt.Sprint(v, " ", source, " ", err)
				if was, ok := found[i]; ok && was != got {
					w.t.Errorf("Ctx.Value of v%d in the order %v: %s, in another %s", i, order, got, was)
				}
				found[i] = got
			}
			return nil
		}, "run")
		if res.code != 0 {
			w.t.Errorf("the order %v: exit %d %s", order, res.code, res.stderr)
		}
		w.same(fmt.Sprint("the order ", order), reqs)
	}
}

// command runs one command line and checks what has to hold of it.
func (w *planWalk) command(command string, typed []int, own []string) {
	w.t.Helper()
	line := func(but int, text string) []string {
		args := append([]string{command}, own...)
		for _, i := range typed {
			if i == but && text != "" {
				args = append(args, fmt.Sprint("--v", i), text)
			} else if i != but {
				args = append(args, fmt.Sprint("--v", i), fmt.Sprint("typed-", i))
			}
		}
		return args
	}
	args := line(-1, "")
	r, reqs := w.g.run(w.t, w.app, nil, args...)
	if w.ran++; typed == nil && own == nil {
		w.same(command, reqs)
	}
	w.dry(args, r, reqs)
	if r.code != 0 {
		found := slices.ContainsFunc(reqs, func(q planRequest) bool { return q.field == command })
		if r.code != commandspec.ExitUsage && r.code != commandspec.ExitNotFound || found {
			w.t.Errorf("%v: exit %d after %v: %s", args, r.code, reqs, r.stderr)
		}
	}
	for _, i := range typed {
		name := fmt.Sprint("v", i)
		if strings.Contains(r.stderr, "--"+name+" has nothing to fill") {
			w.refused++
			if len(reqs) > 0 {
				w.t.Errorf("%v: refused after %v", args, reqs)
			}
			without, sent := w.g.run(w.t, w.app, nil, line(i, "")...)
			for _, q := range sent {
				if without.code == 0 && (q.field == fmt.Sprint("f", i) || strings.Contains(q.String(), "app-"+name) || strings.Contains(q.String(), "default-"+name)) {
					w.t.Errorf("%v: refused, and without it the run asks for %s: %v: %s", args, name, sent, r.stderr)
				}
			}
			continue
		}
		if r.code != 0 {
			continue
		}
		if _, other := w.g.run(w.t, w.app, nil, line(i, "another")...); fmt.Sprint(other) == fmt.Sprint(reqs) {
			w.t.Errorf("%v: exit 0, and --%s is dropped: sent %v", args, name, reqs)
		}
	}
}

// dry checks the dry run of a command line against the run.
func (w *planWalk) dry(args []string, r result, reqs []planRequest) {
	w.t.Helper()
	d, sent := w.g.run(w.t, w.app, nil, append(slices.Clone(args), "--dry-run")...)
	if len(sent) > 0 {
		w.t.Errorf("%v: the dry run sent %v", args, sent)
	}
	if d.code != 0 || r.code != 0 {
		// Only what a lookup finds can make them differ.
		if d.code != r.code && len(reqs) == 0 {
			w.t.Errorf("%v: exit %d, the dry run %d: %s %s", args, r.code, d.code, r.stderr, d.stderr)
		}
		return
	}
	var out struct {
		Lookups []struct {
			Document, Fallback, Resolve string
			Variables                   map[string]any
		}
		Variables map[string]any
	}
	if err := json.Unmarshal([]byte(d.stdout), &out); err != nil {
		w.t.Fatalf("%v: %v: %s", args, err, d.stdout)
	}
	// A fallback that finds nothing leaves what it was for out, which a dry
	// run cannot know.
	for _, q := range reqs {
		if q.field[0] == 'f' && w.g.noAnswer[q.field[1]-'0'] {
			return
		}
	}
	if len(out.Lookups) != len(reqs)-1 {
		w.t.Errorf("%v: %d lookups listed, the run sent %v: %s", args, len(out.Lookups), reqs, d.stdout)
		return
	}
	found := map[string]string{} // by stand-in, the text a Pick may add to included
	real := func(vars map[string]any) string {
		text := sentJSON(vars)
		for in, answer := range found {
			text = strings.ReplaceAll(text, `"`+in+`"`, `"`+answer)
		}
		return text
	}
	matches := func(listed, sent map[string]any) bool {
		a, b := strings.Split(real(listed), ","), strings.Split(sentJSON(sent), ",")
		return slices.EqualFunc(a, b, func(x, y string) bool { return x == y || strings.HasPrefix(y, strings.TrimRight(x, "}")) })
	}
	for i, l := range out.Lookups {
		if l.Document != reqs[i].doc || !matches(l.Variables, reqs[i].vars) {
			w.t.Errorf("%v: lookup %d listed as %s %s, sent %s %s", args, i, l.Document, real(l.Variables), reqs[i].doc, sentJSON(reqs[i].vars))
		}
		in := "$resolved:" + l.Resolve
		if l.Fallback != "" {
			in = "$fallback:" + l.Fallback
		}
		found[in] = reqs[i].answer
	}
	if last := reqs[len(reqs)-1]; !matches(out.Variables, last.vars) {
		w.t.Errorf("%v: the dry run shows %s, sent %s", args, real(out.Variables), last)
	}
}
