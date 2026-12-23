package commands

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A list made or changed by hand may hold an empty part anywhere. Mount,
// ValidateList, App.Check, describe and llms.txt refuse it with an error
// or work: they never panic. The parts are found by reflection, so a new
// field of the list is tried too. Blind test 7, I84.

// fullList is the shop's list with every pointer, slice, map and text of
// commandspec.List set somewhere (TestFullListIsFull).
func fullList(t testing.TB) *commandspec.List {
	t.Helper()
	l := decodeList(t, genList(t, shopSDL, hook(shopSettings)))
	ptr := commandspec.Ptr[string]
	l.GroupSummaries, l.ListVerb = map[string]string{"var": "Read and set variables"}, "list"
	l.AppFlags = &commandspec.FlagSettings{Flags: map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Name: "query", Short: "q"}}, ClashPrefix: "x-"}
	l.Paging.Cursor.Items, l.Paging.Offset.Items = "items", "items"
	l.Values["project"].Doc = "the project"
	l.Values["region"] = &commandspec.Value{Flag: ptr("region"), Fallback: &commandspec.Fallback{Query: "{ orders(first: 1) { nodes { id } } }", Pick: ".orders.nodes[0].id"}}
	l.Output.Default.TTY = commandspec.FormatTable
	l.Output.Formats["wide"] = &commandspec.Format{Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "ID", Path: ".id", Func: func(map[string]any) string { return "" }}}}
	l.Output.Formats["line"] = &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{.id}}"}
	l.Output.Formats["pdf"] = &commandspec.Format{Kind: commandspec.FormatGo, Name: "pdf"}
	l.Secrets.When, l.Secrets.AlwaysMask = map[string]string{"Variable.value": "secret"}, []string{"value"}
	l.Errors.Segment, l.Errors.Exits, l.Errors.Messages = map[string]int{"QUOTA": 70}, map[string]string{"70": "quota"}, map[string]string{"QUOTA": "ask for more"}
	l.Hooks = commandspec.Hooks{Before: []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}, After: []commandspec.HookRef{{Hook: "audit", Commands: []string{"order *"}}}}

	c := l.Command("order cancel")
	c.Aliases, c.Doc, c.Examples = []string{"order stop"}, "Cancels it.", []string{"acme order cancel 5"}
	c.Values, c.NoFlags = []string{"region"}, []string{commandspec.FlagJQ}
	c.SecretPaths, c.SecretWhen, c.SelectSecrets = []string{"key"}, map[string]string{"key": "secret"}, []string{"Order.key"}
	c.Answer = &commandspec.AnswerTypes{Lists: []string{"tags[]"}, Any: []string{"meta"}}
	c.Confirm = &commandspec.Confirm{Message: "Cancel {id}?", When: ".id", If: func(map[string]any) bool { return true }, Match: "id"}
	c.Output = &commandspec.CommandOutput{Default: "json", FormatFlag: "format", FormatShort: "f", Formats: []string{"json", "short"}, From: ".", Columns: []commandspec.Column{{Title: "ID", Path: ".id"}},
		Define: map[string]*commandspec.Format{"short": {Kind: commandspec.FormatLines, Path: ".id"}}}

	i := l.Command("import")
	i.Args = append(i.Args,
		&commandspec.Arg{Name: "grid", Var: "grid", Type: "[[Role!]!]", Kind: commandspec.ArgJSON, List: true, Flag: "grid", Short: "g", Doc: "rows", Items: &commandspec.InputField{Name: "grid", Type: "Role!", Kind: commandspec.ArgEnum, Choices: []string{"ADMIN"}}},
		&commandspec.Arg{Name: "loud", Var: "loud", Type: "Boolean", Kind: commandspec.ArgBool, Flag: "quiet", Invert: &commandspec.Invert{Flag: "quiet"}, Default: true},
		&commandspec.Arg{Name: "size", Var: "size", Type: "[String!]", Kind: commandspec.ArgString, List: true, Flag: "size", Choices: []string{"S", "M"}, Default: []any{"S"}},
		&commandspec.Arg{Name: "who", Var: "who", Type: "BuyerInput", Kind: commandspec.ArgObject, Flag: "who-json", Needs: []string{"name"}})
	l.Inputs["BuyerInput"] = &commandspec.InputType{Fields: []*commandspec.InputField{{Name: "name", Type: "String!", Kind: commandspec.ArgString}, {Name: "role", Type: "Role", Kind: commandspec.ArgEnum, Choices: []string{"ADMIN"}, HasDefault: true, Default: "ADMIN"}}}

	l.Types = map[string]*commandspec.InputField{"Tone": {Name: "Tone", Type: "Tone", Kind: commandspec.ArgEnum, Choices: []string{"LOUD"}}}

	l.Commands = append(l.Commands,
		&commandspec.Command{Name: "tail", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"file"}, Flags: map[string]*commandspec.CustomFlag{"level": {Type: commandspec.CustomFlagString, Doc: "the level", Short: "l", Choices: []string{"info"}}}}},
		&commandspec.Command{Name: "page", Kind: commandspec.KindQuery, Field: "things", Returns: "[Thing]", List: true, Document: "query($p: Int, $o: Int, $c: String, $n: Int) { things(p: $p, o: $o, c: $c, n: $n) { id } }", SelectPlaceholder: "id",
			Args:   []*commandspec.Arg{{Name: "p", Var: "p", Type: "Int", Kind: commandspec.ArgInt, Flag: "p"}, {Name: "limit", Var: "n", Type: "Int", Kind: commandspec.ArgInt, Global: commandspec.FlagLimit}},
			Paging: &commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Cursor: "c", Offset: "o", Page: "p", Next: ".next", HasNext: ".more", TotalPages: ".pages", Start: commandspec.Ptr(0), Items: ".", Keep: []string{"id"}}})
	return l
}

