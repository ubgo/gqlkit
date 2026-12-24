package jqshape

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/itchyny/gojq"
)

// one is a plain value of a kind.
func one(k Kind) func(string) *Value {
	return func(name string) *Value { return &Value{Kind: k, Name: name} }
}

func id(name string) *Value { return &Value{Name: name, Type: "ID!", Scalar: true} }

func listOf(of func(string) *Value) func(string) *Value {
	return func(name string) *Value { return &Value{Kind: List, Name: name, Elem: of(name + "[]")} }
}

func objectOf(fields map[string]func(string) *Value) func(string) *Value {
	return func(name string) *Value {
		at := strings.TrimSuffix(name, ".")
		return &Value{
			Kind: Object, Name: name,
			Field: func(n string) *Value {
				if f := fields[n]; f != nil {
					return f(at + "." + n)
				}
				return nil
			},
			Lacks:  func(n string) string { return name + " has no " + n },
			Fields: func() []string { return slices.Sorted(maps.Keys(fields)) },
		}
	}
}

// shape is what is known of an answer, and answers of that shape.
type shape struct {
	name string
	v    func(string) *Value
	of   []any
}

type object = map[string]any

// gojq writes into the maps it is given, so the tests that share these do
// not run beside each other.
var shapes = []shape{
	{"boolean", one(Bool), []any{true, false}},
	{"text", one(Text), []any{"a", "", "7", "OPEN"}},
	{"number", one(Number), []any{1, 0, -2.5}},
	{"id", id, []any{"a", "7", 7}},
	{"object", objectOf(map[string]func(string) *Value{
		"id": id, "title": one(Text), "count": one(Number), "ok": one(Bool),
		"owner": objectOf(map[string]func(string) *Value{"title": one(Text)}), "tags": listOf(one(Text)),
		"items": listOf(objectOf(map[string]func(string) *Value{"id": id})), "meta": func(string) *Value { return Any },
	}), []any{
		object{"id": "a", "title": "t", "count": 1, "ok": true, "owner": object{"title": "o"}, "tags": []any{"x", "y"}, "items": []any{object{"id": 1}}, "meta": object{"any": 1}},
		object{"id": 7, "title": "", "count": -2.5, "ok": false, "owner": object{"title": "OPEN"}, "tags": []any{"x"}, "items": []any{object{"id": "b"}, object{"id": "c"}}, "meta": "word"},
		object{"id": "b", "title": "7", "count": 0, "ok": true, "owner": object{"title": "7"}, "tags": []any{"7"}, "items": []any{object{"id": "b"}}, "meta": []any{1}},
	}},
	{"texts", listOf(one(Text)), []any{[]any{"a"}, []any{"7", "b"}, []any{"7"}}},
	{"objects", listOf(objectOf(map[string]func(string) *Value{"id": id})), []any{[]any{object{"id": "a"}}, []any{object{"id": 7}, object{"id": 8}}}},
	{"either", func(string) *Value { // --select: an object or a list of them
		return &Value{Name: "it", Field: func(n string) *Value {
			if n == "id" {
				return id(".id")
			}
			return nil
		}, Lacks: func(n string) string { return "it has no " + n }}
	}, []any{object{"id": "a"}, []any{object{"id": 7}}}},
}

