package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// This file walks the Precedence table of docs/commands/values.md as one
// matrix: each source there or not, for each shape an argument has, every way
// to run it, and what the pages say of a run with nothing given.

// placed is an argument x, or a field x at any depth of an input object, and
// which of the types on the way to it are non-null.
type placed struct {
	name string
	path []string // "x"; "in", "x"; "in", "sub", "x"
	// must says of each name in path whether it is non-null.
	must []bool
	list bool
}

// placedShapes are the shapes of an argument: flat, in an object, in an
// object of an object × each of them non-null or not × a list where flat or
// one object deep.
func placedShapes(flatOnly bool) []placed {
	var out []placed
	for depth := 1; depth <= 3 && (!flatOnly || depth == 1); depth++ {
		for bits := range 1 << depth {
			for _, list := range []bool{false, true} {
				if depth == 3 && list {
					continue
				}
				p := placed{name: fmt.Sprintf("Case%d", len(out)), list: list, path: []string{"in", "sub", "x"}[:depth]}
				if depth < 3 {
					p.path = []string{"in", "x"}[2-depth:]
				}
				for i := range depth {
					p.must = append(p.must, bits>>i&1 == 1)
				}
				out = append(out, p)
			}
		}
	}
	return out
}

func (p placed) String() string {
	s := ""
	for i, name := range p.path {
		s += name + map[bool]string{true: "! ", false: " "}[p.must[i]]
	}
	return s + map[bool]string{true: "list", false: "one"}[p.list]
}

// sdl is the shape's query, mutation and paged query, and its input types.
func (p placed) sdl() (query, mutation, types string) {
	bang := func(i int) string { return map[bool]string{true: "!", false: ""}[p.must[i]] }
	last := len(p.path) - 1
	typ := map[bool]string{true: "[ID!]", false: "ID"}[p.list] + bang(last)
	for i := last; i > 0; i-- {
		name := fmt.Sprintf("In%s%d", p.name, i)
		types += fmt.Sprintf("input %s { %s: %s note: String }\n", name, p.path[i], typ)
		typ = name + bang(i-1)
	}
	arg := p.path[0] + ": " + typ
	return fmt.Sprintf("read%s(%s): P\npage%s(%s, first: Int, after: String): PC!\n", p.name, arg, p.name, arg), fmt.Sprintf("make%s(%s): P\n", p.name, arg), types
}

// vars are the variables of a call that sends x, with nothing beside it.
func (p placed) vars(x any) map[string]any {
	for i := len(p.path) - 1; i >= 0; i-- {
		x = map[string]any{p.path[i]: x}
	}
	return x.(map[string]any)
}

// precedence is one list of the matrix: what fills x, where its value comes
// from, whether a hook gave x a default, and what flags there are.
type precedence struct {
	source, from string
	hookDefault  bool
	flags        string
}

func (pc precedence) String() string {
	return fmt.Sprintf("%s from %s, default %v, %s", pc.source, pc.from, pc.hookDefault, pc.flags)
}

// Where the value the source reads comes from: its flag typed, the app, its
// Default, a Fallback, a Fallback that finds nothing, none.
var precedenceFrom = []string{"flag", "app", "default", "fallback", "fallback of nothing", "nothing"}

// The flags there are: the argument's beside the value's, one name for both,
// or the value's alone (m.Fill, or a hook that takes the argument's away).
const (
	flagsBoth   = "two flags"
	flagsShared = "one name"
	flagsValue  = "the value's flag"
)

