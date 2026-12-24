# Paging

An API hands out a long list a page at a time. A command asks for one page and prints what the server answers, until a hook pages it: then `--all` follows every page and `--limit N` gives the first N items. You say how the API pages, by naming its parts; nothing is guessed from names. The program on this page is `shop`, in [`examples/commands/paging/`](../../examples/commands/paging/README.md).

## Contents

- [Before you start](#before-you-start)
- [Step 1 — Find the style](#step-1--find-the-style)
- [Step 2 — Name the parts](#step-2--name-the-parts)
- [Step 3 — Set the page size and the stop](#step-3--set-the-page-size-and-the-stop)
- [What the flags do](#what-the-flags-do)
- [Where a run ends](#where-a-run-ends)
- [When a part is wrong](#when-a-part-is-wrong)
- [Pitfalls](#pitfalls)
- [Related](#related)

## Before you start

In the example's folder start its fake API in one terminal. It logs every request:

<!-- tryit: server -->

```console
$ go run ./fakeshop
fakeshop: serving http://localhost:8082/query
```

In another, build the app:

```console
$ go build -o shop .
```

The summary of `go run ./gen` lists the queries that answer a list and are not paged, so a forgotten one shows.

## Step 1 — Find the style

| The API takes | and answers | Style |
|---|---|---|
| `first`, `after` | `pageInfo { hasNextPage endCursor }` | `PagingRelay` |
| a size and a cursor | the next cursor, null at the end | `PagingCursor` |
| a size and an offset | the list, or an object with it and perhaps a total | `PagingOffset` |
| a page number | the items, and whether or how many pages follow | `PagingPage` |

[Which paging style?](../choosing/commands-paging-style.md) helps where two fit.

## Step 2 — Name the parts

Arguments are named as in the schema, a field of an input object by its path (`list.limit`). Parts of the answer are field paths from the root field (`rows`, `page.total`, `edges.node`).

A Relay connection:

<!-- ds:block id=paging-relay-qmt853xf -->
**pageRelay** · [`examples/commands/paging/gen/main.go:69-78`](../../examples/commands/paging/gen/main.go#L69-L78)

```go
func pageRelay(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("products"), commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes", Max: 250,
		}),
		m.Page(m.Field("collections"), commandspec.PagingSpec{
			Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes",
		}),
	)
}
```
<!-- /ds:block hash=d0fa0e -->

Cursors, whatever the API calls them:

<!-- ds:block id=paging-names-8t7365ns -->
**pageCursors** · [`examples/commands/paging/gen/main.go:83-98`](../../examples/commands/paging/gen/main.go#L83-L98)

```go
func pageCursors(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("customers"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "customers",
		}),
		m.Page(m.Field("events"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "maxResults", Cursor: "nextToken", Next: "nextToken", Items: "items",
		}),
		m.Page(m.Field("reviews"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "pageSize", Cursor: "pageToken", Next: "nextPageToken", Items: "reviews",
		}),
		m.Page(m.Field("activity"), commandspec.PagingSpec{
			Style: commandspec.PagingCursor, Limit: "limit", Cursor: "after", Next: "nextCursor", Items: "items", Max: 10,
		}),
	)
}
```
<!-- /ds:block hash=3a3391 -->

Offsets. Where the answer itself is the list there are no `Items` to name. Name `Total` when the API gives one: it saves the last request.

<!-- ds:block id=paging-offset-nes99xmm -->
**pageOffsets** · [`examples/commands/paging/gen/main.go:104-109`](../../examples/commands/paging/gen/main.go#L104-L109)

```go
func pageOffsets(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("orders"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("invoices"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Max: 10}),
	)
}
```
<!-- /ds:block hash=dd111d -->

Page numbers:

<!-- ds:block id=paging-number-23w6ue98 -->
**pageNumbers** · [`examples/commands/paging/gen/main.go:114-123`](../../examples/commands/paging/gen/main.go#L114-L123)

```go
func pageNumbers(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("reports"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: "totalPages", Items: "rows",
		}),
		m.Page(m.Field("logs"), commandspec.PagingSpec{
			Style: commandspec.PagingPage, Page: "page", Limit: "perPage", HasNext: "hasMore", Items: "entries", Start: commandspec.Ptr(0),
		}),
	)
}
```
<!-- /ds:block hash=7baa87 -->

| Part | Styles | What it names |
|---|---|---|
| `Limit` | all | The page size argument. |
| `Cursor`, `Offset`, `Page` | their own; relay takes `Cursor` | The position argument. |
| `Items` | all | The items in the answer. |
| `Next` | cursor | The next cursor. |
| `Total` | offset | The number of all items. |
| `HasNext`, `TotalPages` | page | Whether another page follows, or how many there are. |
| `Start` | page | The number of the first page, 1 by default. |
| `Max` | all | The most items the server gives per page. |

## Step 3 — Set the page size and the stop

<!-- ds:block id=paging-app-jg6ndhha -->
**app** · [`examples/commands/paging/gen/main.go:56-64`](../../examples/commands/paging/gen/main.go#L56-L64)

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

`PageSize` is what `--all` and `--limit` ask for per page, never above a command's `Max`. `MaxItems` is where a run without `--limit` stops, so that nobody reads a million rows by accident.

## What the flags do

| Given | What is sent and printed |
|---|---|
| neither | One request, printed as the server answers, with its page object. |
| `--limit N` | The first N items, in as many requests as that takes. |
| `--all` | Every item, up to `MaxItems`. |
| the API's own size (`--first 10`) | The page size, alone or with `--all`. |
| the API's own position (`--after`, `--offset`, `--page-no`) | Where the run starts. |

An API argument called `limit` is not a flag of its own on a paged command: `--limit` is the library's.

In a pipe `--all` and `--limit` print one JSON item per line as the pages come. On a terminal, and with `--jq` or another format, the whole list is collected first, so `--all --jq length` counts everything.

```console
$ ./shop product list --first 2
{"nodes":[{"id":"p1","priceCents":525,"title":"Widget 1"},{"id":"p2","priceCents":550,"title":"Widget 2"}],"pageInfo":{"endCursor":"p2","hasNextPage":true}}
$ ./shop product list --limit 2
{"id":"p1","priceCents":525,"title":"Widget 1"}
{"id":"p2","priceCents":550,"title":"Widget 2"}
$ ./shop product list --limit 300 | wc -l
300
$ ./shop order list --all --jq length
145
$ ./shop report list --all --page-size 10 --page-no 3 -o table
ID   NAME
r21  Week 21 sales
r22  Week 22 sales
r23  Week 23 sales
```

## Where a run ends

- Relay ends at `hasNextPage: false`, cursors at a null or empty `Next`, page numbers at `HasNext`, `TotalPages` or an empty page, offsets at `Total` or an empty page.
- **A short page ends nothing.** A server may give fewer items than it was asked for, because of a cap it does not tell. The next offset counts the items that came, so such a server costs requests and never items; the price is one more request at the end where there is no `Total`.

A list that cannot be read to its end prints what came and is exit 11, with a code of its own:

```console
$ ./shop product list --all 2>&1 | tail -n 2
{"id":"p1000","priceCents":500,"title":"Widget 1000"}
{"code":"paging_capped","message":"stopped at 1000 items, the most one run collects, and more follow; pass --limit N to read up to N","exit":11}
$ ./shop activity list --all -o table 2>&1 | tail -n 2
a20  login by alice #20
{"code":"paging_loop","message":"the server gave a next cursor it had already given; stopped after 20 items instead of reading the same pages again","exit":11}
```

| Code | What happened |
|---|---|
| `paging_capped` | The run reached `MaxItems` and more follow. `--limit N` raises the stop. |
| `paging_loop` | The server gave a cursor it had already given, or sent its last page again where its own count says that the list is over. |
| `paging_cut` | The server says that more follows and gives no way to it, or a total that shrinks. |

An error beside a page's data is exit 11 too, with the server's code: the other items are printed.

## When a part is wrong

A part nobody named, one the schema does not have, one of the wrong type, or one argument named for two parts fails the generation, and the message lists what there is:

```
commandgen: hook: command report list: Paging.Items is empty, and the answer is no list itself; the answer's lists are rows [Report!]!
commandgen: hook: command customer list: Paging.Next next: CustomerPage! has no field "next"; the answer has nextCursor String
```

## Pitfalls

- **A page inside an object that requires another field.** `--all` and `--limit` make the object, so they are exit 2 without that field, and name its flag.
- **A field you dropped.** Paging still asks for a field that `FilterFields` drops, such as a total. It is not printed, `--jq` does not see it, and the summary of `go run ./gen` names it.
- **A total that is too small.** Once more rows or pages came than it says, it is not believed, and the run goes on until an empty page.
- **Rows added or deleted while you page.** With offsets and page numbers the server may then skip or repeat an item. Prefer a cursor where the API has one.
- **A size the server caps without a word.** Set `Max`, so a run does not ask for more than it gets each time.
- **A page inside an object that has a default in the schema**, as `page: PageInput = {first: 20, dir: DESC}`, fails the generation: a page would replace that default, its order too.
- **`m.Select` on a paged command** names the fields of one item, not of the page.

## Related

- [Which paging style?](../choosing/commands-paging-style.md)
- [The app's Go](runner.md#send-a-request-from-go): a command of your own that reads every page.
- [Agents and scripts](agents.md#exit-codes): exit 11 for a caller.
