package commands

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const goValuesSDL = `
scalar JSON
scalar Blob
scalar Time
scalar Day
enum Role { ADMIN USER }
input Inner { s: String n: Int r: Role d: JSON }
input In { s: String i: ID n: Int f: Float b: Boolean r: Role t: Time y: Day d: JSON c: Blob x: Inner
  ls: [String!] li: [ID!] ln: [Int!] lr: [Role!] ld: [JSON!] lx: [Inner!] g: [[Int!]!] }
type Query { ok: Int }
type Mutation {
  s(v: String): Int i(v: ID): Int n(v: Int): Int f(v: Float): Int b(v: Boolean): Int r(v: Role): Int
  t(v: Time): Int y(v: Day): Int d(v: JSON): Int c(v: Blob): Int x(v: Inner): Int
  ls(v: [String!]): Int li(v: [ID!]): Int ln(v: [Int!]): Int lr(v: [Role!]): Int ld(v: [JSON!]): Int lx(v: [Inner!]): Int
  g(v: [[Int!]!]): Int in(v: In): Int all(v: [In!]): Int
}
`

type (
	goRole  string
	goCount int
	goBlob  []byte
	goInner struct {
		S *string  `json:"s,omitempty"`
		N goCount  `json:"n"`
		R goRole   `json:"r"`
		D []string `json:"d"`
	}
	// goSelf writes itself as a word, goText as text.
	goSelf struct{ hidden string }
	goText struct{ word string }
)

func (g goSelf) MarshalJSON() ([]byte, error) { return json.Marshal(g.hidden) }
func (g goText) MarshalText() ([]byte, error) { return []byte(g.word), nil }

func ptr[T any](v T) *T { return &v }

// goValues are the Go values a handler may have at hand: what a Go SDK, a
// flag, a file, encoding/json or an answer (Result.Raw) gives.
func goValues() map[string]any {
	role, n := goRole("ADMIN"), 5
	inner := goInner{S: ptr("a"), N: 3, R: "USER", D: []string{"p"}}
	return map[string]any{
		"string": "ADMIN", "named string": role, "*string": ptr("5"), "**string": ptr(ptr("5")), "*named string": &role, "nil *string": (*string)(nil),
		"int": 5, "int8": int8(5), "int64": int64(5), "uint": uint(5), "uint64": uint64(5), "named int": goCount(5), "*int": &n, "nil *int": (*int)(nil),
		"float64": 5.0, "float32": float32(0.1), "half": 0.5, "*float64": ptr(0.5), "json.Number": json.Number("5"), "big": big.NewInt(5), "nil big": (*big.Int)(nil),
		"bool": true, "*bool": ptr(true), "time": time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), "*time": ptr(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)),
		"raw list": json.RawMessage(`[11,12]`), "raw texts": json.RawMessage(`["ADMIN"]`), "raw text": json.RawMessage(`"ADMIN"`), "raw number": json.RawMessage(` 5 `), "raw object": json.RawMessage(`{"s":"a","n":3}`), "raw null": json.RawMessage("null"), "raw objects": json.RawMessage(`[{"s":"a"}]`), "raw lists": json.RawMessage(`[[1],[2]]`), "*raw": ptr(json.RawMessage(`[11]`)),
		"[]int": []int{1, 2}, "[]*int": []*int{&n}, "[1]int": [1]int{7}, "[]string": []string{"ADMIN"}, "[]named": []goRole{"ADMIN"}, "[]any": []any{"USER", role}, "nil []string": []string(nil), "[][]int": [][]int{{1}, {2}}, "*[]int": &[]int{1},
		"[]byte": []byte("hello"), "named bytes": goBlob("hello"),
		"struct": inner, "*struct": &inner, "[]struct": []goInner{inner}, "[]*struct": []*goInner{&inner}, "nil *struct": (*goInner)(nil),
		"map": map[string]any{"s": role, "d": inner}, "map[string]string": map[string]string{"s": "a"}, "map[named]any": map[goRole]any{"s": ptr("a")}, "[]map": []map[string]any{{"n": goCount(2)}}, "map of raw": map[string]any{"d": json.RawMessage(`[1]`)},
		"writes itself": goSelf{"ADMIN"}, "writes text": goText{"ADMIN"},
	}
}

// TestCallSendsAGoValueAsItsJSON (blind test 7, I45, I46): every Go value a
// handler can have × every kind of argument × as the argument, a field of
// an input object, one of a list of them. It is sent as the JSON it is
// would be from the flag, or refused before anything is sent, exactly when
// that JSON is refused.
func TestCallSendsAGoValueAsItsJSON(t *testing.T) {
	t.Parallel()
	matrix(t)
	kinds := []string{"s", "i", "n", "f", "b", "r", "t", "y", "d", "c", "x", "ls", "li", "ln", "lr", "ld", "lx", "g"}
	list := genListWith(t, goValuesSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Blob": commandspec.ArgString, "Time": commandspec.ArgTime, "Day": commandspec.ArgDate}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(nil))
		return nil
	}))
	// A run for each kind: all of them in one take longer than a run may.
	for _, kind := range kinds {
		e := newEnv(t, list)
		e.setup = func(a *App) {
			a.Handle("run", func(c *Ctx) error { checkGoValues(t, e, c, []string{kind}); return nil })
		}
		for _, k := range []string{"in", "all", kind} {
			e.fake.on(k, "1")
		}
		if r := e.run("", "run"); r.code != 0 {
			t.Fatalf("%s: exit %d: %s", kind, r.code, r.stderr)
		}
	}
}