// precedenceList has every shape filled as pc says.
func precedenceList(t *testing.T, pc precedence, shapes []placed, mode string) []byte {
	t.Helper()
	queries, mutations, types := "", "", ""
	for _, p := range shapes {
		q, m, i := p.sdl()
		queries, mutations, types = queries+q, mutations+m, types+i
	}
	sdl := types + "type P { id: ID! }\ntype PI { hasNextPage: Boolean! endCursor: String }\ntype PC { nodes: [P!]! pageInfo: PI! }\ntype K { v: ID }\n" +
		"type Query {\nkey: K\nlook(v: ID!): P\n" + queries + "}\ntype Mutation {\n" + mutations + "}\n"
	return genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		v := &commandspec.Value{Flag: commandspec.Ptr("v")}
		if pc.flags == flagsShared {
			v.Flag = commandspec.Ptr("x")
		}
		switch pc.from {
		case "default":
			v.Default = commandspec.Ptr("vd")
		case "fallback", "fallback of nothing":
			v.Fallback = &commandspec.Fallback{Query: "query { key { v } }", Pick: ".key.v"}
		}
		m.Values = map[string]*commandspec.Value{"v": v}
		look := func(pick string) *commandspec.ListBinding {
			return &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: []string{"v"}, Query: "query($v: ID!) { look(v: $v) { id } }", Pick: pick}}
		}
		if pc.source == "lookup" {
			m.Arguments = map[string]*commandspec.ListBinding{"one": look(".look.id"), "many": look("[.look.id]")}
		}
		for _, p := range shapes {
			for _, field := range []string{"read", "page", "make"} {
				c := m.Field(field + p.name)
				if err := m.Rename(c.Field, c.Field); err != nil {
					return err
				}
				if field == "page" {
					if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "first", Cursor: "after", HasNext: ".pageInfo.hasNextPage", Next: ".pageInfo.endCursor", Items: ".nodes"}); err != nil {
						return err
					}
				}
				a := c.Arg(strings.Join(p.path, "."))
				if a.Flag = "x"; pc.flags == flagsValue {
					a.Flag = ""
				}
				switch {
				case pc.source == "lookup" && p.list:
					a.Source = &commandspec.ArgSource{Resolve: "many"}
				case pc.source == "lookup":
					a.Source = &commandspec.ArgSource{Resolve: "one"}
				case pc.source == "value":
					a.Source = &commandspec.ArgSource{Value: "v"}
				}
				if pc.hookDefault {
					if a.Default, a.SendDefault = any("hd"), true; p.list {
						a.Default = []any{"hd"}
					}
				}
				if mode == commandspec.ModeWrap {
					c.Custom = &commandspec.CustomSpec{Mode: mode}
				}
			}
		}
		if mode == commandspec.ModeAdd {
			run := runCommand(nil)
			run.Values = []string{"v"}
			m.Add(run)
		}
		return nil
	}))
}

// want is what a run of shape p sends for x (a text or a list of one), nil
// for nothing; refused says that it is exit 2.
func (pc precedence) want(p placed, typed, dry bool) (x any, refused bool) {
	text := map[string]string{"app": "va", "default": "vd", "fallback": "vf"}[pc.from]
	if typed {
		text = "vt"
	}
	pending := dry && strings.HasPrefix(pc.from, "fallback")
	if pending {
		text = "$fallback:v"
	}
	switch {
	case typed && pc.flags == flagsShared: // the argument's own flag
	case text == "" || pc.source == "none":
		if text = "hd"; !pc.hookDefault {
			// Nothing gives x: the run is refused where the call needs it, or
			// the object it is in.
			return nil, p.must[0]
		}
	case pc.source == "lookup" && dry:
		return "$resolved:" + map[bool]string{true: "many", false: "one"}[p.list], false
	case pc.source == "lookup":
		text = "got " + text
	}
	if p.list && text != "$fallback:v" {
		return []any{text}, false
	}
	return text, false
}

