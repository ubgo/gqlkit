package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round5ProbeTotal is how many items the probe server holds.
const round5ProbeTotal = 23

// round5ProbeScenarios are the probe app: every input kind, ten paged
// commands and every answer shape, in the tester's five variants.
func round5ProbeScenarios() []*scenario {
	variant := func(name string, steps []step) *scenario {
		cfg := commandgen.Config{Scalars: map[string]string{
			"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "BigInt": commandspec.ArgInt, "JSON": commandspec.ArgJSON, "Decimal": commandspec.ArgFloat,
		}}
		switch name {
		case "-flat2":
			cfg.InputObjects = commandgen.InputObjects{Flatten: commandspec.Ptr(2), Prefix: true}
		case "-flat0":
			cfg.InputObjects = commandgen.InputObjects{Flatten: commandspec.Ptr(0)}
		}
		var probes []scenProbe
		if name == "-flat0" {
			probes = []scenProbe{{note: "the tester's hook: Positional with a whole input object", cfg: func(c *commandgen.Config) { c.InputObjects = cfg.InputObjects }, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				return m.Edit("posIn", func(c *commandspec.Command) error { return m.Positional(c, "input") })
			})}, builds: true}}
		}
		return &scenario{
			name: "round5-probe" + name, dir: "round5-probe", app: "probe", cfg: cfg,
			opts:       []commandgen.Option{commandgen.Hook(round5ProbeHook), commandgen.Hook(round5ProbeVariant(name))},
			setup:      round5ProbeSetup,
			resolve:    round5ProbeResolve,
			inSecrets:  map[string]string{"password": "p4ss-secret"},
			outSecrets: map[string]string{},
			token:      "tok-sentinel-r5p",
			probes:     probes,
			steps:      steps,
		}
	}
	return []*scenario{
		variant("", slices.Concat(round5ProbeFindings(), round5ProbeOutput())),
		variant("-input", round5ProbeInput()),
		variant("-paging", round5ProbePaging()),
		variant("-flat2", round5ProbeFlat2()),
		variant("-flat0", round5ProbeFlat0()),
		variant("-comma", round5ProbeComma()),
		variant("-strict", round5ProbeStrict()),
	}
}

// round5Edit is m.Edit for a change that cannot fail.
func round5Edit(m *commandgen.Model, field string, f func(c *commandspec.Command)) error {
	return m.Edit(field, func(c *commandspec.Command) error { f(c); return nil })
}

func round5ProbeHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "probe", Summary: "Probe"}
	m.Paging.MaxItems = 50
	m.Paging.PageSize = 10
	var errs []error
	for field, args := range map[string][]string{
		"posStr": {"s"}, "posInt": {"i"}, "posFloat": {"f"}, "posBool": {"b"}, "posEnum": {"e"}, "posTime": {"t"}, "posDate": {"d"}, "posBig": {"b"},
		"posJson": {"j"}, "posId": {"ident"}, "posList": {"first", "rest..."}, "posInts": {"rest..."}, "posEnums": {"rest..."}, "posOpt": {"a", "b"},
		"item": {"id"}, "del": {"id"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	numbered := func(p commandspec.PagingSpec) commandspec.PagingSpec {
		p.Style, p.Page, p.Limit, p.Items = commandspec.PagingPage, "page", "perPage", ".rows"
		return p
	}
	for field, p := range map[string]commandspec.PagingSpec{
		"relay":      {Style: commandspec.PagingRelay},
		"relayEdges": {Style: commandspec.PagingRelay, Max: 20},
		"cur":        {Style: commandspec.PagingCursor},
		"off":        {Style: commandspec.PagingOffset},
		"offObj":     {Style: commandspec.PagingOffset},
		"num":        numbered(commandspec.PagingSpec{TotalPages: ".totalPages"}),
		"numMore":    numbered(commandspec.PagingSpec{HasNext: ".meta.hasMore", Start: commandspec.Ptr(0)}),
		"numShort":   numbered(commandspec.PagingSpec{}),
		"numStr":     numbered(commandspec.PagingSpec{TotalPages: ".totalPages"}),
	} {
		errs = append(errs, m.Page(m.Field(field), p))
	}
	// With Flatten 0 offIn's page.limit argument does not exist.
	if c := m.Field("offIn"); c.Arg("page.limit") != nil {
		errs = append(errs, m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "page.limit", Offset: "page.offset", Items: "."}))
	}
	errs = append(errs,
		round5Edit(m, "hdef", func(c *commandspec.Command) {
			for arg, def := range map[string]any{
				"s": "hook", "i": 42, "b": true, "ss": []any{"p", "q"}, "t": "2026-02-02T00:00:00Z", "e": "BLUE", "f": 2.5, "j": map[string]any{"k": 1},
			} {
				c.Arg(arg).Default = def
			}
		}),
		round5Edit(m, "textFile", func(c *commandspec.Command) { c.Arg("body").File = true }),
		round5Edit(m, "login", func(c *commandspec.Command) {
			c.Arg("pin").Secret = true
			switch {
			case c.Arg("input.password") != nil:
				c.Arg("input.password").Secret = true
			case c.Whole("input") != nil:
				c.Whole("input").Secret = true
			default:
				c.Arg("input").Secret = true
			}
		}),
		round5Edit(m, "del", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Delete {id}?"} }),
	)
	pair := func(style string) *commandspec.Format {
		return &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "id", Value: "name", Style: style}
	}
	m.Output.Formats = map[string]*commandspec.Format{
		"ids":   {Kind: commandspec.FormatLines, Path: ".id"},
		"tpl":   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.id}}={{.name}}\n{{end}}"},
		"kv":    pair(""),
		"kvsh":  pair(commandspec.KVShell),
		"kvj":   pair(commandspec.KVJSON),
		"kvy":   pair(commandspec.KVYAML),
		"kvp":   pair(commandspec.KVPlain),
		"tab2":  {Kind: commandspec.FormatTable, Columns: commandspec.Columns("id", "OWNER=.owner.name", "price", "big")},
		"gofmt": {Kind: commandspec.FormatGo},
	}
	for _, n := range []string{"call", "callall", "echo-print", "typed"} {
		m.Add(&commandspec.Command{Name: n, Kind: commandspec.KindCustom, Summary: n, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
			"str": {Type: commandspec.CustomFlagString, Doc: "s"}, "num": {Type: commandspec.CustomFlagInt, Doc: "n"}, "strs": {Type: commandspec.CustomFlagList, Doc: "ss"},
			"dur": {Type: commandspec.CustomFlagDuration, Doc: "d"}, "bo": {Type: commandspec.CustomFlagBool, Doc: "b"},
		}}})
	}
	return errors.Join(errs...)
}