// checkGoValues calls every argument of kinds with every Go value, and with
// the plain JSON of it, from inside a handler.
func checkGoValues(t *testing.T, e *env, c *Ctx, kinds []string) {
	send := func(name string, v any) (string, error) {
		before := len(e.fake.requests())
		_, err := c.Call(name, map[string]any{"v": v})
		sent := e.fake.requests()[before:]
		if (err == nil) != (len(sent) == 1) {
			t.Errorf("%s: %v, and %d requests", name, err, len(sent))
		}
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(sent[0].Variables)
		return string(b), nil
	}
	plain := func(v any) any { // the value as a person's JSON gives it
		raw, err := json.Marshal(v)
		if err != nil {
			t.Error(err)
		}
		p, err := decodeInput(raw)
		if err != nil {
			t.Error(err)
		}
		return p
	}
	bytesValue := func(name string) bool { return strings.HasSuffix(name, "bytes") || name == "[]byte" }
	for name, v := range goValues() {
		for _, k := range kinds {
			for _, at := range []struct {
				in   string
				wrap func(any) any
			}{
				{k, func(v any) any { return v }},
				{"in", func(v any) any { return map[string]any{k: v} }},
				{"all", func(v any) any { return []any{map[string]any{k: v}} }},
				{"all", func(v any) any { return []map[string]any{{k: v}} }},
			} {
				want, wantErr := send(at.in, at.wrap(plain(v)))
				if bytesValue(name) && !strings.Contains("d c ld", k) {
					want, wantErr = "", errors.New("bytes are no text")
				}
				if name == "nil []string" { // a list with nothing in it
					switch {
					case strings.HasPrefix(k, "l") || k == "g":
						want = strings.Replace(want, "null", "[]", 1)
					case k != "d" && k != "c":
						want, wantErr = "", errors.New("a list where none goes")
					}
				}
				got, err := send(at.in, at.wrap(v))
				if (err == nil) != (wantErr == nil) || got != want {
					t.Errorf("%s as %s in %s:\n got %s (%v)\nwant %s (%v)", name, k, at.in, got, err, want, wantErr)
				}
			}
		}
	}
}

// TestCallRefusesWhatIsNoJSON: a Go value JSON cannot hold, and one that
// holds text that is not UTF-8, is refused before anything is sent, at any
// depth, and the handler's own maps are never written to.
func TestCallRefusesWhatIsNoJSON(t *testing.T) {
	t.Parallel()
	list := genListWith(t, goValuesSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Add(runCommand(nil))
		return nil
	}))
	e := newEnv(t, list)
	circle := map[string]any{}
	circle["d"] = circle
	bad := "caf\xe9"
	for name, v := range map[string]struct {
		v    any
		code string
	}{
		"channel": {make(chan int), commandspec.CodeInternal}, "func": {func() {}, commandspec.CodeInternal}, "NaN": {math.NaN(), commandspec.CodeInternal},
		"infinity in a struct": {struct{ X float64 }{math.Inf(1)}, commandspec.CodeInternal}, "broken raw": {json.RawMessage("{"), commandspec.CodeInternal}, "circle": {circle, commandspec.CodeInternal},
		"Latin-1": {bad, commandspec.CodeUsage}, "named Latin-1": {goRole(bad), commandspec.CodeUsage}, "*Latin-1": {&bad, commandspec.CodeUsage}, "Latin-1 in a struct": {goInner{S: &bad}, commandspec.CodeUsage},
		"Latin-1 list": {[]goRole{goRole(bad)}, commandspec.CodeUsage}, "Latin-1 key": {map[string]string{bad: "x"}, commandspec.CodeUsage},
	} {
		for at, wrap := range map[string]func(any) any{"alone": func(v any) any { return v }, "in a map": func(v any) any { return map[string]any{"k": v} }, "in a list": func(v any) any { return []any{v} }} {
			var err error
			e.setup = func(a *App) {
				a.Handle("run", func(c *Ctx) error { _, err = c.Call("d", map[string]any{"v": wrap(v.v)}); return nil })
			}
			e.run("", "run")
			var own *Error
			if !errors.As(err, &own) || own.Code != v.code || len(e.fake.requests()) != 0 {
				t.Errorf("%s %s: %v, %d requests", name, at, err, len(e.fake.requests()))
			}
		}
	}
	given := map[string]any{"x": map[string]any{"n": "5"}, "ls": []any{"a"}}
	keep := map[string]any{"x": map[string]any{"n": "5"}, "ls": []any{"a"}}
	e.fake.on("in", "1")
	e.setup = func(a *App) {
		a.Handle("run", func(c *Ctx) error {
			_, err := c.Call("in", map[string]any{"v": given, "v.n": 7})
			return err
		})
	}
	if r := e.run("", "run"); r.code != 0 || !reflect.DeepEqual(given, keep) {
		t.Errorf("exit %d %s; the handler's map is now %v", r.code, r.stderr, given)
	}
}
