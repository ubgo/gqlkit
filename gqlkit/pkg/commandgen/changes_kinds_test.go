package commandgen

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// lines generates one schema over another and gives the changes, each as
// text, after keeps where no script breaks.
func lines(t *testing.T, was, now string, wasHook, nowHook func(m *Model) error) []string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "cmdlist")
	generateInto(t, out, was, Hook(named), Hook(hooks(wasHook)))
	var got []string
	for _, c := range generateInto(t, out, now, Hook(named), Hook(hooks(nowHook))).Changes {
		if c.Breaks {
			got = append(got, c.Text)
		} else {
			got = append(got, keeps+c.Text)
		}
	}
	return got
}

// inputAt is a place a value can be given at: the schema around one field
// (%s is "name: Type = default", or nothing), the way a script gives it,
// and where else the same field is, in the words of the summary.
type inputAt struct {
	name, sdl string
	at        string // how the change is named
	also      string
	// flag says the place has a flag of its own, when what makes a run
	// need it.
	flag bool
	when string
}

var inputPlacesTried = []inputAt{
	{name: "argument", sdl: "type Query { ok(z: Int, %s): Int }", at: "--x", flag: true},
	{name: "field with a flag", sdl: "input F { z: Int %s } type Query { ok(f: F!): Int }", at: "--x", flag: true},
	{name: "field of an optional object", sdl: "input F { z: Int %s } type Query { ok(f: F): Int }", at: "--x", flag: true, when: " when f is given"},
	{name: "field of a field", sdl: "input G { z: Int %s } input F { g: G } type Query { ok(f: F): Int }", at: "--f-json: g.x"},
	{name: "field of a list's item", sdl: "input G { z: Int %s } input F { gs: [G!] } type Query { ok(f: F): Int }", at: "--f-json: gs[].x"},
	{name: "field of a list argument", sdl: "input F { z: Int %s } type Query { ok(fs: [F!]): Int }", at: "--fs: [].x"},
	{name: "two fields of one type", sdl: "input G { z: Int %s } input F { a: G b: G } type Query { ok(f: F): Int }", at: "--f-json: a.x", also: " (also b.x)"},
	{name: "two arguments of one type", sdl: "input G { z: Int %s } input F { a: G } input H { b: G } type Query { ok(f: F, h: H): Int }", at: "--f-json: a.x", also: " (also --h-json: b.x)"},
	{name: "an object that holds itself", sdl: "input F { z: Int and: [F!] or: [F!] not: F %s } type Query { ok(f: F): Int }", at: "--x", flag: true, when: " when f is given", also: " (also --f-json: and[].x, or[].x, not.x and more places)"},
	{name: "an object that holds itself, further in", sdl: "input G { z: Int %s } input F { g: G and: [F!] } type Query { ok(f: F): Int }", at: "--f-json: g.x", also: " (also and[].g.x, and[].and[].g.x, and[].and[].and[].g.x and more places)"},
}

// inputKind is one kind of change of a field: what stands there before and
// after, and the line it gives (%[1]s the place, %[2]s the others, %[3]s
// the condition of a need); "" for none.
type inputKind struct {
	name, was, now string
	// flag is the line of a place with a flag, json of one without; harm
	// says which of them may break a script.
	flag, json string
	harmless   bool
	// loses says that the field has no flag any more, which is a line
	// beside the one of its JSON.
	loses bool
}