func round5ProbeVariant(name string) func(m *commandgen.Model) error {
	return func(m *commandgen.Model) error {
		switch name {
		case "-flat0":
			// What m.Positional(c, "input") did before F66 was fixed; the
			// probe beside the lines says whether it does so again.
			m.Field("posIn").Whole("input").Positional = 1
		case "-comma":
			m.Flags.Lists.Comma = commandspec.CommaAll
		case "-strict":
			m.Flags.Lists.Comma = commandspec.CommaNone
			m.Flags.Enums.CaseInsensitive = commandspec.Ptr(false)
			m.Flags.Time.Relative = commandspec.Ptr(false)
			m.Output.Unwrap = commandspec.Ptr(false)
			m.Output.Table.Time = commandspec.TimeRFC3339
			m.Output.ListStream = commandspec.Ptr(false)
			m.Output.Pretty = commandspec.PrettyAlways
		}
		return nil
	}
}

func round5ProbeSetup(a *App, _ *scenRun) {
	call := func(all bool) Handler {
		return func(c *Ctx) error {
			vars := map[string]any{}
			d := json.NewDecoder(strings.NewReader(c.Args[1]))
			d.UseNumber()
			if err := d.Decode(&vars); err != nil {
				return err
			}
			f := c.Call
			if all {
				f = c.CallAll
			}
			res, err := f(c.Args[0], vars)
			if err != nil || res == nil {
				return err
			}
			return c.Print(res)
		}
	}
	a.Handle("call", call(false))
	a.Handle("callall", call(true))
	a.Handle("typed", round5Typed5B)
	a.Handle("echo-print", func(c *Ctx) error {
		if len(c.Args) == 1 {
			return c.Print(json.RawMessage(c.Args[0]))
		}
		return c.Print(map[string]any{
			"str": c.Flags.String("str"), "num": c.Flags.Int("num"), "strs": c.Flags.Strings("strs"),
			"dur": c.Flags.Duration("dur").String(), "bo": c.Flags.Bool("bo"),
		})
	})
	a.Format("gofmt", func(w io.Writer, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "GO %s\n", b)
		return err
	})
}

type round5Size struct {
	W    int     `json:"w"`
	Unit *string `json:"unit,omitempty"`
}

// round5Typed5B calls opt, put-opt or put-many with a variable of a Go
// type, by its case's name.
func round5Typed5B(c *Ctx) error {
	when := time.Date(2026, 1, 2, 3, 4, 5, 6000, time.FixedZone("x", 19800))
	huge, _ := new(big.Int).SetString("123456789012345678901", 10)
	cases := map[string]map[string]any{
		"int": {"i": 5}, "int64": {"i": int64(5)}, "float64": {"i": 5.0}, "float.5": {"i": 5.5}, "strs": {"ss": []string{"a", "b"}}, "ints": {"ii": []int{1, 2}},
		"grid": {"grid": [][]int{{1}, {2}}}, "time": {"t": when}, "times": {"tt": []time.Time{when}}, "raw": {"j": json.RawMessage(`{"a":1.10}`)},
		"rawbad": {"j": json.RawMessage(`{`)}, "map": {"j": map[string]int{"a": 1}}, "nan": {"f": math.NaN()}, "f32": {"f": float32(0.5)},
		"num": {"big": json.Number("123456789012345678901")}, "bignum": {"big": huge}, "idint": {"ident": 7}, "chan": {"j": make(chan int)}, "u64big": {"big": uint64(5)},
		"nil": nil,
	}
	cmd, vars := "opt", cases[c.Args[0]]
	switch c.Args[0] {
	case "structs":
		cmd, vars = "put-many", map[string]any{"inputs": []round5Size{{W: 1}, {W: 2}}}
	case "struct":
		cmd, vars = "put-opt", map[string]any{"input": round5Size{W: 1}}
	}
	res, err := c.Call(cmd, vars)
	if err != nil || res == nil {
		return err
	}
	return c.Print(res)
}

// round5ProbeResolve pages through 23 items. Its modes: cap5 never gives
// more than 5 a page, err2 fails from the second page on, http2 answers
// it with HTTP 503.
func round5ProbeResolve(c *scenCall) any {
	items := func(from, n int) []any {
		if c.Mode == "cap5" {
			n = min(n, 5)
		}
		out := []any{}
		for i := from; i < round5ProbeTotal && i < from+n; i++ {
			out = append(out, obj{"id": fmt.Sprint("i", i+1), "name": fmt.Sprint("Item ", i+1)})
		}
		return out
	}
	after, _ := strconv.Atoi(strings.TrimPrefix(argStr(c.Args, "after"), "c"))
	page, _ := c.Args["page"].(map[string]any)
	offset := argInt(c.Args, "offset", argInt(page, "offset", 0))
	start := 1
	if c.Field == "numMore" {
		start = 0
	}
	number := argInt(c.Args, "page", start)
	if later := after > 0 || offset > 0 || c.Field != "offIn" && number > start; later {
		switch c.Mode {
		case "err2":
			return scenErr("boom", "BROKEN")
		case "http2":
			return scenRaw{Status: 503}
		}
	}
	switch c.Field {
	case "relay", "relayEdges":
		n := argInt(c.Args, "first", 5)
		its := items(after, n)
		conn := obj{"pageInfo": obj{"hasNextPage": after+len(its) < round5ProbeTotal, "endCursor": fmt.Sprint("c", after+len(its))}, "totalCount": round5ProbeTotal}
		var edges []any
		for _, it := range its {
			edges = append(edges, obj{"node": it})
		}
		conn["nodes"], conn["edges"] = its, edges
		return conn
	case "cur":
		n := argInt(c.Args, "limit", 5)
		var next any
		if after+n < round5ProbeTotal {
			next = fmt.Sprint("c", after+n)
		}
		return obj{"items": items(after, n), "nextCursor": next, "total": round5ProbeTotal}
	case "off":
		return items(offset, argInt(c.Args, "limit", 5))
	case "offIn":
		return items(offset, argInt(page, "limit", 5))
	case "offObj":
		return obj{"rows": items(offset, argInt(c.Args, "limit", 5)), "total": round5ProbeTotal}
	case "num", "numMore", "numShort", "numStr":
		size := argInt(c.Args, "perPage", 5)
		its := items((number-start)*size, size)
		pages := (round5ProbeTotal + size - 1) / size
		if c.Field == "numStr" {
			names := []any{}
			for _, it := range its {
				names = append(names, it.(obj)["name"])
			}
			return obj{"rows": names, "totalPages": pages}
		}
		return obj{"rows": its, "totalPages": pages, "meta": obj{"hasMore": (number-start+1)*size < round5ProbeTotal, "total": round5ProbeTotal}}
	case "put", "putReq", "item":
		return obj{"id": "1", "name": "n"}
	case "items":
		return items(0, 3)
	}
	return true
}

