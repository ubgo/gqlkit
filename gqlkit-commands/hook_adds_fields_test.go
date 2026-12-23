package commands

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAfterHookKeepsTheFormatCheck (class guard): an app with an after hook
// on every command (a log hook) × each kind of format that reads a field
// the request lacks × a mutation, a query, --select and --all. The run is
// refused before anything is sent (exit 2), as without a hook: a mutation
// must not run for an answer nobody can print. Only a hook registered with
// AddsFields, which may add the field, lets the answer decide.
func TestAfterHookKeepsTheFormatCheck(t *testing.T) {
	t.Parallel()
	l := wrongShapeList(t)
	l.Hooks.After = []commandspec.HookRef{{Hook: "log", Commands: []string{"*"}}, {Hook: "label", Commands: []string{"*"}}}
	formats := map[string]*commandspec.Format{
		"labels": {Kind: commandspec.FormatLines, Path: ".label"},
		"cols":   {Kind: commandspec.FormatTable, Columns: []commandspec.Column{{Title: "LABEL", Path: ".label"}}},
		"pairs":  {Kind: commandspec.FormatKeyValue, Style: "json", Key: "id", Value: "label"},
	}
	for name, f := range formats {
		l.Output.Formats[name] = f
	}
	const row = `{"id":"1","token":"t"}`
	ways := []struct{ data, words string }{
		{`{"rotate":` + row + `}`, "rotate --select id"},
		{`{"project":` + row + `}`, "project --select id"},
		{`{"projects":[` + row + `]}`, "projects"},
		{`{"projects":[` + row + `]}`, "projects --select id"},
		{`{"page":{"items":[` + row + `],"next":null}}`, "page --all"},
	}
	for name := range formats {
		for _, w := range ways {
			for _, adds := range []bool{false, true} {
				sent := 0
				var out, errOut strings.Builder
				a := MustMount(&cobra.Command{Use: "acme"}, commandspec.Clone(l), Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
					Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
						sent++
						return &Response{Data: picked(req.Document, json.RawMessage(w.data))}, nil
					}})
				a.Format("gofmt", func(io.Writer, any) error { return nil })
				a.Handle("ask", func(*Ctx) error { return nil })
				a.Handle("calls", func(*Ctx) error { return nil })
				a.Hook("log", func(*HookCtx) error { return nil })
				var opts []HookOption
				if adds {
					opts = append(opts, AddsFields)
				}
				a.Hook("label", func(h *HookCtx) error {
					h.Data = json.RawMessage(strings.Replace(string(h.Data), `"id":"1"`, `"id":"1","label":"one"`, 1))
					return nil
				}, opts...)
				code := a.Run(append(strings.Fields(w.words), "-o", name))
				wantCode, wantSent := commandspec.ExitUsage, 0
				if adds {
					wantCode, wantSent = 0, 1
				}
				if code != wantCode || sent != wantSent || adds != strings.Contains(out.String(), "one") {
					t.Errorf("%s -o %s, AddsFields %v: exit %d, %d sent, %q %s; want exit %d, %d sent", w.words, name, adds, code, sent, out.String(), errOut.String(), wantCode, wantSent)
				}
			}
		}
	}
}