var inputKindsTried = []inputKind{
	{name: "added", now: "x: String", flag: "%[1]s added", harmless: true},
	{name: "added, required", now: "x: String!", flag: "%[1]s added, required%[3]s%[2]s", json: "%[1]s added, required%[2]s"},
	{name: "added with a default", now: `x: String! = "a"`, flag: "%[1]s added", harmless: true},
	{name: "removed", was: "x: String", flag: "%[1]s removed%[2]s", json: "%[1]s removed%[2]s"},
	{name: "required", was: "x: String", now: "x: String!", flag: "%[1]s is now required%[3]s%[2]s", json: "%[1]s is now required%[2]s"},
	{name: "no longer required", was: "x: String!", now: "x: String"},
	{name: "a default instead of required", was: "x: String!", now: `x: String! = "a"`},
	{name: "required instead of a default", was: `x: String! = "a"`, now: "x: String!", flag: "%[1]s is now required%[3]s%[2]s", json: "%[1]s is now required%[2]s"},
	{name: "another default", was: "x: Int = 1", now: "x: Int = 2", flag: "%[1]s is 2 when left out, was 1%[2]s", json: "%[1]s is 2 when left out, was 1%[2]s"},
	{name: "a default gone", was: "x: Int = 1", now: "x: Int", flag: "%[1]s is not sent when left out, was 1%[2]s", json: "%[1]s is not sent when left out, was 1%[2]s"},
	{name: "a first default", was: "x: Int", now: "x: Int = 1", flag: "%[1]s is 1 when left out, was not sent%[2]s", json: "%[1]s is 1 when left out, was not sent%[2]s"},
	{name: "another type", was: "x: Int", now: "x: String", flag: "%[1]s takes String, was Int%[2]s", json: "%[1]s takes String, was Int%[2]s"},
	{name: "a narrower number", was: "x: Float", now: "x: Int", flag: "%[1]s takes Int, was Float%[2]s", json: "%[1]s takes Int, was Float%[2]s"},
	{name: "a wider number", was: "x: Int", now: "x: Float", flag: "%[1]s takes Float, was Int%[2]s", json: "%[1]s takes Float, was Int%[2]s", harmless: true},
	{name: "a list of it", was: "x: Int", now: "x: [Int!]", flag: "%[1]s takes [Int], was Int%[2]s", json: "%[1]s takes [Int], was Int%[2]s", harmless: true},
	{name: "one of the list", was: "x: [Int!]", now: "x: Int", flag: "%[1]s takes Int, was [Int]%[2]s", json: "%[1]s takes Int, was [Int]%[2]s"},
	{name: "ID for text", was: "x: String", now: "x: ID"},
	{name: "an enum renamed", was: "x: E", now: "x: Same"},
	{name: "an enum value gone", was: "x: E", now: "x: Less", flag: "%[1]s no longer takes C%[2]s", json: "%[1]s no longer takes C%[2]s"},
	{name: "an enum value added", was: "x: Less", now: "x: E"},
	{name: "an enum for text", was: "x: String", now: "x: E", flag: "%[1]s takes E, was String%[2]s", json: "%[1]s takes E, was String%[2]s"},
	{name: "an object renamed", was: "x: [O!]", now: "x: [P!]"},
	{name: "an object for text", was: "x: [String!]", now: "x: [O!]", loses: true, json: "%[1]s takes [O], was [String]%[2]s"},
}

// Blind test 7 (I11 to I14): a change was not named, was named for each
// path that led to it, or was called breaking when no script noticed.
// Every kind of change of an input, at every place a value can be given
// at, gives exactly one line, in the right part.
func TestEveryInputChangeIsOneLine(t *testing.T) {
	t.Parallel()
	const types = " enum E { A B C } enum Same { A B C } enum Less { A B } input O { a: Int } input P { a: Int }"
	for _, p := range inputPlacesTried {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			for _, k := range inputKindsTried {
				want := k.json
				if p.flag && !k.loses {
					want = k.flag
				}
				var lists []string
				if want != "" {
					line := fmt.Sprintf(want+"%[1]s%[2]s%[3]s", p.at, p.also, p.when)
					line = strings.TrimSuffix(line, p.at+p.also+p.when)
					lists = []string{"ok get: " + line}
					if k.harmless {
						lists[0] = keeps + lists[0]
					}
				}
				if k.loses && p.flag && p.name != "argument" {
					lists = []string{"ok get: --x removed", "ok get: " + fmt.Sprintf(k.json, "--f-json: x", strings.ReplaceAll(p.also, "--f-json: ", ""))}
				}
				got := lines(t, fmt.Sprintf(p.sdl, k.was)+types, fmt.Sprintf(p.sdl, k.now)+types, nil, nil)
				if !slices.Equal(got, lists) {
					t.Errorf("%s:\n  %s\nwant\n  %s", k.name, strings.Join(got, "\n  "), strings.Join(lists, "\n  "))
				}
			}
		})
	}
}

