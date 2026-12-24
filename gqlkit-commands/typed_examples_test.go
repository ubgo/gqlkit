package commands

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// everyKindSDL has an argument of every kind, alone and as a list.
const everyKindSDL = `
scalar DateTime scalar Day scalar JSON
enum State { OPEN CLOSED }
input Filter { since: DateTime on: Day count: Int state: State }
type Query {
  rows(text: String, id: ID, count: Int, rate: Float, on: Boolean, state: State, at: DateTime, day: Day, data: JSON, filter: Filter,
    texts: [String!], ids: [ID!], counts: [Int!], rates: [Float!], states: [State!], times: [DateTime!], days: [Day!], size: Int = 20): String
}`

var (
	// typedCuts is what may stand around an example: punctuation, and the
	// words that join two of them.
	typedCuts = regexp.MustCompile(`[][,;:|()"\n]|\.(?:\s|$)|\b(?:or|from|to|default|of|for|takes)\b`)
	// typedValue is a piece that holds an example: a number, an age, a day,
	// true or false.
	typedValue = regexp.MustCompile(`(?:^|\s)[+-]?\d|YYYY|\b(?:true|false)\b`)
)

// typedStands are the names of a form, and a value of it.
var typedStands = map[string]string{"RFC 3339": "2026-12-01T10:00:00Z", "YYYY-MM-DD": "2026-12-01"}

// typedExamples are the examples a text gives, each with all that stands
// around it up to the next cut: what a person copies.
func typedExamples(text string) []string {
	var out []string
	for _, piece := range typedCuts.Split(text, -1) {
		if piece = strings.Trim(piece, " `'"); typedValue.MatchString(piece) {
			if stand := typedStands[piece]; stand != "" {
				piece = stand
			}
			out = append(out, piece)
		}
	}
	return out
}

// typedLine is what a page says of a flag: its line, and those below it
// that say more of it (deeper than the flag's).
func typedLine(page, flag string) string {
	var out []string
	for _, l := range strings.Split(page, "\n") {
		if i := strings.Index(l+" ", "--"+flag+" "); i >= 0 {
			out = append(out, l[i+len(flag)+2:])
		} else if i := strings.Index(l, "`--"+flag+"`"); i >= 0 {
			out = append(out, l[i+len(flag)+4:])
		}
	}
	return strings.Join(out, "\n")
}

// K9: help, describe, llms.txt and the error of a time showed "7d ago, +7d
// ahead", which no flag takes. Every example that one of the four gives for
// a flag of any kind, an app's own flags too, is a value the flag takes as
// it stands.
func TestEveryExampleATextGivesCanBeTyped(t *testing.T) {
	t.Parallel()
	for _, ages := range []bool{true, false} {
		own := map[string]*commandspec.CustomFlag{
			"word": {Type: commandspec.CustomFlagString, Doc: "a word"}, "words": {Type: commandspec.CustomFlagList, Doc: "words"},
			"pick": {Type: commandspec.CustomFlagString, Choices: []string{"1a", "2b"}}, "picks": {Type: commandspec.CustomFlagList, Choices: []string{"1a", "2b"}},
			"many": {Type: commandspec.CustomFlagInt}, "wait": {Type: commandspec.CustomFlagDuration}, "really": {Type: commandspec.CustomFlagBool},
		}
		list := genListWith(t, everyKindSDL, commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Day": commandspec.ArgDate, "JSON": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
			m.App.Name, m.Flags.Time.Relative = "acme", commandspec.Ptr(ages)
			m.Field("rows").Name = "rows"
			m.Add(runCommand(own))
			return nil
		}))
		run := func(args ...string) result {
			e := newEnv(t, list)
			e.setup = func(a *App) { a.Handle("run", func(*Ctx) error { return nil }) }
			return e.run("", args...)
		}
		flags := map[string][]string{"rows": {}, "run": sortedKeys(own)}
		for _, a := range decodeList(t, list).Command("rows").Args {
			flags["rows"] = append(flags["rows"], a.Flag)
		}
		llms := run("describe", "--llms").stdout
		for cmd, names := range flags {
			help := run(cmd, "--help").stdout
			var said struct {
				Command struct {
					Args, Flags []map[string]any
				}
			}
			if err := json.Unmarshal([]byte(run("describe", cmd, "--json").stdout), &said); err != nil {
				t.Fatal(err)
			}
			for _, flag := range names {
				var described strings.Builder
				for _, f := range slices.Concat(said.Command.Args, said.Command.Flags) {
					if f["flag"] == flag || f["flag"] == "--"+flag || f["name"] == flag {
						for _, key := range sortedKeys(f) {
							if _, about := f[key].(bool); about {
								continue // "list": true says nothing to type
							}
							fmt.Fprintln(&described, strings.ReplaceAll(fmt.Sprintf("%q", f[key]), `" "`, `", "`))
						}
					}
				}
				section := llms[strings.Index(llms, "### `acme "+cmd):]
				if i := strings.Index(section[1:], "\n### "); i > 0 {
					section = section[:i+1]
				}
				wrong := run(cmd, "--"+flag+"=?!", "--dry-run")
				kind := ""
				for from, text := range map[string]string{"help": typedLine(help, flag), "describe": described.String(), "llms.txt": typedLine(section, flag), "the error": wrong.stderr} {
					if text == "" && (from != "the error" || wrong.code != 0) {
						t.Errorf("ages %v: %s says nothing of --%s of %s", ages, from, flag, cmd)
					}
					if wrong.code != 0 && from == "the error" {
						text = strings.ReplaceAll(wrong.errLine(t).Message, "broken at byte 1", "")
					}
					for _, example := range typedExamples(text) {
						example = strings.TrimPrefix(example, "--"+flag+"=")
						kind += from + " "
						if r := run(cmd, "--"+flag+"="+example, "--dry-run"); r.code != 0 {
							t.Errorf("ages %v: %s of --%s of %s gives the example %q, which is refused: %s", ages, from, flag, cmd, example, r.stderr)
						}
					}
				}
				if slices.Contains([]string{"at", "day", "times", "days", "wait"}, flag) && len(strings.Fields(kind)) < 8 {
					t.Errorf("ages %v: found too few examples of --%s: %s", ages, flag, kind)
				}
			}
		}
	}
}
