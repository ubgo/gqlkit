package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run ./gen`).
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen`", name)
		}
	}
}

// TestMistakes pins the errors the paging guide quotes: a part nobody named,
// and one the API does not have.
func TestMistakes(t *testing.T) {
	page, err := os.ReadFile("../../../../docs/commands/paging.md")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		field string
		spec  commandspec.PagingSpec
	}{
		"no items": {"reports", commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize"}},
		"no such field": {"customers", commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "next", Items: "customers",
		}},
	} {
		_, err := commandgen.Build(config(".."), commandgen.Hook(func(m *commandgen.Model) error { return m.Page(m.Field(c.field), c.spec) }))
		if err == nil || !strings.Contains(string(page), err.Error()) {
			t.Errorf("%s: the guide does not quote the error:\n%v", name, err)
		}
	}
}