// round5Data is an answer with one root field, given as JSON.
func round5Data(field, value string) string { return `{"data":{"` + field + `":` + value + `}}` }

// round5Rows is n item rows from id 1 on, as JSON.
func round5Rows(from, n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":"%d","name":"n%d"}`, from+i, from+i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// round5Relay is one relay page.
func round5Relay(rows, hasNext, end string) string {
	return round5Data("relay", `{"nodes":`+rows+`,"pageInfo":{"hasNextPage":`+hasNext+`,"endCursor":`+end+`}}`)
}

// yaml expects stdout to be a YAML object whose key reads back as value.
func (s step) yaml(key string, value any) step {
	return s.expect(func(r result, _ []scenLogged, _ func(string) string) error {
		var got map[string]any
		if err := yaml.Unmarshal([]byte(r.stdout), &got); err != nil {
			return fmt.Errorf("the YAML does not parse: %q", r.stdout)
		}
		if got[key] != value {
			return fmt.Errorf("%s reads back as %#v, want %#v; printed %q", key, got[key], value, r.stdout)
		}
		return nil
	})
}

// number expects a number given in an odd spelling to be sent as value,
// or refused with exit 2 naming the flag and nothing sent.
func (s step) number(value, flag string) step {
	return s.expect(func(r result, log []scenLogged, _ func(string) string) error {
		if r.code == commandspec.ExitUsage && len(log) == 0 && strings.Contains(r.stderr, flag) {
			return nil
		}
		if r.code == 0 && (len(log) == 1 && strings.Contains(log[0].Vars, value) || len(log) == 0 && strings.Contains(r.stdout, value)) {
			return nil
		}
		return fmt.Errorf("neither %s sent nor exit 2 naming %s: exit %d %s", value, flag, r.code, strings.TrimSpace(r.stderr))
	})
}

func round5ProbeFindings() []step {
	var steps []step
	add := func(more ...step) { steps = append(steps, more...) }

	for _, name := range []string{"a\r\nb", "\n", "  x\ny", "\n  a\n b", "? a", "\t", ".inf", ".nan", "\x1b[31m", "12:30:45", "a:", "- a", "null", "line one\r\nline two"} {
		b, _ := json.Marshal(name)
		st := ln("F51: yaml keeps "+strconv.Quote(name), "item 1 -o yaml").answer(round5Data("item", `{"id":"1","name":`+string(b)+`}`)).exits(0).yaml("name", name)
		switch name {
		case ".inf", ".nan", "\x1b[31m", "12:30:45", "\t", "? a":
			// Other parsers read these otherwise, so they are quoted.
			st = st.expect(func(r result, _ []scenLogged, _ func(string) string) error {
				if !strings.Contains(r.stdout, `name: "`) && !strings.Contains(r.stdout, `name: '`) || strings.Contains(r.stdout, "\x1b") {
					return fmt.Errorf("not quoted: %q", r.stdout)
				}
				return nil
			})
		}
		add(st)
	}
	two := round5Data("items", `[{"id":"1","name":"a"},{"id":"2","name":"b"}]`)
	add(
		ln("F51: a key with a line break", "json --jq . -o yaml").answer(round5Data("json", `{"a\nb":1}`)).exits(0).yaml("a\nb", uint64(1)).never("|-"),
		ln("F52: several results are several documents", "items --jq '.[]' -o yaml").answer(two).exits(0).shows("\n---\n", "id: \"1\"\nname: a\n", "id: \"2\"\nname: b\n"),
		ln("F52: of a paged command", "relay --limit 2 --jq '.[]' -o yaml").exits(0).shows("\n---\n"),

		ln("F60: a null page after one that claimed more", "relay --all").answer(round5Relay(round5Rows(1, 1), "true", `"a"`), round5Data("relay", "null")).exits(11).says("paging_cut"),
		ln("F60: the cursor style", "cur --all").answer(round5Data("cur", `{"items":`+round5Rows(1, 1)+`,"nextCursor":"a"}`), round5Data("cur", "null")).exits(11).says("paging_cut"),
		ln("F60: a null hasNextPage", "relay --all").answer(round5Relay(round5Rows(1, 1), "null", `"x"`), round5Relay(round5Rows(2, 1), "false", "null")).expect(round5AllOrCut(2)),
		ln("F60: a full page with a null total", "num --all").answer(round5Data("num", `{"rows":`+round5Rows(1, 10)+`,"totalPages":null}`), round5Data("num", `{"rows":`+round5Rows(11, 1)+`,"totalPages":null}`)).
			exits(0).sends(`"page":1`, `"page":2`),
		ln("F60: a full page with a null parent of hasNext", "num-more --all").answer(round5Data("numMore", `{"rows":`+round5Rows(1, 10)+`,"meta":null}`), round5Data("numMore", `{"rows":`+round5Rows(11, 1)+`,"meta":null}`)).
			exits(0).sends(`"page":0`, `"page":1`),
		ln("F60: a null page after a known total", "num --all").answer(round5Data("num", `{"rows":`+round5Rows(1, 10)+`,"totalPages":3}`), round5Data("num", "null")).exits(11).says("paging_cut"),
	)
	for _, n := range []struct{ line, value, flag string }{
		{"opt --f .5", "0.5", "--f"}, {"opt --f 5.", "5", "--f"}, {"opt --f +1.5", "1.5", "--f"}, {"opt --f 007", "7", "--f"}, {"opt --f 00.5", "0.5", "--f"},
		{"opt --f 0x1p3", "8", "--f"}, {"opt --f 1_0", "10", "--f"}, {"opt --ff .5", "0.5", "--ff"}, {"pos-float .5", "0.5", "F"}, {"put --f .5", "0.5", "--f"},
		{"put --dec +1.5", "1.5", "--dec"}, {`put --input-json '{"f":".5"}'`, "0.5", "f"}, {`put --input-json '{"f":".5"}' --dry-run`, "0.5", "f"}, {"opt --f .5 --dry-run", "0.5", "--f"},
		{"api graphql --query 'query($f: Float){opt(f:$f)}' --var f=.5", "0.5", "--var"}, {`call opt '{"f":".5"}'`, "0.5", "f"},
	} {
		add(ln("F53: a number spelled another way", n.line).number(n.value, n.flag).never("unavailable", "marshal"))
	}
	notUnavailable := func(r result, log []scenLogged, _ func(string) string) error {
		if r.code == 0 || r.code == commandspec.ExitUnavailable || len(log) > 0 {
			return fmt.Errorf("exit %d, %d requests: a value that is no JSON is the app's mistake, not a server that is away", r.code, len(log))
		}
		return nil
	}
	refused := func(note, line string, says ...string) step { return ln(note, line).exits(2).sends().says(says...) }
	add(
		ln("F53: Ctx.Call with broken raw JSON", "typed rawbad").expect(notUnavailable),
		ln("F53: Ctx.Call with a type that cannot be encoded", "typed chan").expect(notUnavailable),
		ln("F53: Ctx.Call with NaN", "typed nan").expect(notUnavailable),

		ln("F54: a list of lists as an argument converts", `opt --grid '["1"]'`).exits(0).sends(`{"grid":[[1]]}`),
		refused("F54: and is checked", "opt --grid '[2147483648]'", "--grid"),
		refused("F54: and is checked", "opt --grid null", "--grid"),
		refused("F54: and is checked", "opt --grid '[1,null]'", "--grid"),
		ln("F54: enums in it", `opt --egrid '["red"]'`).exits(0).sends(`{"egrid":[["RED"]]}`),
		ln("F54: Ctx.Call too", `call opt '{"grid":[["1"]]}'`).exits(0).sends(`{"grid":[[1]]}`),
		refused("F54: Ctx.Call too", `call opt '{"grid":[[2147483648]]}'`, "grid"),
		ln("F54: as a field", `put --grid '["1"]'`).exits(0).sends(`{"input":{"grid":[[1]]}}`),
		refused("F54: as a field", "put --grid '[2147483648]'", "grid"),
		refused("F54: as a field", "put --grid null", "--grid"),
		ln("F54: as a field", `put --egrid '["red"]'`).exits(0).sends(`{"input":{"egrid":[["RED"]]}}`),

		refused("F55: a list item without its required field", "put-many --inputs '{}'", "--inputs", "w"),
		refused("F55: a null item", "put-many --inputs null", "--inputs"),
		refused("F55: an optional list", "put-opt --inputs '{}'", "--inputs", "w"),
		refused("F55: a list of lists", "put-matrix --m '[{}]'", "--m", "w"),
		refused("F55: a list of lists", "put-matrix --m '[null]'", "--m"),
		refused("F55: Ctx.Call", `call put-many '{"inputs":[{}]}'`, "w"),
		ln("F55: help says it", "put-many --help").exits(0).shows("must hold"),

		refused("F56: null for a required object", "put --input-json null"),
		ln("F56: from stdin", "put --input-json -").input("null").exits(2).sends(),
		refused("F56: a required JSON word", "pos-json null"),
		refused("F56: Ctx.Call", `call pos-id '{"ident":null}'`),
		refused("F56: Ctx.Call", `call put '{"input":null}'`),
		refused("F56: a required field with a default", `put-req --name n --ident 1 --n 1 --c red --tags a --input-json '{"size":{"w":1},"note":null}'`, "note"),

		refused("F58: a switch given twice", "opt --b=false --b=true", "--b"),
		refused("F58: a switch given twice", "opt --b --b=false", "--b"),
		refused("F58: an added command's", "echo-print --bo=true --bo=false", "--bo"),

		ln("F59: a file that is not UTF-8", "text-file --body «tmp»/latin.txt").file("latin.txt", "caf\xe9\n").exits(2).sends().says("--body", "UTF-8"),
		ln("F59: a word", `opt --s $'caf\xe9'`).exits(2).sends().says("--s", "UTF-8"),
		ln("F59: a JSON file", "put --input-json @«tmp»/bad.json").file("bad.json", "{\"s\":\"\xff\"}").exits(2).sends().says("--input-json", "UTF-8"),
		ln("F59: a secret", "login --user u --password-stdin").input("«password»\xff\n").exits(2).sends().says("--password-stdin", "UTF-8"),

		ln("F61: the page size given in JSON", `off-in --page-json '{"limit":5}' --all --jq length`).mode("cap5").exits(0).prints("23\n").sends(`"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`),
		ln("F61: in Ctx.CallAll", `callall off '{"limit":5}' --jq length`).mode("cap5").exits(0).prints("23\n").sends(`"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`, `"limit":5`),
		ln("F61: the relay style", `callall relay '{"first":5}' --jq length`).exits(0).prints("23\n").sends(`"first":5`, `"first":5`, `"first":5`, `"first":5`, `"first":5`),

		ln("F62: a page of texts on a terminal", "num-str").term("in,out").exits(0).shows("Item 1\nItem 2\n"),
		ln("F62: as a table", "num-str -o table").exits(0).shows("Item 1\nItem 2\n"),
		ln("F62: every page", "num-str --all -o table").exits(0).shows("Item 1\nItem 2\n", "Item 23\n"),
		ln("F62: a list of lists on a terminal", "item-grid").term("in,out").answer(round5Grid).exits(0).shows(`"id": "1"`, `"id": "2"`),
		refused("F62: a lines format on it", "item-grid -o ids"),

		refused("F63: a table that a Boolean cannot fill", `put-many --inputs '{"w":1}' -o tab2`),
		refused("F63: a lines format", `put-many --inputs '{"w":1}' -o ids`),
		refused("F63: on a delete", "del 1 --yes -o tab2"),
		refused("F63: an object without its fields", "deep -o tab2"),
		refused("F63: api graphql", "api graphql --query '{ items { id name } int }' -o tab2"),
	)
	for _, line := range []string{
		"items --jq 'map({n:.id})' -o table", "items --jq 'map({n:.id})' -o tab2", "items --jq to_entries -o table",
		"items --jq '[.[]|{(.id):.name}]|add' -o table", "items --jq '{}' -o table", "items --jq 'map({n:.id})' -o ids",
	} {
		add(ln("F64: a --jq result without the table's fields", line).answer(two).exits(12).says("output_failed").prints(""))
	}
	return append(steps,
		ln("F65: dotenv, a value that ends with a backslash", "items -o kv").answer(round5Data("items", `[{"id":"DATA_DIR","name":"C:\\data\\"},{"id":"B","name":"2"}]`)).
			never(`DATA_DIR='C:\data\'`).expect(func(r result, _ []scenLogged, _ func(string) string) error {
			if r.code == 12 && r.stdout == "" || r.code == 0 && strings.Contains(r.stdout, `DATA_DIR="C:\\data\\"`) {
				return nil
			}
			return fmt.Errorf("neither double quotes nor exit 12: exit %d %q", r.code, r.stdout)
		}),
		refused("F67: --limit above a GraphQL Int", "cur --limit 2147483648", "limit"),
		refused("F67: Ctx.Call", `call cur '{"limit":2147483648}'`, "limit takes a whole number from -2147483648 to 2147483647"),
		refused("F69: which variable", "api graphql --query 'query($a: Int, $b: Int){ a: opt(i:$a) b: opt(i:$b) }' --var a=1 --var b=x", "--var b"),
		ln("F70: a lines format on a JSON scalar", "json -o ids").answer(round5Data("json", `[{"id":"1"}]`)).exits(0).prints("1\n"),
		ln("F70: a table", "json -o table").answer(round5Data("json", `[{"id":"1"}]`)).exits(0).prints("ID\n1\n"),
		ln("F71: a list where the page should be", "relay --all").answer(round5Data("relay", "[]")).exits(1).says(`"code":"api_error"`).never("Paging.HasNext"),
	)
}

// round5AllOrCut expects every item, or exit 11: never a cut list with
// exit 0.
func round5AllOrCut(items int) scenExpect {
	return func(r result, _ []scenLogged, _ func(string) string) error {
		if r.code == commandspec.ExitPartial && strings.Contains(r.stderr, "paging_cut") || r.code == 0 && strings.Count(r.stdout, "\n") == items {
			return nil
		}
		return fmt.Errorf("a cut list with exit %d: %q", r.code, r.stdout)
	}
}

var round5Grid = round5Data("itemGrid", `[[{"id":"1","name":"a"}],[{"id":"2","name":"b"}]]`)

// round5ProbeInput is the "Checked and right" list of the input side.
func round5ProbeInput() []step {
	ok := func(words, vars string) step { return v(words).exits(0).sends(vars).asDryRun() }
	bad := func(words string) step { return v(words).exits(2).sends() }
	needs := `{"name":"n","ident":"1","n":1,"c":"red","tags":["a"],"size":{"w":1}}`
	return []step{
		ln("ok: one value of each kind", "opt").each(
			bad("--i 2147483648"), ok("--i ' 5 '", `{"i":5}`), bad("--i 1.0"), ok("--i 007", `{"i":7}`), ok("--i -2147483648", `{"i":-2147483648}`), bad("--i 1e3"), bad("--i ''"),
			ok("--big 99999999999999999999999", `{"big":99999999999999999999999}`), ok("--dec 1.2345678901234567890123", `{"dec":1.2345678901234567890123}`),
			ok("--e red", `{"e":"RED"}`), ok("--e DEEP_BLUE", `{"e":"deep_blue"}`), bad("--e PURPLE"), bad("--e ''"),
			ok("--t 1h", `{"t":"2026-12-23T11:00:00Z"}`), ok("--t=-1h", `{"t":"2026-12-23T11:00:00Z"}`), ok("--t +1h30m", `{"t":"2026-12-23T13:30:00Z"}`), bad("--t 7D"), bad("--t 1y"), bad("--t null"),
			ok("--s= --i=0 --b=false --j null", `{"b":false,"i":0,"j":null,"s":""}`), ok("--s '<&>'", `{"s":`), ok("--s 'é漢🚚'", `{"s":"é漢🚚"}`), ok("--s @x", `{"s":"@x"}`), ok("--s null", `{"s":"null"}`),
			ok("--ss a --ss b,c", `{"ss":["a","b,c"]}`), ok("--ee 'red,blue'", `{"ee":["RED","BLUE"]}`), bad("--ee red,PURPLE"), ok("--ii 1 --ii 2", `{"ii":[1,2]}`), bad("--ii x"),
			ok("--grid '[1]' --grid '[2,3]'", `{"grid":[[1],[2,3]]}`), ok(`--jj '{"a":1.10}'`, `{"jj":[{"a":1.10}]}`), bad("--s a --s b"), bad("--i 1 --i 1"),
			ok(`--j '{"a":1.10,"b":98765432109876543210}'`, `98765432109876543210`), bad("--j tru"), bad("--b yes"), v("").exits(0).sends("null"),
		),
		ln("ok: a schema default is not sent", "def").exits(0).sends("null"),
		ln("ok: a hook's default is", "hdef").exits(0).sends(`{"b":true,"e":"BLUE","f":2.5,"i":42,"j":{"k":1},"s":"hook","ss":["p","q"],"t":"2026-02-02T00:00:00Z"}`),
		ln("ok: and gives way", "hdef --s= --i=0 --b=false --ss z --f=0 --j null").exits(0).sends(`{"b":false,"e":"BLUE","f":0,"i":0,"j":null,"s":"","ss":["z"],"t":"2026-02-02T00:00:00Z"}`),
		ln("ok: every field of --input-json is checked at every depth", "put --input-json").each(
			bad(`'{"s":1}'`), bad(`'{"i":"x"}'`), bad(`'{"i":2147483648}'`), bad(`'{"e":1}'`), bad(`'{"e":"x"}'`), bad(`'{"ss":["a",null]}'`), bad(`'{"ii":[1,"x"]}'`),
			bad(`'{"grid":[[null]]}'`), bad(`'{"grid":[null]}'`), bad(`'{"grid":[[2147483648]]}'`), bad(`'{"egrid":[["x"]]}'`), bad(`'{"size":{}}'`), bad(`'{"size":{"w":"x"}}'`), bad(`'{"sizes":[{"w":1},{}]}'`),
			bad(`'{"sizes":[null]}'`), bad(`'{"next":{"next":{"i":"x"}}}'`), bad(`'{"next":{"size":{"h":2}}}'`), bad(`'{"S":1}'`), bad(`'{"i":3} {"i":4}'`), bad(`'{"i":3'`), bad("'[]'"), bad(`'""'`),
			ok(`'{}'`, `{"input":{}}`), ok(`'{"b":"true"}'`, `{"input":{"b":true}}`), ok(`'{"slug":{}}'`, `{"input":{"slug":{}}}`), ok(`'{"s":null}'`, `{"input":{"s":null}}`), ok(`'{"ee":["red","BLUE"]}'`, `["RED","BLUE"]`), ok(`'{"egrid":[["red"]]}'`, `[["RED"]]`),
			ok(`'{"next":{"next":{"e":"red","size":{"w":2}}}}'`, `"e":"RED"`), ok(`'{"big":99999999999999999999}'`, `99999999999999999999`), ok(`'{"i":1}' --i 2 --ss x`, `{"input":{"i":2,"ss":["x"]}}`),
			v("-").input(`{"s":"stdin"}`).exits(0).sends(`{"input":{"s":"stdin"}}`),
		),
		ln("ok: broken JSON names the byte, not the text", `put --input-json '{"s":"abcdef",x'`).exits(2).sends().says("broken at byte").never("abcdef"),
		ln("ok: --input-json from a file, a flag over it", "put --input-json @«tmp»/in.json --i 9").file("in.json", `{"s":"from file","i":3}`).exits(0).sends(`{"input":{"i":9,"s":"from file"}}`),
		ln("ok: a file with a byte order mark", "put --input-json @«tmp»/bom.json").file("bom.json", "\ufeff{\"s\":\"bom\"}").exits(2).sends(),
		ln("ok: a required object", "put-req --input-json").each(
			ok("'"+needs+"'", `"tags":["a"]`), bad("'{}'"), bad("'"+strings.Replace(needs, `"1"`, `""`, 1)+"'"), bad("'"+strings.Replace(needs, `"1"`, `"  "`, 1)+"'"),
			bad("'"+strings.Replace(needs, `"n",`, `null,`, 1)+"'"), ok("'"+strings.Replace(needs, `["a"]`, `[]`, 1)+"'", `"tags":[]`)),
		ln("ok: a list of objects", "put-many").each(
			ok(`--inputs '{"w":1}' --inputs '{"w":2}'`, `{"inputs":[{"w":1},{"w":2}]}`), bad(`--inputs '[{"w":1}]'`), bad("")),
		ln("ok: a file argument", "text-file --body").file("f.txt", "file text\n").file("crlf", "a\r\n").file("empty", "").each(
			ok("«tmp»/f.txt", `{"body":"file text\n"}`), ok("@«tmp»/f.txt", `{"body":"file text\n"}`), ok("«tmp»/crlf", `{"body":"a\r\n"}`), ok("«tmp»/empty", `{"body":""}`),
			bad("«tmp»/none"), bad("«tmp»"), v("-").input("in\n").exits(0).sends(`{"body":"in\n"}`)),
		ln("ok: a secret from stdin", "login --user u --password-stdin").each(
			v("").input("«password»\n").exits(0).sends(`"password":"«password»"`), v("").input("«password»\r\n").exits(0).sends(`"password":"«password»"`),
			v("").input(" «password» \n").exits(0).sends(`"password":" «password» "`), v("").input("«password»\n\n").exits(0).sends(`"password":"«password»\n"`), v("").input("\n").exits(2).sends(),
			v("--pin-stdin").input("«password»").exits(2).sends(), v("x").input("«password»").exits(2).sends(), v("--dry-run").input("«password»").exits(0).sends().shows("[redacted]")),
		ln("ok: --var", "api graphql --query").each(
			ok("'query($v: Int) { opt(i: $v) }' --var v=007", `{"v":7}`), bad("'query($v: Int) { opt(i: $v) }' --var v=x"), bad("'query($v: Int) { opt(i: $v) }' --var v=2147483648"), ok("'query($v: String) { opt(s: $v) }' --var v=a=b", `{"v":"a=b"}`),
			ok(`'query($v: [Color!]) { opt(ee: $v) }' --var 'v=["red"]'`, `{"v":["red"]}`), ok("'query($v: BigInt) { opt(big: $v) }' --var v=99999999999999999999", `{"v":99999999999999999999}`),
			bad("'query($a: Int){ opt(i:$a) }' --var a=1 --var a=2"), v("'query($v: ID!) { posId(ident: $v) }' --var w=1").exits(9), bad("'query($v: ID!) { posId(ident: $v) }' --var v"),
			v("'query($v: String!) { posStr(s: $v) }' --var-stdin v").input("line\n").exits(0).sends(`{"v":"line"}`)),
		ln("ok: an added command's flags", "echo-print").each(v("--num 0x10").exits(2), v("--dur 7d").exits(0).shows(`"dur":"168h0m0s"`), v("--str a --str b").exits(2), v("--strs a --strs c").exits(0), v("--dur x").exits(2)),
		ln("ok: Go values in Ctx.Call", "typed").each(
			v("int").sends(`{"i":5}`), v("int64").sends(`{"i":5}`), v("float64").sends(`{"i":5}`), v("float.5").exits(2).sends(), v("strs").sends(`{"ss":["a","b"]}`), v("ints").sends(`{"ii":[1,2]}`), v("grid").sends(`{"grid":[[1],[2]]}`),
			v("time").sends(`{"t":"2026-01-02T03:04:05.000006+05:30"}`), v("raw").sends(`{"j":{"a":1.10}}`), v("map").sends(`{"j":{"a":1}}`), v("num").sends(`{"big":123456789012345678901}`), v("bignum").sends(`{"big":123456789012345678901}`),
			v("idint").sends(`{"ident":"7"}`), v("u64big").sends(`{"big":5}`), v("nil").sends("null")),
		ln("ok: words", "pos-list").each(ok("a b", `{"first":"a","rest":["b"]}`), ok("a b c,d", `"rest":["b","c,d"]`), bad("a"), ok("--first a --rest b --rest c", `"rest":["b","c"]`)),
		ln("ok: a long word", "opt --s "+strings.Repeat("x", 120000)).exits(0).sends(`{"s":"xxx`),
		ln("ok: 5 MB on stdin", "put --input-json -").input(`{"s":"` + strings.Repeat("y", 5_000_000) + `"}`).exits(0).sends(`{"input":{"s":"yyy`),
		ln("ok: JSON 200 levels deep", "opt --j '"+strings.Repeat(`{"a":`, 200)+"1"+strings.Repeat("}", 200)+"'").exits(0).sends(`{"j":{"a":{"a":`),
	}
}

// round5ProbePaging is the "Checked and right" list of paging.
func round5ProbePaging() []step {
	var steps []step
	for _, c := range []string{"relay", "relay-edges", "cur", "off", "off-obj", "off-in", "num", "num-more", "num-short", "num-str"} {
		steps = append(steps, ln("ok: every page, and the first N", c+" --jq length").each(
			v("--all").exits(0).prints("23\n"), v("--limit 3").exits(0).prints("3\n"), v("--limit 12").exits(0).prints("12\n"), v("--limit 23").exits(0).prints("23\n"),
			v("--limit 24").exits(0).prints("23\n"), v("--all --limit 7").exits(0).prints("7\n"), v("--limit 0").exits(2).sends(), v("--limit=-1").exits(2).sends()))
	}
	relayAll := func(note string, exit int, says string, answers ...string) step {
		st := ln(note, "relay --all").answer(answers...).exits(exit)
		if says != "" {
			st = st.says(says)
		}
		return st
	}
	one, two, three := round5Rows(1, 1), round5Rows(2, 1), round5Rows(3, 1)
	steps = append(steps,
		ln("ok: start positions and page sizes", "relay --all --jq length").each(v("--after c20").exits(0).prints("3\n"), v("--first 4").exits(0).prints("23\n")),
		ln("ok: start positions", "off --all --jq length").each(v("--offset 20").exits(0).prints("3\n"), v("--offset 99").exits(0).prints("0\n")),
		ln("ok: numbered pages keep one size", "num --page 3 --limit 12 --per-page 5 --jq length").exits(0).prints("12\n").sends(`"perPage":5`, `"perPage":5`, `"perPage":5`),
		ln("ok: Max caps a page", "relay-edges --first 25 --all --jq length").exits(0).prints("23\n").sends(`"first":20`, `"first":20`),
		ln("ok: the dry run is the first request", "").each(
			v("relay --all").asDryRun(), v("relay --limit 3").asDryRun(), v("cur --limit 7").asDryRun(), v("off --all --offset 3").asDryRun(), v("off-in --all").asDryRun(),
			v("num --all --page 2").asDryRun(), v("num-more --limit 3").asDryRun(), v("relay-edges --limit 40").asDryRun()),
		relayAll("ok: a repeated cursor", 11, "paging_loop", round5Relay(one, "true", `"a"`), round5Relay(two, "true", `"b"`), round5Relay(three, "true", `"a"`)),
		relayAll("ok: no cursor", 11, "paging_cut", round5Relay(one, "true", "null")),
		relayAll("ok: an empty page", 11, "paging_cut", round5Relay(one, "true", `"a"`), round5Relay("[]", "true", `"b"`)),
		ln("ok: fewer pages than before", "num --all").answer(round5Data("num", `{"rows":`+round5Rows(1, 10)+`,"totalPages":3}`), round5Data("num", `{"rows":`+round5Rows(11, 10)+`,"totalPages":1}`)).exits(11).says("paging_cut"),
		ln("ok: a null page where 3 were said", "num --all").answer(round5Data("num", `{"rows":`+round5Rows(1, 10)+`,"totalPages":3}`), round5Data("num", "null")).exits(11).says("paging_cut"),
		ln("ok: the cap", "off --all --jq length").answer(round5Data("off", round5Rows(1, 10))).exits(11).says("paging_capped").prints("50\n"),
		ln("ok: --limit above the cap", "off --limit 60 --jq length").answer(round5Data("off", round5Rows(1, 60))).exits(0).prints("60\n"),
		relayAll("ok: a partial page goes on", 11, "partial", round5Relay(one, "true", `"a"`), strings.TrimSuffix(round5Relay(two, "true", `"b"`), "}")+`,"errors":[{"message":"part"}]}`, round5Relay(three, "false", "null")),
		relayAll("ok: items that are no list", 1, "api_error", round5Relay(`{"a":1}`, "false", "null")),
		relayAll("ok: hasNextPage a text", 1, "api_error", round5Relay(one, `"true"`, `"x"`)),
	)
	for _, f := range []struct {
		mode string
		exit int
	}{{"err2", 1}, {"http2", 8}} {
		steps = append(steps, ln("ok: a failing second page: NDJSON printed stays, collected formats print nothing", "relay --all").mode(f.mode).exits(f.exit).each(
			v("").shows(`"name":"Item 10"`).never("Item 11"), v("--jq length").prints(""), v("-o table").prints(""), v("-o yaml").prints(""), v("-o ids").prints("")))
	}
	for _, f := range []string{"", " -o table", " -o yaml", " -o tpl", " --jq '.[]'", " -o gofmt"} {
		steps = append(steps, ln("ok: a reader that goes away", "off --all"+f).closeAfter(20).exits(0))
	}
	return append(steps,
		ln("ok: and a streaming run stops asking", "off --all").closeAfter(1).exits(0).sends(`"offset":0`),
		ln("ok: a full disk", "off --all").full(20).exits(12),
		ln("ok: a full disk", "item 1").full(1).exits(12),
	)
}

// round5ProbeOutput is the "Checked and right" list of output.
func round5ProbeOutput() []step {
	full := `{"id":"1","name":"N","price":1.10,"big":98765432109876543210,"at":"2026-12-20T10:00:00Z","day":"2026-12-20","tags":["a","b"],"dim":{"w":1,"h":2},"owner":{"id":"o1","name":"Ann"},"active":true,"meta":{"k":[1,null]},"color":"RED","owners":[{"id":"o1","name":"Ann"}]}`
	pairs := round5Data("items", `[{"id":"A","name":"it's $HOME \"x\""},{"id":"B","name":"two\nlines"},{"id":"C","name":"a=b #c"},{"id":"D","name":""}]`)
	wide := round5Data("items", `[{"id":"1","name":"東京 tower","at":"2026-12-23T11:00:00Z"},{"id":"22","name":"tab\there\r\nnew \u001b[31mline","at":null},{"id":"👩‍👩‍👧","name":"z"}]`)
	null := func(line, field string, exit int) step { return v(line).answer(round5Data(field, "null")).exits(exit) }
	var formats []step
	for _, f := range []string{"json", "yaml", "table", "tab2", "gofmt"} {
		formats = append(formats, v("-o "+f).shows("98765432109876543210", "1.1"))
	}
	return []step{
		ln("ok: null answers", "").each(null("item 1", "item", 5), null("int", "int", 0), null("items", "items", 0), null("str", "str", 0), null("del-null --id 1", "delNull", 0)),
		ln("ok: a body that is not GraphQL", "item 1").answer("<html>").exits(1).says("api_error"),
		ln("ok: big numbers keep their digits", "items").answer(round5Data("items", "["+full+"]")).exits(0).each(append(formats, v("--jq '.[0].big'").prints("98765432109876543210\n"), v("--jq '.[0].price'").prints("1.10\n"))...),
		ln("ok: key-value styles", "items").answer(pairs).each(
			v("-o kvsh").exits(0), v("-o kvj").exits(0).prints(`{"A":"it's $HOME \"x\"","B":"two\nlines","C":"a=b #c","D":""}`+"\n"), v("-o kvy").exits(0).yaml("A", `it's $HOME "x"`).yaml("B", "two\nlines").yaml("C", "a=b #c").yaml("D", ""),
			v("-o kvp").exits(12)),
		ln("ok: a table aligns and strips control characters", "items -o table").answer(wide).exits(0).never("\x1b", "\t"),
		ln("ok: --no-headers", "items -o table --no-headers").answer(wide).exits(0).never("NAME"),
		ln("ok: --select", "item 1").answer(round5Data("item", full)).each(
			v("--select 'id }'").exits(2).sends(), v("--select 'owner { id }' -o table").exits(2).sends()),
		ln("ok: columns follow the selection", "item 1 --select 'n: name id' -o table").answer(round5Data("item", `{"n":"N","id":"1"}`)).exits(0).prints("N  ID\nN  1\n"),
		ln("ok: a selection only the server can judge", "item 1").each(v("--select 'id @skip(if: $id)'").exits(9), v("--select bogus").exits(9)),
		ln("ok: paging fields stay under --select", "relay --limit 12 --select id -o table").exits(0).sends("", ""),
		ln("ok: -o yaml --json", "item 1 -o yaml --json").exits(2).sends(),
		ln("ok: --jq that does not parse", "put --s x --jq '.['").exits(2).sends(),
		ln("ok: --jq that fails at run time", "put --s x --jq .id.a").exits(12),
		ln("ok: data and errors of api graphql", "api graphql --query '{ int str }'").answer(`{"data":{"int":1,"str":null},"errors":[{"message":"m"}]}`).exits(11).says("partial"),
	}
}

func round5ProbeFlat2() []step {
	return []step{
		ln("ok: fields two levels down", "put").each(
			v("--input-size-w 1").exits(0).sends(`{"input":{"size":{"w":1}}}`), v("--input-size-h 1").exits(2).sends(), v("--input-next-i x").exits(2).sends(),
			v(`--input-s x --input-size-w 2 --input-json '{"size":{"h":3},"i":1}'`).exits(0).sends(`{"input":{"i":1,"s":"x","size":{"h":3,"w":2}}}`),
			v(`--input-json '{"next":{"s":"a","i":1}}' --input-next-s b`).exits(0).sends(`{"input":{"next":{"i":1,"s":"b"}}}`)),
	}
}

func round5ProbeFlat0() []step {
	return []step{
		ln("F56: null for a required object given as a word", "pos-in null").exits(2).sends(),
		ln("ok: an object as a word", "pos-in").each(
			v(`'{"w":1}'`).exits(0).sends(`{"input":{"w":1}}`), v(`'{"w":"x"}'`).exits(2).sends(), v(`'{"w":null}'`).exits(2).sends(), v("'{}'").exits(2).sends(), v(`'[{"w":1}]'`).exits(2).sends(), v(`'{"W":1}'`).exits(2).sends(),
			v("-").input(`{"w":5}`).exits(0).sends(`{"input":{"w":5}}`)),
	}
}

func round5ProbeComma() []step {
	return []step{
		ln("F57: inline JSON is not cut at its commas", `put-many --inputs '{"w":1,"h":2}'`).exits(0).sends(`{"inputs":[{"h":2,"w":1}]}`),
		ln("F57: a list of JSON values", `opt --jj '{"a":1,"b":2}'`).exits(0).sends(`{"jj":[{"a":1,"b":2}]}`),
		ln("F57: a list of lists", "opt --grid '[1,2]'").exits(0).sends(`{"grid":[[1,2]]}`),
		ln("F57: a comma in a text of it", `opt --sgrid '["a,b"]'`).exits(0).sends(`{"sgrid":[["a,b"]]}`),
		ln("ok: from a file", "put-many --inputs @«tmp»/sz.json").file("sz.json", `{"w":1,"h":2}`).exits(0).sends(`{"inputs":[{"h":2,"w":1}]}`),
		ln("ok: other lists are cut", "opt").each(v("--ss a,b").exits(0).sends(`{"ss":["a","b"]}`), v("--ii 1,2").exits(0).sends(`{"ii":[1,2]}`), v("--ee red,blue").exits(0).sends(`{"ee":["RED","BLUE"]}`)),
	}
}

func round5ProbeStrict() []step {
	const pretty = "{\n  \"item\": {\n    \"id\": \"1\",\n    \"name\": \"n\"\n  }\n}\n"
	item := round5Data("item", `{"id":"1","name":"n"}`)
	return []step{
		ln("F68: PrettyAlways indents a piped run", "item 1").answer(item).exits(0).prints(pretty),
		ln("F68: and with -o json", "item 1 -o json").answer(item).exits(0).prints(pretty),
		ln("ok: lists are not cut, enums keep their case, no relative times", "opt").each(
			v("--ss a,b").exits(0).sends(`{"ss":["a,b"]}`), v("--e red").exits(2).sends(), v("--e RED").exits(0).sends(`{"e":"RED"}`), v("--t 7d").exits(2).sends(), v("--t 2026-01-01").exits(0)),
		ln("ok: exact times in a table", "items -o table").answer(round5Data("items", `[{"id":"1","name":"a","at":"2026-12-20T10:00:00Z"}]`)).exits(0).shows("2026-12-20T10:00:00Z"),
	}
}
