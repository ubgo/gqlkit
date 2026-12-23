package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// pageSizeSDL pages a list whose page size --limit fills, as an argument
// (flat) and as a field of an input object (nested), in the offset style.
const pageSizeSDL = `
input PageIn { limit: Int offset: Int }
type Query { flat(limit: Int, offset: Int): [String!]! nested(page: PageIn): [String!]! }
`

// pageSizes runs a paged app of pageSizeSDL over 30 items and returns the
// sizes asked for, one per request.
func pageSizes(t *testing.T, list []byte, call *waysCall, args ...string) (sizes []int, items int, r waysRun) {
	t.Helper()
	var out, errOut bytes.Buffer
	a, err := Mount(appRoot(), decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			vars := req.Variables
			if p, ok := vars["page"].(map[string]any); ok {
				vars = p
			}
			b, _ := json.Marshal(vars)
			var v struct{ Limit, Offset int }
			_ = json.Unmarshal(b, &v)
			sizes = append(sizes, v.Limit)
			page := []string{}
			for i := v.Offset; i < min(30, v.Offset+v.Limit); i++ {
				page = append(page, fmt.Sprint(i))
			}
			b, _ = json.Marshal(map[string]any{req.Operation: page})
			return &Response{Data: b}, nil
		},
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("probe call", func(c *Ctx) error {
		res, err := c.CallAll(call.command, call.vars)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("swap", func(c *Ctx) error {
		res, err := c.Call("swap", nil)
		if err != nil {
			return err
		}
		return c.Print(res)
	})
	code := a.Run(args)
	return sizes, strings.Count(out.String(), `"`) / 2, waysRun{code: code, stderr: errOut.String()}
}

func pageSizeList(t *testing.T, levels int) []byte {
	t.Helper()
	sdl := strings.Replace(pageSizeSDL, "type Query {", "type Query { swap(page: PageIn): [String!]!", 1)
	return genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &levels}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "CallAll", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		m.Field("swap").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
		for f, p := range map[string]commandspec.PagingSpec{
			"flat":   {Style: commandspec.PagingOffset, Items: ".", Limit: "limit", Offset: "offset"},
			"nested": {Style: commandspec.PagingOffset, Items: ".", Limit: "page.limit", Offset: "page.offset"},
			"swap":   {Style: commandspec.PagingOffset, Items: ".", Limit: "page.limit", Offset: "page.offset"},
		} {
			if err := m.Page(m.Field(f), p); err != nil {
				return err
			}
			if a := m.Field(f).Arg(p.Limit); a != nil {
				a.Flag = commandspec.FlagLimit
			}
		}
		return nil
	}))
}

// TestGivenPageSizeIsUsed (blind test 5, F61): where --limit fills the
// page-size argument, a page size the person gives in the object's JSON,
// or a handler gives Ctx.CallAll, was ignored: every page asked for the
// list's default. It is the page size, and --limit then only says where
// to stop.
func TestGivenPageSizeIsUsed(t *testing.T) {
	t.Parallel()
	list := pageSizeList(t, 1)
	for _, f := range []string{"flat", "nested", "swap"} {
		if a := decodeList(t, list).Command(f).PageSizeArg(); a == nil {
			t.Fatalf("%s's page size is not filled by --limit", f)
		}
	}
	all := func(command string, vars map[string]any, more ...string) ([]string, *waysCall) {
		return append([]string{"probe", "call"}, more...), &waysCall{command: command, vars: vars}
	}
	for _, tc := range []struct {
		name  string
		args  []string
		call  *waysCall
		sizes []int
		items int
	}{
		{name: "JSON and --all", args: []string{"nested", "--page-json", `{"limit":12}`, "--all"}, sizes: []int{12, 12, 12}, items: 30},
		{name: "JSON and --limit", args: []string{"nested", "--page-json", `{"limit":5}`, "--limit", "12"}, sizes: []int{5, 5, 2}, items: 12},
		{name: "JSON alone", args: []string{"nested", "--page-json", `{"limit":5}`}, sizes: []int{5}, items: 5},
		{name: "--limit alone", args: []string{"nested", "--limit", "12"}, sizes: []int{12}, items: 12},
		{name: "--all alone", args: []string{"nested", "--all"}, sizes: []int{100}, items: 30},
		{name: "replaced, JSON and --all", args: []string{"swap", "--page-json", `{"limit":12}`, "--all"}, sizes: []int{12, 12, 12}, items: 30},
		{name: "replaced, --limit", args: []string{"swap", "--limit", "12"}, sizes: []int{12}, items: 12},
	} {
		sizes, items, r := pageSizes(t, list, nil, tc.args...)
		if r.code != 0 || !slices.Equal(sizes, tc.sizes) || items != tc.items {
			t.Errorf("%s: exit %d, pages of %v, %d items; want %v, %d: %s", tc.name, r.code, sizes, items, tc.sizes, tc.items, r.stderr)
		}
	}
	for name, vars := range map[string]map[string]any{
		"flat":   {"limit": 12},
		"nested": {"page": map[string]any{"limit": 12}},
	} {
		for _, v := range []map[string]any{vars, {map[string]string{"flat": "limit", "nested": "page.limit"}[name]: 12}} {
			args, call := all(name, maps.Clone(v))
			if sizes, items, r := pageSizes(t, list, call, args...); r.code != 0 || !slices.Equal(sizes, []int{12, 12, 12}) || items != 30 {
				t.Errorf("CallAll(%s, %v): exit %d, pages of %v, %d items: %s", name, v, r.code, sizes, items, r.stderr)
			}
		}
	}
}

// TestLimitPastIntIsRefused (blind test 5, F67): --limit fills the page
// size, a GraphQL Int, and a number past 32 bits was sent. It is exit 2,
// as the argument's own flag would be.
func TestLimitPastIntIsRefused(t *testing.T) {
	t.Parallel()
	list := pageSizeList(t, 1)
	for _, args := range [][]string{
		{"flat", "--limit", "2147483648"}, {"nested", "--limit", "2147483648"}, {"flat", "--all", "--limit", "4294967297"}, {"swap", "--limit", "2147483648"},
	} {
		sizes, _, r := pageSizes(t, list, nil, args...)
		if r.code != commandspec.ExitUsage || sizes != nil || !strings.Contains(r.stderr, "--limit takes a whole number from") {
			t.Errorf("%q: exit %d, sent pages of %v; want exit 2 naming --limit: %s", args, r.code, sizes, r.stderr)
		}
	}
	if sizes, _, r := pageSizes(t, list, nil, "flat", "--limit", "2147483647"); r.code != 0 || !slices.Equal(sizes, []int{2147483647}) {
		t.Errorf("the largest Int: exit %d, pages of %v: %s", r.code, sizes, r.stderr)
	}
}
