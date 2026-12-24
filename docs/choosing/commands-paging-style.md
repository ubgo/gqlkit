# Which paging style for a generated command

A generated command sends one request and prints what the server answered, until a generator hook pages it with `m.Page`. Paging gives the command `--all` (follow every page) and `--limit N` (the first N items, pages followed), and streams one JSON item per line in a pipe. This page helps you decide whether to page a command at all, which of the four styles fits its API, and which settings to state with it.

## Before you start

You have a generator program (`gen/main.go`) as in [Getting started](../commands/getting-started.md). Run it once with no paging hook and read the summary it prints: every query that answers a list, a connection or a recognised page shape is listed under "not paged", and the ones whose shape matches a style get a hint with the `m.Page` call to make ([Paging, Step 1](../commands/paging.md#step-1--generate-and-read-the-summary)). The hint changes nothing by itself: nothing is paged from a name or a shape until your hook says so.

## Page it or not

| The query | Page it? | Why |
| --- | --- | --- |
| Answers a list the server hands out a page at a time, and people need all of it (every order, every log line) | Yes | `--all` follows the pages, `--limit N` gives the first N, NDJSON streams as pages arrive. |
| Answers a short, fixed list (three featured items, the enum of plans) | No, or turn it off with a zero `PagingSpec{}` | One request is the whole answer; `--all` would only add a flag nobody needs. |
| Answers one page and the caller always wants just that page (a dashboard's latest 20) | No | The API's own page-size and position flags already work; the answer prints as sent, `pageInfo` included. |
| Takes a whole-number argument but answers no page shape (`topProducts(first: Int)`) | No | An argument name alone never makes a shape; each style needs its arguments and its answer together. |

## Decision table: which style

| What the API takes and answers | Style | What to state | Guide | Example |
| --- | --- | --- | --- | --- |
| `first`, `after`; answers `pageInfo { hasNextPage endCursor }` and `nodes` or `edges.node` (a Relay connection) | `commandspec.PagingRelay` | Nothing else; `Max` when the server refuses large pages | [Step 2](../commands/paging.md#step-2--page-relay-connections) | `pageRelay` in [`examples/commands/paging/gen/main.go`](../../examples/commands/paging/gen/main.go) |
| A page size (`limit`, `first`) and a cursor (`after`, `before`, `cursor`); answers a list and a scalar `next` or `nextCursor` | `commandspec.PagingCursor` | Nothing else when the names are the defaults | [Step 3](../commands/paging.md#step-3--page-cursor-and-offset-apis-by-their-style) | `pageByStyle` (`customers`) |
| A page size (`limit`) and an offset (`offset`, `skip`); answers a list, or an object holding one | `commandspec.PagingOffset` | `Max` when the server answers fewer items than asked without saying so | [Step 3](../commands/paging.md#step-3--page-cursor-and-offset-apis-by-their-style) | `pageByStyle` (`orders`) |
| A page number (and maybe a page size); answers the items and `hasNext` or `totalPages` | `commandspec.PagingPage` | Always every part: `Page`, `Items`, and `HasNext`, `TotalPages` or `Limit`; `Start: commandspec.Ptr(0)` when pages count from 0 | [Step 4](../commands/paging.md#step-4--page-numbered-pages-from-1-or-from-0) | `pageByNumber` (`reports`, `logs`) |
| One query with its own names (`maxResults`, `nextToken`, `items`) | The style it behaves like, with every part named in the `PagingSpec` | `Limit`, `Cursor`, `Next`, `Items` (naming any part states them all) | [Step 5](../commands/paging.md#step-5--page-an-api-with-its-own-names) | `pageOwnNames` (`events`) |
| Many queries with the same own names (`pageSize`, `pageToken`, `nextPageToken`) | The style alone, after adding the names to `m.Paging.Cursor` (or `Offset`, `Relay`) | The names once, in the same hook before the `m.Page` calls | [Step 5](../commands/paging.md#step-5--page-an-api-with-its-own-names) | `pageOwnNames` (`reviews`) |

The full table of default names and end conditions is in [Paging: styles](../commands/paging.md#styles).

## If X, then Y

- **If the summary hints a style for every list query of an API,** page them in a loop over `m.Commands` with `m.Operation(c).Paging` as the style, as `pageRelay` does, and then turn off the few that should not be paged.
- **If the server refuses pages above a maximum** (250 is common), set `Max` on that command. `--all` and `--limit` never ask for more at once and follow pages to reach a larger limit.
- **If people start mid-list,** you need nothing extra: the API's own position flag (`--after`, `--offset`, `--page-no`) is where `--all` starts. `--page-no 3` starts at the page 3 it gives alone, so the pages keep the API's own size unless its page-size flag is given.
- **If a full run could be huge,** lower `m.Paging.MaxItems` (default 10,000) and raise `m.Paging.PageSize` (default 100, capped by `Max`) so `--all` takes fewer round trips and stops at a sane size ([Step 6](../commands/paging.md#step-6--set-the-page-size-and-the-stop-of---all)).
- **If the API counts pages from 0,** say `Start: commandspec.Ptr(0)`; left nil, the first page asked for is 1 and page 0 is skipped.
- **If the answer's end marker is nested** (`.meta.totalPages`), give the jq path; the generator adds it to the document, and a path the document cannot select fails generation.
- **If the API's page-size argument is called `limit`,** expect one `--limit` that is both the page size and the stop. Any other API argument named like a runner flag (a price cap called `limit`) keeps the name, and the runner's flag on that command becomes `--cli-limit` ([arguments named like the runner's flags](../commands/paging.md#arguments-named-like-the-runners-flags)).

## Pitfalls

- **A style alone needs the whole shape, with one list.** Of an answer with two (`warnings` beside `orders`), name the one that holds the items (`Items`). Paging an offset list as Relay fails generation and names the missing parts; name them in the `PagingSpec` or pick the style the API really has.
- **A style alone fills the operation's own argument before a field of a filter.** Of the arguments with its names whose type can carry the part (a number for a size or an offset, no enum, boolean or list), it takes the one in the fewest objects, whatever the order: `after`, not `filter.after`. Of two as deep in different objects it takes the one beside the page's other part (`page.limit` beside `page.offset`, not `filter.limit`); where that does not choose (`filter.after` and `page.after` with a `first` of the operation's own), generation fails, which names both and the parts to state. Where many queries have them, a name with a dot says which: `m.Paging.Cursor.Cursor = []string{"page.after"}`. Where only a filter has the name, the style takes that field: state the parts, or do not page the command.
- **The page style is never recognised from a schema.** Every part must be named, and generation fails when nothing says where the pages end.
- **A server that silently caps its page ends offset paging early.** A short page reads as the last page; state the cap with `Max`.
- **Stopping at `MaxItems` with more to come is exit 11 (`paging_capped`).** The items read print; a script that must have every item raises `MaxItems` or passes a `--limit` above it.
- **Without `--all` or `--limit` the output is the server's page,** not a list of items; scripts that want items pass `--limit N`, `--all` or `--jq '.nodes[]'`.
- **A failing page in a pipe leaves earlier pages printed,** and a server whose pages cannot be followed (a repeated cursor, more pages claimed with no cursor or an empty page, 100 pages in a row without an item) ends the run with exit 11 after the items read before. Check the exit code, not the output ([Step 7](../commands/paging.md#step-7--see-the-safety-stops)).
- **`Items` may be any jq that gives a list** (`[.edges[].node]`, `.data.rows`, `[.rows[] | select(.live)]`), and `m.Select` and `--select` are then still one item's fields. A field the paging itself reads (`live`, or `id` where `Next` is `.rows[-1].id`) must stay in the selection: generation refuses an `m.Select` without it, and `--all --select` without it is exit 2. Jq that makes rows of its own (`[.rows[] | {id}]`) leaves the selection the whole page's. A filter ends no run early: rows are counted as the server sent them, so the offset style, and the page style with only `Limit`, refuse an `Items` that reads two lists or none it names, or gives the items of the lists inside a list however it rebuilds them (`[.orders[].lines[] | {id}]`, `map(.lines) | add`): a page may hold N orders or N lines. One item an order that carries its lines (`[.orders[] | {id, lines}]`) is taken, and orders are then what is counted. The page style with `HasNext` or `TotalPages` takes any.
- **Hooks run in order.** Names added to `m.Paging` help only the `m.Page` calls after them.

## Related

- [Paging](../commands/paging.md): the step-by-step guide behind every row above, with the requests each command sends.
- [Generator reference: paging](../commands/generator.md#paging): every `Paging` and `PagingSpec` field.
- [Agents and scripts: output is stable JSON](../commands/agents.md#output-is-stable-json): NDJSON and exit codes for scripts.
- [`examples/commands/paging/`](../../examples/commands/paging/README.md): one query per shape and its test.