// checkPrecedence runs field in a mode and compares what is sent.
func checkPrecedence(t *testing.T, list []byte, pc precedence, p placed, field, mode string, bare bool) (refused bool) {
	t.Helper()
	dry := mode == "dry run"
	at := fmt.Sprintf("%s: %s%s (%s), %s", pc, field, p.name, p, mode)
	name := field + p.name
	e := newEnv(t, list)
	e.fake.on("key", map[bool]string{true: `{"v":null}`, false: `{"v":"vf"}`}[pc.from == "fallback of nothing"])
	e.fake.handlers["look"] = func(r gqlReq) (int, string, map[string]string) {
		return 200, fmt.Sprintf(`{"data":{"look":{"id":"got %v"}}}`, r.Variables["v"]), nil
	}
	e.fake.on(name, `{"id":"ok"}`)
	if field == "page" {
		e.fake.on(name, `{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
	}
	args := []string{name}
	switch mode {
	case "call":
		args = []string{"run"}
		e.setup = func(a *App) {
			a.Handle("run", func(c *Ctx) error { _, err := c.Call(name, nil); return err })
		}
	case "wrap":
		e.setup = func(a *App) {
			for _, c := range decodeList(t, list).Commands {
				if c.Custom != nil {
					a.Wrap(c.Name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
				}
			}
		}
	case "all pages":
		args = append(args, "--all")
	case "dry run":
		args = append(args, "--dry-run")
	}
	typed := pc.from == "flag" && !bare
	switch {
	case typed && pc.flags == flagsShared:
		args = append(args, "--x", "vt")
	case typed:
		args = append(args, "--v", "vt")
	case pc.from == "app" && !bare:
		e.appValues["v"] = "va"
	}
	if bare && (pc.from == "flag" || pc.from == "app") {
		pc.from = "nothing"
	}
	x, refused := pc.want(p, typed, dry)
	r := e.run("", args...)
	if refused {
		asked := 0
		if pc.from == "fallback of nothing" {
			asked = 1 // only its answer says that there is none
		}
		if n := len(e.fake.requests()); r.code != commandspec.ExitUsage || n > asked {
			t.Errorf("%s: exit %d after %d requests, want 2: %s%s", at, r.code, n, r.stdout, r.stderr)
		}
		return true
	}
	if r.code != 0 {
		t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
		return true
	}
	got, _ := lastSent(t, e, r, dry)
	maps.DeleteFunc(got, func(name string, _ any) bool { return name == "first" || name == "after" })
	want := map[string]any{}
	if x != nil {
		want = p.vars(x)
	}
	if a, b := sentJSON(got), sentJSON(want); a != b {
		t.Errorf("%s: sent %s, want %s", at, a, b)
	}
	return false
}

// TestPrecedence (blind test 9, K1, K3, K4): where an argument's value comes
// from, as the Precedence table has it: a value or a lookup, or neither × the
// value's sources × a hook's default × an argument, a field or a field of a
// field × each needed or not × one or a list × query, mutation, paged query ×
// a run, a dry run, every page, a wrapped command, Ctx.Call × an argument with
// a flag beside the value's, of the same name, or none.
//
// The earlier guards each walked a slice: J12's had optional objects, J26's a
// needed object with a needed field, J47's no two flags of one name, and none
// a hook's default beside a source.
func TestPrecedence(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, pc := range precedenceCases() {
		t.Run(pc.String(), func(t *testing.T) {
			t.Parallel()
			shapes := placedShapes(pc.flags != flagsBoth)
			for mode, of := range map[string]string{"": "read make page", "dry run": "read make", "all pages": "page"} {
				list := precedenceList(t, pc, shapes, "")
				for _, p := range shapes {
					for _, field := range strings.Fields(of) {
						checkPrecedence(t, list, pc, p, field, mode, false)
					}
				}
			}
			for mode, custom := range map[string]string{"call": commandspec.ModeAdd, "wrap": commandspec.ModeWrap} {
				if mode == "call" && pc.flags == flagsShared && pc.from == "flag" {
					continue // the argument has its flag on its own command alone
				}
				list := precedenceList(t, pc, shapes, custom)
				for _, p := range shapes {
					checkPrecedence(t, list, pc, p, "make", mode, false)
				}
			}
		})
	}
}

func precedenceCases() []precedence {
	var out []precedence
	for _, source := range []string{"value", "lookup", "none"} {
		for _, from := range precedenceFrom {
			for _, def := range []bool{false, true} {
				for _, flags := range []string{flagsBoth, flagsShared, flagsValue} {
					if source == "none" && (from != "nothing" || flags != flagsBoth) {
						continue
					}
					out = append(out, precedence{source, from, def, flags})
				}
			}
		}
	}
	return out
}

// TestPagesSayRequiredAsTheRunDoes (blind test 9, K2 and K4): for each
// combination of TestPrecedence's, the command is run with nothing given and
// no setting of the app: help, describe and llms.txt call something of it
// required exactly where that run is exit 2. A fallback counts as finding
// something: only the API's answer says that it does not.
func TestPagesSayRequiredAsTheRunDoes(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, pc := range precedenceCases() {
		if pc.from == "flag" || pc.from == "app" || pc.from == "fallback of nothing" {
			continue // bare, the first two are a value that nothing gives
		}
		t.Run(pc.String(), func(t *testing.T) {
			t.Parallel()
			shapes := placedShapes(pc.flags != flagsBoth)
			list := precedenceList(t, pc, shapes, "")
			page := newEnv(t, list).run("", "describe", "--llms").stdout
			for _, p := range shapes {
				for _, field := range []string{"read", "make", "page"} {
					refused := checkPrecedence(t, list, pc, p, field, "", true)
					name := field + p.name
					pages := map[string]string{
						"help": newEnv(t, list).run("", name, "--help").stdout, "llms.txt": llmsSection(page, "acme", name),
						"describe": newEnv(t, list).run("", "describe", "--json", name).stdout,
					}
					for where, text := range pages {
						says, when := saysRequired(text), strings.Contains(text, "required when")
						if where == "describe" {
							says, when = describesRequired(t, text)
						}
						if says != refused {
							t.Errorf("%s: %s (%s): %s says required: %v, a run with nothing given is refused: %v\n%s", pc, name, p, where, says, refused, text)
						}
						if given, runs := heldRun(t, list, p, name); runs && (given && !says && !when || when && !given) {
							t.Errorf("%s: %s (%s): %s says required: %v, or once an object is given: %v; a run with the object that x is in is refused: %v\n%s", pc, name, p, where, says, when, given, text)
						}
					}
				}
			}
		})
	}
}

// heldRun runs a command with the object that x is in given as JSON, without
// x: refused is exit 2; runs is false where x is in none.
func heldRun(t *testing.T, list []byte, p placed, name string) (refused, runs bool) {
	t.Helper()
	if len(p.path) == 1 {
		return false, false
	}
	e := newEnv(t, list)
	e.fake.on("key", `{"v":"vf"}`)
	e.fake.on("look", `{"id":"i"}`)
	e.fake.on(name, `{"id":"ok","nodes":[],"pageInfo":{"hasNextPage":false}}`)
	object := map[int]string{2: `{"note":"n"}`, 3: `{"sub":{"note":"n"}}`}[len(p.path)]
	return e.run("", name, "--in-json", object).code != 0, true
}

// saysRequired reports whether a page calls something required for every run.
func saysRequired(text string) bool {
	return strings.Contains(strings.ReplaceAll(text, "required when", ""), "required")
}

// describesRequired is saysRequired of describe --json, and whether it says
// that something is required once an object is given.
func describesRequired(t *testing.T, text string) (always, when bool) {
	t.Helper()
	type input struct {
		Required     bool
		RequiredWhen string
	}
	var d struct {
		Command struct{ Flags, Values []input }
	}
	if err := json.Unmarshal([]byte(text), &d); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	for _, i := range append(d.Command.Flags, d.Command.Values...) {
		always, when = always || i.Required, when || i.RequiredWhen != ""
	}
	return always, when
}

// TestOneFlagIsOneThing (blind test 9, K4): a flag that an argument and a
// value both have by name. Where the value fills the argument, the flag typed
// once gives the argument, and so the value to all that reads it; where it
// does not, the flag is the argument's alone and gives no lookup its value.
// It is never "nothing to fill", and each page says when a run needs it.
func TestOneFlagIsOneThing(t *testing.T) {
	t.Parallel()
	const sdl = `type P { id: ID! }
type Query { look(zone: ID!): P  fill(zone: ID!): P  both(zone: ID!, near: ID): P  reads(zone: ID!, placeId: ID): P  other(zone: ID, placeId: ID): P  word(zone: ID!): P }`
	list := func(custom string) []byte {
		return genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Values = map[string]*commandspec.Value{"zone": {Doc: "the zone"}}
			m.Arguments = map[string]*commandspec.ListBinding{"place": {Resolve: &commandspec.Resolve{Uses: []string{"zone"}, Query: "query($zone: ID!) { look(zone: $zone) { id } }", Pick: ".look.id"}}}
			for _, f := range []string{"fill", "both", "reads", "word"} {
				m.Field(f).Arg("zone").Source = &commandspec.ArgSource{Value: "zone"}
			}
			m.Field("both").Arg("near").Source = &commandspec.ArgSource{Value: "zone"}
			for _, f := range []string{"reads", "other"} {
				m.Field(f).Arg("placeId").Source = &commandspec.ArgSource{Resolve: "place"}
			}
			m.Field("word").Arg("zone").Positional = 1
			if custom != "" {
				m.Field("fill").Custom = &commandspec.CustomSpec{Mode: custom}
			}
			return nil
		}))
	}
	// What is typed and the app's setting: what is sent, or the refusal.
	for in, want := range map[[2]string]string{
		{"fill --zone z1", ""}:                 `{"zone":"z1"}`,
		{"fill --zone z1", "za"}:               `{"zone":"z1"}`,
		{"fill", "za"}:                         `{"zone":"za"}`,
		{"fill", ""}:                           "zone is not set; give it with --zone, or the app's settings",
		{"both --zone z1", ""}:                 `{"near":"z1","zone":"z1"}`,
		{"both --zone z1 --near z2", ""}:       `{"near":"z2","zone":"z1"}`,
		{"both --near z2", "za"}:               `{"near":"z2","zone":"za"}`,
		{"reads --zone z1", ""}:                `{"placeId":"in z1","zone":"z1"}`,
		{"reads --zone z1 --place-id p", ""}:   `{"placeId":"p","zone":"z1"}`,
		{"reads --place-id p", "za"}:           `{"placeId":"p","zone":"za"}`,
		{"other --zone z1", ""}:                `{"zone":"z1"}`, // the argument's own: the lookup has no zone
		{"other --zone z1", "za"}:              `{"placeId":"in za","zone":"z1"}`,
		{"other --zone z1 --place-id p", "za"}: `{"placeId":"p","zone":"z1"}`,
		{"word z1", ""}:                        `{"zone":"z1"}`,
		{"word --zone z1", "za"}:               `{"zone":"z1"}`,
		{"word", "za"}:                         `{"zone":"za"}`,
	} {
		line, app := in[0], in[1]
		for _, custom := range []string{"", commandspec.ModeWrap} {
			e := newEnv(t, list(custom))
			e.fake.handlers["look"] = func(r gqlReq) (int, string, map[string]string) {
				return 200, fmt.Sprintf(`{"data":{"look":{"id":"in %v"}}}`, r.Variables["zone"]), nil
			}
			name, _, _ := strings.Cut(line, " ")
			e.fake.on(name, `{"id":"ok"}`)
			if app != "" {
				e.appValues["zone"] = app
			}
			if custom != "" {
				e.setup = func(a *App) {
					a.Wrap("fill", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
						if v, _, err := c.Value("zone"); err != nil || !strings.Contains(want, v) {
							t.Errorf("%s: c.Value gives %q, %v", line, v, err)
						}
						return next()
					})
				}
			}
			r := e.run("", strings.Fields(line)...)
			if !strings.HasPrefix(want, "{") {
				if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, want+`"`) {
					t.Errorf("%s: exit %d, want 2 saying %q: %s", line, r.code, want, r.stderr)
				}
				continue
			}
			if r.code != 0 {
				t.Errorf("%s (app %q): exit %d: %s", line, app, r.code, r.stderr)
				continue
			}
			if got, _ := lastSent(t, e, r, false); sentJSON(got) != want {
				t.Errorf("%s (app %q): sent %s, want %s", line, app, sentJSON(got), want)
			}
		}
	}
	e := newEnv(t, list(""))
	for name, want := range map[string]string{"fill": "(required unless the app's settings give it)", "word": "(required: the word ZONE or this flag, unless the app's settings give it)"} {
		if help := e.run("", name, "--help").stdout; !strings.Contains(lineWith(help, "--zone "), want) {
			t.Errorf("%s --help does not say %q:\n%s", name, want, help)
		}
	}
	if line := lineWith(e.run("", "other", "--help").stdout, "--zone "); strings.Contains(line, "required") {
		t.Errorf("other --help calls its own --zone required: %s", line)
	}
}

