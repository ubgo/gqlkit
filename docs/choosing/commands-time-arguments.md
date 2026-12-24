# Time or date argument?

A GraphQL API has its own scalars for times (`DateTime`, `Timestamp`, `Date`), and their names do not say how they are written. Say it in `Config.Scalars`:

```go
Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
```

| The API wants | Kind | Sent |
|---|---|---|
| A moment, RFC 3339 | `ArgTime` | `2026-01-31T12:00:00Z` |
| A day | `ArgDate` | `2026-01-31` |
| Seconds or milliseconds since 1970 | `ArgInt` | the number |
| Anything else | none | the text as typed |

## What a person may type

| Typed | On an `ArgTime` | On an `ArgDate` |
|---|---|---|
| `2026-01-31T12:00:00+02:00` | sent as typed | the day it names, `2026-01-31` |
| `2026-01-31` | the start of that day, UTC | that day |
| `7d`, `-7d` | a week ago | the day a week ago |
| `+2h`, `+7d` | in two hours, in a week | the day it is then |

An age counts back, since most time arguments are filters (`--since 7d`). The units are `s`, `m`, `h`, `d` and `w`, and `1h30m` works.

An age on an `ArgDate` counts in the zone of the machine (of `Options.Now`): `0d` typed in New York at 22:30 is today there, though the date in UTC is tomorrow's. `1d` is the day before in the calendar, also when the clocks change.

## Ages are for people

- In `Arg.Default` and `m.Set` an age is refused: the value is written into the code once, when it is generated. Compute it in a [fill](../commands/fills.md) from `c.Now()`.
- In the JSON of an input object an age is refused too; it takes RFC 3339 or a day.

In answers, times print as the server sent them. A table shows them as ages (`3d ago`).

## Related

- [How a command reads its input](../commands/input.md#values)
- [Generator reference](../commands/generator.md#config)
