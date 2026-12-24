package jqshape

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itchyny/gojq"
)

// orNull is a value of a field that may be null, and its answers with one.
func (sh shape) orNull() shape {
	return shape{sh.name + " or null", func(name string) *Value { return sh.v(name).orNull() }, append(slices.Clone(sh.of), nil)}
}

// everyShape are the shapes an input or a field may have, with answers of
// that shape other than the values the check itself tries (tried.go).
func everyShape() []shape {
	plain := []shape{
		{"boolean", one(Bool), []any{true, false}},
		{"text", one(Text), []any{"b c", "", "12.5", "false", `{"b":[2]}`, "2020-02-29T12:00:00Z", "aGVsbG8=", "%41", "base64"}},
		{"number", one(Number), []any{3, 0, -7.25, 86400, 1e18}},
		{"id", id, []any{"b", "31", 31, "", "false", "2020-02-29T12:00:00Z"}},
		{"texts", listOf(one(Text)), []any{[]any{}, []any{"b"}, []any{"4", "b"}, []any{"b", "4", ""}}},
		{"numbers", listOf(one(Number)), []any{[]any{}, []any{104, 105}, []any{0}, []any{2020, 1, 29, 12, 0, 0, 6, 59}}},
		{"objects", listOf(objectOf(map[string]func(string) *Value{"id": id})), []any{[]any{}, []any{object{"id": "b"}}, []any{object{"id": 7}, object{"id": 8}}}},
		{"object", objectOf(map[string]func(string) *Value{"id": id, "title": one(Text)}), []any{object{"id": "b", "title": "t"}, object{"id": 4, "title": ""}}},
		{"counts", objectOf(map[string]func(string) *Value{"count": one(Number)}), []any{object{"count": 5}, object{"count": 0}}},
	}
	for _, sh := range slices.Clone(plain) {
		plain = append(plain, sh.orNull())
	}
	return append(plain, shape{"not known", func(string) *Value { return Any }, []any{
		nil, true, "b", "12.5", "2020-02-29T12:00:00Z", 3, 0, []any{}, []any{"b"}, []any{104}, []any{2020, 1, 29, 12, 0, 0, 6, 59}, []any{object{"key": "k", "value": 1}}, object{}, object{"b": 2}, object{"start": 0, "end": 1},
	}})
}

// everyArgument are arguments of every kind, right for some functions and
// wrong for others, spelled and read from the input.
var everyArgument = []string{`1`, `0`, `-1`, `0.5`, `"b"`, `""`, `"("`, `"g"`, `"zq"`, `"%Y"`, `"csv"`, `"xml"`, `null`, `true`, `[]`, `["b"]`, `[["b"]]`, `[1]`, `[1, "b"]`, `{}`, `{"b": 1}`, `.`, `tostring`, `(tostring | length)`, `[.]`, `empty`, `(. == 1)`}

// fewArguments are those of a function of several, each beside each; the
// first few of them for one of three or four.
var fewArguments = []string{`1`, `"b"`, `null`, `"("`, `.`, `[]`, `-1`, `{}`, `["b"]`, `"zq"`, `tostring`, `.[]?`}

// builtinCalls are the calls of every function, format and operator the
// linked jq has, by name.
func builtinCalls(t *testing.T) map[string][]string {
	q, err := gojq.Parse("builtins")
	if err != nil {
		t.Fatal(err)
	}
	names, _ := q.Run(nil).Next()
	out := map[string][]string{}
	for _, x := range names.([]any) {
		name, arity, _ := strings.Cut(x.(string), "/")
		n, _ := strconv.Atoi(arity)
		calls := []string{name}
		for i := range n {
			args, sep := everyArgument, "; "
			if i == 0 {
				sep = "("
			}
			_, reads := patterns[x.(string)]
			switch {
			case n == 2 && (reads || closures[x.(string)] != nil):
				args = fewArguments
			case n == 2:
				args = fewArguments[:6] // the most are of two numbers
			case n > 2:
				args = fewArguments[:9/n]
			}
			var next []string
			for _, c := range calls {
				for _, a := range args {
					next = append(next, c+sep+a)
				}
			}
			calls = next
		}
		for _, c := range calls {
			out[x.(string)] = append(out[x.(string)], c+strings.Repeat(")", min(n, 1)))
		}
	}
	for f := range formats {
		out[f] = []string{f, f + ` "\(.)"`, f + ` "a\([.])b"`, f + ` "a"`}
	}
	for _, op := range []string{"+", "-", "*", "/", "%"} {
		for _, a := range everyArgument {
			out[op] = append(out[op], ". "+op+" "+a, a+" "+op+" .")
			for _, b := range fewArguments {
				out[op] = append(out[op], a+" "+op+" "+b)
			}
		}
	}
	for _, a := range everyArgument {
		out["index"] = append(out["index"], ".["+a+"]", "["+a+"][0]")
		out["slice"] = append(out["slice"], ".["+a+":]", ".[:"+a+"]", ".["+a+":1]")
		out["negate"] = append(out["negate"], "-("+a+")", "-.")
	}
	return out
}

