# Paging

How a generated command reads a long list: nothing is paged unless a hook says so, the generator's summary shows what it saw, and `--limit` and `--all` appear only on paged commands.

- [The rule: no assumptions](#the-rule-no-assumptions)
- [The summary](#the-summary)
- [Switching paging on](#switching-paging-on)
- [Styles](#styles)
- [A Relay API like many e-commerce platforms](#a-relay-api-like-many-e-commerce-platforms)
- [APIs that follow no common pattern](#apis-that-follow-no-common-pattern)
- [A shape that is not paged](#a-shape-that-is-not-paged)
- [Arguments named like the runner's flags](#arguments-named-like-the-runners-flags)
- [Safety](#safety)
- [Where it is tested](#where-it-is-tested)

## The rule: no assumptions

The generator never switches paging on by itself. A command is paged only when a hook pages it with `m.Page`. With no hook, no command gets `--limit` or `--all`, and each sends one request with exactly the arguments the user gave and prints what the server answered.

The same rule holds everywhere else: an argument is secret only when a hook sets `Secret`, a command asks for confirmation only when a hook gives it a `Confirm`, an argument is filled by the app only through `m.Fill`, and a custom scalar is a string flag unless `Config.Scalars` names its kind. Nothing is read from a name. What the generator recognises comes back as a hint in its summary.

An argument name alone never makes a shape. `searchProducts(limit: Int)` (a price cap), `rateLimit(limit: Int)` or `topProducts(first: Int)` (how many best sellers) have no paging shape: each style needs its whole shape, arguments and answer together (below), and `m.Page` with a style alone fails on them.

## The summary

`Generate` returns a summary of which commands are paged and in which style, which list-like commands are left unpaged, and hints for what a hook could switch on; `gen/main.go` prints it with `Summary.Text()`. A wrong guess or a forgotten list shows at once. With a `Filter` keeping `products`, `customers`, `tags`, `topProducts` and `deleteProduct`, and only `products` paged:

```
$ go run ./gen
paged:
  product list (products): relay
not paged (fetched once, as the server answers):
  customer list (customers)
  tag list (tags)
  top-product list (topProducts)
hints (nothing changed; a hook can switch these on):
  customer list: customers looks like cursor paging; page it in a hook: m.Page(m.Field("customers"), commandspec.PagingSpec{Style: "cursor"})
  product delete: deleteProduct looks destructive; ask before it runs in a hook: c.Confirm = &commandspec.Confirm{}
notes:
  command customer list: --limit is the API's argument limit, sent as given; the runner adds no --limit here (where it needs one, it is --cli-limit)
```

The `Summary` struct has the same parts (`Paged`, `Unpaged`, `Hints`, `Notes`) and marshals to JSON. Hint kinds: `paging`, `table` (a connection whose items could be tabled with `Output.From`), `confirm`, `secret`, `scalar`. "Not paged" lists queries that answer a list, a connection, a recognised page shape, or an object holding a list with a whole-number argument (it may be a page in a shape the generator does not know). Each operation's hint is also on `Operation.Paging`, for filters and hooks.

## Switching paging on

With a style alone, the parts are found by that style's names in `m.Paging` (defaults below); `Max` caps the page size the runner asks for:

```go
commandgen.Hook(func(m *commandgen.Model) error {
	for field, p := range map[string]commandspec.PagingSpec{
		"products":  {Style: commandspec.PagingRelay, Max: 250},
		"customers": {Style: commandspec.PagingCursor},
		"orders":    {Style: commandspec.PagingOffset},
	} {
		if err := m.Edit(field, func(c *commandspec.Command) error { return m.Page(c, p) }); err != nil {
			return err
		}
	}
	return nil
})
```

A style alone fails generation when the field does not have that whole shape, naming what is missing. Naming any part (`Limit`, `Cursor`, `Offset`, `Page`, `Next`, `HasNext`, `TotalPages`, `Items`) states them all instead, for APIs with their own names (below). A zero `PagingSpec` turns paging off again.

To page every query whose whole shape matches a style, loop over the hints:

```go
for _, c := range m.Commands {
	if op := m.Operation(c); op != nil && op.Paging == commandspec.PagingRelay {
		if err := m.Page(c, commandspec.PagingSpec{Style: op.Paging}); err != nil {
			return err
		}
	}
}
```

On a paged command `--all` follows every page and `--limit N` stops after N items. Without `--all`, `--limit N` asks the server for N items in one request (above the style's `Max`, the runner follows pages up to N). Without either, one request is sent with the server's defaults and the answer is printed as it came. The API's own position and page-size flags (`--offset 20`, `--page 3 --per-page 50`, `--after CURSOR`) work with both: `--all` starts there and reads pages of that size.

## Styles

| Style | Arguments | Answer | Ends when |
|---|---|---|---|
| `relay` | `m.Paging.Relay.First`, `.After` (`first`, `after`) | `pageInfo { hasNextPage endCursor }` and a list in `nodes` or `edges.node` | `hasNextPage` is false |
| `cursor` | one of `m.Paging.Cursor.Limit` (`limit`, `first`), one of `.Cursor` (`after`, `before`, `cursor`) | an object with a list and a scalar `next` or `nextCursor` | no next cursor |
| `offset` | one of `m.Paging.Offset.Limit` (`limit`), one of `.Offset` (`offset`, `skip`) | a list, or an object with one | a page shorter than asked |
| `page` | `Page` (the page number) and optionally `Limit` (the page size), named by the hook | `items`, plus `hasNext` or `totalPages` | `hasNext` false, the last page by `totalPages`, else a short page |

Argument names may be fields of an input object (`pagination.limit`). `page` is never recognised from a schema: the hook names it in full; `Start` is the first page's number (default 1; `Start: commandspec.Ptr(0)` for an API that counts from 0). A hook may change the names in `m.Paging` before it calls `m.Page`.

## A Relay API like many e-commerce platforms

A shop API answers products in Relay connections and takes at most 250 a page:

```graphql
type Query {
  products("Items a page, 250 at most." first: Int, "Read after this cursor." after: String, query: String): ProductConnection!
}
type ProductConnection { nodes: [Product!]! edges: [ProductEdge!]! pageInfo: PageInfo! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
```

With no hook, `catalog product list` has `--first`, `--after` and `--query` (the API's own) and no `--limit` or `--all`; the summary hints `products looks like relay paging`. With `m.Page(m.Field("products"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250})`:

- `catalog product list --limit 50` sends `first: 50` once;
- `catalog product list --all` sends `first: 250` (the page size, capped by `max`), then `first: 250, after: "<endCursor>"`, until `hasNextPage` is false, and prints every product (one JSON line each in a pipe);
- `catalog product list --limit 300` sends `first: 250`, then `first: 50` after the first page's cursor.

## APIs that follow no common pattern

A page-number API answering `{ rows, totalPages }`:

```go
m.Page(m.Field("reports"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows"})
```

The same with a `hasMore` flag: `{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: ".hasMore", Items: ".entries"}`.

A token API (`maxResults`, `nextToken`, answering `{ items, nextToken }`) is the cursor style with its names:

```go
m.Page(m.Field("events"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: ".nextToken", Items: ".items"})
```

`Next`, `HasNext`, `TotalPages` and `Items` are jq paths into the answer; a nested path (`.pageInfo.hasNextPage`, `.meta.totalPages`) is selected in the document for you.

## A shape that is not paged

Some fields have a paging shape but are not paged in practice (a short fixed list behind a connection). Leave them out of the hook that pages (a loop over the hints can skip them by name), and they stay one request.

## Arguments named like the runner's flags

The API's own arguments always keep their flag names. When an operation has an argument whose flag would be `--limit`, `--all`, `--yes`, `--json`, `--select`, `--jq`, `--dry-run`, `--output`, `--show-secrets` or `--no-headers`:

- the flag keeps the API's meaning and help text, and its value is sent as given (`catalog product search --limit 1500` sends `limit: 1500`, the price cap);
- the runner adds no flag of that name to that command; where it still needs one (output, a confirmation) it is `--cli-<name>`: `catalog document render --output html --cli-output yaml`, `catalog refund approve r1 --yes --cli-yes`;
- the summary has a note naming the command and the flag, and `llms.txt` says it under the command.

When a command is paged and its page-size argument's flag is literally `--limit`, `--limit` is that argument: one flag, which sets the page size and the stop. `--help` is cobra's: an argument named `help` is `--arg-help`. The prefix is `Options.ClashPrefix` (default `cli-`).

## Safety

- `--all` stops at `m.Paging.MaxItems` (default 10000) with a note on stderr and exit 0; `--limit` sets a lower stop.
- A server that gives a next cursor it already gave is stopped with `{"code":"paging_loop",...}` and exit 1, never an endless loop. Offset and page styles move on by themselves and end on a short page, `hasNext` or `totalPages`, else at `maxItems`.
- A paging path the document does not select (a misspelt `HasNext`, a field a filter dropped) fails generation.
- A page with data and errors keeps its items; the run goes on and ends with exit 11 (`partial`).
- An error with no data on any page fails the run with that error's exit code. Collected output (a table, YAML, or JSON on a terminal or with `m.Output.ListStream` off) is printed only when every page came back, so a failed run prints nothing on stdout. Streamed output (JSON in a pipe with `m.Output.ListStream`, the default) prints each item as it arrives: the items of the pages before the failure are already out, and the exit code says the run failed.

## Where it is tested

- Generator goldens (`llms.txt` and the summary) for the synthetic catalog schema with no hook and with its paging stated: [`gqlkit/pkg/commandgen/testdata/catalog`](../../gqlkit/pkg/commandgen/testdata/catalog) and `catalog-bare`, built by [`fixtures_test.go`](../../gqlkit/pkg/commandgen/fixtures_test.go).
- The built test app against a GraphQL server in the test process: [`gqlkit-commands/catalog_e2e_test.go`](../../gqlkit-commands/catalog_e2e_test.go) (no hook pages nothing; every style followed; API arguments keep their names; maxItems, a repeated cursor, an error on page 3).
- Each runner flag only where it fits, renamed or off by the app, and help goldens: [`gqlkit-commands/flags_fit_test.go`](../../gqlkit-commands/flags_fit_test.go).
- Every style with every mix of page size, position, `--all`, `--limit`, server maximum and output, against a model of the API: [`gqlkit-commands/matrix_paging_test.go`](../../gqlkit-commands/matrix_paging_test.go).
- The never-breaks gate over a schema corpus and random schemas: [`gqlkit-commands/robust_test.go`](../../gqlkit-commands/robust_test.go).