// answerTypesTried are the types a field can answer, by the form a script
// reads: two of one form are read alike.
var answerTypesTried = []struct{ typ, form string }{
	{"Int", "int"}, {"Float", "float"}, {"Boolean", "bool"}, {"String", "text"}, {"ID", "text"}, {"E", "text"}, {"Same", "text"},
	{"Money", "Money"}, {"Stamp", "Stamp"}, {"O { a }", "object"}, {"P { a }", "object"},
	{"[Int]", "[int"}, {"[String]", "[text"}, {"[ID]", "[text"}, {"[O] { a }", "[object"}, {"[[Int]]", "[[int"},
	{"Int!", "int!"}, {"String!", "text!"}, {"O! { a }", "object!"}, {"[Int]!", "[int!"}, {"[Int!]", "[int^"},
}

// Blind test 7 (I11): an answer whose type changed was not named. Every
// type for every other, at the root, in an object, two objects down, in a
// list and at two places at once, is one line where a script reads another
// form or may find null, and none where it does not.
func TestEveryAnswerChangeIsOneLine(t *testing.T) {
	t.Parallel()
	const types = " enum E { A } enum Same { A } scalar Money scalar Stamp type O { a: Int } type P { a: Int } "
	places := []struct{ name, sdl, at, also string }{
		{"root", "type Query { ok: %s }", "", ""},
		{"field", "type T { z: Int x: %s } type Query { ok: T }", "x in the answer", ""},
		{"field two objects down", "type U { z: Int x: %s } type T { u: U } type Query { ok: T }", "u.x in the answer", ""},
		{"field of a list's item", "type T { z: Int x: %s } type Query { ok: [T!] }", "x in the answer", ""},
		{"field of two objects", "type U { z: Int x: %s } type T { a: U b: U } type Query { ok: T }", "a.x in the answer", " (also b.x)"},
		{"field of a member of a union", "type U { x: %s } type V { y: Int } union T = U | V type Query { ok: T }", "x in the answer", ""},
	}
	for _, p := range places {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			for _, was := range answerTypesTried {
				for _, now := range answerTypesTried {
					before, after := typeOnly(was.typ), typeOnly(now.typ)
					if strings.Contains(p.name, "union") && (strings.Contains(was.form, "object") || strings.Contains(now.form, "object")) {
						continue // a union's objects are not asked for by default
					}
					form := func(f string) string { return strings.TrimRight(f, "!^") }
					want := 0
					if form(was.form) != form(now.form) || strings.HasSuffix(was.form, "!") && !strings.HasSuffix(now.form, "!") || strings.HasSuffix(was.form, "^") && !strings.HasSuffix(now.form, "^") {
						want = 1
					}
					named := func(m *Model) error { m.Commands[0].Name = "ok get"; return nil }
					got := lines(t, fmt.Sprintf(p.sdl, before)+types, fmt.Sprintf(p.sdl, after)+types, named, named)
					if want == 1 && len(got) == 1 && strings.HasPrefix(got[0], "ok get: "+p.at) && strings.HasSuffix(got[0], p.also) {
						continue
					}
					if len(got) != want || want == 1 {
						t.Errorf("%s for %s: want %d line at %q%s, got\n  %s", after, before, want, p.at, p.also, strings.Join(got, "\n  "))
					}
				}
			}
		})
	}
}

// typeOnly is a type without the selection beside it.
func typeOnly(s string) string { typ, _, _ := strings.Cut(s, " "); return typ }

