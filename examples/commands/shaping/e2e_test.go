package main

import (
	"bytes"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// The end-to-end test runs the shop app in-process, as a pipe (no
// terminal), against the in-memory store. Every output quoted in the
// "Try it" blocks of docs/commands/hooks.md is a case here, so the page
// and the program cannot drift apart.

// shopRun is one run of the app.
type shopRun struct {
	code           int
	stdout, stderr string
}

// shop runs the app with args.
func shop(args ...string) shopRun {
	var out, errb bytes.Buffer
	app := newApp(commands.Options{Stdout: &out, Stderr: &errb, Stdin: strings.NewReader(""), Terminal: &commands.Terminal{}})
	code := app.Run(args)
	return shopRun{code: code, stdout: out.String(), stderr: errb.String()}
}

func TestTryIt(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code int
		out  string // stdout, or stderr when the code is not 0
	}{
		{"list as a table", []string{"widget", "ls", "-o", "table"}, 0, `ID  NAME       COLOR  PRICE CENTS  ARCHIVED
w1  Sprocket   RED    1200         false
w2  Gizmo      BLUE   2500         false
w3  Doohickey  GREEN  800          false
`},
		{"bare group and group alias run ls", []string{"w", "-o", "table", "--no-headers"}, 0, `w1  Sprocket   RED    1200  false
w2  Gizmo      BLUE   2500  false
w3  Doohickey  GREEN  800   false
`},
		{"list alias", []string{"widget", "list", "--jq", "length"}, 0, "3\n"},
		{"dropped field stays out", []string{"widget", "get", "w1"}, 0,
			`{"archived":false,"color":"RED","id":"w1","name":"Sprocket","priceCents":1200,"size":{"height":40,"width":40},"tags":["metal"]}` + "\n"},
		{"select asks for a dropped field", []string{"widget", "get", "w1", "--select", "id name internalCostCents"}, 0,
			`{"id":"w1","internalCostCents":400,"name":"Sprocket"}` + "\n"},
		{"snake-case and nested input flags", []string{"widget", "create", "--name", "Gadget", "--price_cents", "999", "--width", "10", "--height", "20", "--jq", "{id, size}"}, 0,
			`{"id":"w4","size":{"height":20,"width":10}}` + "\n"},
		{"variadic position", []string{"widget", "tag", "sale", "w1", "w2", "--jq", "map({id, tags})"}, 0,
			`[{"id":"w1","tags":["metal","sale"]},{"id":"w2","tags":["sale"]}]` + "\n"},
		{"delete without force asks nothing", []string{"widget", "delete", "w2"}, 0, "true\n"},
		{"forced delete asks for the id", []string{"widget", "delete", "w2", "--force"}, 10,
			`{"code":"confirmation_required","message":"widget delete asks for the value of ID (or --id) typed back; pass --confirm with that value to run it without a terminal.","exit":10}` + "\n"},
		{"forced delete in a dry run", []string{"widget", "delete", "w2", "--force", "--dry-run"}, 0,
			`{"operation":"deleteWidget","kind":"mutation","document":"mutation($id: ID!, $force: Boolean = false) { deleteWidget(id: $id, force: $force) }","variables":{"force":true,"id":"w2"},"confirm":"Delete widget w2 and the orders that name it?"}` + "\n"},
		{"yes does not skip the typed id", []string{"widget", "delete", "w2", "--force", "--yes"}, 10,
			`{"code":"confirmation_required","message":"--yes does not skip this confirmation: widget delete asks for the value of ID (or --id) typed back; pass --confirm with that value to run it without a terminal.","exit":10}` + "\n"},
		{"forced delete with another id", []string{"widget", "delete", "w2", "--force", "--confirm", "w3"}, 10,
			`{"code":"confirmation_required","message":"the --confirm value does not match ID (or --id); nothing was sent","exit":10}` + "\n"},
		{"forced delete with the id", []string{"widget", "delete", "w2", "--force", "--confirm", "w2"}, 0, "true\n"},
		{"archive of old widgets asks nothing", []string{"widget", "archive", "--color", "BLUE"}, 0, "1\n"},
		{"archive of every widget asks", []string{"widget", "archive", "--color", "BLUE", "--older_than_days", "0", "--dry-run"}, 0,
			`{"operation":"archiveWidgets","kind":"mutation","document":"mutation($color: Color!, $olderThanDays: Int = 30) { archiveWidgets(color: $color, olderThanDays: $olderThanDays) }","variables":{"color":"BLUE","olderThanDays":0},"confirm":"Archive every BLUE widget?"}` + "\n"},
		{"hidden command still runs", []string{"reset-demo"}, 0, "true\n"},
		{"renamed help flag", []string{"report", "sales", "--period", "7d", "--explain"}, 0,
			`"Sales for 7d: 3 widgets, 45.00 total."` + "\n"},
		{"no --jq on the report", []string{"report", "sales", "--period", "7d", "--jq", "."}, 2,
			`{"code":"usage","message":"unknown flag: --jq","exit":2}` + "\n"},
		{"own document", []string{"widget", "get", "w1", "--select", "id name", "--dry-run"}, 0,
			`{"operation":"widget","kind":"query","document":"query WidgetGet($id: ID!) { widget(id: $id) { id name } }","variables":{"id":"w1"}}` + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := shop(tc.args...)
			got := r.stdout
			if tc.code != 0 {
				got = r.stderr
			}
			if r.code != tc.code || got != tc.out {
				t.Errorf("shop %s: exit %d (want %d)\nstdout:\n%s\nstderr:\n%s\nwant:\n%s", strings.Join(tc.args, " "), r.code, tc.code, r.stdout, r.stderr, tc.out)
			}
		})
	}
}

// TestHelp checks the parts of --help the guide quotes: the variadic
// usage line, the hidden command and the group alias.
func TestHelp(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		has, hasnt []string
	}{
		{[]string{"--help"}, []string{"help-topic", "report", "widget"}, []string{"reset-demo", "legacy"}},
		{[]string{"widget", "--help"}, []string{"widget, w", "ls          List the widgets.", "count       Run the widget count query (deprecated: count the rows of widget list)"}, nil},
		{[]string{"widget", "tag", "--help"}, []string{"shop widget tag TAG IDS... [flags]"}, nil},
		{[]string{"widget", "create", "--help"}, []string{"--price_cents int", "--input_json string", "--width int", "--dry-run"}, []string{"--price-cents"}},
		{[]string{"report", "sales", "--help"}, []string{"--explain", "--output"}, []string{"--jq", "--json"}},
	} {
		r := shop(tc.args...)
		for _, s := range tc.has {
			if !strings.Contains(r.stdout, s) {
				t.Errorf("shop %s: no %q in\n%s", strings.Join(tc.args, " "), s, r.stdout)
			}
		}
		for _, s := range tc.hasnt {
			if strings.Contains(r.stdout, s) {
				t.Errorf("shop %s: %q should not be in\n%s", strings.Join(tc.args, " "), s, r.stdout)
			}
		}
	}
}

// TestCheck runs the runner's start-up check on the generated list.
func TestCheck(t *testing.T) {
	if err := newApp(commands.Options{}).Check(); err != nil {
		t.Fatal(err)
	}
}