// emptied is one part of a list made empty: where it is and how.
type emptied struct {
	at    string // the path in this list: Commands[3].Args[0].Flag
	field string // the field alone: Arg.Flag
	how   string
}

// emptyPart makes the n-th part of l empty and says which; ok is false
// past the last one. The walk is in a fixed order.
func emptyPart(l *commandspec.List, n int) (done emptied, ok bool) {
	at := 0
	visit := func(p emptied, do func()) {
		if at == n {
			do()
			done, ok = p, true
		}
		at++
	}
	var walk func(v reflect.Value, path, field string)
	walk = func(v reflect.Value, path, field string) {
		if ok {
			return
		}
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
			visit(emptied{path, field, "nil"}, func() { v.SetZero() })
			if !ok {
				walk(v.Elem(), path, field)
			}
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Type().Field(i)
				walk(v.Field(i), strings.TrimPrefix(path+"."+f.Name, "."), v.Type().Name()+"."+f.Name)
			}
		case reflect.Func:
			if !v.IsNil() {
				visit(emptied{path, field, "nil"}, func() { v.SetZero() })
			}
		case reflect.Slice:
			if v.Len() == 0 {
				return
			}
			visit(emptied{path, field, "nil"}, func() { v.SetZero() })
			visit(emptied{path, field, "no items"}, func() { v.SetLen(0) })
			for i := range v.Len() {
				if ok {
					return
				}
				item := fmt.Sprintf("%s[%d]", path, i)
				if v.Index(i).Kind() == reflect.Struct {
					visit(emptied{item, field + "[]", "empty"}, func() { v.Index(i).SetZero() })
				}
				if !ok {
					walk(v.Index(i), item, field+"[]")
				}
			}
		case reflect.Map:
			if v.Len() == 0 {
				return
			}
			visit(emptied{path, field, "nil"}, func() { v.SetZero() })
			keys := v.MapKeys()
			slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
			for _, k := range keys {
				if ok {
					return
				}
				item, val := path+"["+k.String()+"]", v.MapIndex(k)
				visit(emptied{item, field + "[]", "zero"}, func() { v.SetMapIndex(k, reflect.Zero(val.Type())) })
				visit(emptied{item, field + "[key]", "no key"}, func() { v.SetMapIndex(k, reflect.Value{}); v.SetMapIndex(reflect.ValueOf(""), val) })
				if ok {
					return
				}
				// A map's value cannot be set in place.
				own := reflect.New(val.Type()).Elem()
				own.Set(val)
				if walk(own, item, field+"[]"); ok {
					v.SetMapIndex(k, own)
				}
			}
		case reflect.String:
			if v.String() == "" {
				return
			}
			visit(emptied{path, field, "empty"}, func() { v.SetString("") })
			visit(emptied{path, field, "blank"}, func() { v.SetString(" ") })
		case reflect.Interface:
			if !v.IsNil() {
				visit(emptied{path, field, "nil"}, func() { v.SetZero() })
			}
		}
	}
	walk(reflect.ValueOf(l).Elem(), "", "List")
	return done, ok
}