// Blind test 7 (I12): the default of a paged command's page-size argument,
// which the runner's --limit fills, is named as a bare list's is; paging a
// command switches its own --limit for the runner's, which is no change.
func TestChangesOfThePageSize(t *testing.T) {
	t.Parallel()
	const sdl = "type T { id: ID! } type Query { ts(limit: Int = %s, offset: Int = 0): [T!]! }"
	paged := func(m *Model) error {
		return m.Page(m.Field("ts"), commandspec.PagingSpec{Style: commandspec.PagingOffset})
	}
	const now = "ts list: now paged (offset); without --all a run sends one request, --all follows every page"
	const not = "ts list: no longer paged; a run sends one request; --all is gone"
	const size = "ts list: --limit is 50 when left out, was 100"
	for _, tc := range []struct {
		name     string
		was, now func(m *Model) error
		cur      string
		want     []string
	}{
		{"a bare list", nil, nil, "50", []string{size}},
		{"a paged one", paged, paged, "50", []string{size}},
		{"a paged one as it was", paged, paged, "100", nil},
		{"paged", nil, paged, "100", []string{now}},
		{"paged with another default", nil, paged, "50", []string{size, now}},
		{"no longer paged", paged, nil, "100", []string{not}},
	} {
		if got := lines(t, fmt.Sprintf(sdl, "100"), fmt.Sprintf(sdl, tc.cur), tc.was, tc.now); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
		}
	}
}

// Blind test 7 (I13): a field that may be null now was told as its whole
// object being required, which every run had to send before too.
func TestChangesOfAWholeObject(t *testing.T) {
	t.Parallel()
	const sdl = "input F { a: Int%s b: Int } type Query { ok(f: F%s): Int }"
	for _, tc := range []struct {
		name                       string
		field, arg, field2, whole2 string
		want                       []string
	}{
		{"its last required field is optional", "!", "!", "", "!", nil},
		{"it is optional", "", "!", "", "", nil},
		{"it is required", "", "", "", "!", []string{"ok get: --f-json is now required: it or its field flags"}},
		{"it is required, and so a field of it", "!", "", "!", "!", []string{"ok get: --a is now required"}},
	} {
		if got := lines(t, fmt.Sprintf(sdl, tc.field, tc.arg), fmt.Sprintf(sdl, tc.field2, tc.whole2), nil, nil); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n  %s\nwant\n  %s", tc.name, strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
		}
	}
}

// Blind test 8, J19: a default object of an argument decides what its field
// flags mean when they are left out, and Changes told the field's own only.
func TestChangesOfADefaultObject(t *testing.T) {
	t.Parallel()
	const sdl = "input G { n: Int = 7 } input F { a: Int = 30 b: Int g: G%s } type Query { ok(f: F%s): Int }"
	for _, tc := range []struct{ name, inner, own, inner2, own2, want string }{
		{"the same", "", " = {a: 0}", "", " = {a: 0}", ""},
		{"a default that says what the fields do", "", "", "", " = {a: 30}", "ok get: --f-json is {\"a\":30} when left out, was not sent"},
		{"another field in it", "", " = {a: 0}", "", " = {a: 1}", "ok get: --a is 1 (30 once another field of f is given) when left out, was 0 (30 once another field of f is given)|ok get: --f-json is {\"a\":1} when left out, was {\"a\":0}"},
		{"a default for a field with none", "", " = {}", "", " = {b: 2}", "ok get: --b is 2 (none once another field of f is given) when left out, was not sent|ok get: --f-json is {\"b\":2} when left out, was {}"},
	} {
		got := strings.Join(lines(t, fmt.Sprintf(sdl, tc.inner, tc.own), fmt.Sprintf(sdl, tc.inner2, tc.own2), nil, nil), "|")
		if got != tc.want {
			t.Errorf("%s:\n  %s\nwant\n  %s", tc.name, got, tc.want)
		}
	}
}
