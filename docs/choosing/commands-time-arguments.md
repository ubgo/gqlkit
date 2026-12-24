# Time or date argument for a generated command

A custom scalar becomes a string flag unless `Config.Scalars` gives it a kind. Two kinds read a point in time: `commandspec.ArgTime` sends an RFC 3339 timestamp, `commandspec.ArgDate` sends a calendar day (`YYYY-MM-DD`). This page helps you pick the kind for each scalar, and says what every form a person or an agent can type sends.

## Before you start

You have a generator program (`gen/main.go`) as in [Getting started](../commands/getting-started.md). Run it once: the summary's hints name each custom scalar with no kind (`scalar Date: arguments take it as a string; set Config.Scalars["Date"] (one of string, int, float, bool, time, date, json) to parse it`).

## Decision table: which kind

| The scalar | Kind | Sent for `--on 2026-12-01` | Why |
| --- | --- | --- | --- |
| A moment (`DateTime`, `Timestamp`, `Instant`): the server parses RFC 3339 | `commandspec.ArgTime` | `2026-12-01T00:00:00Z` | A bare day is UTC midnight; a full time is sent as given, every digit of its fraction and its zone kept. |
| A calendar day (`Date`, `LocalDate`, `Day`): the server parses `YYYY-MM-DD` | `commandspec.ArgDate` | `2026-12-01` | A date scalar refuses a timestamp; as `ArgTime` every call is refused by the server. |
| A time of day, a duration, or a format of the API's own | none (a string flag) | `2026-12-01` | The runner checks nothing; the server's error says what is wrong. |

```go
Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
```

## What each form sends

| Typed | Time flag sends | Date flag sends |
| --- | --- | --- |
| `2026-12-01T23:30:00-05:00`, `2026-12-01T10:00:00.000Z` (RFC 3339, with its zone) | as given | `2026-12-01`, the day as written |
| `2026-12-01` | `2026-12-01T00:00:00Z`, UTC midnight, not local | `2026-12-01` |
| an age: `7d`, `-7d`, `24h` | that long before now, in UTC | the UTC day then |
| `+7d`, `+36h` | that long after now, in UTC | the UTC day then |

An age is a Go duration in `s`, `m` or `h` (`90s`, `30m`, `24h`, `1h30m`), or a number of days or weeks alone (`7d`, `1.5d`, `0d`, `2w`). `1y`, `7D`, `1e1d`, ` 7d`, `1w2d`, a bare number (`7`, `0`), a unit below a second (`500ms`) and a time that is not RFC 3339 (no zone, `9:00:00`, `,5` for a fraction, a zone of `+24:00`) are refused with exit 2, naming the forms. Help, `describe` (`forms`) and `llms.txt` name them for each flag. Ages need `Flags.Time.Relative` (on by default; off, only the dates and times are taken).

## If X, then Y

- **If the scalar's name says "date" but the server takes a timestamp** (some APIs name one `createdDate`), read its description or try one call: the server's parser decides, not the name.
- **If people think in local days,** give a full time with its zone (`2026-12-01T00:00:00+05:30`); a bare day on a time flag is midnight in UTC.
- **If an argument is a deadline or an expiry,** tell its users to type `+7d`; its summary or description is the place (a hook can set `Doc`).

## Pitfalls

- **An age is the past.** `--expires-at 7d` sends a time a week ago, so an invite or a snooze made that way has already expired; the future needs `+7d`.
- **A date flag's age is a UTC day.** Late in the evening west of UTC, `0d` is already tomorrow's date.
- **A date scalar mapped to `ArgTime`** is sent as a timestamp and refused by the server (exit 9 or 1), not by the runner.

## Related

- [Generator reference: Config](../commands/generator.md#config): `Scalars` and `commandspec.ScalarKinds`.
- [Generator reference: list-wide settings](../commands/generator.md#list-wide-settings): `Flags.Time.Relative`.
- [Agents and scripts](../commands/agents.md): what `describe` and `llms.txt` say per flag.
- [`time_forms_test.go`](../../gqlkit-commands/time_forms_test.go) and [`as_typed_test.go`](../../gqlkit-commands/as_typed_test.go): every form above, sent and refused.
