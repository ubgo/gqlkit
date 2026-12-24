package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// agesTaken and agesRefused are ages as the guide on time arguments names
// them, and the Go durations and numbers near them that it does not.
var (
	agesTaken   = []string{"7d", "-7d", "+7d", "1.5d", ".5d", "0d", "2w", "0s", "90s", "30m", "+36h", "1h30m", "1h30m5s", "1.5h"}
	agesRefused = []string{"0", "+0", "-0", "00", "0.0", "7", "500ms", "0ms", "5us", "5µs", "5ns", "1h500ms", "1s1ms", "1e3d", "1e1d", "1_0d", "0x1p4d", "0x10w", "infd", "NaNd", "1_0h", "1d12h", "1w2d", "7D", "1H", " 7d", "7d ", "7 d", "--7d", "+-7d", "", "+", "d", "h", ".d", "1h30"}
)

// TestAgesByEveryWayIn (class guard, blind test 8, J7): 0 and 500ms were
// taken as ages, a counter that was 0 meaning "now". The forms the guide
// names, and none else, are ages: each form × a time and a date × every way a
// time comes in (a flag, a word, an input object's field, a value's flag and
// the app's value, Ctx.Call, api graphql, a Default, a value's Default and
// Choices).
func TestAgesByEveryWayIn(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, K := range []string{"T", "D"} {
		for _, taken := range []bool{true, false} {
			ages := agesRefused
			if taken {
				ages = agesTaken
			}
			for _, age := range ages {
				t.Run(fmt.Sprintf("%s %q", K, age), func(t *testing.T) {
					t.Parallel()
					ageByEveryWay(t, K, age, taken)
				})
			}
		}
	}
}

func ageByEveryWay(t *testing.T, kind, age string, taken bool) {
	low, scalar := strings.ToLower(kind), waysKinds[kind]
	build := func(edit func(m *commandgen.Model)) ([]byte, error) {
		res, err := buildWith(t, waysSDL, waysConfig, hook(func(m *commandgen.Model) error {
			m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			m.Values = map[string]*commandspec.Value{"pv": {Flag: commandspec.Ptr("pv")}}
			edit(m)
			return do(pos(m, "probe"+kind, "v"), m.Fill(m.Field("value"+kind), "v", "pv"))
		}))
		if err != nil {
			return nil, err
		}
		return listJSON(t, res.Model.List), nil
	}
	list, err := build(func(*commandgen.Model) {})
	if err != nil {
		t.Fatal(err)
	}
	obj, _ := json.Marshal(map[string]any{low: age})
	varObj, _ := json.Marshal(map[string]any{low: age})
	for way, w := range map[string]struct {
		call *waysCall
		in   string
		args []string
	}{
		"a flag":            {&waysCall{}, "", []string{"probe-" + low, "--v=" + age}},
		"a word":            {&waysCall{}, "", []string{"probe-" + low, "--", age}},
		"a field's flag":    {&waysCall{}, "", []string{"probe-input", "--" + low + "=" + age}},
		"JSON":              {&waysCall{}, "", []string{"probe-input", "--input-json", string(obj)}},
		"JSON on stdin":     {&waysCall{}, string(obj), []string{"probe-input", "--input-json", "-"}},
		"a value's flag":    {&waysCall{}, "", []string{"value-" + low, "--pv=" + age}},
		"Ctx.Call":          {&waysCall{command: "probe-" + low, vars: map[string]any{"v": age}}, "", []string{"probe", "call"}},
		"Ctx.Call's object": {&waysCall{command: "probe-input", vars: map[string]any{"input": map[string]any{low: age}}}, "", []string{"probe", "call"}},
		"--var":             {&waysCall{}, "", []string{"api", "graphql", "--query", "mutation($v: " + scalar + ") { probe" + kind + "(v: $v) { id } }", "--var", "v=" + age}},
		"--var's object":    {&waysCall{}, "", []string{"api", "graphql", "--query", "mutation($v: ProbeInput!) { probeInput(input: $v) { id } }", "--var", "v=" + string(varObj)}},
	} {
		r := runWays(t, list, w.call, w.in, w.args...)
		if taken && r.code != 0 || !taken && (r.code != commandspec.ExitUsage || r.sent != nil) {
			t.Errorf("%s: exit %d, sent %v: %s", way, r.code, r.sent, r.stderr)
		}
	}
	if age != "" { // the app's value "" is none: the next source
		if r := runWays(t, list, &waysCall{value: age}, "", "value-"+low); taken != (r.code == 0) || !taken && r.sent != nil {
			t.Errorf("the app's value: exit %d, sent %v: %s", r.code, r.sent, r.stderr)
		}
	}
	for way, edit := range map[string]func(m *commandgen.Model){
		"a Default":         func(m *commandgen.Model) { m.Field("probe" + kind).Arg("v").Default = age },
		"a value's Default": func(m *commandgen.Model) { m.Values["pv"].Default = &age },
		"Choices":           func(m *commandgen.Model) { m.Field("probe" + kind).Arg("v").Choices = []string{age, "2026-12-01"} },
	} {
		if _, err := build(edit); (err == nil) != taken {
			t.Errorf("%s: generation says %v", way, err)
		}
	}
}

// A length of time (a custom command's duration flag) is no age: it is a Go
// duration, so a handler's --wait takes 0 and 500ms. Its days and weeks are
// plain numbers, as an age's are (J81: 1e1d and 0x1p4d were 10 and 16 days).
func TestADurationIsNoAge(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	for text, want := range map[string]string{
		"0": "0s", "500ms": "500ms", "90m": "1h30m0s", "7d": "168h0m0s", ".5d": "12h0m0s", "1.d": "24h0m0s", "+2w": "336h0m0s", "-1d": "-24h0m0s",
		"7": "", "1e1d": "", "1_0d": "", "0x1p4d": "", "0x10w": "", "infd": "", "NaNd": "", "1_0h": "", "+-1d": "", "d": "", ".w": "", "1 d": "", "9999999d": "",
	} {
		r := runWays(t, list, &waysCall{}, "", "probe", "flags", "--dur", text)
		if got, _ := r.sent["v"].(string); got != want || (want == "") != (r.code == commandspec.ExitUsage) {
			t.Errorf("--dur %s: exit %d, the handler read %q, want %q: %s", text, r.code, got, want, r.stderr)
		}
	}
}
