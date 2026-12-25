package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table/example/cmdlist"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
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
		{[]string{"projects", "list"}, rows + "\n"},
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
		_ = list.Flags().Lookup("output").Value.Set("table")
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
		{"projects list --json", 0, "[]\n"},
		{"--json projects list", 0, "[]\n"},
		{"projects list -o json --json", 0, "[]\n"},
		{"projects list -o table --json=false", 0, header},
		{"projects list -o table --json", 2, ""},
		{"hello --json", 0, "true\n"},
	} {
		if r := s.Run(tables, false, "", strings.Fields(c.args)...); r.Code != c.code || r.Out != c.out {
			t.Errorf("%s: exit %d %q %s", c.args, r.Code, r.Out, r.Err)
		}
	}
}
