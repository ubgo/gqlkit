package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 3 (2026-12-23): acme by the getting-started guide (all
// defaults), and freight, a shipping API with every unusual setting: every
// runner flag renamed or off, ClashPrefix, a four-level input flattened two
// levels, interface and union answers, secrets at several depths, every
// confirmation kind, replaced, wrapped and added commands, a Go format, an
// audit hook and app exits. freight-defaults is the same list with the
// default flag names. Report: docsi/reviews/2026-12-23-blind-test-3.md
// (private).

// round3Flags rename or turn off every runner flag.
var round3Flags = map[string]FlagName{
	commandspec.FlagOutput:      {Name: "out", Short: "O"},
	commandspec.FlagJSON:        {Off: true},
	commandspec.FlagJQ:          {Name: "filter"},
	commandspec.FlagSelect:      {Name: "fields"},
	commandspec.FlagDryRun:      {Name: "preview", Short: "n"},
	commandspec.FlagAll:         {Name: "every"},
	commandspec.FlagLimit:       {Name: "max"},
	commandspec.FlagYes:         {Name: "assume-yes", Short: "Y", Everywhere: true},
	commandspec.FlagConfirm:     {Name: "confirm-value"},
	commandspec.FlagShowSecrets: {Name: "reveal"},
	commandspec.FlagNoHeaders:   {Name: "bare"},
}

// round3ExitCarrier is freight's own exit: the carrier's system is down.
const round3ExitCarrier = 71

func round3Scenarios() []*scenario {
	start := &scenario{
		name: "round3-start",
		app:  "acme",
		cfg:  commandgen.Config{Naming: commandgen.Naming{Command: commandgen.GroupVerb()}},
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool {
				return slices.Contains([]string{"todo", "todos", "users", "createTodo", "updateTodo", "deleteTodo", "requestHeader"}, op.Name)
			}),
			commandgen.Hook(round3StartHook),
		},
		resolve: todoResolve,
		token:   "tok-sentinel-r3",
		steps:   round3StartSteps(),
	}
	freight := &scenario{
		name:    "round3-freight",
		app:     "freight",
		schemas: []string{"schema.graphql"},
		cfg: commandgen.Config{
			Scalars:      map[string]string{"Date": commandspec.ArgDate, "Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON, "BigInt": commandspec.ArgInt},
			Naming:       commandgen.Naming{Command: commandgen.GroupVerb()},
			InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2), Prefix: true},
		},
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "legacyStats" }),
			commandgen.Hook(round3FreightHook),
		},
		flags:       round3Flags,
		clashPrefix: "x-",
		edit:        round3Edit,
		setup:       round3Setup,
		resolve:     round3Resolve,
		inSecrets: map[string]string{
			"pin": "hunterpin", "apikeyin": "sentinel-input-field", "carrierkey": "carrier-key-sentinel", "urlkey": "Sentinel.Query_one", "urlpass": "Sentinel.Pass_one",
		},
		outSecrets: map[string]string{
			"tracking": "trk-sentinel-", "pdftoken": "pdf-sentinel-", "apitoken": "cotok-sentinel-", "dock": "dock-sentinel-", "meapikey": "me-sentinel-key",
		},
		token:  "tok-sentinel-r3f",
		probes: round3Probes(),
		steps:  round3FreightSteps(),
	}
	defaults := &scenario{
		name:    "round3-freight-defaults",
		app:     "freight",
		schemas: []string{"../round3-freight/schema.graphql"},
		cfg:     freight.cfg,
		opts:    freight.opts,
		edit:    round3Edit,
		setup:   round3Setup,
		resolve: round3Resolve,
		inSecrets: map[string]string{
			"pin": "hunterpin",
		},
		outSecrets: freight.outSecrets,
		token:      "tok-sentinel-r3d",
		steps:      round3DefaultsSteps(),
	}
	return []*scenario{start, freight, defaults}
}

