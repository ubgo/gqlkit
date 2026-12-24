package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// asTypedSDL has a mutation that takes a value (v), an input object that
// holds it and a list of it, and one that a named value fills, per kind.
const asTypedSDL = `
scalar T
scalar D
enum E { low Low HIGH }
input In { t: T d: D e: E s: String }
type Mutation {
  oneT(v: T): String  oneD(v: D): String  oneE(v: E): String  oneS(v: String): String
  manyT(v: [T!]): String  manyD(v: [D!]): String  manyE(v: [E!]): String  manyS(v: [String!]): String
  filledT(v: T): String  filledD(v: D): String  filledE(v: E): String  filledS(v: String): String
  object(in: In): String
}
type Query { ping: String }
`

// typedList generates asTypedSDL's list; choices limit every value of kind K.
func typedList(t *testing.T, K string, choices []string, more func(m *commandgen.Model)) ([]byte, error) {
	t.Helper()
	res, err := buildWith(t, asTypedSDL, commandgen.Config{Scalars: map[string]string{"T": commandspec.ArgTime, "D": commandspec.ArgDate}}, hook(func(m *commandgen.Model) error {
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		if err := do(pos(m, "one"+K, "v"), m.Fill(m.Field("filled"+K), "v", "pv")); err != nil {
			return err
		}
		m.Values["pv"].Flag = commandspec.Ptr("pv")
		if choices != nil {
			for _, f := range []string{"one", "many", "filled"} {
				m.Field(f + K).Arg("v").Choices = choices
			}
			m.Field("object").Arg("in." + strings.ToLower(K)).Choices = choices
		}
		if more != nil {
			more(m)
		}
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return listJSON(t, res.Model.List), nil
}

// typedByEveryWay gives the text s of kind K by every way in: want is what is
// sent, "" a refusal with exit 2 that names says. api graphql knows the schema
// alone, no Choices.
func typedByEveryWay(t *testing.T, K string, choices []string, s, want, says string) {
	t.Helper()
	list, err := typedList(t, K, choices, nil)
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(K)
	obj, _ := json.Marshal(map[string]any{low: s})
	items, _ := json.Marshal([]string{s})
	one := func(v map[string]any) any { return v["v"] }
	first := func(v map[string]any) any { l, _ := v["v"].([]any); return append(l, nil)[0] }
	field := func(v map[string]any) any { o, _ := v["in"].(map[string]any); return o[low] }
	type way struct {
		call *waysCall
		in   string
		at   func(map[string]any) any
		args []string
	}
	ways := map[string]way{
		"a flag":            {&waysCall{}, "", one, []string{"one-" + low, "--v=" + s}},
		"a word":            {&waysCall{}, "", one, []string{"one-" + low, "--", s}},
		"a list's flag":     {&waysCall{}, "", first, []string{"many-" + low, "--v=" + s}},
		"a field's flag":    {&waysCall{}, "", field, []string{"object", "--" + low + "=" + s}},
		"JSON":              {&waysCall{}, "", field, []string{"object", "--in-json", string(obj)}},
		"JSON on stdin":     {&waysCall{}, string(obj), field, []string{"object", "--in-json", "-"}},
		"a value's flag":    {&waysCall{}, "", one, []string{"filled-" + low, "--pv=" + s}},
		"the app's value":   {&waysCall{value: s}, "", one, []string{"filled-" + low}},
		"Ctx.Call":          {&waysCall{command: "one-" + low, vars: map[string]any{"v": s}}, "", one, []string{"probe", "call"}},
		"Ctx.Call's list":   {&waysCall{command: "many-" + low, vars: map[string]any{"v": []string{s}}}, "", first, []string{"probe", "call"}},
		"Ctx.Call's object": {&waysCall{command: "object", vars: map[string]any{"in": map[string]any{low: s}}}, "", field, []string{"probe", "call"}},
	}
	if choices == nil && K != "S" {
		ways["--var"] = way{&waysCall{}, "", one, []string{"api", "graphql", "--query", "mutation($v: " + K + ") { one" + K + "(v: $v) }", "--var", "v=" + s}}
		ways["--var's list"] = way{&waysCall{}, "", first, []string{"api", "graphql", "--query", "mutation($v: [" + K + "!]) { many" + K + "(v: $v) }", "--var", "v=" + string(items)}}
	}
	for name, w := range ways {
		r := runWays(t, list, w.call, w.in, w.args...)
		got, _ := w.at(r.sent).(string)
		switch {
		case want != "" && (r.code != 0 || got != want):
			t.Errorf("%s %q by %s: exit %d, sent %q, want %q: %s", K, s, name, r.code, got, want, r.stderr)
		case want == "" && (r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, says)):
			t.Errorf("%s %q by %s: exit %d, sent %v; want exit 2 naming %q: %s", K, s, name, r.code, r.sent, says, r.stderr)
		}
	}
	// What the app writes is read as a flag is.
	for name, args := range map[string][]string{"a Default": {"one-" + low}, "a value's Default": {"filled-" + low}} {
		list, err := typedList(t, K, choices, func(m *commandgen.Model) {
			if name == "a Default" {
				m.Field("one" + K).Arg("v").Default = s
			} else {
				m.Values["pv"].Default = &s
			}
		})
		if want == "" || err != nil {
			if (err == nil) != (want != "") {
				t.Errorf("%s %q as %s: generation says %v", K, s, name, err)
			}
			continue
		}
		if r := runWays(t, list, &waysCall{}, "", args...); r.code != 0 || r.sent["v"] != want {
			t.Errorf("%s %q as %s: exit %d, sent %v, want %q: %s", K, s, name, r.code, r.sent["v"], want, r.stderr)
		}
	}
}

// TestAFullTimeIsSentAsTyped (blind test 8, J80): `.000Z` was sent as `Z`,
// `+00:00` as `Z`, and the digits past the ninth were dropped, where the guide
// says a full time is sent as given; `9:00:00`, `,5` and `+05:60`, which are
// no RFC 3339, were taken and rewritten.
func TestAFullTimeIsSentAsTyped(t *testing.T) {
	t.Parallel()
	for s, day := range map[string]string{
		"2026-12-01T10:00:00Z": "2026-12-01", "2026-12-01T10:00:00.000Z": "2026-12-01", "2026-12-01T10:00:00.120Z": "2026-12-01",
		"2026-12-01T10:00:00+00:00": "2026-12-01", "2026-12-01T10:00:00-00:00": "2026-12-01",
		"2026-01-30T00:59:59.1234567890123Z": "2026-01-30", "2028-02-29T23:59:59.9+23:59": "2028-02-29",
	} {
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			typedByEveryWay(t, "T", nil, s, s, "")
			typedByEveryWay(t, "D", nil, s, day, "")
		})
	}
	for _, s := range []string{
		"2026-12-01T9:00:00Z", "2026-12-01T10:00:00,5Z", "2026-12-01T10:00:00+05:60", "2026-12-01T10:00:00+24:00", "2026-12-01T10:00:00.Z",
		"2026-02-29T10:00:00Z", "2026-13-01T10:00:00Z", "2026-12-01T24:00:00Z", "2026-12-01T10:60:00Z", "2026-12-01T10:00:00", "2026-12-01T10:00Z",
		"2026-12-01T10:00:00+0500", "2026-12-01T10:00:00+05", "2026-12-01 10:00:00Z", "2026-12-01t10:00:00z", " 2026-12-01T10:00:00Z", "2026-12-01T10:00:00Z\n", "2026-12-1",
	} {
		t.Run(s, func(t *testing.T) {
			t.Parallel()
			typedByEveryWay(t, "T", nil, s, "", "takes a time (RFC 3339")
			typedByEveryWay(t, "D", nil, s, "", "takes a date (YYYY-MM-DD")
		})
	}
}

