# Paging

How a generated command reads a long list: nothing is paged unless the config says so, the generator's summary shows what it saw, and `--limit` and `--all` appear only on paged commands.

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

The generator never switches paging on by itself. A command is paged only when the config says so: `commands.<field>.paging` for one command, or `paging.styles` for every query whose shape matches. With no config, no command gets `--limit` or `--all`, and each sends one request with exactly the arguments the user gave and prints what the server answered.

The same rule holds everywhere else: an argument is secret only when the config marks it (`secrets.args`, `commands.<f>.args.<a>.secret`), a command asks for confirmation only when the config gives it a `confirm`, and a custom scalar is a string flag unless `schema.scalars` names its kind. Nothing is read from a name. What the generator recognises comes back as a hint in its summary.

An argument name alone never makes a command paged. `searchProducts(limit: Int)` (a price cap), `rateLimit(limit: Int)` or `topProducts(first: Int)` (how many best sellers) stay as they are even when the config switches a style on for every query: each style needs its whole shape, arguments and answer together (below).

## The summary

Every `gqlkit generate-commands` run prints, on stderr, which commands are paged and in which style, which list-like commands are left unpaged, and hints for what the config could switch on. A wrong guess or a forgotten list shows at once:

With `"operations": { "include": ["products", "customers", "tags", "topProducts", "deleteProduct"] }` and only `products` paged:

```
$ gqlkit generate-commands -o gen
note: command customer list: --limit is the API's argument limit, sent as given; the runner adds no --limit here (where it needs one, it is --cli-limit)
paged:
  product list (products): relay, from commands.<field>.paging
not paged (fetched once, as the server answers):
  customer list (customers)
  tag list (tags)
  top-product list (topProducts)
hints (nothing changed; add to the config to switch on):
  customer list: customers looks like cursor paging; add "commands": { "customers": { "paging": { "style": "cursor" } } } to page it
  product delete: deleteProduct looks destructive; add "commands": { "deleteProduct": { "confirm": {} } } to ask before it runs
wrote gen/commands.gen.json
wrote gen/llms.txt
```

`--summary` prints the same as JSON on stdout and writes nothing: `{"paged":[{command, field, style, from}], "unpaged":[{command, field}], "hints":[{kind, command, field, text}], "notes":[...]}`. Hint kinds: `paging`, `table` (a connection whose items could be tabled with `output.from`), `confirm`, `secret`, `scalar`. "Not paged" lists queries that answer a list, a connection, a recognised page shape, or an object holding a list with a whole-number argument (it may be a page in a shape the generator does not know).

## Switching paging on

With a style alone, the parts are found by that style's names in the `paging` section (defaults below); `max` caps the page size the runner asks for:

```jsonc
"commands": {
  "products": { "paging": { "style": "relay", "max": 250 } },
  "customers": { "paging": { "style": "cursor" } },
  "orders": { "paging": { "style": "offset" } }
}
```

A style alone fails generation when the field does not have that whole shape, naming what is missing. Naming any part (`limit`, `cursor`, `offset`, `page`, `next`, `hasNext`, `totalPages`, `items`) states them all instead, for APIs with their own names (next section). `"paging": false` turns paging off for one command.

`"paging": { "styles": ["relay"] }` switches a style on for every query of that shape; the summary then says `from paging.styles`. It is off (`[]`) by default.

