# examples/commands/paging

The program behind the [paging guide](../../../docs/commands/paging.md): `shop`, a command line for a made-up shop whose API has one query per way to page.

| Command | Query | Style |
|---|---|---|
| `shop product list` | `products(first, after)` | relay, 250 a page at most |
| `shop collection list` | `collections(first, after)` | relay |
| `shop featured-product list` | `featuredProducts(first, after)` | not paged: it is never long |
| `shop customer list` | `customers(limit, after)` | cursor |
| `shop event list` | `events(maxResults, nextToken)` | cursor, under other names |
| `shop review list` | `reviews(pageSize, pageToken)` | cursor, under other names |
| `shop activity list` | `activity(limit, after)` | cursor; the server repeats one: `paging_loop` |
| `shop order list` | `orders(limit, offset)` | offset; the answer is the list itself |
| `shop invoice list` | `invoices(limit, offset)` | offset; page 2 comes with an error: exit 11 |
| `shop report list` | `reports(pageNo, pageSize)` | page numbers from 1, with their count |
| `shop log list` | `logs(page, perPage)` | page numbers from 0, with `hasMore` |

## What is here

| Path | What it is |
|---|---|
| [`schema.graphql`](schema.graphql) | The shop's schema. |
| [`gen/main.go`](gen/main.go) | Generates `cmdlist` and prints the summary; its hooks page each query. |
| [`cmdlist/`](cmdlist) | Generated; never edit it. |
| [`main.go`](main.go) | The `shop` app: mounts the commands and sends to `SHOP_HOST` (default `http://localhost:8082`). |
| [`shopapi/`](shopapi) | The fake GraphQL server with made-up data; it logs every request as its root field and variables. |
| [`fakeshop/`](fakeshop) | Serves `shopapi` on `localhost:8082` for trying the app by hand (`SHOP_ADDR` changes the address). |
| [`e2e_test.go`](e2e_test.go) | Builds `shop` and runs every command of the guide against `shopapi` in the test process. |

## Run it

From this folder, start the fake server in one terminal:

<!-- tryit: server -->

```console
$ go run ./fakeshop
fakeshop: serving http://localhost:8082/query
```

In another, build the app and page through the shop; the server's terminal shows each request:

```console
$ go build -o shop .
$ ./shop product list --limit 300 | wc -l
     300
```

```
products first=250
products after=p250 first=50
```

After changing `gen/main.go` or the schema, regenerate with `go run ./gen` (it prints the summary). The tests need no server and no network beyond 127.0.0.1:

```
go test ./...
```

From the repository root the same runs as `task examples:commands:paging:serve`, `task examples:commands:paging:generate` and `task examples:commands:paging:test`.
