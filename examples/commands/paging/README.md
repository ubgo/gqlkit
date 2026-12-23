# examples/commands/paging

The program behind the [paging guide](../../../docs/commands/paging.md): `shop`, a command line for a made-up widgets shop whose API has one query per paging shape. Every step of the guide is one hook in [`gen/main.go`](gen/main.go), and every command the guide runs is checked by [`e2e_test.go`](e2e_test.go), output and requests both.

| Command | Query | Paged in | How |
|---|---|---|---|
| `shop product list` | `products(first, after)` | `pageRelay` | Relay, `Max: 250` |
| `shop collection list` | `collections(first, after)` | `pageRelay` | Relay, found by `Operation.Paging` |
| `shop featured-product list` | `featuredProducts(first, after)` | `pageRelay` | not paged: a zero `PagingSpec` |
| `shop customer list` | `customers(limit, after)` | `pageByStyle` | cursor, default names |
| `shop order list` | `orders(limit, offset)` | `pageByStyle` | offset, default names |
| `shop report list` | `reports(pageNo, pageSize)` | `pageByNumber` | page numbers from 1, `TotalPages` |
| `shop log list` | `logs(page, perPage)` | `pageByNumber` | page numbers from 0, `HasNext` |
| `shop event list` | `events(maxResults, nextToken)` | `pageOwnNames` | cursor, every part named |
| `shop review list` | `reviews(pageSize, pageToken)` | `pageOwnNames` | cursor, names added to the style |
| `shop activity list` | `activity(limit, after)` | `pageFaulty` | the server repeats a cursor: `paging_loop` |
| `shop invoice list` | `invoices(limit, offset)` | `pageFaulty` | page 2 has an error beside its data: exit 11 |

## What is here

| Path | What it is |
|---|---|
| [`schema.graphql`](schema.graphql) | The shop's schema. |
| [`gen/main.go`](gen/main.go) | Generates `cmdlist` and prints the summary; its hooks page each query. |
| [`cmdlist/`](cmdlist) | The generated command list (do not edit). |
| [`main.go`](main.go) | The `shop` app: mounts the list and sends to `SHOP_HOST` (default `http://localhost:8082`). |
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