On a paged command `--all` follows every page and `--limit N` stops after N items. Without `--all`, `--limit N` asks the server for N items in one request (above the style's `max`, the runner follows pages up to N). Without either, one request is sent with the server's defaults and the answer is printed as it came.

## Styles

| Style | Arguments | Answer | Ends when |
|---|---|---|---|
| `relay` | `paging.relay.first`, `paging.relay.after` (`first`, `after`) | `pageInfo { hasNextPage endCursor }` and a list in `nodes` or `edges.node` | `hasNextPage` is false |
| `cursor` | one of `paging.cursor.limit` (`limit`, `first`), one of `paging.cursor.cursor` (`after`, `before`, `cursor`) | an object with a list and a scalar `next` or `nextCursor` | no next cursor |
| `offset` | one of `paging.offset.limit` (`limit`), one of `paging.offset.offset` (`offset`, `skip`) | a list, or an object with one | a page shorter than asked |
| `page` | `page` (the page number) and optionally `limit` (the page size), named by the config | `items`, plus `hasNext` or `totalPages` | `hasNext` false, the last page by `totalPages`, else a short page |

Argument names may be fields of an input object (`pagination.limit`). `page` is never recognised from a schema: the config names it in full; `start` is the first page's number (default 1).

## A Relay API like many e-commerce platforms

A shop API answers products in Relay connections and takes at most 250 a page:

```graphql
type Query {
  products("Items a page, 250 at most." first: Int, "Read after this cursor." after: String, query: String): ProductConnection!
}
type ProductConnection { nodes: [Product!]! edges: [ProductEdge!]! pageInfo: PageInfo! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
```

With no config, `catalog product list` has `--first`, `--after` and `--query` (the API's own) and no `--limit` or `--all`; the summary hints `products looks like relay paging`. With `"products": { "paging": { "style": "relay", "max": 250 } }`:

- `catalog product list --limit 50` sends `first: 50` once;
- `catalog product list --all` sends `first: 250` (the page size, capped by `max`), then `first: 250, after: "<endCursor>"`, until `hasNextPage` is false, and prints every product (one JSON line each in a pipe);
- `catalog product list --limit 300` sends `first: 250`, then `first: 50` after the first page's cursor.

## APIs that follow no common pattern

A page-number API answering `{ rows, totalPages }`:

```jsonc
"reports": { "name": "report list", "paging": { "style": "page", "page": "pageNo", "limit": "pageSize", "totalPages": ".totalPages", "items": ".rows" } }
```

The same with a `hasMore` flag: `{ "style": "page", "page": "page", "limit": "perPage", "hasNext": ".hasMore", "items": ".entries" }`.

A token API (`maxResults`, `nextToken`, answering `{ items, nextToken }`) is the cursor style with its names:

```jsonc
"events": { "name": "event list", "paging": { "style": "cursor", "limit": "maxResults", "cursor": "nextToken", "next": ".nextToken", "items": ".items" } }
```

`next`, `hasNext`, `totalPages` and `items` are jq paths into the answer; a nested path (`.pageInfo.hasNextPage`, `.meta.totalPages`) is selected in the document for you.

## A shape that is not paged

Some fields have a paging shape but are not paged in practice (a short fixed list behind a connection). `"featuredProducts": { "paging": false }` keeps it one request, also when `paging.styles` switches relay on for every query.

## Arguments named like the runner's flags

The API's own arguments always keep their flag names. When an operation has an argument whose flag would be `--limit`, `--all`, `--yes`, `--json`, `--select`, `--jq`, `--dry-run`, `--output`, `--show-secrets` or `--no-headers`:

- the flag keeps the API's meaning and help text, and its value is sent as given (`catalog product search --limit 1500` sends `limit: 1500`, the price cap);
- the runner adds no flag of that name to that command; where it still needs one (output, a confirmation) it is `--cli-<name>`: `catalog document render --output html --cli-output yaml`, `catalog refund approve r1 --yes --cli-yes`;
- `generate-commands` prints a note naming the command and the flag, and `llms.txt` says it under the command.

When a command is paged and its page-size argument's flag is literally `--limit`, `--limit` is that argument: one flag, which sets the page size and the stop. `--help` is cobra's: an argument named `help` is `--arg-help`. The prefix is `Options.ClashPrefix` (default `cli-`).

## Safety

- `--all` stops at `paging.maxItems` (default 10000) with a note on stderr and exit 0; `--limit` sets a lower stop.
- A server that gives a next cursor it already gave is stopped with `{"code":"paging_loop",...}` and exit 1, never an endless loop. Offset and page styles move on by themselves and end on a short page, `hasNext` or `totalPages`, else at `maxItems`.
- An error on any page fails the run with that error's exit code. Collected output (a table, YAML, or JSON on a terminal or with `output.listStream: false`) is printed only when every page came back, so a failed run prints nothing on stdout. Streamed output (JSON in a pipe with `output.listStream`, the default) prints each item as it arrives: the items of the pages before the failure are already out, and the exit code says the run failed.

## Where it is tested

- Generator goldens for the synthetic catalog schema with no config and with its paging stated, including the summary: [`gqlkit/pkg/commandgen/testdata/catalog`](../../gqlkit/pkg/commandgen/testdata/catalog) and `catalog-bare`.
- The built test app against a GraphQL server in the test process: [`gqlkit-commands/catalog_e2e_test.go`](../../gqlkit-commands/catalog_e2e_test.go) (no config pages nothing; every style followed; API arguments keep their names; maxItems, a repeated cursor, an error on page 3).
- Each runner flag only where it fits, renamed or off by the app, and help goldens: [`gqlkit-commands/flags_fit_test.go`](../../gqlkit-commands/flags_fit_test.go).
- The never-breaks gate over a schema corpus and random schemas: [`gqlkit-commands/robust_test.go`](../../gqlkit-commands/robust_test.go).