// round3StartHook is the getting-started guide's hook.
func round3StartHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Todos and users of the mock API"}
	for field, arg := range map[string]string{"todo": "id", "updateTodo": "id", "deleteTodo": "id", "requestHeader": "name"} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) }); err != nil {
			return err
		}
	}
	return errors.Join(
		m.Rename("requestHeader", "request-header"),
		m.Edit("todos", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset})
		}),
		m.Edit("deleteTodo", func(c *commandspec.Command) error { c.Confirm = &commandspec.Confirm{}; return nil }),
	)
}

func round3StartSteps() []step {
	return []step{
		ln("guide: help", "--help"),
		ln("guide: a table on a terminal", "todo list").term("out"),
		ln("guide: JSON in a pipe", "todo list"),
		ln("guide: one object indented on a terminal", "todo get 1").term("out"),
		ln("guide: the client's header", "request-header User-Agent"),
		ln("guide: create", `todo create --text "Buy milk" --user-id 1`),
		ln("guide: delete without a terminal is exit 10", "todo delete 1"),
		ln("guide: the dry run", "todo delete 1 --dry-run"),
		ln("guide: --yes", "todo delete 1 --yes"),
		ln("guide: a Boolean flag", "todo update 2 --done"),
		ln("guide: -o table", "todo list -o table"),
		ln("guide: -o yaml --limit 1", "todo list -o yaml --limit 1"),
		ln("guide: --jq on a terminal", "todo list --jq '.[0].text'").term("out"),
		ln("guide: --jq in a pipe", "todo list --jq '.[].id'"),
		ln("guide: --select", "todo get 1 --select 'id text'"),
		ln("guide: not found is exit 5", "todo get 99"),
		ln("D2: the generated command refuses an ID given twice", "todo get 1 --id 2"),
		ln("D2: and extra words", "todo get 1 -- extra"),
		ln("D13: -o table --jq with a scalar", "user list -o table --jq '.[0].id'"),
		ln("dry run equals the request", "todo create --text 'say \"hi\" ünïcode' --user-id 1 --dry-run"),
		ln("dry run equals the request", "todo create --text 'say \"hi\" ünïcode' --user-id 1"),
	}
}

func round3FreightHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "freight", Summary: "Shipments, warehouses and carriers"}
	m.Groups = map[string][]string{"shipment": {"s", "ship"}}
	m.GroupSummaries = map[string]string{"shipment": "Shipments", "warehouse": "Warehouses"}
	m.Secrets.Fields = []string{"Shipment.trackingSecret", "Label.pdfToken", "Company.apiToken", "Warehouse.dockCode", "Me.apiKey"}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Prefix = map[string]int{"carrier.": round3ExitCarrier}
	m.Errors.Exits = map[string]string{strconv.Itoa(round3ExitCarrier): "carrier_down"}
	m.Output.Formats = map[string]*commandspec.Format{"md": {Kind: commandspec.FormatGo}}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
	m.Add(&commandspec.Command{
		Name: "shipment export-all", Kind: commandspec.KindCustom, Summary: "Every shipment, one per line",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"status": {Type: commandspec.CustomFlagString, Doc: "only this status", Choices: []string{"DRAFT", "IN_TRANSIT", "DELIVERED", "CANCELLED"}},
		}},
	})
	m.Add(&commandspec.Command{
		Name: "me show", Kind: commandspec.KindCustom, Summary: "Who am I (a raw query)",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
	m.Add(&commandspec.Command{
		Name: "shipment explode", Kind: commandspec.KindCustom, Summary: "A handler that panics", Hidden: true,
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd},
	})
	return errors.Join(
		m.Edit("shipments", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 2})
		}),
		m.Edit("shipment", func(c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Select: true}
			return m.Positional(c, "id")
		}),
		m.Edit("cancelShipment", func(c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
			c.Confirm = &commandspec.Confirm{Message: "Cancel shipment {id}?"}
			return errors.Join(m.Rename("cancelShipment", "shipment cancel"), m.Positional(c, "id"))
		}),
		m.Edit("warehouses", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{FormatFlag: "as", FormatShort: "a", Define: map[string]*commandspec.Format{
				"env": {Kind: commandspec.FormatKeyValue, Key: "id", Value: "city"},
				"tpl": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}} in {{.city}}\n{{end}}"},
			}}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
		}),
		m.Edit("relabel", func(c *commandspec.Command) error { return m.Positional(c, "carrier", "ids...") }),
		m.Edit("setBrokerPin", func(c *commandspec.Command) error {
			c.Arg("pin").Secret = true
			return m.Rename("setBrokerPin", "broker-pin set")
		}),
		m.Edit("rotateCarrierKey", func(c *commandspec.Command) error {
			c.Arg("key").Secret = true
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
			return nil
		}),
		m.Edit("createShipment", func(c *commandspec.Command) error { c.Arg("input.apiKey").Secret = true; return nil }),
		m.Edit("purgeWarehouse", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Purge warehouse {id} keeping {keepDays} days?", Match: "id"}
			return m.Positional(c, "id")
		}),
		m.Edit("archive", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{When: ".olderThanDays < 7"}
			return nil
		}),
		m.Rename("ping", "ping"),
		m.Rename("options", "options"),
		m.Edit("party", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("node", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("ping", func(c *commandspec.Command) error {
			c.Hidden, c.NoFlags = true, []string{commandspec.FlagJQ}
			return nil
		}),
	)
}

