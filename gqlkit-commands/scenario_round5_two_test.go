package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round5TwoScenarios are two, an app whose arguments are named like the
// runner's flags, with nested page paths, a switch that sends a text and
// a key-value default format; and whole, a generator run for every
// Flatten and WholeFlag.
func round5TwoScenarios() []*scenario {
	two := &scenario{
		name: "round5-two", app: "two",
		cfg:  commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "BigInt": commandspec.ArgInt}},
		opts: []commandgen.Option{commandgen.Hook(round5TwoHook)},
		edit: func(l *commandspec.List) {
			// What the answers of these two do not have, in a list no
			// generator checked (one made by hand): since H4 of blind test 6
			// generation refuses it, and the runner must still say so.
			define := l.Command("wrap2").Output.Define
			define["ln"] = &commandspec.Format{Kind: commandspec.FormatLines, Path: ".name"}
			define["tp"] = &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}}{{end}}\n"}
			c := l.Command("ts")
			c.Output.Columns = slices.Insert(c.Output.Columns, 3, commandspec.Columns("OWN=.owner.name")...)
			c.Output.Columns = append(c.Output.Columns, commandspec.ColumnFromFunc("FN", func(row map[string]any) string {
				return fmt.Sprintf("%v|%v", row["big"], row["parts"])
			}))
		},
		// The other lines have the server's answers beside them, or send
		// nothing.
		resolve: round5TwoResolve,
		token:   "tok-sentinel-r5t",
		steps:   round5TwoSteps(),
	}
	whole := &scenario{
		name: "round5-whole", app: "whole",
		opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.App = commandspec.App{Name: "whole", Summary: "One input object"}
			return nil
		})},
		resolve: func(*scenCall) any { return 1 },
		steps:   []step{ln("ok: the whole object and a field over it", `w --p-json '{"f":{"a":1}}' --n 2`).exits(0).sends(`{"p":{"f":{"a":1},"n":2}}`)},
	}
	for _, flag := range []string{"", "<arg>-obj"} {
		for flatten := range 3 {
			want := "p-json"
			if flag != "" {
				want = "p-obj"
			}
			var seen string
			whole.probes = append(whole.probes, scenProbe{
				note: fmt.Sprintf("F66: Flatten %d, WholeFlag %q", flatten, flag),
				cfg: func(c *commandgen.Config) {
					c.InputObjects = commandgen.InputObjects{Flatten: commandspec.Ptr(flatten), WholeFlag: flag}
				},
				opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
					c := m.Field("w")
					var flags []string
					for _, a := range c.Args {
						flags = append(flags, "--"+a.Flag)
					}
					seen = strings.Join(flags, " ")
					if c.Whole("p") == nil || c.Whole("p").Flag != want {
						return fmt.Errorf("expected by the report: c.Whole(%q) is the flag --%s; the flags are %s", "p", want, seen)
					}
					return nil
				})},
				report: func(_ *commandgen.Result, err error) string {
					if err != nil {
						return "error: " + err.Error()
					}
					return "flags " + seen
				},
				builds: true,
			})
		}
	}
	two.probes = append(two.probes, scenProbe{
		note: "F72: From on a lines format, which reads none",
		opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Output.Formats["nl"].From = ".data.items"
			return nil
		})},
		fails: "lines reads no From",
	})
	return []*scenario{two, whole}
}

// round5TwoResolve answers clash and ts, of which the server sends only
// the fields a document selects.
func round5TwoResolve(c *scenCall) any {
	switch c.Field {
	case "clash":
		return obj{"id": "1", "name": "a"}
	case "ts":
		return []any{obj{"id": "1", "n": 3, "big": json.Number("99999999999999999999999"), "f": json.Number("0.1234567890123456789"), "parts": []any{obj{"sku": "s1", "qty": 1}},
			"owner": obj{"id": "9", "name": "Ow"}, "at": "2026-12-20T10:00:00Z", "name": "abcdefghijkl"}}
	}
	return nil
}