// emptyParts are the parts of l emptyPart can make empty, in its order.
func emptyParts(l *commandspec.List) []emptied {
	var out []emptied
	for {
		part, ok := emptyPart(commandspec.Clone(l), len(out))
		if !ok {
			return out
		}
		out = append(out, part)
	}
}

// panicOf runs f and returns what it panicked with, nil for nothing.
func panicOf(f func()) (p any) {
	defer func() { p = recover() }()
	f()
	return nil
}

// mountEmptied mounts l, checks it and reads its help and describe pages:
// the error Mount, Check or a page gives, "" when all took the list.
func mountEmptied(l *commandspec.List) string {
	var out bytes.Buffer
	mount := func() (*App, error) {
		a, err := Mount(appRoot(), l, Options{Stdout: &out, Stderr: &out, Terminal: &Terminal{}, Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Data: []byte(`{}`)}, nil
		}})
		if err != nil {
			return nil, err
		}
		a.Handle("tail", func(*Ctx) error { return nil })
		a.Hook("audit", func(*HookCtx) error { return nil })
		a.Format("pdf", func(io.Writer, any) error { return nil })
		return a, nil
	}
	a, err := mount()
	if err == nil {
		err = a.Check()
	}
	if a == nil {
		return err.Error()
	}
	refused := ""
	if err != nil {
		refused = err.Error()
	}
	for _, args := range [][]string{{"--help"}, {"order", "cancel", "--help"}, {"describe"}, {"describe", "--json"}, {"describe", "--llms"}, {"__complete", "import", ""}} {
		out.Reset()
		if a, err = mount(); err != nil { // Run once per Mount
			return err.Error()
		}
		if code := a.Run(args); code != 0 && refused == "" {
			refused = strings.Join(args, " ") + ": " + out.String()
		}
	}
	return refused
}

func TestEmptyPartsNeverPanic(t *testing.T) {
	matrix(t)
	t.Parallel()
	full := fullList(t)
	surfaces := map[string]func(l *commandspec.List){
		"Mount, Check, help and describe": func(l *commandspec.List) { mountEmptied(l) },
		"ValidateList":                    func(l *commandspec.List) { _ = commandspec.ValidateList(l) },
		"FillList and ValidateList":       func(l *commandspec.List) { commandspec.FillList(l); _ = commandspec.ValidateList(l) },
		"Llms":                            func(l *commandspec.List) { commandspec.Llms(l) },
		"ListFlagGaps":                    func(l *commandspec.List) { commandspec.ListFlagGaps(l, nil, "") },
		"CheckExpressions":                func(l *commandspec.List) { _ = commandspec.CheckExpressions(l) },
		"CheckGlobs":                      func(l *commandspec.List) { _ = commandspec.CheckGlobs(l) },
	}
	parts := emptyParts(full)
	if len(parts) < 1000 {
		t.Errorf("only %d parts tried", len(parts))
	}
	const shards = 8
	for shard := range shards {
		t.Run(fmt.Sprint("part ", shard), func(t *testing.T) {
			t.Parallel()
			for n := shard; n < len(parts); n += shards {
				for name, f := range surfaces {
					l := commandspec.Clone(full)
					emptyPart(l, n)
					if p := panicOf(func() { f(l) }); p != nil {
						t.Errorf("%s with %s %s panics: %v", name, parts[n].at, parts[n].how, p)
					}
				}
			}
		})
	}
}