// jqForms are the forms an expression may take over a path (X).
var jqForms = []string{
	`X`, `X?`, `(X)?`, `X // "none"`, `"none" // X`, `X // .id`, `.id // X`, `.zork // X`, `X // empty`, `X?//"n"`, `(X?) // "none"`, `(X?) // .id`,
	`if X then X else .id end`, `if X then X else "n" end`, `if X then "y" else "n" end`, `if .id then X else X end`, `if .id then X end`, `if X then 1 elif .id then 2 else X end`,
	`try X`, `try X catch "none"`, `try X catch .`, `X | tostring`, `X | length`, `X | not`, `X | ascii_downcase`, `X | ascii_upcase | length`, `X | floor`, `X | keys`, `X | tojson`, `X | type`,
	`X | test("a")`, `X | startswith("a")`, `X | join(",")`, `X | has("id")`, `X | has(0)`, `X | add`, `X | first`, `X | sort`, `X | tonumber?`, `X | tonumber`,
	`"P_" + X`, `X + "s"`, `X + X`, `X - 1`, `X * 2`, `X / 2`, `X % 2`, `-X`, `X + 1`, `"\(X)"`, `"a\(.id)b\(X)"`, `@base64 "\(X)"`, `X | @text`,
	`X == "a"`, `X > 1`, `X and true`, `X or false`, `true or X`, `X != null`, `select(X)`, `select(X) | .id`, `select(X == null)`, `select(X != null) | .id`, `select(.id) | X`,
	`X as $x | $x`, `X as $x | .id`, `. as $x | $x | X`, `. as {id: $i} | $i`, `def f: X; f`, `def f(g): g; f(X)`, `def f($a): $a; f(X)`, `def f: if . == null then 0 else null | f end; X | f`,
	`{a: X}`, `{a: X} | .a`, `{a: X} | .b`, `{(X): 1}`, `[X]`, `[X][0]`, `[X] | length`, `X, .id`, `.id, X`, `X | ., .`, `[X, .id] | join("-")`, `[.id, X] | map(tostring) | join("-")`,
	`X | .[]`, `X[]?`, `X | .[0]`, `X | .[0:1]`, `X | map(.id)`, `[X[] | .id]`, `X | .id`, `X.id`, `X.id?`, `X["id"]`, `X[0]`, `X | any`, `first(X)`, `limit(1; X)`, `reduce X as $i (0; . + 1)`,
	`[foreach X as $i (0; . + 1)]`, `label $out | X, break $out`, `X | error`, `X // error("none")`, `error(X)?`, `X |= "z"`, `X = 1`, `X = 1 | .id`, `del(X)`, `path(X)`, `X | sort_by(.id)`, `X | group_by(.id)`,
	`X | recurse`, `[..] | length`, `$ENV | X`, `null | X`, `"lit"`, `X | select(. != null)`, `X | select(.)`, `(X | length) > 0`, `IN(X; "a")`, `X | IN("a", "b")`, `isempty(X)`, `X | min`, `X | map(.)`, `X | reverse`,
	`X | . as [$a] | $a`, `X | . as [$a] | $a | .id`, `X | . as {id: $i, $title} | $i, $title`, `X as {owner: {title: $t}} | $t`, `X as {"id": $i} | $i`, `. as {id: $i} ?// $i | $i`,
	`[.[] | X?] | length`, `[X | .[] | .id?] | length`, `first(X | .[])`, `first(.id, X)`, `first(X, .id)`, `limit(1; X | .[] | .id)`, `[X[] | select(.id)]`, `X | with_entries(.) | .id`, `X | [.[]] | length`, `X | map(. + 1)`, `X | .[] | .a.b`, `X | .[] | length`,
	`((X)? | .id.a) // "n"`, `[(X)? | .id.a]`, `X | any(.id)`, `X | all(.a.b)`, `X | .[] | .id // "n"`, `X | (.. | .id?)`, `[X | .. | .id?]`, `try X.id.a catch 1`, `X[0].id`, `X[0] | length`, `[X] | first | .id`, `if X == null then "none" else X end`, `if (X | not) then .id else X end`, `if has("zork") then .zork else .id end`, `if type == "object" then .id else X end`,
	`X | if . then . else "n" end`, `(X, .id) // "x"`, `X | tostring | length`, `X | explode`, `X | ltrimstr("a")`, `X | contains("a")`, `X | gsub("a"; "b")`, `X | split(",") | .[0]`,
}

// jqPaths are the paths of the forms: fields that are there, of every kind,
// one that is not, and fields below each.
var jqPaths = []string{`.`, `.id`, `.title`, `.count`, `.ok`, `.owner`, `.owner.title`, `.owner.zork`, `.tags`, `.tags[]`, `.tags[0]`, `.items[].id`, `.items[0].zork`, `.zork`, `.zork.a`, `.title.a`, `.ok.a`, `.id.a`, `.count[]`, `.["id"]`, `.["zo" + "rk"]`, `.[]`, `.[0]`, `.[].id`, `.[].zork`}