func round5TwoHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "two", Summary: "Two"}
	m.Paging.PageSize, m.Paging.MaxItems = 3, 7
	template := func(s string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatTemplate, Text: s}
	}
	m.Output.Formats = map[string]*commandspec.Format{
		"nums":  template("{{range .}}{{.id}} big={{.big}} n={{.n}} f={{.f}} {{if gt .n 1}}gt{{end}}\n{{end}}"),
		"one":   template("{{.id}}:{{.big}}:{{.f}}:{{.name}}\n"),
		"parts": {Kind: commandspec.FormatLines, Path: ".parts[].sku"},
		"nl":    {Kind: commandspec.FormatLines, Path: ".name"},
		"kvb":   {Kind: commandspec.FormatKeyValue, Key: ".id", Value: ".big"},
		"wide": {Kind: commandspec.FormatTable, Columns: []commandspec.Column{
			{Title: "ID", Path: ".id"}, {Title: "NAME", Path: ".name", Width: 6}, {Title: "P", Path: `[.parts[].sku]|join("+")`},
		}},
	}
	cursor := func(limit, arg, next, items string) commandspec.PagingSpec {
		return commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: limit, Cursor: arg, Next: next, Items: items}
	}
	nested := cursor("size", "token", ".page.next", ".data.items")
	nested.HasNext, nested.Max = ".page.more", 2
	const from = ".data.items"
	pair := func(style, key, value string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Style: style, From: from, Key: key, Value: value}
	}
	return errors.Join(
		m.Page(m.Field("clashList"), cursor("first", "after", ".page.next", ".data.items")),
		m.Page(m.Field("nested"), nested),
		m.Page(m.Field("intCursor"), cursor("limit", "after", ".next", ".ints")),
		m.Page(m.Field("pageOnly"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", TotalPages: ".page.last", Items: ".data.items"}),
		m.Page(m.Field("curBefore"), cursor("limit", "before", ".page.next", ".data.items")),
		m.Edit("t", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("search", func(c *commandspec.Command) error { return m.Positional(c, "term", "ids...") }),
		m.Edit("bulk", func(c *commandspec.Command) error { return m.Positional(c, "name", "ids...") }),
		round5Edit(m, "ts", func(c *commandspec.Command) {
			c.Output.Columns = commandspec.Columns("id", "big", "f", "PARTS=.parts", "at")
		}),
		round5Edit(m, "wrap2", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: from, Define: map[string]*commandspec.Format{
				"kf": pair("", "name", "big"), "kj": pair(commandspec.KVJSON, "name", "big"), "kp": pair("", ".name", ".big"),
			}}
		}),
		round5Edit(m, "kvs", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{From: from, Columns: commandspec.Columns("id", "name"), Default: "kv", FormatFlag: "format", FormatShort: "f",
				Define: map[string]*commandspec.Format{"kv": pair("", "name", "big")}, Formats: []string{"kv", "json", "table"}}
		}),
		round5Edit(m, "mapped", func(c *commandspec.Command) {
			c.Arg("replace").Bool = &commandspec.BoolMap{Flag: "replace", True: "yes!", False: "no!"}
			c.Arg("apply").Invert = &commandspec.Invert{Flag: "preview"}
			c.Arg("mode").Choices = []string{"Alpha", "beta"}
		}),
	)
}