// TestAnObjectFromAValue (blind test 9, K1 and K2): an input object that a
// value fills whole × where the value comes from: its needed field is not
// called required where the value gives it, and a run agrees.
func TestAnObjectFromAValue(t *testing.T) {
	t.Parallel()
	for _, from := range []string{"default", "fallback", "nothing"} {
		list := genListWith(t, `input In { a: ID! b: ID } type Query { one(in: In!): ID  may(in: In): ID  key: String }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			v := &commandspec.Value{Flag: commandspec.Ptr("obj")}
			switch from {
			case "default":
				v.Default = commandspec.Ptr(`{"a":"1"}`)
			case "fallback":
				v.Fallback = &commandspec.Fallback{Query: "{ key }", Pick: ".key"}
			}
			m.Values = map[string]*commandspec.Value{"obj": v}
			for _, f := range []string{"one", "may"} {
				m.Field(f).Whole("in").Source = &commandspec.ArgSource{Value: "obj"}
			}
			return nil
		}))
		for _, name := range []string{"one", "may"} {
			e := newEnv(t, list)
			e.fake.on("key", `"{\"a\":\"1\"}"`)
			e.fake.on(name, `"ok"`)
			r := e.run("", name)
			refused := r.code != 0
			if want := from == "nothing" && name == "one"; refused != want {
				t.Errorf("%s from %s: exit %d: %s", name, from, r.code, r.stderr)
			}
			if r := e.run("", name, "--b", "2"); from != "nothing" {
				reqs := e.fake.requests()
				if got := sentJSON(reqs[len(reqs)-1].Variables); got != `{"in":{"a":"1","b":"2"}}` {
					t.Errorf("%s from %s, a field given beside it: sent %s: %s", name, from, got, r.stderr)
				}
			}
			if r := e.run("", name, "--dry-run"); (r.code != 0) != refused {
				t.Errorf("%s from %s, dry run: exit %d: %s", name, from, r.code, r.stderr)
			}
			if r := e.run("", name, "--b", "2", "--dry-run"); from != "nothing" && r.code != 0 {
				t.Errorf("%s from %s, a field given beside it, dry run: exit %d: %s", name, from, r.code, r.stderr)
			}
			if help := e.run("", name, "--help").stdout; saysRequired(help) != refused {
				t.Errorf("%s from %s: a run with nothing given is refused: %v, and help says:\n%s", name, from, refused, help)
			}
			if always, _ := describesRequired(t, e.run("", "describe", "--json", name).stdout); always != refused {
				t.Errorf("%s from %s: describe says required: %v, a run with nothing given is refused: %v", name, from, always, refused)
			}
		}
	}
}

// TestValuesNeededThroughAFallback (blind test 9, K2): a value that only
// another one's fallback reads is needed as that one is, and help says so.
func TestValuesNeededThroughAFallback(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Query { envOf(ws: ID!): ID  show(env: ID!): ID }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"ws": {}, "env": {Fallback: &commandspec.Fallback{Query: "query($ws: ID!) { envOf(ws: $ws) }", Pick: ".envOf"}}}
		return m.Fill(m.Field("show"), "env", "env")
	}))
	e := newEnv(t, list)
	if r := e.run("", "show"); r.code != commandspec.ExitUsage {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
	if line := lineWith(e.run("", "show", "--help").stdout, "--ws "); !strings.Contains(line, "required unless the app's settings") {
		t.Errorf("help says of --ws: %s", line)
	}
}