// outcome runs an expression over every answer of a shape: fails says
// every run failed, nothing that none gave a value.
func outcome(code *gojq.Code, answers []any) (fails, nothing bool) {
	fails, nothing = true, true
	for _, v := range answers {
		got, failed, known := run(code, v)
		fails = fails && failed && known
		one := !failed && known && len(got) > 0
		for _, x := range got {
			one = one && x == nil
		}
		nothing = nothing && (one || failed || len(got) == 0) && known
	}
	return fails, nothing
}

// untold are the forms whose fate no reading tells: it hangs on a value
// the expression works out, not on what is there.
var untold = []string{"select(X == null)", "select(X != null)", ". != null", "== null", "path(", "del(", "IN(X;", "isempty", "foreach", "recurse", "any", `["zo"`, "min", "$ENV | X", "= 1 | .id", "null | f", "| add", "type ==", "| not)",
	"[$a]", "(X)? | .id.a", "| X?] | length", "limit(1; X | .[] | .id)", ".id?] | length", "select(.id)]", "with_entries", "[.[]] | length", "map(. + 1)", "| .[] |", "?// $i"}

// TestReadsTellsWhatEveryRunDoes (class guard; I9 of blind test 7): every
// form of a jq expression × every path × every shape of an answer. What
// Reads says is held against jq itself over answers of that shape: an
// expression it refuses fails (or finds null) on every one of them, so a
// run that would have printed is never refused; and one that fails on
// every one is refused, but for the forms no reading tells.
func TestReadsTellsWhatEveryRunDoes(t *testing.T) {
	refused, told, missed := 0, 0, 0
	for _, form := range jqForms {
		for _, path := range jqPaths {
			text := strings.ReplaceAll(form, "X", path)
			q, err := gojq.Parse(text)
			if err != nil {
				continue // .[]?//"n" is no expression
			}
			code, err := gojq.Compile(q)
			if err != nil {
				t.Fatalf("%s: %v", text, err)
			}
			for _, sh := range shapes {
				fails, nothing := outcome(code, sh.of)
				_, why, _ := Reads(text, sh.v("a row"))
				switch {
				case why != nil && !nothing:
					t.Errorf("%s over %s: refused (%s), and jq gives something", text, sh.name, why.Full)
				case why == nil && fails:
					tells := sh.name != "either" && form != `if .id then X end` && sh.name != "object" || sh.name == "object" && form != `if .id then X end` && !strings.HasPrefix(path, ".[]") && !strings.Contains(form, "join(") // .[] is each field's value
					if strings.HasPrefix(sh.name, "text") && strings.HasPrefix(path, ".[]") || sh.name == "objects" && strings.HasPrefix(path, ".[]") || strings.Contains(form, "X[0].id") || strings.Contains(form, "all(") {
						tells = false // a list with no items gives none, and a text has a first character
					}
					if strings.HasPrefix(form, "first(") || strings.HasPrefix(form, "limit(") {
						tells = false // the first value may be one that prints
					}
					for _, u := range untold {
						tells = tells && !strings.Contains(form, u) && !strings.Contains(path, u)
					}
					if form == `X | join(",")` && sh.name == "objects" || path == ".[0]" && (sh.name == "text" || sh.name == "id") || strings.Contains(form, "map(.id)") || strings.Contains(form, "[] | .id]") {
						tells = false // a text's first character, an object's every value
					}
					if strings.Contains(path, "[0]") && (strings.HasSuffix(form, ` + "s"`) || strings.HasSuffix(form, ` + 1`) || strings.HasPrefix(form, `"P_" +`) || strings.Contains(form, "| has(")) {
						tells = false // a list with no items gives null, which these take
					}
					missed++
					if tells {
						t.Errorf("%s over %s: every run fails, and it is not refused", text, sh.name)
					}
				case why != nil:
					refused++
				default:
					told++
				}
			}
		}
	}
	t.Logf("%d refused, %d may print, %d not told", refused, told, missed)
}