// TestATimeAgreesWithItsChoices (J80): a time is a choice by the moment it
// means, however it is written, to its last digit, and is sent as typed.
func TestATimeAgreesWithItsChoices(t *testing.T) {
	t.Parallel()
	choices := []string{"2026-12-01T10:00:00Z", "2026-12-01T10:00:00.1234567891Z", "2026-12-05", "7d"}
	for _, s := range []string{"2026-12-01T10:00:00Z", "2026-12-01T10:00:00.000Z", "2026-12-01T12:00:00+02:00", "2026-12-01T10:00:00.12345678910Z", "2026-12-05T00:00:00.0-00:00"} {
		typedByEveryWay(t, "T", choices, s, s, "")
	}
	for _, s := range []string{"2026-12-01T10:00:00.1234567892Z", "2026-12-01T10:00:00.1Z", "2026-12-01T10:00:00+02:00", "8d"} {
		typedByEveryWay(t, "T", choices, s, "", "must be one of")
	}
}

// TestAChoiceIsTheValueTyped (blind test 8, J82): with Choices low and HIGH of
// `enum E { low Low HIGH }`, `Low`, a value the hook took away, was sent as
// low. A word is a value of the enum first, then one of its Choices.
func TestAChoiceIsTheValueTyped(t *testing.T) {
	t.Parallel()
	const no = "must be one of"
	for _, tc := range []struct {
		kind    string
		choices []string
		want    map[string]string
	}{
		{"E", nil, map[string]string{"low": "low", "Low": "Low", "LOW": "", "high": "HIGH", "mid": ""}},
		{"E", []string{"low", "HIGH"}, map[string]string{"low": "low", "Low": "", "LOW": "", "high": "HIGH", "HIGH": "HIGH", "mid": ""}},
		{"E", []string{"Low"}, map[string]string{"low": "", "Low": "Low", "lOW": "", "HIGH": "", "high": ""}},
		{"S", []string{"low", "Low", "HIGH"}, map[string]string{"low": "low", "Low": "Low", "LOW": "", "high": "HIGH"}},
		{"S", []string{"low", "HIGH"}, map[string]string{"low": "low", "Low": "low", "LOW": "low", "high": "HIGH", "mid": ""}},
	} {
		for s, want := range tc.want {
			t.Run(tc.kind+" "+strings.Join(tc.choices, "|")+" "+s, func(t *testing.T) {
				t.Parallel()
				typedByEveryWay(t, tc.kind, tc.choices, s, want, no)
			})
		}
	}
}

// TestLimitReadsAWholeNumberAsArgumentsDo (J81's class: one reader of a number
// typed as text): --limit takes a sign, zeros and spaces around it, as a
// whole-number argument does, and no other notation.
func TestLimitReadsAWholeNumberAsArgumentsDo(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	for s, want := range map[string]any{"5": 5.0, "+5": 5.0, "007": 7.0, " 5 ": 5.0, "1e1": nil, "1_0": nil, "0x5": nil, "5.0": nil, "0": nil, "-1": nil, "99999999999999999999": nil} {
		for _, args := range [][]string{{"books", "--limit=" + s}, {"probe-i", "--v=" + s}} {
			if args[0] == "probe-i" && (s == "0" || s == "-1") {
				continue // whole numbers, and no page size
			}
			r := runWays(t, list, &waysCall{}, "", args...)
			got := r.sent["v"]
			if args[0] == "books" {
				got = r.sent["first"]
			}
			if got != want || (want == nil) != (r.code == commandspec.ExitUsage) {
				t.Errorf("%v: exit %d, sent %v, want %v: %s", args, r.code, got, want, r.stderr)
			}
		}
	}
}
