package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// overSDL has an input object with an object in it, both with defaults, in a
// mutation and a paged query, each optional, needed and with a default of its
// own.
var overSDL = func() string {
	sdl := `scalar JSON
input Sub { p: String = "tp" q: Int = 5 r: ID }
input In { x: String y: String = "ty" z: Int = 2 t: ID first: Int after: String sub: Sub = {p: "dp", q: 6} }
type W { id: ID! }
type PI { hasNextPage: Boolean! endCursor: String }
type PC { nodes: [W!]! pageInfo: PI! }
`
	queries, mutations := "find: JSON text: String key: ID", ""
	for i, typ := range overShapes {
		queries += fmt.Sprintf(" page%d(d: %s): PC!", i, typ)
		mutations += fmt.Sprintf(" make%d(d: %s): W", i, typ)
	}
	return sdl + "type Query { " + queries + " }\ntype Mutation { " + mutations + " }"
}()

var overShapes = []string{"In", "In!", `In = {x: "S", first: 2, sub: {q: 7}}`}

// What the object is given by, beside the schema's default, and each of its
// fields. "typed" is the flag of the value that fills it.
var (
	overObjects = []string{"", "default", "default as text", "required", "typed", "app", "value's default", "fallback", "lookup"}
	overFields  = []string{"", "default", "app", "value's default", "fallback", "fallback of nothing", "lookup"}
	overPaths   = []string{"x", "z", "t", "sub.p", "sub.r"}
	overWays    = []string{"flags", "json", "hook", "wrap", "own call", "call", "call with the object"}
)

const (
	overWhole = `{"x":"X","y":"W","first":5,"sub":{"q":9}}` // what a hook, a value or a lookup gives
	overJSON  = `{"y":"j","sub":{"r":"j"}}`                 // what a person gives whole
)

// overCase is one list: the object's setting and its fields'.
type overCase struct {
	shape  int
	object string
	fields map[string]string
	mode   string
	hook   bool // a before hook gives the field y
}

func (oc overCase) String() string {
	return fmt.Sprintf("d: %s, the object %q, its fields %v, mode %q", overShapes[oc.shape], oc.object, oc.fields, oc.mode)
}

// overSource makes a value or a lookup of kind from that gives text, and is
// the source that reads it.
func overSource(m *commandgen.Model, name, from, text, query string) *commandspec.ArgSource {
	v := &commandspec.Value{Flag: commandspec.Ptr("v-" + name)}
	m.Values[name] = v
	switch from {
	case "value's default":
		v.Default = &text
	case "fallback", "fallback of nothing":
		v.Fallback = &commandspec.Fallback{Query: "{ " + query + " }", Pick: map[bool]string{true: "." + query, false: "null"}[from == "fallback"]}
	case "lookup":
		delete(m.Values, name)
		m.Arguments[name] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "{ " + query + " }", Pick: "." + query}}
		return &commandspec.ArgSource{Resolve: name}
	}
	return &commandspec.ArgSource{Value: name}
}

func (oc overCase) list(t *testing.T) []byte {
	return genListWith(t, overSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Values, m.Arguments = "acme", map[string]*commandspec.Value{}, map[string]*commandspec.ListBinding{}
		m.Add(runCommand(nil))
		if oc.hook {
			m.Hooks.Before = []commandspec.HookRef{{Hook: "late", Commands: []string{"make*", "page*"}}}
		}
		for _, name := range []string{fmt.Sprintf("make%d", oc.shape), fmt.Sprintf("page%d", oc.shape)} {
			c := m.Field(name)
			if err := m.Rename(name, name); err != nil {
				return err
			}
			if c.Kind == commandspec.KindQuery {
				if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "d.first", Cursor: "d.after", HasNext: ".pageInfo.hasNextPage", Next: ".pageInfo.endCursor", Items: ".nodes"}); err != nil {
					return err
				}
			}
			whole := c.Whole("d")
			switch oc.object {
			case "":
			case "default":
				_ = json.Unmarshal([]byte(overWhole), &whole.Default)
			case "default as text":
				whole.Default = overWhole
			case "required":
				whole.Required = true
			default:
				whole.Source = overSource(m, "obj", oc.object, overWhole, map[bool]string{true: "text", false: "find"}[oc.object == "fallback"])
			}
			for path, set := range oc.fields {
				a := c.Arg("d." + path)
				switch set {
				case "":
				case "default":
					a.Default = "f"
				default:
					a.Source = overSource(m, "f_"+strings.ReplaceAll(path, ".", "_"), set, "f", "key")
				}
			}
			for _, a := range c.Args {
				if a.Field != "" {
					a.Flag = strings.ReplaceAll(a.Field, ".", "-")
				}
			}
			if oc.mode != "" {
				c.Custom = &commandspec.CustomSpec{Mode: oc.mode}
			}
		}
		return nil
	}))
}

