package main

import (
	"testing"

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
