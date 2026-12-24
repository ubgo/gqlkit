# Which paging style?

A generated command sends one request until a hook pages it ([Paging](../commands/paging.md)). First decide whether to page it, then find the style in what the API answers.

## Page it or not

| The query | Page it? |
|---|---|
| A list the server hands out in pages, and people want all of it | Yes: `--all`, `--limit N`, one JSON item per line in a pipe. |
| A short list that never grows (three featured items) | No. One request is the whole answer. |
| A list where the caller wants just the latest page | No. The API's own size and position flags work without paging. |

Without paging the command prints the server's page as it is, with its page object. The summary of `go run ./gen` lists such commands, so the choice stays visible.

## Which style

Look at the answer, not at the arguments' names.

| In the answer | Style | Name also |
|---|---|---|
| `pageInfo { hasNextPage endCursor }` | `PagingRelay` | `Max`, when the server refuses large pages |
| a cursor or token for the next page (`nextCursor`, `nextToken`) | `PagingCursor` | `Next` |
| `hasMore` or `totalPages`, and the API takes a page number | `PagingPage` | `HasNext` or `TotalPages`; `Start: commandspec.Ptr(0)` when pages count from 0 |
| nothing about pages, or a total, and the API takes an offset | `PagingOffset` | `Total`, when there is one |

## Where two fit

- **A cursor before an offset.** While rows are added or deleted, an offset skips or repeats some; a cursor does not.
- **Relay before a plain cursor** for a connection: it asks `hasNextPage`, so a server that always gives an `endCursor` still ends.
- **An offset with a total before one without:** the total saves the last, empty request.

## What it costs

`--all` asks for 100 items per page, or `Max`. Offsets without a total and page numbers without an end mark cost one request more, since only an empty page ends them: a short page may only mean that the server caps the size. Where the server answers `null` for a total or `hasMore`, an empty page ends the list too; a total that was there and becomes `null` gives exit 11, `paging_cut`, and so does a null `hasNextPage`. A run stops at 10,000 items (exit 11, `paging_capped`) unless `--limit` or `m.Paging.MaxItems` says otherwise.

## Related

- [Paging](../commands/paging.md): the four styles as code.
- [`examples/commands/paging/`](../../examples/commands/paging/README.md): one query per shape, with a fake server that also misbehaves.