// want is the object that a run has to send, by the rule of the pages alone;
// ok is false where nothing gives it.
func (oc overCase) want(typed map[string]any, json bool, paged bool) (obj map[string]any, ok bool) {
	read := func(text string) map[string]any { v, _ := decodeInput([]byte(text)); return v.(map[string]any) }
	server := oc.shape == 2
	person := json // the person gave the object itself: only what it lacks is filled
	switch {
	case json:
		obj = read(overJSON)
	case oc.object == "typed":
		obj, person = read(overWhole), true
	case oc.object == "required" && server:
		obj = read(`{"x":"S","first":2,"sub":{"q":7}}`)
	case oc.object != "" && oc.object != "required":
		obj = read(overWhole)
	}
	size := any(nil)
	if obj != nil {
		size = obj["first"]
	}
	give := func(path string, v any) {
		if obj == nil {
			obj = map[string]any{}
		}
		if name, in := strings.CutPrefix(path, "sub."); in {
			if obj["sub"] == nil {
				obj["sub"] = map[string]any{}
			}
			obj["sub"].(map[string]any)[name] = v
			return
		}
		obj[path] = v
	}
	held := func(path string) bool { return pathOf(obj, path) != nil }
	kept := map[string]bool{}
	for path := range oc.fields {
		_, isTyped := typed[path]
		kept[path] = isTyped || person && held(path)
	}
	for path, v := range typed {
		give(path, v)
	}
	// What nobody typed goes over what the object is without it.
	start := func(sub bool) {
		if obj == nil {
			if obj = map[string]any{}; server {
				obj = read(`{"x":"S","first":2,"sub":{"q":7}}`)
			}
		}
		if sub && obj["sub"] == nil {
			obj["sub"] = read(`{"p":"dp","q":6}`)
		}
	}
	for path, set := range oc.fields {
		if set == "" || set == "fallback of nothing" || kept[path] {
			continue
		}
		start(strings.HasPrefix(path, "sub."))
		give(path, "f")
	}
	if paged {
		start(false)
		if give("first", 100); size != nil {
			give("first", size)
		}
	}
	return obj, obj != nil
}

// TestWhatIsTypedIsSentOverTheObject (blind test 9, K32 and K33): what gives
// an input object (its schema's default, a hook's, a value, a lookup, JSON,
// nothing) × random settings of its fields and of those of an object in it ×
// random fields given × flags, JSON beside them, a before hook, a wrapped command, a replaced
// one that calls itself, Ctx.Call × one request, every page, a dry run. Each
// field given is in the request; the rest of the object is what gave it, and
// one that nobody typed a field of keeps its default under what a value, a
// lookup, a hook's default or paging fills.
//
// TestPrecedence had each source on a field alone, and TestAnObjectFromAValue
// one field beside a filled object; no guard set both.
func TestWhatIsTypedIsSentOverTheObject(t *testing.T) {
	matrix(t)
	t.Parallel()
	for shape := range overShapes {
		for _, object := range overObjects {
			for _, way := range overWays {
				if object == "typed" && strings.HasPrefix(way, "call") {
					continue // another command does not have the value's flag
				}
				t.Run(fmt.Sprintf("%d, %s, %s", shape, object, way), func(t *testing.T) {
					t.Parallel()
					rng := rand.New(rand.NewPCG(uint64(shape), uint64(len(object)*100+len(way))))
					for range 12 {
						oc := overCase{shape: shape, object: object, fields: map[string]string{}, hook: way == "hook", mode: map[string]string{"wrap": commandspec.ModeWrap, "own call": commandspec.ModeReplace}[way]}
						for _, path := range overPaths {
							if path != "z" && rng.IntN(2) == 0 {
								oc.fields[path] = overFields[rng.IntN(len(overFields))]
							}
						}
						list := oc.list(t)
						for range 6 {
							typed := map[string]any{}
							for _, path := range overPaths {
								if rng.IntN(3) == 0 {
									typed[path] = map[bool]any{true: json.Number("3"), false: "typed"}[path == "z"]
								}
							}
							for _, mode := range []string{"", "all", "dry"} {
								checkOver(t, list, oc, way, typed, mode)
							}
						}
					}
				})
			}
		}
	}
}

