package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Every kind of argument the app's Go fills, each beside the kind of value a
// typed one is refused for.
const heldSDL = `
scalar DateTime
scalar Date
enum Color { RED BLUE GREEN }
enum Near { low Low HIGH }
type Query { ok: Boolean! }
type Mutation {
  color(v: Color): Boolean!
  must(v: Color!): Boolean!
  colors(v: [Color!]): Boolean!
  text(v: String): Boolean!
  texts(v: [String!]!): Boolean!
  near(v: Near): Boolean!
  at(v: DateTime): Boolean!
  day(v: Date): Boolean!
  ids(v: [ID!]): Boolean!
  count(v: Int): Boolean!
  ratio(v: Float): Boolean!
  shapes(v: [Shape!]!): Boolean!
  inner(v: Shape): Boolean!
}
input Shape { color: Color! at: DateTime key: String more: [Shape!] }
`

func heldHook(m *Model) error {
	m.App.Name = "acme"
	m.Field("text").Arg("v").Choices, m.Field("texts").Arg("v").Choices = []string{"a", "b"}, []string{"a", "b"}
	m.Field("near").Arg("v").Choices = []string{"low", "HIGH"}
	m.Field("shapes").Arg("v").SecretFields = []string{"key"}
	var errs []error
	for field, code := range map[string]string{
		"color": "Color", "must": "Color", "colors": "Colors", "text": "Text", "texts": "Texts", "near": "Near", "at": "At",
		"day": "Day", "ids": "Ids", "count": "Count", "ratio": "Ratio", "shapes": "Shapes",
	} {
		errs = append(errs, m.Fill(m.Field(field), "v", code))
	}
	errs = append(errs, m.Fill(m.Field("inner"), "v.color", "Color"), m.Fill(m.Field("inner"), "v.at", "At"))
	for _, field := range []string{"text", "texts", "near", "color"} {
		m.Field(field).Arg("v").Flag = "v" // beside its fill
	}
	m.Field("inner").Arg("v.color").Flag = "color"
	return steps(errs...)
}

const heldMain = `package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"example.com/fixtures/list"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// gives reads what the app gives from the environment, as an app reads a file.
func gives[T any](c *commands.Ctx) (v T, err error) {
	if err := json.Unmarshal([]byte(os.Getenv("GIVES")), &v); err != nil {
		return v, err
	}
	return v, nil
}

func main() {
	app := list.MustMount(&cobra.Command{Use: "acme"}, list.Code{
		Color: gives[list.Color], Colors: gives[[]list.Color], Text: gives[string], Texts: gives[[]string], Near: gives[list.Near],
		At: gives[commands.Time], Day: gives[commands.Date], Ids: gives[[]commands.ID], Count: gives[int], Ratio: gives[json.Number], Shapes: gives[[]list.Shape],
	}, commands.Options{Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		fmt.Printf("%s\n", r.Variables)
		return &commands.Response{Data: []byte("{\"" + r.Operation + "\":true}")}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

// A value of the app's Go is refused for what a typed one is, before anything is
// sent.
func TestAFillIsHeldToWhatATypedValueIs(t *testing.T) {
	t.Parallel()
	bin := program(t, heldSDL, heldMain, Config{
		Naming:  Naming{Command: func(op *Operation) string { return op.Name }},
		Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
	}, heldHook)
	for _, tc := range []struct{ args, gives, sent, says string }{
		{"color", `"RED"`, `{"v":"RED"}`, ""},
		{"color", `"red"`, `{"v":"RED"}`, ""}, // as typed
		{"color", `"PINK"`, "", "the value the app gives for v is not one of RED|BLUE|GREEN"},
		{"color", `""`, `{}`, ""},
		{"color --v blue", `"PINK"`, `{"v":"BLUE"}`, ""},
		{"must", `"PINK"`, "", "is not one of"},
		{"must", `""`, "", "v is not set"},
		{"colors", `["RED","blue"]`, `{"v":["RED","BLUE"]}`, ""},
		{"colors", `["RED","PINK"]`, "", "v[1] is not one of"},
		{"colors", `[]`, `{"v":[]}`, ""},
		{"colors", `null`, `{}`, ""},
		{"text", `"a"`, `{"v":"a"}`, ""},
		{"text", `"q"`, "", "is not one of a|b"},
		{"text --dry-run", `"q"`, "", "is not one of a|b"},
		{"texts", `["a","q"]`, "", "v[1] is not one of a|b"},
		{"near", `"low"`, `{"v":"low"}`, ""},
		{"near", `"Low"`, "", "is a value this command does not take"},
		{"at", `"2026-01-31T12:00:00+02:00"`, `{"v":"2026-01-31T12:00:00+02:00"}`, ""},
		{"at", `"2026-01-31"`, `{"v":"2026-01-31T00:00:00Z"}`, ""},
		{"at", `"next week"`, "", "must be a time like"},
		{"day", `"2026-02-30"`, "", "must be a day like"},
		{"ids", `["1",""]`, "", "v[1] must be an id"},
		{"count", `3000000000`, "", "must be a whole number of 32 bits"},
		{"ratio", `1.50`, `{"v":1.50}`, ""},
		{"shapes", `[{"color":"blue","key":"k","more":[{"color":"RED"}]}]`, `{"v":[{"color":"BLUE","key":"k","more":[{"color":"RED"}]}]}`, ""},
		{"shapes", `[{"color":"RED","more":[{"color":"PINK"}]}]`, "", "v[0].more[0].color is not one of"},
		{"shapes", `[{"color":"RED","at":"soon"}]`, "", "v[0].at must be a time like"},
	} {
		out, err := runOnce(t, bin, []string{"GIVES=" + tc.gives}, tc.args)
		sent, _, _ := strings.Cut(out, "\n")
		if tc.sent != "" && (err != nil || !sameJSON(sent, tc.sent)) || tc.sent == "" && (err == nil || !strings.Contains(out, tc.says) || !strings.Contains(out, `"exit":2`)) {
			t.Errorf("%s, given %s: %v %s, want %s%s", tc.args, tc.gives, err, out, tc.sent, tc.says)
		}
	}
	for args, gives := range map[string]string{"inner": `"PINK"`, "inner --color red": `"soon"`} {
		if out, err := runOnce(t, bin, []string{"GIVES=" + gives}, args); err == nil || !strings.Contains(out, "the value the app gives for v.") {
			t.Errorf("%s, given %s: %s", args, gives, out)
		}
	}
}
