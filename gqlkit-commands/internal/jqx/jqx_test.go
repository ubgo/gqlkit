package jqx

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()
	v := map[string]any{"id": json.Number("98765432109876543210"), "l": []any{"a", "b"}}
	for expr, want := range map[string]string{".id": "[98765432109876543210]", ".l[]": "[a b]", "empty": "[]", ".l|length": "[2]", ".l[0], halt, 1": "[a]"} {
		if got, err := Run(t.Context(), expr, v); err != nil || fmt.Sprint(got) != want {
			t.Errorf("%s: %v, %v; want %s", expr, got, err, want)
		}
	}
	for _, expr := range []string{".l.a", ".l + .id", "error(.l[0])", ".l[0] | tonumber"} {
		_, err := Run(t.Context(), expr, map[string]any{"id": 1, "l": []any{"sentinel"}})
		if err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Errorf("%s: %v", expr, err)
		}
	}
	for _, expr := range []string{".[", "nosuch", "@nosuch", ". | @base65"} {
		if Check(t.Context(), expr) == nil {
			t.Errorf("%s is taken", expr)
		}
	}
}

// Blind test 8, J70: an argument no value makes right is the program's fault, and
// is told before a run; one that is right for some value is not.
func TestCheckNamesAWrongArgument(t *testing.T) {
	t.Parallel()
	for expr, says := range map[string]string{
		`splits(1)`: "splits(1): it fails", `.name | ltrimstr(1)`: "ltrimstr(1): it fails", `test("(")`: "missing closing )", `.[] | select(test("a"; "z"))`: `flag: "z"`, `[.[] | startswith(1)]`: "startswith(1): it fails",
		`if . then endswith(null) else 1 end`: "endswith(null): it fails", `getpath("a")`: `getpath("a"): it fails`, `strptime(1)`: "strptime(1): it fails", `range("a")`: `range("a"): it fails`, `flatten(-1)`: "flatten(-1): it fails", `sub("["; "x")`: "missing closing ]",
		`def f: scan(1); f`: "scan(1): it fails", `del("name")`: `del("name"): it fails`,
	} {
		if err := Check(t.Context(), expr); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", expr, err, says)
		}
	}
	for _, expr := range []string{
		`splits("a")`, `ltrimstr("a")`, `test("a"; null)`, `has("a")`, `has(0)`, `join(",")`, `strptime("%Y")`, `strftime("%Y")`, `error("x")`, `halt_error(1)`, `getpath(["a", 0])`, `setpath(["a"]; 1)`, `delpaths([["a"]])`, `del(.a)`, `path(.a)`,
		`contains("a")`, `contains(["a"])`, `inside({"a": 1})`, `inside([1])`, `index("a")`, `indices(1)`, `flatten(1)`, `range(3)`, `limit(2; .[])`, `nth(1)`, `first(1)`, `map(1)`, `map_values(1)`, `with_entries(.)`, `group_by(1)`, `combinations(2)`, `bsearch(1)`, `pow(2; 3)`, `until(true; 1)`, `split("a")`, `split("a"; "g")`,
		`startswith(.a)`, `. as $p | test($p)`, `has(.k)`, `ltrimstr("\(.a)")`, `test("(")?`, `try test("(") catch 1`, `[.[] | (splits(1))?]`, `def test(p): 1; test("(")`, `contains({"a": 1})`, `contains({a})`, `IN("a", "b")`, `any(. == 1)`, `walk(1)`, `tojson`, `ascii_downcase`,
	} {
		if err := Check(t.Context(), expr); err != nil {
			t.Errorf("%s is refused: %v", expr, err)
		}
	}
}

// P29: $ENV was empty without a word, so a filter on it found nothing, exit 0.
// What reads something beside the answer is refused, by any way to name it.
func TestRegressionNothingFromOutside(t *testing.T) {
	t.Parallel()
	for _, expr := range []string{
		`$ENV`, `env`, `.[] | select(.id == $ENV.ID)`, `env.ID`, `"\($ENV.ID)"`, `{$ENV}`, `def f: env; f`, `if . then env else 1 end`, `try $ENV.A catch 1`, `(env)?`, `. as $env | $ENV`,
		`input`, `inputs`, `[inputs]`, `debug`, `debug("x")`, `input_filename`, `input_line_number`, `get_search_list`, `stderr`, `"m" | modulemeta`, `import "m" as m; .`, `include "m"; .`,
	} {
		if err := Check(t.Context(), expr); err == nil {
			t.Errorf("%s is not refused", expr)
		}
	}
	for _, expr := range []string{`.env`, `{env: 1}`, `.ENV`, `"$ENV"`, `def env: 1; env`, `. as $ENV | $ENV`, `. as $env | $env`, `now`, `builtins`, `def modulemeta: 1; modulemeta`} {
		if err := Check(t.Context(), expr); err != nil {
			t.Errorf("%s is refused: %v", expr, err)
		}
	}
	// A function that a newer gojq brings is looked at before it is let in.
	names, err := Run(t.Context(), `builtins[] | select(test("env|input|module|debug|stderr|file|search_|exec|http|read|loc"))`, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		name, args, _ := strings.Cut(name.(string), "/")
		if name == "localtime" || name == "strflocaltime" { // the zone of the machine, as jq has it
			continue
		}
		call := name
		if args == "1" {
			call += "(1)"
		}
		if Check(t.Context(), call) == nil {
			t.Errorf("%s/%s may read something from outside", name, args)
		}
	}
}

// The reason of a failure is whole, and has nothing of the answer.
func TestReasonIsWhole(t *testing.T) {
	t.Parallel()
	v := map[string]any{"s": "sentinel (1) and number (2", "n": 1, "z": 0, "p": "sentinel(", "l": []any{"sentinel"}}
	for expr, want := range map[string]string{
		`.s | tonumber`: "tonumber cannot be applied to this value", `.s | keys`: "keys cannot be applied to: string", `.n as $n | .s | splits($n)`: "match cannot be applied to: string with this argument", `.n | test("a")`: "test cannot be applied to: number with this argument",
		`.p as $p | .n | startswith($p)`: "startswith cannot be applied to: number with this argument", `.p as $p | .s | test($p)`: "invalid regular expression", `.s - .n`: "cannot subtract: string and number", `.n / .z`: "cannot divide number by: number", `null - .s`: "cannot subtract: null and string",
		`.l | .[{}]`: `expected "start" and "end" for slicing but got: object`, `.s.x`: "expected an object but got: string", `.s[]`: "cannot iterate over: string", `[[.s]] | @csv`: "@csv cannot format an array including: array",
	} {
		if _, err := Run(t.Context(), expr, v); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", expr, err, want)
		}
	}
}
