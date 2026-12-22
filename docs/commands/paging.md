# Paging

How a generated command reads a long list. Nothing is paged unless a hook pages it with `m.Page`: with no hook, no command gets `--limit` or `--all`, and each sends one request with the arguments given and prints what the server answered.

- [The summary](#the-summary)
- [Switching paging on](#switching-paging-on)
- [Styles](#styles)
- [A Relay API like many e-commerce platforms](#a-relay-api-like-many-e-commerce-platforms)
- [APIs that follow no common pattern](#apis-that-follow-no-common-pattern)
- [Arguments named like the runner's flags](#arguments-named-like-the-runners-flags)
- [Safety](#safety)
- [Where it is tested](#where-it-is-tested)

An argument name alone never makes a shape: `searchProducts(limit: Int)` (a price cap) or `topProducts(first: Int)` have none, since each [style](#styles) needs its arguments and answer together, and `m.Page` with a style alone fails on them.

## The summary

`gen/main.go` prints the summary `Generate` returns (`Summary.Text()`), so a forgotten list shows at once. With a `Filter` keeping `products`, `customers`, `tags`, `topProducts` and `deleteProduct`, and only `products` paged:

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

"Not paged" lists queries that answer a list, a connection, a recognised page shape, or an object holding a list with a whole-number argument. The parts are in the [generator reference](generator.md#the-summary); each operation's paging hint is also on `Operation.Paging`.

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

A style alone fails generation when the field does not have that whole shape. Naming any part (`Limit`, `Cursor`, `Offset`, `Page`, `Next`, `HasNext`, `TotalPages`, `Items`) states them all instead ([own names](#apis-that-follow-no-common-pattern)). A zero `PagingSpec` turns paging off.

To page every query whose whole shape matches Relay:

```go
for _, c := range m.Commands {
	if op := m.Operation(c); op != nil && op.Paging == commandspec.PagingRelay {
		if err := m.Page(c, commandspec.PagingSpec{Style: op.Paging}); err != nil {
			return err
		}
	}
}
```

On a paged command `--all` follows every page and `--limit N` stops after N items. Without `--all`, `--limit N` asks for N items in one request (above `Max`, it follows pages up to N). Without either, one request is sent with the server's defaults. The API's own position and page-size flags (`--offset 20`, `--after CURSOR`) work with both: `--all` starts there.

## Styles

| Style | Arguments | Answer | Ends when |
|---|---|---|---|
| `relay` | `m.Paging.Relay.First`, `.After` (`first`, `after`) | `pageInfo { hasNextPage endCursor }` and a list in `nodes` or `edges.node` | `hasNextPage` is false |
| `cursor` | one of `m.Paging.Cursor.Limit` (`limit`, `first`), one of `.Cursor` (`after`, `before`, `cursor`) | an object with a list and a scalar `next` or `nextCursor` | no next cursor |
| `offset` | one of `m.Paging.Offset.Limit` (`limit`), one of `.Offset` (`offset`, `skip`) | a list, or an object with one | a page shorter than asked |
| `page` | `Page` (the page number) and optionally `Limit` (the page size), named by the hook | `items`, plus `hasNext` or `totalPages` | `hasNext` false, the last page by `totalPages`, else a short page |

Argument names may be input-object fields (`pagination.limit`). `page` is never recognised: the hook names it in full; `Start` is the first page's number (default 1; `commandspec.Ptr(0)` for an API that counts from 0). A hook may change the names in `m.Paging` before calling `m.Page`.

## A Relay API like many e-commerce platforms

A shop API answers products in Relay connections and takes at most 250 a page:

```graphql
type Query {
  products("Items a page, 250 at most." first: Int, "Read after this cursor." after: String, query: String): ProductConnection!
}
type ProductConnection { nodes: [Product!]! edges: [ProductEdge!]! pageInfo: PageInfo! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
```

With no hook, `catalog product list` has only the API's `--first`, `--after` and `--query`. With `m.Page(m.Field("products"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 250})`:

- `catalog product list --limit 50` sends `first: 50` once;
- `catalog product list --all` sends `first: 250` (the page size, capped by `Max`), then `first: 250, after: "<endCursor>"`, until `hasNextPage` is false;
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

## Arguments named like the runner's flags

The API's own arguments keep their flag names; the runner's flag of that name becomes `--cli-<name>` where it needs one (`catalog product search --limit 1500` sends the price cap; `catalog refund approve r1 --yes --cli-yes`). The rule is in [translation flags](generator.md#translation-flags). When a paged command's page-size argument's flag is `--limit`, `--limit` is that argument: one flag, which sets the page size and the stop.

## Safety

- `--all` stops at `m.Paging.MaxItems` (default 10000) with a note on stderr and exit 0; `--limit` sets a lower stop.
- A next cursor the server already gave stops the run with code `paging_loop` and exit 1. Offset and page styles end on a short page, `hasNext` or `totalPages`, else at `MaxItems`.
- A paging path the document does not select (a misspelt `HasNext`, a field a filter dropped) fails generation.
- A page with data and errors keeps its items; the run goes on and ends with exit 11 (`partial`).
- An error with no data on any page fails the run with that error's exit code. Collected output (a table, YAML, JSON on a terminal or with `m.Output.ListStream` off) prints only when every page came back. Streamed output (NDJSON in a pipe, the default) prints items as they arrive, so the pages before the failure are already out; the exit code says the run failed.

## Where it is tested

- Generator goldens for the synthetic catalog schema, with and without paging: [`testdata/catalog`](../../gqlkit/pkg/commandgen/testdata/catalog), built by [`fixtures_test.go`](../../gqlkit/pkg/commandgen/fixtures_test.go).
- The catalog app against an in-process server (every style, API arguments keeping their names, the stops, an error on page 3): [`catalog_e2e_test.go`](../../gqlkit-commands/catalog_e2e_test.go).
- Every style with every mix of page size, position, `--all`, `--limit`, server maximum and output: [`matrix_paging_test.go`](../../gqlkit-commands/matrix_paging_test.go).
- Flags only where they fit: [`flags_fit_test.go`](../../gqlkit-commands/flags_fit_test.go); the never-breaks gate: [`robust_test.go`](../../gqlkit-commands/robust_test.go).