// endless are the functions that may never end: whether they do is not known.
var endless = []string{"until/2", "while/2", "repeat/1", "recurse/0", "recurse/1", "recurse/2", "combinations/1"}

// notTold are the functions whose calls may fail on every answer and not be
// told, whatever their arguments read, with why.
var notTold = map[string]string{
	"halt_error/1": meant, "modulemeta/0": meant, "halt_error/0": meant,
	"strptime/1": onText,
	"path/1":     same, "pick/1": same, "del/1": same,
	"join/1": none, "with_entries/1": none, "JOIN/2": none, "JOIN/4": none, "from_entries/0": none, "combinations/0": none,
	"contains/1": none, "inside/1": none,
}

const (
	meant  = "it fails, or ends the run, as it is meant to"
	onText = "it hangs on what the text holds: whether it is a time of that form"
	same   = "a path that is a value is one where the input is that value"
	none   = "a list or an object may hold nothing, which it takes"
)

// readsInput reports whether an argument of the call reads the input, whose
// value and the argument's are then of one answer, or how many it gives is
// not known: neither is told.
func readsInput(name, call string) bool {
	reads := strings.Count(strings.ReplaceAll(call, "0.5", ""), ".") + strings.Count(call, "tostring")
	if formats[name] || slices.Contains([]string{"+", "-", "*", "/", "%", "index", "slice", "negate"}, name) {
		reads-- // the input itself
	}
	return reads > 0 || strings.Contains(call, "[.]") || strings.Contains(call, "empty")
}

// TestEveryCallOfJQ (class guard; J69 of blind test 8): every function,
// format and operator the linked jq has (its own list) × arguments of every
// kind, right and wrong, spelled and read × every shape of an input, null
// among its answers or not. What is refused gives nothing on any answer: a
// call that works on one is never refused. What fails on every answer is.
func TestEveryCallOfJQ(t *testing.T) {
	if testing.Short() {
		t.Skip("a matrix of runs: the pass without -short has it")
	}
	is := maxRun
	maxRun = 5 * time.Second // a busy machine is no answer
	t.Cleanup(func() { maxRun = is })
	calls := builtinCalls(t)
	if len(calls) < 200 {
		t.Fatalf("%d functions: the walk is empty", len(calls))
	}
	for name, texts := range calls {
		if slices.Contains(endless, name) {
			continue
		}
		t.Run(strings.ReplaceAll(name, "/", "|"), func(t *testing.T) {
			t.Parallel()
			all, untold := everyShape(), 0 // its own values: jq may write into them
			if len(texts) > 100 {
				all = all[len(all)/2:] // those that may be null, and what is not known
			}
			for _, text := range texts {
				q, err := gojq.Parse(text)
				if err != nil {
					continue
				}
				code, err := gojq.Compile(q)
				if err != nil {
					continue // input, debug: not in a list or a --jq either
				}
				for _, sh := range all {
					if (name == "jn/2" || name == "yn/2") && strings.HasPrefix(sh.name, "n") {
						continue // Go counts up to the number, 1e18 among them
					}
					fails, nothing := outcome(code, sh.of)
					_, why, failing := Reads(text, sh.v("a row"))
					switch {
					case failing && !nothing:
						t.Errorf("%s over %s: refused (%s), and jq gives something", text, sh.name, why.Full)
					case failing:
					case fails && !readsInput(name, text):
						if untold++; notTold[name] == "" {
							t.Errorf("%s over %s: jq fails on every answer, and it is not refused", text, sh.name)
						}
					}
				}
			}
			if notTold[name] != "" && untold == 0 {
				t.Errorf("%s: every failure is told; take it off notTold", name)
			}
		})
	}
}
