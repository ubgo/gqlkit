# Paging

How a generated command reads a long list. Nothing is paged unless a hook pages it with `m.Page`: with no hook, no command gets `--limit` or `--all`; each sends one request and prints the answer. Page a command whose list the API hands out a page at a time: `--all` then follows the pages, `--limit N` gives the first N items, and scripts get one JSON item per line as the pages arrive.

This guide pages every kind of list API with the [`examples/commands/paging`](../../examples/commands/paging) program: `shop`, a command line for a made-up shop whose API has one query per paging shape. Each step is one hook of its [`gen/main.go`](../../examples/commands/paging/gen/main.go), and its [test](../../examples/commands/paging/e2e_test.go) checks every command shown here, output and requests.

- [Before you start](#before-you-start)
- [Step 1 — Generate and read the summary](#step-1--generate-and-read-the-summary)
- [Step 2 — Page Relay connections](#step-2--page-relay-connections)
- [Step 3 — Page cursor and offset APIs by their style](#step-3--page-cursor-and-offset-apis-by-their-style)
- [Step 4 — Page numbered pages, from 1 or from 0](#step-4--page-numbered-pages-from-1-or-from-0)
- [Step 5 — Page an API with its own names](#step-5--page-an-api-with-its-own-names)
- [Step 6 — Set the page size and the stop of --all](#step-6--set-the-page-size-and-the-stop-of---all)
- [Step 7 — See the safety stops](#step-7--see-the-safety-stops)
- [The summary](#the-summary) · [Styles](#styles) · [How the flags combine](#how-the-flags-combine) · [Arguments named like the runner's flags](#arguments-named-like-the-runners-flags)
- [Pitfalls](#pitfalls)
- [Where it is tested](#where-it-is-tested) · [Related](#related)

## Before you start

You need Go and this repository. The example is its own module; from its folder, start the fake shop server in one terminal (it logs each request's root field and variables, so you see every page asked for):

<!-- tryit: server -->

```console
$ cd examples/commands/paging
$ go run ./fakeshop
fakeshop: serving http://localhost:8082/query
```

In a second terminal, build the app. Its `main.go` is all the code an app needs around a generated list: a root command, where requests go (`SHOP_HOST`, `http://localhost:8082` by default), and the mount:

<!-- ds:block id=paging-app-main-ecwnkmtb -->
**commands** · [`examples/commands/paging/main.go:8-38`](../../examples/commands/paging/main.go#L8-L38)

```go
import (
	"os"
	"strings"

	"examples/commands/paging/cmdlist"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Where the app sends its requests: SHOP_HOST, else where fakeshop
// listens by default.
const (
	envHost     = "SHOP_HOST"
	defaultHost = "http://localhost:8082"
)

func main() {
	commands.End(newApp(os.Getenv, commands.Options{}).Run(os.Args[1:]))
}

// newApp builds the app. getenv and opts are for tests (streams, terminal).
func newApp(getenv func(string) string, opts commands.Options) *commands.App {
	host := getenv(envHost)
	if host == "" {
		host = defaultHost
	}
	root := &cobra.Command{Use: "shop", Short: "Products, orders and reports of the widgets shop"}
	opts.Send = commands.HTTPSender(strings.TrimRight(host, "/")+"/query", nil)
	return commands.MustMount(root, cmdlist.List(), opts)
}
```
<!-- /ds:block hash=efb6ca -->

```console
$ go build -o shop .
```

The schema is [`schema.graphql`](../../examples/commands/paging/schema.graphql). New here? Start with [getting started](getting-started.md); hooks are explained in the [generator reference](generator.md#hooks-and-the-model).

## Step 1 — Generate and read the summary

`gen/main.go` generates the command list with the shop's hooks, one per step of this guide, and prints the summary `Generate` returns, so a list nobody paged shows at once:

<!-- ds:block id=paging-gen-main-kcu876du -->
**main** · [`examples/commands/paging/gen/main.go:21-51`](../../examples/commands/paging/gen/main.go#L21-L51)

```go
func main() {
	sum, err := commandgen.Generate(config("."), options()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Print(sum.Text())
}

// config is the shop's generator config; root is the example folder.
func config(root string) commandgen.Config {
	return commandgen.Config{
		Schema:  []string{filepath.Join(root, "schema.graphql")},
		Output:  filepath.Join(root, "cmdlist"),
		Package: "cmdlist",
		// "product list", "report list": the noun is the group.
		Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
	}
}

// options are the shop's hooks, one per step of the guide, in order.
func options() []commandgen.Option {
	return []commandgen.Option{
		commandgen.Hook(app),
		commandgen.Hook(pageRelay),
		commandgen.Hook(pageByStyle),
		commandgen.Hook(pageByNumber),
		commandgen.Hook(pageOwnNames),
		commandgen.Hook(pageFaulty),
	}
}
```
<!-- /ds:block hash=4eda19 -->

### Try it

```console
$ go run ./gen
paged:
  activity list (activity): cursor
  collection list (collections): relay
  customer list (customers): cursor
  event list (events): cursor
  invoice list (invoices): offset
  log list (logs): page
  order list (orders): offset
  product list (products): relay
  report list (reports): page
  review list (reviews): cursor
not paged (fetched once, as the server answers):
  featured-product list (featuredProducts)
hints (nothing changed; a hook can switch these on):
  featured-product list: featuredProducts looks like relay paging; page it in a hook: m.Page(m.Field("featuredProducts"), commandspec.PagingSpec{Style: "relay"})
notes:
  command featured-product list: query featuredProducts has no known verb (rename it in a hook to choose)
```

Without hooks every query is "not paged" and a recognised shape gets a hint; only `featuredProducts` is left, on purpose (Step 2), and its name is noted.

## Step 2 — Page Relay connections

`products(first, after)` answers a Relay connection (`nodes` and `pageInfo { hasNextPage endCursor }`) and refuses more than 250 a page. The hook pages every query whose whole answer has the Relay shape: `Operation.Paging` is the style the generator recognised from the schema, a hint that changes nothing by itself. It then states the products' page maximum with `Max`, and turns paging off again for `featuredProducts`, which never holds more than three, with a zero `PagingSpec`:

<!-- ds:block id=paging-relay-qmt853xf -->
**pageRelay** · [`examples/commands/paging/gen/main.go:71-84`](../../examples/commands/paging/gen/main.go#L71-L84)

```go
func pageRelay(m *commandgen.Model) error {
	for _, c := range m.Commands {
		if op := m.Operation(c); op != nil && op.Paging == commandspec.PagingRelay {
			if err := m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay}); err != nil {
				return err
			}
		}
	}
	return errors.Join(
		m.Page(m.Field("products"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250}),
		// A zero PagingSpec turns paging off: one request, as the server answers.
		m.Page(m.Field("featuredProducts"), commandspec.PagingSpec{}),
	)
}
```
<!-- /ds:block hash=d4cef5 -->

A style alone (`{Style: commandspec.PagingRelay}`) finds the parts by that style's names, listed under [Styles](#styles), and fails generation when the answer does not have the whole shape. Calling `m.Page` again on a command replaces its paging.

### Try it

`--limit 3` prints the first three items and asks for no more. Without `--all` or `--limit`, one request prints the answer as sent, `pageInfo` included, so you can carry on from `endCursor` with `--after`:

```console
$ ./shop product list --limit 3
{"id":"p1","priceCents":525,"title":"Widget 1"}
{"id":"p2","priceCents":550,"title":"Widget 2"}
{"id":"p3","priceCents":575,"title":"Widget 3"}
$ ./shop product list --first 2
{"nodes":[{"id":"p1","priceCents":525,"title":"Widget 1"},{"id":"p2","priceCents":550,"title":"Widget 2"}],"pageInfo":{"endCursor":"p2","hasNextPage":true}}
```

Above `Max`, `--limit` follows pages up to the limit and never asks for more than 250 at once; the server's terminal shows the two requests:

```console
$ ./shop product list --limit 300 | wc -l
     300
```

```
products first=250
products after=p250 first=50
```

`--all` starts where you say: `--after p1150` reads the last 50 of the 1,200 products. The unpaged command has no `--all` and sends one request:

```console
$ ./shop product list --all --after p1150 | wc -l
      50
$ ./shop featured-product list
{"nodes":[{"id":"p1","priceCents":525,"title":"Widget 1"},{"id":"p2","priceCents":550,"title":"Widget 2"},{"id":"p3","priceCents":575,"title":"Widget 3"}],"pageInfo":{"endCursor":null,"hasNextPage":false}}
```

## Step 3 — Page cursor and offset APIs by their style

`customers(limit, after)` answers `{ customers, nextCursor }`; `orders(limit, offset)` answers a plain list. Both use the default names of their style, so the style alone is enough:

<!-- ds:block id=paging-style-nes99xmm -->
**pageByStyle** · [`examples/commands/paging/gen/main.go:90-95`](../../examples/commands/paging/gen/main.go#L90-L95)

```go
func pageByStyle(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("customers"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("orders"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
	)
}
```
<!-- /ds:block hash=a3977d -->

Cursor paging ends when the answer has no next cursor (an empty page with a new one goes on); offset paging ends on a page shorter than asked for. The server's answer decides: a hook that drops rows ends nothing.

### Try it

The API's own position flags work with `--all`: it starts there. For `customer list`, the API's page-size argument is called `limit`, so `--limit` is that argument and also the stop ([below](#arguments-named-like-the-runners-flags)):

```console
$ ./shop customer list --all --after c100 --limit 100 | head -2
{"email":"customer101@example.com","id":"c101"}
{"email":"customer102@example.com","id":"c102"}
$ ./shop order list --all --offset 140
{"id":"o141","number":"#1141","totalCents":6135}
{"id":"o142","number":"#1142","totalCents":6170}
{"id":"o143","number":"#1143","totalCents":6205}
{"id":"o144","number":"#1144","totalCents":6240}
{"id":"o145","number":"#1145","totalCents":6275}
```

```
customers after=c100 limit=100
orders limit=500 offset=140
```

In a pipe, `--all` or `--limit` prints one JSON item per line (NDJSON) as each page arrives (a wrapped or replaced command: at the end); otherwise (a terminal, `-o table`, `-o yaml`, `--jq`) the items print once every page came back, and `--jq` sees the whole list.

## Step 4 — Page numbered pages, from 1 or from 0

`reports(pageNo, pageSize)` answers `{ rows, totalPages }` and counts pages from 1; `logs(page, perPage)` answers `{ entries, hasMore }` and counts from 0. The page style is never recognised from a schema, so the hook names every part: the argument that takes the page number (`Page`), the page size (`Limit`), where the answer says the pages end (`TotalPages` or `HasNext`, jq paths) and the items (`Items`). `Start` is the first page's number; it is a pointer, so `commandspec.Ptr(0)` can say 0:

<!-- ds:block id=paging-number-23w6ue98 -->
**pageByNumber** · [`examples/commands/paging/gen/main.go:102-113`](../../examples/commands/paging/gen/main.go#L102-L113)

```go
func pageByNumber(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("reports"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize",
			TotalPages: ".totalPages", Items: ".rows",
		}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "page", Limit: "perPage",
			HasNext: ".hasMore", Items: ".entries", Start: commandspec.Ptr(0),
		}),
	)
}
```
<!-- /ds:block hash=db7c61 -->

The run ends on `hasNext` false, on the last page by `totalPages`, or else (none named, or null) on a short page (with `Limit` named).

### Try it

```console
$ ./shop report list --all --page-size 10 | wc -l
      23
$ ./shop log list --all --per-page 5 -o table | head -4
ID   LINE
l1   job 1 finished
l2   job 2 finished
l3   job 3 finished
```

```
reports pageNo=1 pageSize=10
reports pageNo=2 pageSize=10
reports pageNo=3 pageSize=10
logs page=0 perPage=5
logs page=1 perPage=5
logs page=2 perPage=5
logs page=3 perPage=5
```

A run of numbered pages keeps one page size, since where page N starts depends on it: `./shop log list --limit 7 --per-page 5` asks for pages 0 and 1 of 5 and prints 7. `--page-no 2` starts at the page 2 it gives alone: without `--page-size`, in the API's own size.

## Step 5 — Page an API with its own names

`events(maxResults, nextToken)` answers `{ items, nextToken }`. Naming any part of a `PagingSpec` (`Limit`, `Cursor`, `Offset`, `Page`, `Next`, `HasNext`, `TotalPages`, `Items`) states them all, and nothing is looked up by name. For `reviews(pageSize, pageToken)`, answering `{ reviews, nextPageToken }`, the hook instead adds the API's names to the cursor style's lists in `m.Paging`, so the style alone finds them, here and on any later query with the same names:

<!-- ds:block id=paging-names-8t7365ns -->
**pageOwnNames** · [`examples/commands/paging/gen/main.go:119-130`](../../examples/commands/paging/gen/main.go#L119-L130)

```go
func pageOwnNames(m *commandgen.Model) error {
	m.Paging.Cursor.Limit = append(m.Paging.Cursor.Limit, "pageSize")
	m.Paging.Cursor.Cursor = append(m.Paging.Cursor.Cursor, "pageToken")
	m.Paging.Cursor.Next = append(m.Paging.Cursor.Next, "nextPageToken")
	return errors.Join(
		m.Page(m.Field("events"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken",
			Next: ".nextToken", Items: ".items",
		}),
		m.Page(m.Field("reviews"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
	)
}
```
<!-- /ds:block hash=42573c -->

`Next`, `HasNext`, `TotalPages` and `Items` are jq paths into the answer; a nested path (`.meta.totalPages`) is selected in the document for you, and one the document cannot select (a misspelt field, a field a filter dropped) fails generation. Beside the items the document selects the page's scalars and its single objects' scalars (`page { total limit offset }`), so a total is in the answer; another list of the page is not asked for.

### Try it

```console
$ ./shop event list --all --max-results 20 | wc -l
      41
$ ./shop review list --all --page-size 5 -o table | head -3
ID    STARS
rv1   2
rv2   3
```

```
events maxResults=20
events maxResults=20 nextToken=e20
events maxResults=20 nextToken=e40
reviews pageSize=5
reviews pageSize=5 pageToken=rv5
reviews pageSize=5 pageToken=rv10
```

## Step 6 — Set the page size and the stop of --all

`m.Paging.PageSize` is the page size `--all` asks for when nobody gives one (default 100); a command's `Max` caps it, and the API's own page-size flag replaces it; below 1 is exit 2. `m.Paging.MaxItems` is the most items a run without `--limit` collects (default 10000); a larger `--limit` raises it. The shop asks for 500 a page and stops at 1,000:

<!-- ds:block id=paging-app-jg6ndhha -->
**app** · [`examples/commands/paging/gen/main.go:57-65`](../../examples/commands/paging/gen/main.go#L57-L65)

```go
func app(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "shop", Summary: "Products, orders and reports of the widgets shop"}
	m.Paging.PageSize = 500
	m.Paging.MaxItems = 1000
	return errors.Join(
		m.Rename("reports", "report list"), m.Rename("logs", "log list"),
		m.Rename("events", "event list"), m.Rename("reviews", "review list"),
	)
}
```
<!-- /ds:block hash=d9cb48 -->

### Try it

The shop has 1,200 products; `--all` reads four pages of 250 (500 capped by `Max`) and stops. More follow, so the run ends with `paging_capped`, exit 11, after the items print (1000 means at least 1000); `--limit 1200` reads them all:

```console
$ ./shop product list --all | wc -l
{"code":"paging_capped","message":"product list: stopped at 1000 items, the most one run collects, and more items follow; pass --limit N to read up to N items","exit":11}
    1000
$ ./shop product list --limit 1200 | wc -l
    1200
```

```
products first=250
products after=p250 first=250
products after=p500 first=250
products after=p750 first=250
```

The other lists are shorter than 500: `--all` reads each in one request unless you pass the API's page-size flag.

## Step 7 — See the safety stops

The fake server misbehaves on two queries: `activity` gives page 1's next cursor again on page 2, and on `invoices` page 2 one invoice could not be read, so that page has data and an error. Both are paged at 10 a page:

<!-- ds:block id=paging-faulty-w782wwug -->
**pageFaulty** · [`examples/commands/paging/gen/main.go:136-141`](../../examples/commands/paging/gen/main.go#L136-L141)

```go
func pageFaulty(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("activity"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Max: 10}),
		m.Page(m.Field("invoices"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Max: 10}),
	)
}
```
<!-- /ds:block hash=c8b100 -->

### Try it

A repeated next cursor ends the run with `paging_loop`, exit 11, after the items read print; `paging_cut` ends it when a page claims more but is empty, null or without a next cursor, gives fewer total pages than before, or leaves its end marker null and nothing else (a cursor, a full page) tells, or when 100 pages in a row give no item; reaching `MaxItems` is `paging_capped` ([Step 6](#step-6--set-the-page-size-and-the-stop-of---all)):

```console
$ ./shop activity list --all | wc -l
{"code":"paging_loop","message":"activity list: page 2 gave a next cursor the server already gave; stopped after 20 items instead of reading the same pages again","exit":11}
      20
```

Items not a list, a non-boolean `HasNext`, a fractional `TotalPages`: exit 1. `c.CallAll` reports a cut in `Result.Partial()`.

A page with data and errors keeps its items; the run reads on and ends with exit 11 (the server's code, else `partial`):

```console
$ ./shop invoice list --all > invoices.ndjson; echo "exit $?"
{"code":"INVOICE_UNREADABLE","message":"invoice (not shown) could not be read","exit":11}
exit 11
$ sed -n 11,13p invoices.ndjson
{"id":"inv11","number":"INV-0011"}
{"id":"inv12","number":null}
{"id":"inv13","number":"INV-0013"}
```

An error with no data on any page fails the run with that error's exit code. The exit codes are listed in [agents: exit codes](agents.md#exit-codes).

## The summary

`Generate` returns a `Summary` (`Summary.Text()` for a terminal, JSON tags for tools): the paged commands and their style; the commands left unpaged (queries answering a list, a connection, a recognised page shape, or an object holding a list with a whole-number argument); hints a hook could act on (the style is also on `Operation.Paging`); and notes about names. All parts: the [generator reference](generator.md#the-summary).

## Styles

| Style | Arguments (default names in `m.Paging`) | Answer | Ends when |
|---|---|---|---|
| `relay` | `Relay.First`, `Relay.After` (`first`, `after`) | `pageInfo { hasNextPage endCursor }` and a list in `nodes` or `edges.node` | `hasNextPage` is false |
| `cursor` | one of `Cursor.Limit` (`limit`, `first`), one of `Cursor.Cursor` (`after`, `before`, `cursor`) | an object with one list and a scalar `next` or `nextCursor` | no next cursor |
| `offset` | one of `Offset.Limit` (`limit`), one of `Offset.Offset` (`offset`, `skip`) | a list, or an object with one | a page shorter than asked |
| `page` | `Page` (the page number) and optionally `Limit` (the page size), named by the hook | the items, plus `HasNext` or `TotalPages` | `HasNext` false, the last page by `TotalPages`, else a short page |

Argument names may be input-object fields (`pagination.limit`). An argument name alone never makes a shape (`topProducts(first: Int)`): each style needs its arguments and its answer. An answer with two lists (`warnings` or texts beside the items, or inside an object) does not say which holds the items: a style alone fails generation, and the hint lists them. Name `Items`.

## How the flags combine

| Flags | Requests |
|---|---|
| none | one, with the server's defaults; the answer printed as sent |
| `--limit N` | as `--all --limit N`; no page asks for more than N |
| `--all` | every page, `PageSize` a page (capped by `Max`), until the end, or `MaxItems` with exit 11 if more follow (one more request may ask) |
| `--all --limit N` | every page until N items, above `MaxItems` too |
| the API's position (`--after`, `--offset`, `--page-no`), or its default | the run starts there; past the first page number, in the API's own page size |
| the API's page size (`--first`, `--page-size`) | the run asks for that size (capped by `Max`) |
| `--select` | the fields of one item; those the paging reads (`.nodes[-1].id`) must stay, else exit 2 |

## Arguments named like the runner's flags

The API's own arguments keep their flag names; the runner's becomes `--cli-<name>` where needed (a `searchProducts(limit: Int)` price cap keeps `--limit`, and the runner's stop is `--cli-limit`), as in [translation flags](flags.md#the-apis-own-arguments-keep-their-names). When a paged command's page-size argument's flag is `--limit` (`customer list`, `order list`), `--limit` is that argument, the page size and the stop; help, `describe` and `llms.txt` say so with its name, default and text.

## Pitfalls

- **Without `--all` or `--limit`, the output is the server's page** (`{"nodes":[...],"pageInfo":{...}}`), not items: pass `--limit N`, `--all` or `--jq '.nodes[]'`.
- **A style alone needs the whole shape:** paging an offset list as Relay fails generation:

  ```
  commandgen: hook: Edit orders: Page order list: orders does not have the relay shape (arguments first and after, an answer with pageInfo { hasNextPage endCursor } and a list in nodes or edges.node); name its parts (Limit, Cursor, Next, HasNext, Items)
  ```

- **The page style must know its end.** Name `HasNext`, `TotalPages` or `Limit`, or generation fails: `Page reports: style page needs HasNext, TotalPages or Limit (a short page ends it) to know where the pages end`.
- **An API counting pages from 0 needs `Start: commandspec.Ptr(0)`;** left nil, page 0 is skipped.
- **A server that sends fewer items than asked, without saying so, ends offset paging early** (and page with only `Limit`): one that answers at most 50 when asked for 500 looks finished after one page. Set `Max`.
- **One `--limit` can be two things.** On `customer list`, `--limit 100` reads one page of 100. A size in an input object's JSON (`--page-json '{"limit":20}'`) or from `Ctx.CallAll` stays the page size; `--limit` is then only the stop.
- **Hooks run in order:** names added to `m.Paging` help only later `m.Page` calls.
- **A failing page in a pipe leaves earlier pages printed.** Check the exit code; collected output prints only whole.

## Where it is tested

- This guide: [`examples/commands/paging/e2e_test.go`](../../examples/commands/paging/e2e_test.go) runs every command above against the fake server and checks output, stderr, exit and requests; [`gen/main_test.go`](../../examples/commands/paging/gen/main_test.go) pins the summary and the two generation errors.
- Generator goldens for the synthetic catalog schema, with and without paging: [`testdata/catalog`](../../gqlkit/pkg/commandgen/testdata/catalog), built by [`fixtures_test.go`](../../gqlkit/pkg/commandgen/fixtures_test.go).
- The catalog app against an in-process server (every style, API arguments keeping their names, the stops, an error on page 3): [`catalog_e2e_test.go`](../../gqlkit-commands/catalog_e2e_test.go).
- Every style with every mix of page size, position, `--all`, `--limit`, server maximum and output: [`matrix_paging_test.go`](../../gqlkit-commands/matrix_paging_test.go).
- Flags only where they fit: [`flags_fit_test.go`](../../gqlkit-commands/flags_fit_test.go); the never-breaks gate: [`robust_test.go`](../../gqlkit-commands/robust_test.go).

## Related

- [Generator reference: paging](generator.md#paging): every `Paging` and `PagingSpec` field.
- [Agents: output is stable JSON](agents.md#output-is-stable-json): NDJSON in a pipe, and the exit codes.
- [Getting started](getting-started.md): the first command line from a schema.
- [Regressions](../../gqlkit-commands/REGRESSIONS.md#regressions): every paging bug and the test that keeps it fixed.