func checkOver(t *testing.T, list []byte, oc overCase, way string, typed map[string]any, mode string) {
	t.Helper()
	looks := func(set string) bool { return strings.HasPrefix(set, "fallback") || set == "lookup" }
	if mode == "dry" && (looks(oc.object) || slices.ContainsFunc(slices.Collect(maps.Values(oc.fields)), looks)) {
		return // a stand-in stands for what only a lookup tells
	}
	name := fmt.Sprintf("%s%d", map[bool]string{true: "page", false: "make"}[mode == "all"], oc.shape)
	at := fmt.Sprintf("%s; %s, %s with %v", oc, name, way, typed)
	byJSON := way == "json" || way == "call with the object"
	e := newEnv(t, list)
	e.fake.on("find", overWhole)
	text, _ := json.Marshal(overWhole)
	e.fake.on("text", string(text))
	e.fake.on("key", `"f"`)
	e.fake.on(name, `{"id":"i","nodes":[],"pageInfo":{"hasNextPage":false}}`)
	if oc.object == "app" {
		e.appValues["obj"] = overWhole
	}
	for path, set := range oc.fields {
		if set == "app" {
			e.appValues["f_"+strings.ReplaceAll(path, ".", "_")] = "f"
		}
	}
	args, vars := []string{name}, map[string]any{}
	if byJSON && way == "json" {
		args = append(args, "--d-json", overJSON)
	} else if byJSON {
		v, _ := decodeInput([]byte(overJSON))
		vars["d"] = v
	}
	if oc.object == "typed" && !byJSON {
		args = append(args, "--v-obj", overWhole)
	}
	for i, path := range slices.Sorted(maps.Keys(typed)) {
		if strings.HasPrefix(way, "call") || way == "own call" && i%2 == 0 {
			vars["d."+path] = typed[path]
			continue
		}
		args = append(args, "--"+strings.ReplaceAll(path, ".", "-"), fmt.Sprint(typed[path]))
	}
	e.setup = func(a *App) {
		if oc.hook {
			a.Hook("late", func(h *HookCtx) error {
				d, _ := h.Variables["d"].(map[string]any)
				if d == nil {
					d = map[string]any{}
				}
				d["y"], h.Variables["d"] = "late", d
				return nil
			})
		}
		a.Handle("run", func(c *Ctx) error {
			if mode == "all" {
				_, err := c.CallAll(name, vars)
				return err
			}
			_, err := c.Call(name, vars)
			return err
		})
		for _, name := range []string{fmt.Sprintf("make%d", oc.shape), fmt.Sprintf("page%d", oc.shape)} {
			switch oc.mode {
			case commandspec.ModeWrap:
				a.Wrap(name, func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
			case commandspec.ModeReplace:
				a.Handle(name, func(c *Ctx) error { _, err := c.Call(name, vars); return err })
			}
		}
	}
	if strings.HasPrefix(way, "call") {
		args = []string{"run"}
	} else if mode == "all" {
		args = append(args, "--all")
	}
	if mode == "dry" {
		args = append(args, "--dry-run")
	}
	r := e.run("", args...)
	want, sent := oc.want(typed, byJSON, mode == "all")
	if way == "own call" && !sent && oc.shape == 1 || !sent && (oc.shape == 1 || oc.object == "required") {
		if r.code != commandspec.ExitUsage {
			t.Errorf("%s: exit %d, and nothing gives the object: %s", at, r.code, r.stderr)
		}
		return
	}
	if r.code != 0 {
		// A replaced command is checked with what the person gave, before its
		// handler gives the rest.
		if way != "own call" || oc.shape != 1 && oc.object != "required" || !strings.Contains(r.stderr, "is required") {
			t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
		}
		return
	}
	if oc.hook && mode != "dry" { // no hook runs in a dry run
		if want == nil {
			want, sent = map[string]any{}, true
		}
		want["y"] = "late"
	}
	got, _ := lastSent(t, e, r, mode == "dry")
	wants := map[string]any{}
	if sent {
		wants["d"] = output.Clone(want)
	}
	if a, b := sentJSON(got), sentJSON(wants); a != b {
		t.Errorf("%s:\nsent %s\nwant %s", at, a, b)
	}
}