func round5TwoSteps() []step {
	page := func(field, rows, info string) string {
		return round5Data(field, `{"data":{"items":`+rows+`},"page":`+info+`}`)
	}
	rows := round5Rows
	kvs := func(items string) string { return round5Data("kvs", `{"data":{"items":`+items+`}}`) }
	wrap2 := func(items string) string { return round5Data("wrap2", `{"data":{"items":`+items+`}}`) }
	intPages := []string{round5Data("intCursor", `{"ints":[1,2,3],"next":3}`), round5Data("intCursor", `{"ints":[4],"next":null}`)}
	clashPages := []string{page("clashList", rows(1, 3), `{"next":"a"}`), page("clashList", rows(4, 1), `{"next":null}`)}
	nestedPages := []string{page("nested", rows(1, 2), `{"next":"a","more":true}`), page("nested", rows(3, 1), `{"next":"zz","more":false}`)}
	pageOnly := []string{page("pageOnly", rows(1, 2), `{"last":2}`), page("pageOnly", rows(3, 1), `{"last":2}`)}

	steps := []step{
		ln("F62: a page of numbers as a table", "int-cursor --all -o table").answer(intPages...).exits(0).shows("1\n2\n3\n4\n"),
		ln("F63: a selection its format cannot read", "kvs --select 'page{next}'").answer(round5Data("kvs", `{"page":{"next":"a"}}`)).exits(2).sends(),
	}
	for _, empty := range []string{"[]", "null"} {
		steps = append(steps,
			ln("F72: a key-value format with From, no rows", "kvs").answer(kvs(empty)).exits(0).prints(""),
			ln("F72: with --jq", "kvs --jq .").answer(kvs(empty)).exits(0).prints(""),
			ln("F72: every style", "wrap2").answer(wrap2(empty)).exits(0).each(v("-o kf").prints(""), v("-o kj").prints("{}\n"), v("-o kp").prints("")))
	}
	// Not of F72, which is about key-value formats: a lines or template
	// format has no From (the generator refuses one, see the probe), so
	// these two read
	// the answer itself, an object without a name, and are refused before
	// sending whatever the server would answer.
	steps = append(steps, ln("ok: a lines or template format has no From", "wrap2").exits(2).sends().each(v("-o ln").says("it reads .name, which the rows do not have"), v("-o tp")))
	steps = append(steps,
		ln("F72: one row", "kvs").answer(kvs(`[{"name":"A","big":1}]`)).exits(0).prints("A=1\n"),
		ln("F73: an empty ID in a list of required IDs", "bulk n ''").exits(2).sends(),
		ln("F73: by its flag", "bulk n --ids ''").exits(2).sends(),
		ln("F73: beside a good one", "bulk n 1 '' --dry-run").exits(2).sends(),
		ln("F73: only spaces", "bulk n --ids ' ' --dry-run").exits(2).sends(),
		ln("F73: one required ID", "t ''").exits(2).sends(),
		ln("F73: by its flag", "set-t --id ''").exits(2).sends(),
	)
	return append(steps,
		ln("ok: arguments named like the runner's flags", "clash --output x --json '{}' --jq .a --select s --limit 3 --all --yes --dry-run --no-headers h --o oo --y 4 -o table").exits(0).
			sends(`{"all":true,"dryRun":true,"jq":".a","json":"{}","limit":3,"noHeaders":"h","o":"oo","output":"x","select":"s","y":4,"yes":true}`).shows("ID", "a"),
		ln("ok: the runner's flags under --cli-", "clash").each(v("--cli-dry-run --all=false").exits(0).sends().shows(`"all":false`), v("--cli-jq .id").exits(0).prints(`"1"`+"\n"),
			v("--cli-select id").exits(0).prints(`{"id":"1"}`+"\n"), v("-o table --cli-no-headers").exits(0).never("NAME"), v("--cli-json -o yaml").exits(2).sends()),
		ln("ok: --cli-limit", "clash-list --cli-limit 4 --jq length").answer(clashPages...).exits(0).prints("4\n").sends(`"first":3`, `"first":1`),
		ln("ok: the API's --limit and --all", "clash-list --limit 4 --all").answer(clashPages...).exits(0).sends(`{"all":true,"limit":4}`),
		ln("ok: nested page paths", "nested").answer(nestedPages...).each(v("--q x --size 9 --all --jq length").exits(0).prints("3\n").sends(`"size":2`, `"size":2,"token":"a"`),
			v("--q x --token T --all").exits(0).sends(`"token":"T"`, `"token":"a"`), v("").exits(2).sends().says("--q is required")),
		ln("ok: Int cursors", "int-cursor --all").answer(intPages...).exits(0).prints("1\n2\n3\n4\n").sends("", `"after":3`),
		ln("ok: an Int cursor of 0", "int-cursor --all").answer(round5Data("intCursor", `{"ints":[1,2,3],"next":0}`), intPages[1]).exits(0).sends("", `"after":0`),
		ln("ok: pages without a size", "page-only --jq length").answer(pageOnly...).each(v("--all").exits(0).prints("3\n"), v("--limit 1").exits(0).prints("1\n")),
		ln("ok: from a page", "page-only --page 2 --all --jq length").answer(pageOnly[1]).exits(0).prints("1\n"),
		ln("ok: an empty next is the end", "cur-before --all --jq length").answer(page("curBefore", rows(1, 3), `{"next":"a"}`), page("curBefore", rows(4, 1), `{"next":""}`)).exits(0).prints("4\n"),
		ln("ok: switches that send something else", "mapped --dry-run").each(v("--replace").shows(`"replace":"yes!"`), v("--replace=false").shows(`"replace":"no!"`), v("--replace --preview").shows(`"apply":false`),
			v("--replace --preview=false").shows(`"apply":true`), v("--replace --mode ALPHA").shows(`"mode":"Alpha"`), v("--replace --mode gamma").exits(2), v("--replace=maybe").exits(2), v("").exits(2)),
		ln("ok: schema defaults stay in the document", "def-obj --dry-run").each(v("").exits(0).shows(`"variables":{}`), v(`--f-json '{"range":{}}'`).exits(2), v("--user-name u --user-id x --id y").exits(0).shows(`"User_Name":"u"`, `"userId":"x"`, `"ID":"y"`)),
		ln("ok: words and flags of one argument", "").each(v("search t 1 2 --ids 3").exits(2).sends().says("given twice"), v("search --term t a --term b").exits(2).sends(), v("bulk n").exits(2).sends(), v("bulk n 1 2 --dry-run").exits(0).shows(`"ids":["1","2"]`)),
		ln("ok: numbers in a template", "ts -o nums").exits(0).prints("1 big=99999999999999999999999 n=3 f=0.1234567890123456789 gt\n"),
		ln("ok: a template for one row", "ts -o one").exits(2).sends().says("range"),
		// OWN reads .owner.name, which ts does not ask for: a blank column in
		// round 5, a refusal since H4 of blind test 6.
		ln("ok: every format of a row", "ts").each(v("-o table").exits(2).sends().says("it reads .owner.name"), v("-o parts").exits(0).prints("s1\n"), v("-o nl").exits(0), v("-o wide").exits(0)),
		ln("ok: a key that is no dotenv name", "ts -o kvb").exits(12).says("is not a name the dotenv style can write"),
		ln("ok: every format of no row", "ts").answer(round5Data("ts", "[]")).each(v("-o nums").exits(0).prints(""), v("-o parts").exits(0).prints(""), v("-o nl").exits(0).prints(""), v("-o kvb").exits(0).prints(""), v("-o json").exits(0).prints("[]\n"), v("-o table").exits(2).sends(), v("-o wide").exits(0)),
		ln("ok: a format the command does not offer", "kvs --format ids").exits(2).sends(),
		ln("ok: a selection without the format's fields", "kvs --select 'data{items{id}}'").exits(2).sends(),
	)
}
