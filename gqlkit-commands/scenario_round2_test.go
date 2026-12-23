package commands

import (
	"errors"
	"fmt"
	"maps"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 2 (2026-12-23): a library API. Relay paging with Max, offset
// paging, a fine cap named limit, a three-level input with a secret
// field, every hook (aliases, Hidden, Remove, NoFlags, ClashPrefix,
// --yes renamed --force/-f everywhere, --json off), two custom commands
// and every exit code. Report: docsi/reviews/2026-12-23-blind-test-2.md
// (private).

// round2Flags rename --yes to --force/-f on every command and turn
// --json off; the same map goes to Config.Flags.
var round2Flags = map[string]FlagName{
	commandspec.FlagYes:  {Name: "force", Short: "f", Everywhere: true},
	commandspec.FlagJSON: {Off: true},
}

// round2ExitExpired is the app's own exit for a library card that ran out.
const round2ExitExpired = 70

func round2Scenarios() []*scenario {
	return []*scenario{{
		name: "round2-library",
		app:  "lib",
		cfg: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		},
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "ping" }),
			commandgen.Hook(round2Hook),
			commandgen.RequireHelp(),
			commandgen.Templates(`{{define "COMMANDS.md"}}# {{.App.Name}} commands
{{range .Commands}}- {{.Name}}
{{end}}{{end}}`),
		},
		flags:       round2Flags,
		clashPrefix: "x-",
		edit:        round2Edit,
		setup:       round2Setup,
		resolve:     round2Resolve,
		inSecrets:   map[string]string{"pw": "correcthorsebattery", "admintoken": "Admin.Token_r2-9"},
		outSecrets:  map[string]string{"apikey": "key-sentinel-m"},
		token:       "tok-sentinel-r2",
		probes: []scenProbe{
			{note: "the COMMANDS.md template is written", report: func(res *commandgen.Result, err error) string {
				if err != nil {
					return "error: " + err.Error()
				}
				return string(res.Files["COMMANDS.md"])
			}},
			{note: "Confirm.Match on a list argument", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				return m.Edit("booksByIds", func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{Match: "ids"}; return nil })
			})}},
			positionalProbe("a secret positional", "registerMember", "password"),
			{note: "an app exit outside 64 to 113", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				m.Errors.Exits["200"] = "too_high"
				return nil
			})}},
			{note: "an alias equal to a command", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				return m.Edit("book", func(c *commandspec.Command) error { c.Aliases = []string{"list"}; return nil })
			})}},
			{note: "a summary of a group that has no command", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				m.GroupSummaries["shelf"] = "Shelves"
				return nil
			})}},
		},
		steps: round2Steps(),
	}}
}

func round2Hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "lib", Summary: "The library's API"}
	m.GroupSummaries = map[string]string{
		"book": "Books of the catalog", "branch": "Library branches", "loan": "Loans",
		"member": "Members", "catalog": "The catalog",
	}
	m.Groups = map[string][]string{"book": {"books", "b"}}
	m.Secrets.Fields = []string{"Member.apiKey"}
	m.Errors.Exact = map[string]int{"card_expired": round2ExitExpired, "CONFLICT": commandspec.ExitConflict}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Prefix = map[string]int{"auth.": commandspec.ExitUnauthenticated}
	m.Errors.Exits = map[string]string{strconv.Itoa(round2ExitExpired): "card_expired"}
	m.Output.Formats = map[string]*commandspec.Format{
		"ids": {Kind: commandspec.FormatLines, Path: ".id"},
		"env": {Kind: commandspec.FormatKeyValue, Key: "name", Value: "opens", Style: commandspec.KVShell},
	}
	m.Add(&commandspec.Command{
		Name: "loan stats", Kind: commandspec.KindCustom, Summary: "Count loans",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by":     {Type: commandspec.CustomFlagString, Doc: "count by", Required: true, Choices: []string{"status", "member"}},
			"status": {Type: commandspec.CustomFlagString, Doc: "only loans of this status"},
		}},
	})
	m.Add(&commandspec.Command{
		Name: "book card", Kind: commandspec.KindCustom, Summary: "A book's card",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"id"}},
	})
	return errors.Join(
		m.Edit("books", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "title", "genre", "year")}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 3})
		}),
		m.Edit("book", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("booksByIds", func(c *commandspec.Command) error { return m.Positional(c, "ids...") }),
		m.Edit("loans", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
		}),
		m.Edit("members", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay})
		}),
		m.Edit("member", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("stats", func(c *commandspec.Command) error { c.Hidden = true; return nil }),
		m.Edit("registerMember", func(c *commandspec.Command) error { c.Arg("password").Secret = true; return nil }),
		m.Edit("createBranch", func(c *commandspec.Command) error { c.Arg("input.adminToken").Secret = true; return nil }),
		m.Edit("deleteBranch", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Match: "id"}
			return m.Positional(c, "id")
		}),
		m.Edit("deleteLoan", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete loan {id}?"}
			return m.Positional(c, "id")
		}),
		m.Edit("renewLoans", func(c *commandspec.Command) error {
			c.NoFlags = []string{commandspec.FlagJQ}
			return errors.Join(m.Rename("renewLoans", "loan renew"), m.Positional(c, "id"))
		}),
		m.Rename("exportCatalog", "catalog export"),
		m.Rename("registerMember", "member register"),
		m.Rename("booksByIds", "book by-ids"),
		m.Rename("stats", "stats"),
	)
}