// TestReadsNeverRefusesWhatPrints: forms within forms, every 23rd of them:
// what is refused gives no value on any answer of the shape.
func TestReadsNeverRefusesWhatPrints(t *testing.T) {
	n, refused := 0, 0
	for _, outer := range jqForms {
		for _, inner := range jqForms {
			for _, path := range jqPaths {
				if n++; n%23 != 0 {
					continue
				}
				text := strings.ReplaceAll(outer, "X", "("+strings.ReplaceAll(inner, "X", path)+")")
				q, err := gojq.Parse(text)
				if err != nil {
					continue
				}
				code, err := gojq.Compile(q)
				if err != nil {
					continue // path(...) of what is no path
				}
				for _, sh := range shapes {
					_, why, _ := Reads(text, sh.v("a row"))
					if _, nothing := outcome(code, sh.of); why != nil && !nothing {
						t.Errorf("%s over %s: refused (%s), and jq gives something", text, sh.name, why.Full)
					} else if why != nil {
						refused++
					}
				}
			}
		}
	}
	if refused < 1000 {
		t.Errorf("only %d refused: the walk is empty", refused)
	}
}

// TestTemplateReadsTellsWhatEveryRunDoes: a template it refuses fails on
// every answer of the shape or prints "<no value>" in one.
func TestTemplateReadsTellsWhatEveryRunDoes(t *testing.T) {
	forms := []string{
		`{{X}}`, `{{printf "%v" X}}`, `{{X | printf "%v"}}`, `{{if X}}{{X}}{{else}}none{{end}}`, `{{if .id}}{{X}}{{end}}`, `{{with X}}{{.}}{{else}}none{{end}}`, `{{with X}}{{.title}}{{end}}`,
		`{{or X "none"}}`, `{{range X}}{{.}}{{else}}none{{end}}`, `{{range X}}{{.id}}{{end}}`, `{{$x := X}}{{if $x}}{{$x}}{{end}}`, `{{$.id}}{{X}}`, `{{range .}}{{.id}}{{end}}`, `{{range .}}{{.title}}{{end}}`,
	}
	// What a function makes of a value of a wrong type only the run tells;
	// of a field that is not there, the reading does.
	functions := []string{
		`{{index X 0}}`, `{{len X}}`, `{{X | len}}`, `{{gt X 1}}`, `{{if gt X 1}}a{{else}}b{{end}}`, `{{if lt 1 X}}a{{end}}`, `{{eq X 1}}`, `{{X | not}}`, `{{(not X)}}`,
		`{{if and X (gt X 1)}}a{{else}}b{{end}}`, `{{if and (gt X 1) .id}}a{{end}}`, `{{if or X (gt X 1)}}a{{else}}b{{end}}`, `{{or .zork (len X)}}`, `{{or (not X) (len X)}}`,
	}
	forms = append(forms, functions...)
	paths := []string{`.`, `.id`, `.title`, `.owner`, `.owner.title`, `.owner.zork`, `.zork`, `.zork.a`, `.title.a`, `.items`, `.tags`}
	for _, form := range forms {
		for _, path := range paths {
			text := strings.ReplaceAll(form, "X", path)
			if text == "{{$.id}}{{.}}" {
				continue
			}
			tmpl, err := template.New("t").Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			for _, sh := range shapes {
				if sh.name == "number" || sh.name == "id" || sh.name == "either" || path == ".id" && strings.HasPrefix(form, "{{range X}}") {
					continue // a template ranges over a whole number, and only the answer tells
				}
				if form == `{{range X}}{{.id}}{{end}}` && path == ".owner" {
					continue // it ranges over each field's value
				}
				fails, some, gap := true, false, false
				for _, v := range sh.of {
					var b bytes.Buffer
					err := tmpl.Execute(&b, v)
					fails, some = fails && err != nil, some || err != nil
					gap = gap || strings.Contains(b.String(), "<no value>") || strings.Contains(b.String(), "<nil>")
				}
				why := TemplateReads(text, sh.v("the answer"))
				if why != "" && !some && !gap && !strings.Contains(why, "one object") {
					t.Errorf("%s over %s: refused (%s), and it prints", text, sh.name, why)
				}
				told := !slices.Contains(functions, form) || TemplateReads("{{"+path+"}}", sh.v("the answer")) != ""
				if why == "" && told && (fails || gap) {
					t.Errorf("%s over %s: fails %v, no value %v, and it is not refused", text, sh.name, fails, gap)
				}
			}
		}
	}
}
