package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// fillSDL has a purge whose question names an optional argument, an
// archive whose argument has a schema default, and a mutation whose input
// object has a field with a default.
const fillSDL = `
input RuleInput { name: String! days: Int = 14 }
type Query { ping: String }
type Mutation {
  purge(id: ID!, keepDays: Int): Boolean!
  archive(before: String!, olderThanDays: Int = 30): Boolean!
  addRule(input: RuleInput): Boolean!
}
`

// fillEnv mounts fillSDL with each mutation's confirmation set by confirm.
func fillEnv(t *testing.T, confirm map[string]*commandspec.Confirm) *env {
	t.Helper()
	return newEnv(t, genList(t, fillSDL, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		if err := pos(m, "purge", "id"); err != nil {
			return err
		}
		for f, c := range confirm {
			m.Field(f).Confirm = c
		}
		return nil
	})))
}

// dryConfirm is the question a dry run says the command would ask ("" none).
func dryConfirm(t *testing.T, r result) string {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var out struct {
		Confirm string `json:"confirm"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("dry run: %v: %s", err, r.stdout)
	}
	return out.Confirm
}

// D14 (blind test 3): a placeholder of an argument not given printed raw
// ("keeping {keepDays} days?"), and a misspelt one passed generation and
// printed raw too. Every placeholder kind (an argument given, not given,
// not given with a default, an input field, a field not given with a
// default, a value) renders, and one naming nothing is refused by
// ValidateList (generation, Mount and Check).
func TestConfirmPlaceholdersRender(t *testing.T) {
	t.Parallel()
	e := fillEnv(t, map[string]*commandspec.Confirm{
		"purge":   {Message: "Purge {id} keeping {keepDays} days?"},
		"archive": {Message: "Archive before {before}, older than {olderThanDays} days?"},
		"addRule": {Message: "Add {name} for {days} days ({input})?"},
	})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"purge", "w1", "--dry-run"}, "Purge w1 keeping (none) days?"},
		{[]string{"purge", "w1", "--keep-days", "7", "--dry-run"}, "Purge w1 keeping 7 days?"},
		{[]string{"archive", "--before", "2026-01-01", "--dry-run"}, "Archive before 2026-01-01, older than 30 days?"},
		{[]string{"archive", "--before", "2026-01-01", "--older-than-days", "3", "--dry-run"}, "Archive before 2026-01-01, older than 3 days?"},
		{[]string{"rule", "add", "--name", "r", "--dry-run"}, `Add r for 14 days ({"days":14,"name":"r"})?`},
		{[]string{"rule", "add", "--name", "r", "--days", "2", "--dry-run"}, `Add r for 2 days ({"days":2,"name":"r"})?`},
	} {
		if got := dryConfirm(t, e.run("", tc.args...)); got != tc.want {
			t.Errorf("%q: asks %q, want %q", tc.args, got, tc.want)
		}
	}
	for _, msg := range []string{"Cancel {idd} {id}?", "Purge {keep_days}?", "Purge {input}?"} {
		list := decodeList(t, genList(t, fillSDL))
		list.Command("purge").Confirm = &commandspec.Confirm{Message: msg}
		err := commandspec.ValidateList(list)
		if err == nil || !strings.Contains(err.Error(), "Confirm.Message: {") {
			t.Errorf("%q: ValidateList = %v, want the placeholder refused", msg, err)
		}
	}
}

// D16 (blind test 3): Confirm.When saw null for an argument left out,
// though the server applies its schema default (`.olderThanDays < 7` with
// the default 30 asked, null < 7). When and If see the default in place
// of an argument left out, and a field's default only where its object
// is sent.
func TestConfirmConditionSeesDefaults(t *testing.T) {
	t.Parallel()
	var seen []map[string]any
	confirms := map[string]*commandspec.Confirm{
		"archive": {Message: "Archive?", When: ".olderThanDays < 7"},
		"addRule": {Message: "Add?", When: ".input.days < 7"},
	}
	e := fillEnv(t, confirms)
	for _, tc := range []struct {
		args []string
		asks bool
	}{
		{[]string{"archive", "--before", "b", "--dry-run"}, false},
		{[]string{"archive", "--before", "b", "--older-than-days", "3", "--dry-run"}, true},
		{[]string{"rule", "add", "--name", "r", "--dry-run"}, false},
		{[]string{"rule", "add", "--name", "r", "--days", "3", "--dry-run"}, true},
	} {
		if got := dryConfirm(t, e.run("", tc.args...)) != ""; got != tc.asks {
			t.Errorf("When %q: asks %v, want %v", tc.args, got, tc.asks)
		}
	}
	e.edit = func(l *commandspec.List) {
		l.Command("archive").Confirm = &commandspec.Confirm{Message: "Archive?", If: func(vars map[string]any) bool {
			seen = append(seen, vars)
			return true
		}}
	}
	dryConfirm(t, e.run("", "archive", "--before", "b", "--dry-run"))
	if len(seen) != 1 || seen[0]["olderThanDays"] != 30.0 && seen[0]["olderThanDays"] != int64(30) {
		t.Errorf("If saw %v, want olderThanDays 30", seen)
	}
}