// round2Edit adds the computed column the JSON does not carry.
func round2Edit(l *commandspec.List) {
	c := l.Command("book list")
	c.Output.Columns = append(c.Output.Columns, commandspec.ColumnFromFunc("AGE", func(row map[string]any) string {
		y, _ := row["year"].(float64)
		return strconv.Itoa(2026-int(y)) + "y"
	}))
}

func round2Setup(a *App, _ *scenRun) {
	a.Handle("loan stats", func(c *Ctx) error {
		vars := map[string]any{}
		if s := c.Flags.String("status"); s != "" {
			vars["status"] = s
		}
		res, err := c.CallAll("loan list", vars)
		if err != nil || res == nil {
			return err
		}
		var loans []map[string]any
		if err := res.Decode(&loans); err != nil {
			return err
		}
		key := map[string]string{"status": "status", "member": "memberId"}[c.Flags.String("by")]
		counts := map[string]int{}
		for _, l := range loans {
			counts[fmt.Sprint(l[key])]++
		}
		var rows []map[string]any
		for _, k := range sortedKeys(counts) {
			rows = append(rows, map[string]any{"key": k, "count": counts[k]})
		}
		return c.Print(rows)
	})
	a.Handle("book card", func(c *Ctx) error {
		if len(c.Args) == 0 {
			return Exit(commandspec.ExitUsage, commandspec.CodeUsage, "book card needs ID")
		}
		res, err := c.Call("book get", map[string]any{"id": c.Args[0]})
		if err != nil || res == nil {
			return err
		}
		var b map[string]any
		if err := res.Decode(&b); err != nil {
			return err
		}
		return c.Print(map[string]any{"card": fmt.Sprintf("%v (%v)", b["title"], b["year"]), "genre": b["genre"]})
	})
}

func round2Books() []obj {
	var out []obj
	for i, t := range []string{"Dune", "Cosmos", "Odyssey", "Ulysses", "Origins", "Leaves", "Beowulf"} {
		out = append(out, obj{"id": fmt.Sprintf("b%d", i+1), "title": t, "genre": []string{"FICTION", "SCIENCE", "POETRY", "FICTION", "SCIENCE", "POETRY", "HISTORY"}[i], "year": 1950 + i*10})
	}
	return out
}

// scenRelayPage serves a relay page of nodes: cursors are "c<index>".
func scenRelayPage(nodes []obj, first int, after string) obj {
	start := 0
	if after != "" {
		start, _ = strconv.Atoi(after[1:])
	}
	page := window(nodes, start, first)
	var edges []any
	for i, n := range page {
		edges = append(edges, obj{"node": n, "cursor": "c" + strconv.Itoa(start+i+1)})
	}
	end := start + len(page)
	var endCursor any
	if len(page) > 0 {
		endCursor = "c" + strconv.Itoa(end)
	}
	if edges == nil {
		edges = []any{}
	}
	return obj{"edges": edges, "pageInfo": obj{"hasNextPage": end < len(nodes), "endCursor": endCursor}}
}

