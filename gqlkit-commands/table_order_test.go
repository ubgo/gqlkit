package commands

import (
	"os"
	"strings"
	"testing"
)

// B21: a table the runner builds from the answer (a single object, or a
// list under --select) took its columns in the answer's key order, so a
// server that sorts keys gave "CREATED AT ID NUMBER ..." while the list
// table, whose columns the generator wrote, follows the selection. Both
// follow the selection the request asked with, aliases and a paged
// command's items (its --select is the items' selection) included.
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
		{"orders", `{"edges":[{"node":{"id":"o_1","number":"#1","total":12.5}}],"pageInfo":{"endCursor":null,"hasNextPage":false}}`, []string{"order", "list", "-o", "table", "--select", "total number id"}, "TOTAL NUMBER ID"},
	} {
		checkHeader(t, e, tc.field, tc.answer, tc.header, tc.args...)
	}
}

// Blind test 4, E15: output.md said a table run with --select "shows the
// fields it asked for", but `-o table --select 'id user { name }'`
// printed only the ID column. A table's columns are the top-level scalar
// fields of the selection, as default columns are; an object field asked
// for in --select is no column, on a single object, a list and a paged
// list alike, and the page says so.
func TestTableSelectShowsTopLevelScalars(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.tty = [3]bool{false, true, false}
	for _, tc := range []struct {
		field, answer string
		args          []string
		header        string
	}{
		{"order", `{"id":"o_1","customer":{"name":"Alice"}}`, []string{"order", "get", "o_1", "-o", "table", "--select", "id customer { name }"}, "ID"},
		{"order", `{"customer":{"name":"Alice"},"number":"#1"}`, []string{"order", "get", "o_1", "-o", "table", "--select", "customer { name } number"}, "NUMBER"},
		{"orders", `{"edges":[{"node":{"id":"o_1","customer":{"name":"Alice"},"total":1}}],"pageInfo":{"endCursor":null,"hasNextPage":false}}`, []string{"order", "list", "-o", "table", "--select", "id customer { name } total"}, "ID TOTAL"},
	} {
		checkHeader(t, e, tc.field, tc.answer, tc.header, tc.args...)
	}
	b, err := os.ReadFile("../docs/commands/output.md")
	if err != nil {
		t.Fatal(err)
	}
	if page := string(b); strings.Contains(page, "shows the fields it asked for") || !strings.Contains(page, "top-level scalar fields") {
		t.Error("output.md does not say a table with --select shows the top-level scalar fields")
	}
}

// checkHeader answers field with answer, runs args and checks the
// table's header row.
func checkHeader(t *testing.T, e *env, field, answer, header string, args ...string) {
	t.Helper()
	e.fake.on(field, answer)
	r := e.run("", args...)
	if r.code != 0 {
		t.Errorf("%v: exit %d %s", args, r.code, r.stderr)
		return
	}
	head, _, _ := strings.Cut(r.stdout, "\n")
	if got := strings.Join(strings.Fields(head), " "); got != header {
		t.Errorf("%v: header %q, want %q\n%s", args, got, header, r.stdout)
	}
}
