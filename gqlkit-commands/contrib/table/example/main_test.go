package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

func TestTable(t *testing.T) {
	const rows = `[{"id":"p1","name":"Shop\tone\u001b[2K","size":12345678901234567890,"owner":{"name":"Ann"},"environments":[{"slug":"dev"},{"slug":"prod"}]},{"id":"p2","name":"Blog","size":null,"owner":null,"environments":[]}]`
	s := fake.New(t, map[string]func(map[string]any) string{
		"projects": fake.Data(`{"projects":` + rows + `}`),
		"search":   fake.Data(`{"search":{"hits":[{"id":"p1","name":"Shop"}]}}`),
		"project":  fake.Data(`{"project":{"id":"p1","name":"Shop"}}`),
	})
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"projects", "list"}, `{"data":{"projects":` + rows + `}}`},
		{[]string{"projects", "list", "-o", "table"}, "" +
			"ID  NAME          SIZE                  OWNER  ENVIRONMENTS\n" +
			"p1  Shop one [2K  12345678901234567890  Ann    dev,prod\n" +
			"p2  Blog                                       \n"},
		{[]string{"searches", "get", "--text", "s", "-o", "table"}, "ID  NAME\np1  Shop\n"},
		{[]string{"projects", "get", "--id", "p1", "-o", "table"}, "ID  NAME\np1  Shop\n"},
	} {
		if r := s.Run(run, false, "", c.args...); r.Code != 0 || r.Out != c.want {
			t.Errorf("%v: exit %d %s\n%q", c.args, r.Code, r.Err, r.Out)
		}
	}
	sent := len(s.Requests)
	if r := s.Run(run, false, "", "projects", "list", "-o", "yaml"); r.Code != 2 || len(s.Requests) != sent {
		t.Errorf("-o yaml: exit %d, sent %d", r.Code, len(s.Requests)-sent)
	}
}

// TestJSONFlag: the table extension gives the root --json, the same as
// -o json, on every command, a hand-written one too.
func TestJSONFlag(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"projects": fake.Data(`{"projects":[]}`)})
	// A program that prints tables unless told otherwise.
	tables := func(app *commands.App, args []string) int {
		root := &cobra.Command{Use: "acme"}
		cmdlist.AddTo(root, app)
		list, _, _ := root.Find([]string{"projects", "list"})
		f := list.Flags().Lookup("output")
		f.DefValue = "table"
		_ = f.Value.Set("table")
		root.AddCommand(&cobra.Command{Use: "hello", RunE: func(cmd *cobra.Command, _ []string) error {
			on, err := cmd.Flags().GetBool("json")
			if err != nil {
				return err
			}
			return app.Print(on)
		}})
		return app.Run(root, args)
	}
	const header = "ID  NAME  SIZE  OWNER  ENVIRONMENTS\n"
	for _, c := range []struct {
		args string
		code int
		out  string
	}{
		{"projects list", 0, header},
		{"projects list --json", 0, `{"data":{"projects":[]}}`},
		{"--json projects list", 0, `{"data":{"projects":[]}}`},
		{"projects list -o json --json", 0, `{"data":{"projects":[]}}`},
		{"projects list -o table --json=false", 0, header},
		{"projects list -o table --json", 2, ""},
		{"hello --json", 0, "true\n"},
	} {
		if r := s.Run(tables, false, "", strings.Fields(c.args)...); r.Code != c.code || r.Out != c.out {
			t.Errorf("%s: exit %d %q %s", c.args, r.Code, r.Out, r.Err)
		}
	}
}

// TestDirection (L15): what turns the direction of a line is taken out, and
// text of other scripts and joined emoji stay.
func TestDirection(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"project": fake.Data(`{"project":{"id":"a\u202eb\u2066c\u200fd","name":"\u05d0 \ud83d\udc68\u200d\ud83d\udcbb"}}`)})
	if r := s.Run(run, false, "", "projects", "get", "--id", "1", "-o", "table"); !strings.Contains(r.Out, "a b c d") || !strings.Contains(r.Out, "\u05d0 \U0001f468\u200d\U0001f4bb") {
		t.Errorf("%q", r.Out)
	}
}

// TestRootShortFlag: -o belongs to the table; a root that has it too is told
// when the program starts.
func TestRootShortFlag(t *testing.T) {
	defer func() {
		if r := fmt.Sprint(recover()); !strings.Contains(r, "--org of the root") || !strings.Contains(r, "--output") {
			t.Error(r)
		}
	}()
	root := &cobra.Command{Use: "acme"}
	root.PersistentFlags().StringP("org", "o", "", "")
	cmdlist.AddTo(root, &commands.App{})
}

// TestRowsNotAsked: rows that the query did not ask for are an
// error with the server's answer, never an empty table.
func TestRowsNotAsked(t *testing.T) {
	for answer, code := range map[string]int{`{"search":{"total":2}}`: 1, `{}`: 1, `{"search":null}`: 0, `{"search":{"hits":null}}`: 0, `{"search":{"hits":[]}}`: 0} {
		s := fake.New(t, map[string]func(map[string]any) string{"search": fake.Data(answer)})
		r := s.Run(run, false, "", "searches", "get", "--text", "s", "-o", "table")
		if r.Code != code || code == 1 && r.Out != `{"data":`+answer+`}` || code == 0 && r.Out != "ID  NAME\n" {
			t.Errorf("%s: exit %d %q %s", answer, r.Code, r.Out, r.Err)
		}
	}
}

// TestJSONCell: JSON in a cell has its characters as they are.
func TestJSONCell(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"project": fake.Data(`{"project":{"id":{"z":"<b>&"},"name":"n"}}`)})
	if r := s.Run(run, false, "", "projects", "get", "--id", "1", "-o", "table"); !strings.Contains(r.Out, `{"z":"<b>&"}`) {
		t.Errorf("%q", r.Out)
	}
}

// TestNoData: where the server gave no data the error does not blame the query.
func TestNoData(t *testing.T) {
	for _, body := range []string{`{"data":null}`, "", "<html>", "{}"} {
		s := fake.New(t, map[string]func(map[string]any) string{"search": func(map[string]any) string { return body }})
		if r := s.Run(run, false, "", "searches", "get", "--text", "s", "-o", "table"); r.Code != 1 || r.Out != body || !strings.Contains(r.Err, "has no data") || strings.Contains(r.Err, "query") {
			t.Errorf("%q: exit %d %q %s", body, r.Code, r.Out, r.Err)
		}
	}
}