// TestEmptyPartsAreNamed: what cannot be read is refused by ValidateList,
// with its place; what FillList drops is no error for Mount.
func TestEmptyPartsAreNamed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		edit            func(l *commandspec.List)
		validate, mount string // what the error says, "" for none
	}{
		{"no name", func(l *commandspec.List) { l.Command("order cancel").Name = "" }, `] (mutation cancelOrder) has no Name; give it its words ("widget list")`, `] (mutation cancelOrder) has no Name`},
		{"a blank name", func(l *commandspec.List) { l.Command("order cancel").Name = " " }, "has no Name", "has no Name"},
		{"an empty command", func(l *commandspec.List) { l.Commands[0] = &commandspec.Command{} }, "Commands[0] has no Name", "Commands[0] has no Name"},
		{"a nil input field", func(l *commandspec.List) { l.Inputs["BuyerInput"].Fields[1] = nil }, `Inputs["BuyerInput"].Fields[1] is nil; give it a value or remove it`, `Inputs["BuyerInput"].Fields[1] is nil`},
		{"a nil input type", func(l *commandspec.List) { l.Inputs["BuyerInput"] = nil }, "Inputs[BuyerInput]: nil", "Inputs[BuyerInput]: nil"},
		{"a nil command", func(l *commandspec.List) { l.Commands[0] = nil }, "Commands[0] is nil", ""},
		{"a nil argument", func(l *commandspec.List) { l.Command("import").Args[0] = nil }, "command import: Args[0] is nil", ""},
		{"a nil flag", func(l *commandspec.List) { l.Command("tail").Custom.Flags["level"] = nil }, `command tail: Custom.Flags["level"] is nil`, ""},
		{"a nil format", func(l *commandspec.List) { l.Output.Formats["wide"] = nil }, `Output.Formats["wide"] is nil`, ""},
	} {
		l := fullList(t)
		tc.edit(l)
		got := ""
		if err := commandspec.ValidateList(l); err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, tc.validate) {
			t.Errorf("%s: ValidateList says %q, want %q", tc.name, got, tc.validate)
		}
		_, err := Mount(appRoot(), l, Options{Send: func(context.Context, *cobra.Command, Request) (*Response, error) { return &Response{}, nil }})
		if tc.mount == "" && err != nil || tc.mount != "" && (err == nil || !strings.Contains(err.Error(), tc.mount)) {
			t.Errorf("%s: Mount says %v, want %q", tc.name, err, tc.mount)
		}
	}
	if err := commandspec.ValidateList(nil); err == nil || err.Error() != "the command list is nil" {
		t.Errorf("ValidateList(nil) says %v", err)
	}
}

// TestFullListIsFull: fullList mounts, and sets every field the walk can
// make empty, so a new field of the list joins the test with a value.
func TestFullListIsFull(t *testing.T) {
	t.Parallel()
	full := fullList(t)
	if got := mountEmptied(full); got != "" {
		t.Errorf("the full list is refused: %s", got)
	}
	seen := map[string]bool{}
	for _, part := range emptyParts(full) {
		seen[part.field] = true
	}
	types := map[reflect.Type]bool{}
	var walk func(t reflect.Type, field string)
	walk = func(typ reflect.Type, field string) {
		switch typ.Kind() {
		case reflect.Struct:
			if types[typ] {
				return
			}
			types[typ] = true
			for i := range typ.NumField() {
				f := typ.Field(i)
				walk(f.Type, typ.Name()+"."+f.Name)
			}
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.String, reflect.Func, reflect.Interface:
			if !seen[strings.TrimSuffix(field, "[]")] {
				t.Errorf("fullList sets no %s; give it a value", field)
			}
			if typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
				walk(typ.Elem(), field)
			}
		}
	}
	walk(reflect.TypeFor[commandspec.List](), "List")
}