func round2Resolve(c *scenCall) any {
	books := round2Books()
	members := []obj{}
	for i := 1; i <= 4; i++ {
		members = append(members, obj{"id": fmt.Sprintf("m%d", i), "name": []string{"Ann", "Ben", "Cid", "Dee"}[i-1],
			"email": fmt.Sprintf("reader%d@example.com", i), "role": "READER", "apiKey": fmt.Sprintf("key-sentinel-m%d", i), "joined": "2026-01-0" + strconv.Itoa(i) + "T09:00:00Z"})
	}
	loans := []obj{}
	for i := 1; i <= 6; i++ {
		loans = append(loans, obj{"id": fmt.Sprintf("l%d", i), "bookId": fmt.Sprintf("b%d", i), "memberId": fmt.Sprintf("m%d", (i%2)+1),
			"status": []string{"ACTIVE", "OVERDUE", "RETURNED"}[i%3], "due": fmt.Sprintf("2026-12-%02d", 20+i)})
	}
	switch c.Field {
	case "books":
		var picked []obj
		for _, b := range books {
			if g := argStr(c.Args, "genre"); g == "" || b["genre"] == g {
				picked = append(picked, b)
			}
		}
		first := argInt(c.Args, "first", 3)
		if first > 3 {
			return scenErr("first takes at most 3", "BAD_REQUEST")
		}
		return scenRelayPage(picked, first, argStr(c.Args, "after"))
	case "book":
		switch id := argStr(c.Args, "id"); id {
		case "b401":
			return scenRaw{Status: 401, Body: `{"message":"no token"}`}
		case "b403":
			return scenErr("not allowed", "auth.FORBIDDEN_SHELF")
		case "b404":
			return scenErr("no such book", "book.NOT_FOUND")
		case "b409":
			return scenErr("the book is being edited", "CONFLICT")
		case "b429":
			return scenRaw{Status: 429, Body: "slow down", Type: "text/plain"}
		case "b500":
			return scenRaw{Status: 500, Body: "<html>oops</html>", Type: "text/html"}
		case "b502":
			return scenRaw{Status: 502, Body: "bad gateway", Type: "text/plain"}
		case "b70":
			return scenErr("the library card ran out", "card_expired")
		case "bweird":
			return scenRaw{Status: 200, Body: `{"oops":true}`}
		case "bpart":
			return scenPartial{Data: books[0], Errors: []map[string]any{{"message": "year unknown", "path": []any{"book", "year"}}}}
		default:
			for _, b := range books {
				if b["id"] == id {
					return b
				}
			}
			return nil
		}
	case "booksByIds":
		var out []any
		ids, _ := c.Args["ids"].([]any)
		for _, id := range ids {
			for _, b := range books {
				if b["id"] == id {
					out = append(out, b)
				}
			}
		}
		return out
	case "loans":
		var picked []obj
		for _, l := range loans {
			if s := argStr(c.Args, "status"); s == "" || l["status"] == s {
				picked = append(picked, l)
			}
		}
		return obj{"items": anys(window(picked, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 4))), "total": len(picked)}
	case "members":
		ms := members
		if lim := argInt(c.Args, "limit", -1); lim >= 0 {
			ms = window(ms, 0, lim)
		}
		return scenRelayPage(ms, argInt(c.Args, "first", 2), argStr(c.Args, "after"))
	case "member":
		for _, m := range members {
			if m["id"] == argStr(c.Args, "id") {
				return m
			}
		}
		return nil
	case "branches":
		return []any{obj{"id": "br1", "name": "Central", "opens": "09:00"}, obj{"id": "br2", "name": "North Hill", "opens": "10:00"}}
	case "stats":
		return 42
	case "registerMember":
		m := maps.Clone(members[0])
		m["id"], m["name"] = "m9", argStr(c.Args, "name")
		return m
	case "createBranch":
		return obj{"id": "br9", "name": "New", "opens": "08:00"}
	case "deleteBranch", "deleteLoan":
		return true
	case "renewLoans":
		return 2
	case "exportCatalog":
		return "exported"
	}
	return nil
}

