package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestGraphQLIntRange: a whole number outside GraphQL's Int (a signed
// 32-bit number) for an argument or field of type Int is exit 2 before
// anything is sent, whichever way it comes in: a flag, a positional word,
// a field flag, a list flag's item, a named value's flag and the app's
// value, a resolver's hidden flag, api graphql's --var and --var-stdin
// (a variable and an input object's field), Ctx.Call by argument and by
// field (an input object's JSON: TestJSONInputChecksEveryField). The ends of the
// range are sent; a scalar mapped to a whole number (a BigInt) takes any.
// Blind test 4, E15.
func TestGraphQLIntRange(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	for _, tc := range []struct {
		text string
		want string // sent as JSON; "" refused
	}{
		{"2147483647", "2147483647"},
		{"-2147483648", "-2147483648"},
		{"2147483648", ""},
		{"-2147483649", ""},
		{"99999999999999999999", ""},
	} {
		var n any = json.Number(tc.text)
		type way struct {
			name  string
			call  *waysCall
			args  []string
			at    func(map[string]any) any
			stdin string
		}
		atIn := func(v map[string]any) any { o, _ := v["in"].(map[string]any); return o["i"] }
		const (
			intDoc   = `mutation($v: Int) { probeI(v: $v) { id } }`
			inputDoc = `mutation($in: ProbeInput!) { probeInput(input: $in) { id } }`
		)
		atV := func(v map[string]any) any { return v["v"] }
		atI := func(v map[string]any) any { o, _ := v["input"].(map[string]any); return o["i"] }
		for _, w := range []way{
			{"flag", nil, []string{"probe-i", "--v=" + tc.text}, atV, ""},
			{"positional", nil, []string{"probe-i", "--", tc.text}, atV, ""},
			{"field flag", nil, []string{"probe-input", "--i=" + tc.text}, atI, ""},
			{"value flag", nil, []string{"value-i", "--pv=" + tc.text}, atV, ""},
			{"app value", &waysCall{value: tc.text}, []string{"value-i"}, atV, ""},
			{"hidden flag", nil, []string{"hidden-i", "--v=" + tc.text}, atV, ""},
			{"Call", &waysCall{command: "probe-i", vars: map[string]any{"v": n}}, []string{"probe", "call"}, atV, ""},
			{"Call text", &waysCall{command: "probe-i", vars: map[string]any{"v": tc.text}}, []string{"probe", "call"}, atV, ""},
			{"Call field", &waysCall{command: "probe-input", vars: map[string]any{"input.i": n}}, []string{"probe", "call"}, atI, ""},
			{"Call object", &waysCall{command: "probe-input", vars: map[string]any{"input": map[string]any{"i": n}}}, []string{"probe", "call"}, atI, ""},
			{"list item", &waysCall{command: "probe-input", vars: map[string]any{"input": map[string]any{"g": []any{[]any{1, n}}}}}, []string{"probe", "call"}, nil, ""},
			{"--var", nil, []string{"api", "graphql", "--query", intDoc, "--var", "v=" + tc.text}, atV, ""},
			{"--var-stdin", nil, []string{"api", "graphql", "--query", intDoc, "--var-stdin", "v"}, atV, tc.text},
			{"--var object", nil, []string{"api", "graphql", "--query", inputDoc, "--var", `in={"i":` + tc.text + `}`}, atIn, ""},
		} {
			call := w.call
			if call == nil {
				call = &waysCall{}
			}
			r := runWays(t, list, call, w.stdin, w.args...)
			what := fmt.Sprintf("%s via %s", tc.text, w.name)
			if tc.want == "" {
				if r.code != 2 || r.sent != nil || !strings.Contains(r.stderr, "from -2147483648 to 2147483647") {
					t.Errorf("%s: exit %d, sent %v; want exit 2 naming the Int range: %s", what, r.code, r.sent, r.stderr)
				}
				continue
			}
			if r.code != 0 {
				t.Errorf("%s: exit %d: %s", what, r.code, r.stderr)
				continue
			}
			if w.at == nil {
				continue
			}
			if got, _ := json.Marshal(w.at(r.sent)); string(got) != tc.want {
				t.Errorf("%s: sent %s, want %s", what, got, tc.want)
			}
		}
	}
	// A scalar mapped to a whole number (Big) takes one past int64, by
	// its field flag, the object's JSON and Ctx.Call.
	big := jsonFieldsList(t)
	for _, args := range [][]string{
		{"put", "--big", "99999999999999999999"},
		{"put", "--input-json", `{"big":99999999999999999999}`},
	} {
		r := runJSONFields(t, big, "", "", nil, args...)
		in, _ := r.sent["input"].(map[string]any)
		if r.code != 0 || fmt.Sprint(in["big"]) != "99999999999999999999" {
			t.Errorf("%v: exit %d, sent %v: %s", args, r.code, r.sent, r.stderr)
		}
	}
	r := runJSONFields(t, big, "", "put", map[string]any{"input": map[string]any{"big": json.Number("99999999999999999999")}}, "probe", "call")
	if in, _ := r.sent["input"].(map[string]any); r.code != 0 || fmt.Sprint(in["big"]) != "99999999999999999999" {
		t.Errorf("Call big: exit %d, sent %v: %s", r.code, r.sent, r.stderr)
	}
}