// round3Edit binds relabel's If (more than two shipments asks).
func round3Edit(l *commandspec.List) {
	if c := l.Command("relabel"); c != nil {
		c.Confirm = &commandspec.Confirm{If: func(vars map[string]any) bool {
			ids, _ := vars["ids"].([]any)
			return len(ids) > 2
		}}
	}
}

func round3Setup(a *App, r *scenRun) {
	a.Handle("shipment get", func(c *Ctx) error {
		if len(c.Args) == 0 || c.Args[0] == "" {
			return Exit(commandspec.ExitUsage, commandspec.CodeUsage, "shipment get needs ID")
		}
		res, err := c.Call("shipment get", map[string]any{"id": c.Args[0]})
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Wrap("shipment cancel", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		_, _ = fmt.Fprintln(c.Stderr, "wrap: before")
		res, err := next()
		_, _ = fmt.Fprintln(c.Stderr, "wrap: after")
		return res, err
	})
	a.Handle("shipment export-all", func(c *Ctx) error {
		vars := map[string]any{}
		if s := c.Flags.String("status"); s != "" {
			vars["status"] = s
		}
		res, err := c.CallAll("shipment list", vars)
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("me show", func(c *Ctx) error {
		var out json.RawMessage
		if err := c.Query("{ me { id name apiKey } }", nil, &out); err != nil {
			return err
		}
		if c.DryRun() {
			return nil
		}
		return c.Print(out)
	})
	a.Handle("shipment explode", func(c *Ctx) error {
		return []func() error{}[len(c.Args)]()
	})
	a.Format("md", func(w io.Writer, data any) error {
		rows, _ := data.([]any)
		_, err := fmt.Fprintf(w, "| rows |\n|---|\n| %d |\n", len(rows))
		return err
	})
	a.Hook("audit", round3Audit(r))
}

// round3Audit is a hook that prints the variables it is shown, where the
// step's environment asks for it.
func round3Audit(r *scenRun) func(h *HookCtx) error {
	return func(h *HookCtx) error {
		if r.getenv("AUDIT") == "1" {
			b, _ := json.Marshal(h.Variables)
			_, _ = fmt.Fprintf(r.stderr, "audit: %s %s\n", h.Command, b)
		}
		return nil
	}
}

func round3Shipments() []obj {
	var out []obj
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("s%d", i)
		var shipper any = obj{"__typename": "Person", "id": "p1", "name": "Alice"}
		if i%2 == 0 {
			shipper = obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-" + id}
		}
		out = append(out, obj{"__typename": "Shipment", "id": id, "reference": "REF-" + id, "status": []string{"DRAFT", "IN_TRANSIT", "DELIVERED"}[i%3],
			"carrier": "FASTCO", "trackingSecret": "trk-sentinel-" + id, "shipper": shipper,
			"label": obj{"url": "https://example.com/l/" + id, "pdfToken": "pdf-sentinel-" + id}, "createdOn": fmt.Sprintf("2026-12-%02d", i)})
	}
	return out
}

func round3Resolve(c *scenCall) any {
	if c.Mode == "echoerr" {
		b, _ := json.Marshal(c.Vars)
		return scenErr("could not handle "+string(b), "BAD_INPUT")
	}
	if body, ok := strings.CutPrefix(c.Mode, "raw:"); ok {
		return scenRaw{Body: body}
	}
	ships := round3Shipments()
	switch c.Field {
	case "shipments":
		var picked []obj
		for _, s := range ships {
			if st := argStr(c.Args, "status"); st == "" || s["status"] == st {
				picked = append(picked, s)
			}
		}
		return scenRelayPage(picked, min(argInt(c.Args, "first", 2), 2), argStr(c.Args, "after"))
	case "shipment", "node":
		switch id := argStr(c.Args, "id"); id {
		case "s404":
			return scenErr("no shipment", "shipment.NOT_FOUND")
		case "s-carrier":
			return scenErr("the carrier is down", "carrier.TIMEOUT")
		default:
			for _, s := range ships {
				if s["id"] == id {
					return s
				}
			}
			if id == "w1" {
				return obj{"__typename": "Warehouse", "id": "w1", "name": "North", "city": "Oslo", "dockCode": "dock-sentinel-w1"}
			}
			return nil
		}
	case "warehouses":
		ws := []obj{
			{"id": "w1", "name": "North", "city": "Oslo", "dockCode": "dock-sentinel-w1"},
			{"id": "w2", "name": "Sür 🚚", "city": "Izmir", "dockCode": "dock-sentinel-w2"},
			{"id": "w3", "name": "East", "city": "Tallinn", "dockCode": "dock-sentinel-w3"},
		}
		return obj{"items": anys(window(ws, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 10))), "total": len(ws)}
	case "carriers":
		return []any{"FASTCO", "SLOWCO", "AIRCO", "SEACO"}
	case "party":
		if argStr(c.Args, "id") == "co1" {
			return obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-co1"}
		}
		return obj{"__typename": "Person", "id": "p1", "name": "Alice"}
	case "search":
		return []any{ships[0], obj{"__typename": "Company", "id": "co1", "name": "Widgets Ltd", "apiToken": "cotok-sentinel-co1"}}
	case "me":
		return obj{"id": "me1", "name": "Ops", "apiKey": "me-sentinel-key"}
	case "bigNumber":
		return 12345678901234567
	case "ping":
		return "pong"
	case "options":
		b, _ := json.Marshal(c.Vars)
		return string(b)
	case "createShipment":
		return ships[0]
	case "cancelShipment":
		s := ships[0]
		s["id"], s["status"] = argStr(c.Args, "id"), "CANCELLED"
		return s
	case "relabel":
		var out []any
		ids, _ := c.Args["ids"].([]any)
		for _, id := range ids {
			out = append(out, obj{"__typename": "Shipment", "id": id, "reference": "REF-" + fmt.Sprint(id), "status": "DRAFT", "carrier": c.Args["carrier"]})
		}
		return out
	case "setBrokerPin":
		return true
	case "rotateCarrierKey":
		return "rotated"
	case "purgeWarehouse":
		return 3
	case "archive":
		return 9
	}
	return nil
}

// round3Ship is the field flags of a whole shipment but its parcels.
const round3Ship = "--input-reference R1 --input-from-name A --input-from-line1 L --input-from-city C --input-from-country SE " +
	"--input-to-name B --input-to-line1 L --input-to-city C --input-to-country NO"

// round3Parcels is a valid parcels JSON.
const round3Parcels = `{"parcels":[{"label":"P","items":[{"sku":"S","qty":1}]}]}`

func round3Probes() []scenProbe {
	hook := func(field string, f func(c *commandspec.Command)) []commandgen.Option {
		return []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			return m.Edit(field, func(c *commandspec.Command) error { f(c); return nil })
		})}
	}
	return []scenProbe{
		{note: "D10: an invalid Confirm.When fails generation", opts: hook("archive", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{When: ".id ==="} })},
		{note: "D10: a When that always errors", opts: hook("archive", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{When: `error("x")`} })},
		{note: "D14: an unknown placeholder fails generation", opts: hook("purgeWarehouse", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Purge {idd} {id}?"}
		})},
		{note: "D19: template file names with a folder", opts: []commandgen.Option{commandgen.Templates(`{{define "notes.txt"}}n{{end}}{{define "sub/notes.txt"}}s{{end}}{{define "../escape.txt"}}e{{end}}`)},
			report: func(res *commandgen.Result, err error) string {
				if err != nil {
					return "error: " + err.Error()
				}
				return strings.Join(slices.Sorted(func(yield func(string) bool) {
					for k := range res.Files {
						if !yield(k) {
							return
						}
					}
				}), "\n")
			}},
		{note: "D20: a ListVerb no command uses", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.ListVerb = "ls"; return nil })}},
		{note: "D20: a hook glob that matches nothing", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Hooks.After = []commandspec.HookRef{{Hook: "audit", Commands: []string{"nosuch *"}}}
			return nil
		})}},
		{note: "Match on a missing argument", opts: hook("purgeWarehouse", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Match: "warehouse"} })},
		{note: "relay on an offset list", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			return m.Edit("warehouses", func(c *commandspec.Command) error {
				return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay})
			})
		})}},
		{note: "a misspelt Secrets.Fields entry", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Secrets.Fields = append(m.Secrets.Fields, "Shipment.trackingSecrets")
			return nil
		})}},
	}
}