// round2Branch is a whole valid branch input without the token.
const round2Branch = `{"shelves":[{"label":"A","sections":[{"code":"A1","genre":"FICTION","capacity":40}]}]}`

func round2Steps() []step {
	ty := "in,out,err"
	return []step{
		ln("C1: --jq sees the whole list under --all in a pipe", "book list --all --jq length"),
		ln("C1: the same on a terminal", "book list --all --jq length").term("out"),
		ln("C1", "book list --all --jq 'map(.id)'"),
		ln("C1", "book list --all --jq 'map(.id)'").term("out"),
		ln("C1: a format that collects", "member list --all -o ids --jq '{id: .apiKey}'"),
		ln("C2: a jq error never shows the value", "member get m1 --jq .apiKey -o ids --show-secrets").reveal(),
		ln("C2", "member get m1 --jq '.apiKey | tonumber' --show-secrets").reveal(),
		ln("C2", "member get m1 --jq .email -o ids"),
		ln("C2: in c.Print too", "loan stats --by status --jq '.[0].key' -o ids"),
		ln("C3: an unknown flag word holding a value", `member register --name A "--password «pw»"`),
		ln("C3", `loan list "--since 7d"`),
		ln("C4: describe through a group alias", "describe --json books list"),
		ln("C4", "describe --json book ls"),
		ln("C4", "describe --json b card"),
		ln("C4", "describe --json books get"),
		ln("C5: a translation flag NoFlags drops", "loan renew l1 --until 2026-12-30 --jq ."),
		ln("C5: llms.txt names it", "describe --llms"),
		ln("C6: c.Print with a format the rows cannot fill", "loan stats --by status -o ids"),
		ln("C6", "book card b1 -o ids"),
		ln("C6", "loan stats --by status -o env"),
		ln("C7: a --jq result the table cannot read", "loan list --all -o table --jq '.[].id'"),
		ln("C8: -f where only the long name clashes", "branch delete br2 -f --confirm br2"),
		ln("C9: a required secret read from empty stdin", "member register --name Ann --password-stdin"),
		ln("C9: blank", "member register --name Ann --password-stdin").input("   \n"),
		ln("C10: a null item in a non-null list", `branch create --admin-token-stdin --name W --input-json '{"shelves":[null]}'`).input("«admintoken»\n"),
		ln("C10: an empty item names the field", `branch create --admin-token-stdin --name W --input-json '{"shelves":[{}]}'`).input("«admintoken»\n"),
		ln("C11: Ctx.CallAll vars follow the flag rules", "loan stats --by status --status overdue"),
		ln("C11", "loan list --status overdue --dry-run"),
		ln("C13: a custom command's positional in help", "book card --help"),
		ln("C13: the secret prompt names the flag", "branch create --name W --input-json '"+round2Branch+"'").input("«admintoken»\n").term(ty),
		ln("C14: an odd page size under --all", "book list --first -2 --all"),
		ln("C14", "book list --first -2 --dry-run"),
		ln("C15: describe completes command paths", "__complete describe ''"),
		ln("C15: a time flag does not complete files", "__complete loan list --since ''"),
		ln("C15", "__complete branch delete br2 --confirm ''"),

		// Checked and right: renamed and disabled flags.
		ln("ok: --yes is unknown", "loan delete l1 --yes"),
		ln("ok: -y is unknown", "loan delete l1 -y"),
		ln("ok: --json is unknown", "book get b1 --json"),
		ln("ok: describe keeps its own --json", "describe --json book get"),
		ln("ok: exit 10 names --force", "loan delete l1"),
		ln("ok: -f runs it", "loan delete l1 -f"),
		ln("ok: -f on the root", "-f book get b1"),
		ln("ok: -f on version-like built-ins", "describe --json -f book get"),
		ln("ok: -f on help", "help -f"),
		ln("ok: -f on api graphql", "api graphql -f --query '{ stats }'"),
		ln("ok: -f on completion", "completion bash -f --help"),
		// Positionals.
		ln("ok: positional", "book get b2"),
		ln("ok: as a flag", "book get --id b2"),
		ln("ok: both", "book get b2 --id b3"),
		ln("ok: variadic words", "book by-ids b1 b2"),
		ln("ok: a repeated list flag", "book by-ids --ids b1 --ids b3"),
		ln("ok: words and the flag", "book by-ids b1 --ids b2"),
		ln("ok: aliases run", "b ls --limit 2"),
		ln("ok: through a group alias", "books get b2"),
		// Confirmations.
		ln("ok: y on a terminal", "loan delete l1").input("y\n").term(ty),
		ln("ok: n on a terminal", "loan delete l1").input("n\n").term(ty),
		ln("ok: empty on a terminal", "loan delete l1").input("\n").term(ty),
		ln("ok: typed back", "branch delete br2").input("br2\n").term(ty),
		ln("ok: a wrong value", "branch delete br2").input("br1\n").term(ty),
		ln("ok: y is not the value", "branch delete br2").input("y\n").term(ty),
		ln("ok: --x-force does not skip it", "branch delete br2 --x-force").input("y\n").term(ty),
		ln("ok: --confirm runs it", "branch delete br2 --confirm br2"),
		ln("ok: --dry-run shows the question", "branch delete br2 --dry-run"),
		// Secrets in.
		ln("ok: --password VALUE is refused", "member register --name A --password «pw»"),
		ln("ok: --password=VALUE is refused", "member register --name A --password=«pw»"),
		ln("ok: --password-stdin", "member register --name A --password-stdin").input("«pw»\n"),
		ln("ok: no terminal names the switch", "member register --name A"),
		ln("ok: a no-echo prompt", "member register --name A").input("«pw»\n").term(ty),
		ln("ok: inline JSON with the token is refused", `branch create --name W --input-json '{"adminToken":"«admintoken»","shelves":[]}'`),
		ln("ok: broken JSON with the token is refused too", `branch create --name W --input-json '{"adminToken":"«admintoken»",'`),
		ln("ok: from stdin", "branch create --name W --input-json -").input(`{"adminToken":"«admintoken»","shelves":[{"label":"A","sections":[]}]}`),
		ln("ok: from a file", "branch create --name W --input-json @«tmp»/b.json").file("b.json", `{"adminToken":"«admintoken»","shelves":[{"label":"A","sections":[]}]}`),
		ln("ok: two stdin readers", "branch create --name W --admin-token-stdin --input-json -").input("«admintoken»\n"),
		ln("ok: redacted in a dry run", "member register --name A --password-stdin --dry-run").input("«pw»\n"),
		// Secrets out.
		ln("ok: masked in json", "member get m1"),
		ln("ok: masked in yaml", "member get m1 -o yaml"),
		ln("ok: masked in a table", "member list -o table"),
		ln("ok: masked through --jq", "member get m1 --jq .apiKey"),
		ln("ok: masked under an alias", "member get m1 --select 'id k: apiKey'"),
		ln("ok: masked in an inline fragment", "member get m1 --select 'id ... on Member { apiKey }'"),
		ln("ok: masked in api graphql with a fragment", `api graphql --query '{ member(id:"m1") { ...F } } fragment F on Member { secret: apiKey }'`),
		ln("ok: --show-secrets unmasks", "member get m1 --show-secrets").reveal(),
		ln("ok: the mask mode wins", "member get m1 --show-secrets").with("AGENT"),
		ln("ok: the mask mode in a table", "member list -o table --show-secrets").with("AGENT"),
		// Nested input.
		ln("ok: shelves missing", "branch create --name W --admin-token-stdin --input-json '{}'").input("«admintoken»\n"),
		ln("ok: a shelf's sections missing", `branch create --name W --admin-token-stdin --input-json '{"shelves":[{"label":"A"}]}'`).input("«admintoken»\n"),
		ln("ok: a section's capacity missing", `branch create --name W --admin-token-stdin --input-json '{"shelves":[{"label":"A","sections":[{"code":"A1","genre":"FICTION"}]}]}'`).input("«admintoken»\n"),
		ln("ok: the second shelf's code", `branch create --name W --admin-token-stdin --input-json '{"shelves":[{"label":"A","sections":[]},{"label":"B","sections":[{"genre":"POETRY","capacity":1}]}]}'`).input("«admintoken»\n"),
		ln("ok: not an object", "branch create --name W --admin-token-stdin --input-json '[1]'").input("«admintoken»\n"),
		ln("ok: whole and valid", "branch create --name W --admin-token-stdin --input-json '"+round2Branch+"'").input("«admintoken»\n"),
		// Time and date forms.
		ln("ok: 7d", "loan list --since 7d --dry-run"),
		ln("ok: +1d", "loan list --since +1d --dry-run"),
		ln("ok: 1.5d", "loan list --since 1.5d --dry-run"),
		ln("ok: 90m", "loan list --since 90m --dry-run"),
		ln("ok: a bare day", "loan list --since 2026-12-01 --dry-run"),
		ln("ok: RFC 3339 keeps its zone", "loan list --since 2026-12-01T10:00:00+05:30 --dry-run"),
		ln("ok: a time without a zone is refused", "loan list --since 2026-12-01T10:00:00 --dry-run"),
		ln("ok: 7 is refused", "loan list --since 7 --dry-run"),
		ln("ok: 1w2d is refused", "loan list --since 1w2d --dry-run"),
		ln("ok: a date flag takes RFC 3339's day", "loan renew l1 --until 2026-12-30T23:00:00-05:00 --dry-run"),
		ln("ok: an impossible day", "loan renew l1 --until 2026-13-45 --dry-run"),
		ln("ok: +2w on a date", "loan renew l1 --until +2w --dry-run"),
		ln("ok: enums in any case", "loan list --status overdue --dry-run"),
		ln("ok: a bad enum", "loan list --status lost"),
		// Paging.
		ln("ok: relay with Max 3 takes 3 requests", "book list --all"),
		ln("ok: --limit 2 is one request, the page", "book list --limit 2"),
		ln("ok: --limit 5 takes 2 requests", "book list --limit 5"),
		ln("ok: --all --limit 4", "book list --all --limit 4"),
		ln("ok: --after starts there", "book list --all --after c5"),
		ln("ok: the API's limit beside --x-limit", "member list --limit 3 --all"),
		ln("ok: --x-limit stops", "member list --all --x-limit 3"),
		ln("ok: --limit 0 is refused", "loan list --limit 0"),
		ln("ok: --all streams NDJSON in a pipe", "loan list --all"),
		ln("ok: --all collects for a table", "loan list --all -o table"),
		ln("ok: --all collects for yaml", "book list --all -o yaml"),
		ln("ok: CallAll follows pages", "loan stats --by member"),
		// Exit codes.
		ln("ok: HTTP 401 is 3", "book get b401"),
		ln("ok: a Prefix auth. is 3", "book get b403"),
		ln("ok: Segment NOT_FOUND is 5", "book get b404"),
		ln("ok: null is 5", "book get b99"),
		ln("ok: Exact CONFLICT is 6", "book get b409"),
		ln("ok: HTTP 429 is 7", "book get b429"),
		ln("ok: HTTP 500 HTML is 8", "book get b500"),
		ln("ok: HTTP 502 is 8", "book get b502"),
		ln("ok: not GraphQL is 1", "book get bweird"),
		ln("ok: validation is 9", "api graphql --query '{ nope }'"),
		ln("ok: partial is 11", "book get bpart"),
		ln("ok: the app's own exit 70", "book get b70"),
		ln("ok: describe lists 70", "describe --json loan delete"),
		// Formats and help.
		ln("ok: the shell style cannot write the key North Hill", "branch list -o env"),
		ln("ok: a plain value prints alone", "loan renew l1 --until 2026-12-30"),
		ln("ok: no --no-headers on a plain value", "loan renew l1 --until 2026-12-30 --no-headers"),
		ln("ok: computed columns", "book list --all -o table"),
		ln("ok: a hidden command is absent from help", "--help"),
		ln("ok: but runs", "stats"),
		ln("ok: and has help", "stats --help"),
		ln("ok: a removed command", "ping get"),
		ln("ok: help nope", "help nope"),
		ln("ok: describe --llms COMMAND", "describe --llms book list"),
		ln("ok: describe --json --llms", "describe --json --llms"),
		ln("ok: --x-output completes the formats", "__complete catalog export --x-output ''"),
		ln("ok: the API's --output, --all and --jq are its own", "catalog export --output out.csv --all --jq .title --dry-run"),
	}
}
