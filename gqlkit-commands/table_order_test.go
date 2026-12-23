package commands

import (
	"strings"
	"testing"
)

// B21: a table the runner builds from the answer (a single object, or a
// list under --select) took its columns in the answer's key order, so a
// server that sorts keys gave "CREATED AT ID NUMBER ..." while the list
// table, whose columns the generator wrote, follows the selection. Both
// follow the selection the request asked with, aliases and nested paging
// paths included.
func TestTableColumnsFollowTheSelection(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.tty = [3]bool{false, true, false}
	// Every object's keys sorted, as some servers send them.
	for _, tc := range []struct {
		field, answer string
		args          []string
		header        string
	}{
		{"order", `{"createdAt":"2026-12-19T09:00:00Z","customer":{"email":"a@example.com","id":"c_1","name":"Alice"},"id":"o_1","number":"#1","status":"PAID","total":12.5}`, []string{"order", "get", "o_1", "-o", "table"}, "ID NUMBER STATUS TOTAL CREATED"},
		{"order", `{"id":"o_1","number":"#1","total":12.5}`, []string{"order", "get", "o_1", "-o", "table", "--select", "total number id"}, "TOTAL NUMBER ID"},
		{"order", `{"id":"o_1","no":"#1","status":"PAID"}`, []string{"order", "get", "o_1", "-o", "table", "--select", "status no: number id"}, "STATUS NO ID"},
		{"order", `{"id":"o_1","total":1}`, []string{"order", "get", "o_1", "-o", "table", "--select", "... on Order { total id }"}, "TOTAL ID"},
		{"products", `[{"id":"p_1","priceCents":100,"title":"Sprocket"}]`, []string{"product", "list", "-o", "table", "--select", "title priceCents id"}, "TITLE PRICE CENTS ID"},
		{"orders", `{"edges":[{"node":{"id":"o_1","number":"#1","total":12.5}}],"pageInfo":{"endCursor":null,"hasNextPage":false}}`, []string{"order", "list", "-o", "table", "--select", "edges { node { total number id } } pageInfo { hasNextPage endCursor }"}, "TOTAL NUMBER ID"},
	} {
		e.fake.on(tc.field, tc.answer)
		r := e.run("", tc.args...)
		if r.code != 0 {
			t.Errorf("%v: exit %d %s", tc.args, r.code, r.stderr)
			continue
		}
		header, _, _ := strings.Cut(r.stdout, "\n")
		if got := strings.Join(strings.Fields(header), " "); got != tc.header {
			t.Errorf("%v: header %q, want %q\n%s", tc.args, got, tc.header, r.stdout)
		}
	}
}