func round3FreightSteps() []step {
	ty := "in,out,err"
	raw := func(s string) string { return "raw:" + s }
	return []step{
		ln("D1: a secret argument shaped like a word, echoed by the server", "broker-pin set --id b1 --pin-stdin").input("«pin»\n").mode("echoerr"),
		ln("D1: an input field's secret", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' --input-api-key-stdin").input("«apikeyin»\n").mode("echoerr"),
		ln("D1: a SecretsShow command's secret argument", "rotate-carrier-key --carrier FASTCO --key-stdin").input("«carrierkey»\n").mode("echoerr"),
		ln("D1: a masked answer field in an error", "shipment get s1 --fields 'id trackingSecret reference'").mode(raw(`{"data":{"shipment":{"id":"s1","trackingSecret":"trk-sentinel-one","reference":"r"}},"errors":[{"message":"bad trk-sentinel-one here"}]}`)),
		ln("D2: a replaced command keeps the positional checks", "shipment get"),
		ln("D2", "shipment get --id s1"),
		ln("D2", "shipment get --id="),
		ln("D2", "shipment get s1 --id s2"),
		ln("D2", "shipment get s1 extra"),
		ln("D2", "shipment get s1 -- extra"),
		ln("D3: a panic in a handler is exit 1 internal", "shipment explode"),
		ln("D4: positional order in help", "relabel --help"),
		ln("D4: in describe", "describe --json relabel"),
		ln("D4: the order taken", "relabel s1 s2 FASTCO -Y"),
		ln("D4", "relabel FASTCO s1 s2 -Y"),
		ln("D5: the command's own format flag", "warehouse list --help"),
		ln("D5", "describe --json warehouse list"),
		ln("D5", "__complete warehouse list --as ''"),
		ln("D5", "__complete warehouse list -a ''"),
		ln("D6: --input-json needs only what no flag gives", "shipment create --help"),
		ln("D6", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' -n"),
		ln("D7: two format flags that disagree", "warehouse list --as env --out json"),
		ln("D7", "warehouse list -a json -O yaml"),
		ln("D7: equal values pass", "warehouse list --as json --out json"),
		ln("D8: the URL's query never shows in an error", "ping").host("http://ADDR/x?api_key=«urlkey»&"),
		ln("D8: nor its user info", "ping").host("http://USERINFO(ops,«urlpass»)ADDR"),
		ln("D10: a When that fails at run time is not an API error", "archive --before 2026-01-01").edited(func(l *commandspec.List) {
			l.Command("archive").Confirm = &commandspec.Confirm{When: `error("x")`}
		}),
		ln("D11: yaml keeps a big number", "big-number get").mode(raw(`{"data":{"bigNumber":98765432109876543210}}`)),
		ln("D11", "big-number get --out table").mode(raw(`{"data":{"bigNumber":98765432109876543210}}`)),
		ln("D11", "big-number get --out yaml").mode(raw(`{"data":{"bigNumber":98765432109876543210}}`)),
		ln("D12: more pages claimed, no cursor", "shipment list --every").mode(raw(`{"data":{"shipments":{"edges":[{"node":{"id":"a"},"cursor":"x"}],"pageInfo":{"hasNextPage":true,"endCursor":null}}}}`)),
		ln("D12: an empty page that claims more", "shipment list --every").mode(raw(`{"data":{"shipments":{"edges":[],"pageInfo":{"hasNextPage":true,"endCursor":"same"}}}}`)),
		ln("D12", "shipment list --every --out table").mode(raw(`{"data":{"shipments":{"edges":[],"pageInfo":{"hasNextPage":true,"endCursor":"same"}}}}`)),
		ln("D12: items that are not a list", "shipment list --every").mode(raw(`{"data":{"shipments":{"edges":"oops","pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}}`)),
		ln("D12: hasNextPage a string", "shipment list --every").mode(raw(`{"data":{"shipments":{"edges":[{"node":{"id":"a"},"cursor":"x"}],"pageInfo":{"hasNextPage":"yes","endCursor":"c1"}}}}`)),
		ln("D13: -o table --jq with a scalar", "relabel FASTCO s1 -Y --out table --filter '.[0].id'"),
		ln("D13: with --fields", "relabel FASTCO s1 -Y --out table --fields id --filter '.[0].id'"),
		ln("D13: with the command's columns", "warehouse list --every --out table --filter '.[0].id'"),
		ln("D14: a placeholder of an argument not given", "purge-warehouse w1").input("w1\n").term(ty),
		ln("D15: the wrapper runs after the checks", "shipment cancel s1 --id s2"),
		ln("D15: and after the confirmation", "shipment cancel s1"),
		ln("D15: and around the call", "shipment cancel s1 -Y"),
		ln("D16: When sees only the variables sent", "archive --before 2026-01-01"),
		ln("D16", "archive --before 2026-01-01 --older-than-days 3"),
		ln("D17: a null in a list flag names the flag", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' --input-grid '[1,null]' -n"),
		ln("D18: a JSON value of the wrong type", `shipment create `+round3Ship+` --input-json '{"parcels":"x"}' -n`),
		ln("D18: a nested object's required field", `shipment create `+round3Ship+` --input-json '{"parcels":[{"label":"P","items":[{"sku":"S","qty":1,"dims":{"widthMm":1}}]}]}' -n`),
		ln("D22: --fields cannot close the item's braces", `shipment get s1 --fields 'id } mutation { cancelShipment(id: "s9") '`),
		ln("D22", "shipment get s1 --fields 'id } me { apiKey'"),
		ln("D23: a secret of only spaces", "broker-pin set --id b1 --pin-stdin").input("   \n"),
		ln("D23: a control character is masked whole", `shipment get $'a\x1b[31mred'`).mode("echoerr"),
		ln("D24: api graphql takes a secret variable from stdin only", "api graphql --query 'mutation($c: Carrier!, $k: String!) { rotateCarrierKey(carrier: $c, key: $k) }' --var c=FASTCO --var k=plain"),
		ln("D24", "api graphql --query 'mutation($c: Carrier!, $k: String!) { rotateCarrierKey(carrier: $c, key: $k) }' --var c=FASTCO --var-stdin k").input("«carrierkey»\n"),
		ln("D25: custom Choices in any case", "shipment export-all --status in_transit"),
		ln("D25: as a generated enum flag", "shipment list --status in_transit -n"),
		ln("D25: a BigInt mapped to int", "big-number get --min 99999999999999999999 -n"),
		ln("D25: wide characters in a table", "warehouse list --out table"),
		ln("D25: an empty required ID", "purge-warehouse --id= --confirm-value="),
		ln("D25: a one-value flag given twice", "shipment list --status DRAFT --status DELIVERED -n"),
		ln("D25", "purge-warehouse w2 --confirm-value w2 --confirm-value w1"),

		// Checked and right.
		ln("ok: nothing is sent on a dry run of a replaced command", "shipment get s1 -n"),
		ln("ok: nor of a wrapped one", "shipment cancel s1 -n"),
		ln("ok: nor of a custom one (CallAll)", "shipment export-all -n"),
		ln("ok: nor of c.Query", "me show -n"),
		ln("ok: --every follows Max 2 pages", "shipment list --every"),
		ln("ok: --max stops", "shipment list --every --max 3"),
		ln("ok: CallAll", "shipment export-all --status IN_TRANSIT"),
		ln("ok: c.Query and c.Print mask by field name", "me show"),
		ln("ok: --reveal unmasks c.Print", "me show --reveal").reveal(),
		ln("ok: the mask mode", "me show --reveal").with("AGENT"),
		ln("ok: masked in a union fragment", "party get co1 --fields '... on Company { id apiToken }'"),
		ln("ok: masked in an interface answer", "node get w1 --fields 'id ... on Warehouse { dockCode }'"),
		ln("ok: masked in search", "search list --term widgets --fields '__typename ... on Shipment { id trackingSecret } ... on Company { apiToken }'"),
		ln("ok: masked in api graphql fragments", "api graphql --query '{ search(term:\"x\") { ... on Company { t: apiToken } } }'"),
		ln("ok: masked in yaml", "shipment get s1 --out yaml"),
		ln("ok: masked in the template format", "warehouse list --as tpl"),
		ln("ok: masked in the Go format", "warehouse list --out md"),
		ln("ok: NDJSON masks", "shipment list --every --fields 'id trackingSecret'"),
		ln("ok: --reveal", "shipment get s1 --fields 'id trackingSecret' --reveal").reveal(),
		ln("ok: the mask mode over --reveal", "shipment get s1 --fields 'id trackingSecret' --reveal").with("AGENT"),
		ln("ok: SecretsShow prints", "rotate-carrier-key --carrier FASTCO --key-stdin").input("«carrierkey»\n"),
		ln("ok: hooks see secrets redacted", "broker-pin set --id b1 --pin-stdin").input("«pin»\n").with("AUDIT"),
		ln("ok: and in a confirmation question", "broker-pin set --id b1 --pin-stdin --preview").input("«pin»\n"),
		ln("ok: default names are unknown: -o", "shipment list -o json"),
		ln("ok: --jq", "shipment list --jq ."),
		ln("ok: --select", "shipment list --select id"),
		ln("ok: --dry-run", "shipment list --dry-run"),
		ln("ok: --all", "shipment list --all"),
		ln("ok: --yes", "shipment cancel s1 --yes"),
		ln("ok: --confirm", "purge-warehouse w1 --confirm w1"),
		ln("ok: --show-secrets", "shipment get s1 --show-secrets"),
		ln("ok: --json", "shipment get s1 --json"),
		ln("ok: messages name the new names", "shipment cancel s1"),
		ln("ok: -Y before the command", "-Y shipment cancel s1"),
		ln("ok: --assume-yes=false does not confirm", "shipment cancel s1 --assume-yes=false"),
		ln("ok: -- makes --assume-yes a word", "shipment cancel -- --assume-yes"),
		ln("ok: -Y on describe, help, api graphql, a group alias, NoFlags", "describe -Y --json ping"),
		ln("ok: -Y on a group alias", "s -Y --help"),
		ln("ok: arguments keep the runner's names", "options --help"),
		ln("ok: and are sent", "options --output o --limit 1 --select s --all --jq j --dry-run --yes --confirm c --show-secrets --json --no-headers --filter f --max 2 --preview --reveal --x-preview"),
		ln("ok: a Match is typed back", "purge-warehouse w1").input("w1\n").term(ty),
		ln("ok: wrong case refused", "purge-warehouse w1").input("W1\n").term(ty),
		ln("ok: --assume-yes does not skip Match", "purge-warehouse w1 -Y"),
		ln("ok: If asks for more than two", "relabel FASTCO s1 s2 s3"),
		ln("ok: If does not ask for two", "relabel FASTCO s1 s2"),
		ln("ok: When asks under 7 days", "archive --before 2026-01-01 --older-than-days 3 -Y"),
		ln("ok: exit 5 by Segment", "shipment get s404"),
		ln("ok: the app's own exit by Prefix", "shipment get s-carrier"),
		ln("ok: the app's own exit in describe", "describe --json ping"),
		ln("ok: a hidden command runs", "ping"),
		ln("ok: NoFlags on ping", "ping --filter ."),
		ln("ok: a removed command", "legacy-stats get"),
		ln("ok: an unpaged list", "carrier list"),
		ln("ok: aliases", "ship ls --max 1"),
		ln("ok: lists of lists in flags: one inner list per flag", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' --input-grid '[1,2]' --input-grid '[3]' --input-serials '[\"a\"]' --input-carriers fastco,slowco --input-hazards fragile -n"),
		ln("ok: a whole list of lists in one flag is one item, refused", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' --input-grid '[[1,2],[3]]' -n"),
		ln("ok: JSON scalar", "shipment create "+round3Ship+" --input-json '"+round3Parcels+"' --input-notes '{\"k\":[1,2]}' -n"),
		ln("ok: nested Needs at depth 4", `shipment create `+round3Ship+` --input-json '{"parcels":[{"label":"P","items":[{"sku":"S"}]}]}' -n`),
		ln("ok: a secret field as inline JSON is refused", `shipment create `+round3Ship+` --input-json '{"apiKey":"«apikeyin»","parcels":[]}'`),
		ln("ok: the format flag offers the Go format", "warehouse list --as md"),
		ln("ok: the summary of describe --llms", "describe --llms"),
	}
}

func round3DefaultsSteps() []step {
	return []step{
		ln("2b: runner flags move to --cli-*", "options --help"),
		ln("2b: the notes in describe", "describe --json options"),
		ln("2b: -o kept on --cli-output", "options --output o -o yaml"),
		ln("2b: --all and --limit", "shipment list --all --limit 3"),
		ln("2b: dry run", "shipment list --all --dry-run"),
		ln("2b: --yes and --confirm", "purge-warehouse w1 --yes --confirm w1"),
		ln("2b: masked", "shipment get s1 --select 'id trackingSecret'"),
		ln("2b: a secret from stdin", "broker-pin set --id b1 --pin-stdin --dry-run").input("«pin»\n"),
	}
}
