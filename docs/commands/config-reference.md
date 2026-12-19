# commands.config.jsonc reference

Every key `gqlkit generate-commands` accepts, section by section, with its type, its default and what it does. The config is JSONC: comments and trailing commas are allowed. A key that is not on this page fails generation (`unknown key "..." (not in the commands config spec)`), so a typo never passes silently. Durations are Go duration strings (`30s`, `2m`, `500ms`). Every default is filled into `commands.gen.json`, so the generated list shows exactly what the binary will do.

An empty config with only `app.name` works: every other key has a default.

The config describes only the translation: which operations become commands, how input becomes a GraphQL request (document and variables) and how the answer becomes output (formats, masking, paging, exit codes). Everything else belongs to the app that mounts the commands: its root command and flags (`--host`, `--profile`), its env vars, sign-in and where the token is kept, the server address, retries, timeouts and logging, version and completion. The app does that in Go and hands every request to its own `Send` (see [custom commands: Mount options](custom-commands.md#mount-options)). Keys that described those parts in earlier versions (`server`, `auth`, `profiles`, `projectFile`, `app.envPrefix`, `app.builtins`, `app.version`, `app.configDir`, `app.userAgent`, `flags.short`, `flags.global`, `secrets.showFlag`, `agents.dryRun`, `values.<n>.env`, `values.<n>.profile`, `values.<n>.projectFile`) are gone and now fail generation as unknown keys.

## Contents

- [Top-level keys](#top-level-keys)
- [schema](#schema)
- [app](#app)
- [values, arguments](#values-arguments)
- [operations, naming, commands](#operations-naming-commands)
- [flags](#flags)
- [output](#output)
- [secrets](#secrets)
- [paging](#paging)
- [errors](#errors)
- [custom](#custom)
- [hooks](#hooks)
- [agents](#agents)
- [Translation flags](#translation-flags)
- [Precedence](#precedence)
- [Exit codes](#exit-codes)

## Top-level keys

| Key | Used by | Section |
|---|---|---|
| `schema` | generator | [schema](#schema) |
| `app` | generator and runner | [app](#app) |
| `values` | generator and runner | [values, arguments](#values-arguments) |
| `arguments` | generator and runner | [values, arguments](#values-arguments) |
| `operations` | generator | [operations, naming, commands](#operations-naming-commands) |
| `naming` | generator | [operations, naming, commands](#operations-naming-commands) |
| `commands` | generator | [operations, naming, commands](#operations-naming-commands) |
| `flags` | generator and runner | [flags](#flags) |
| `output` | runner | [output](#output) |
| `secrets` | generator and runner | [secrets](#secrets) |
| `paging` | generator and runner | [paging](#paging) |
| `errors` | runner | [errors](#errors) |
| `custom` | generator and runner | [custom](#custom) |
| `hooks` | runner | [hooks](#hooks) |
| `agents` | generator and runner | [agents](#agents) |

## schema

| Key | Type | Default | Meaning |
|---|---|---|---|
| `schema.files` | string[] (globs) | none | SDL files to read, relative to the config file. The `-s` flag replaces this list (its globs are relative to the current folder). One of the two is required. |
| `schema.scalars` | object | `{}` | Flag kind per custom scalar: `string`, `int`, `float`, `bool`, `time`, `duration` or `json`. |

Built-in kinds: GraphQL's own `String` and `ID` are `string`, `Int` is `int`, `Float` is `float`, `Boolean` is `bool`. Every custom scalar (`DateTime`, `JSON`, `Int64`, `Upload`...) is `string` unless `schema.scalars` names its kind: nothing is read from a scalar's name, and the summary hints at each one an argument uses.

```jsonc
"schema": {
  "files": ["schema/*.graphql"],
  "scalars": { "DateTime": "time", "Metadata": "json", "Cursor": "string" }
}
```

## app

| Key | Type | Default | Meaning |
|---|---|---|---|
| `app.name` | string | required | The app's name, shown by `describe` and at the top of `llms.txt`, and used in examples. Lower case, `[a-z][a-z0-9-]*`. Use the same name as the app's root command. |
| `app.summary` | string | `""` | One line shown by `describe` and at the top of `llms.txt`. The root command's own `--help` text is the app's (`cobra.Command.Short`). |

## values, arguments

**Values** are named settings many commands share (a project slug, an environment, a workspace id). **Arguments** are GraphQL arguments; one can be **bound** to a value, or **resolved** from values by a lookup query. A bound or resolved argument gets no flag of its own; the value's flag is added to the command instead.

`values.<name>`:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `flag` | string | kebab-case of the name | Flag added to every command that uses the value. `""` means no flag. |
| `short` | string | none | One-letter alias. |
| `default` | string | none | Fixed fallback. |
| `fallback` | object | none | `{ "query": "...", "pick": "<jq>" }`: a query run (through the app's `Send`) when nothing else gave a value. The jq must yield exactly one value, else the value counts as missing. Values whose fallbacks share one query send it once per run. |
| `doc` | string | `""` | Help text of the flag. |

A value is taken from, first hit wins: its flag, the app's `Options.Value` (the app's own settings: its config file, env vars, a project file, a saved profile), `default`, `fallback`. A required value that ends up missing fails with exit 2 and names every source it tried.

`arguments.<argName>` applies to that argument name on every operation; `commands.<field>.args.<arg>` overrides it for one operation:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `value` | string | none | Bind the argument to a value: `"value": "workspaceId"`. Exclusive with `resolve`. |
| `resolve.uses` | string[] | `[]` | Values the lookup needs. Their flags are added to the command. |
| `resolve.query` | string | required | GraphQL document with `$value` variables. Validated against the schema at generation. |
| `resolve.pick` | string | required | jq over the answer's `data`, with the values as `$vars`; must yield one scalar. |
| `resolve.notFound` | string | none | Message when `pick` yields nothing; `{project}`-style placeholders. Exit 5. |
| `resolve.cache` | string | `"run"` | `run`: one lookup per process. `none`: every time. |
| `flagOverride` | bool | `true` | An explicit `--<arg>` flag still exists (hidden in help) and skips the lookup. |

```jsonc
"values": {
  "project": { "short": "p", "doc": "project slug" },
  "environment": { "short": "e", "default": "development" }
},
"arguments": {
  "environmentId": {
    "resolve": {
      "uses": ["project", "environment"],
      "query": "query($project: String!, $environment: String!) { environment(project: $project, slug: $environment) { id } }",
      "pick": ".environment.id",
      "notFound": "no environment {environment} in project {project}"
    }
  }
}
```

With this, every operation that takes `environmentId` gets `--project/-p` and `--environment/-e` instead, and the id is looked up once per run. When `--project` is not given, the app's `Options.Value` is asked (an app that keeps the project in a committed project file reads it there). In `--dry-run` the lookup is listed under `lookups` and not sent.

## operations, naming, commands

`operations` picks which root fields become commands:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `operations.include` | string[] | `["*"]` | Globs over `Query.x` / `Mutation.x` or bare field names. |
| `operations.exclude` | string[] | `[]` | Removed after `include`. |
| `operations.subscriptions` | bool | `false` | Subscriptions are skipped. |

`naming` turns a root field into `group verb`:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `naming.style` | string | `"noun-verb"` | `noun-verb` (`todo create`) or `flat` (`create-todo`). |
| `naming.verbs` | string[] | `create update delete set add remove get list import export restore reveal roll revoke enable disable send start stop cancel move copy` | Words read as the verb, at the start (`createTodo` gives `todo create`) or the end (`messageSend` gives `message send`) of a mutation's name. |
| `naming.queryList` | string | `"list"` | Verb of a query that returns a list (`todos` gives `todo list`). A bare group (`acme todo`) runs its command with this verb. |
| `naming.queryGet` | string | `"get"` | Verb of a query that returns one object (`todo` gives `todo get`). |
| `naming.singular` | object | `{}` | Fixes where de-pluralising goes wrong: `{ "statuses": "status" }`. |
| `naming.case` | string | `"kebab"` | Case of command words. |

A field that cannot be split, or two fields that give the same name, fail generation and name both fields. Fix it with `commands.<field>.name`.

`commands.<field>` (keyed by the root field's name):

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | from `naming` | Full command path (`"todo complete-all"`), or one word for a top-level command (`"ping"`). |
| `aliases` | string[] | `[]` | Other names: `["ls"]`. |
| `summary` | string | first sentence of the schema description, else built from the operation's name and kind | One line in the command list. Without a schema description it reads "Create a todo", "List todos" or "Run the ping query", so every command has one. |
| `doc` | string | the schema description | Long help. |
| `examples` | string[] | `[]` | Shown in `--help`, `describe` and `llms.txt`. |
| `positional` | string[] | `[]` | Arguments taken by position, in order: `["id"]`. A list argument may be last, written `"ids..."`. A positional argument has no flag. |
| `hidden` | bool | `false` | Callable, but left out of help and `llms.txt` (still in `describe --json`). |
| `args.<arg>.secret` | bool | `false` | Read only from `--<flag>-stdin` or a no-echo prompt; `--<flag> VALUE` is refused (see [secrets](#secrets)). |
| `args.<arg>.file` | bool | `false` | The flag takes a path (`-` for stdin) and sends the file's text. |
| `args.<arg>.flag` | string | kebab-case | Flag name. |
| `args.<arg>.short` | string | none | One-letter alias. |
| `args.<arg>.default` | any | schema default | Client-side default; sent when the flag is not given. A schema default is only shown, not sent. |
| `args.<arg>.choices` | string[] | enum values | Allowed values for a `String` argument the schema does not type as an enum. |
| `args.<arg>.bool` | object | none | A bool flag mapped to two string values: `{ "flag": "replace", "true": "replace", "false": "merge" }`. |
| `args.<arg>.invert` | object | none | A bool flag that sends the opposite: `{ "flag": "preview" }` sends `apply: false` when given. |
| `args.<arg>.value`, `resolve`, `flagOverride` | | | As in [`arguments`](#values-arguments), for this operation only. |
| `args.<arg>.doc` | string | schema description | Flag help. |
| `select` | string | generated | Default selection set, without braces. |
| `confirm` | object | none (the summary hints at mutations named `delete*`, `remove*`, `revoke*`) | Ask before running: `{ "message": "Delete todo {id}?", "when": "<jq over the variables>" }`. Without `message` the question is `Run <command>?`. |
| `output` | object | from `output` | `default` (format), `formatFlag` (an extra flag name that sets `-o`), `formatShort` (a one-letter alias of `formatFlag`; needs `formatFlag`), `formats` (allowed names; others exit 2), `define` (formats for this command only, see [per-command formats](#per-command-formats)), `columns`, `from` (jq to the list to show in a table). |
| `paging` | object or `false` | none (not paged) | See [paging](#paging) and the [Paging guide](paging.md). `false` turns paging off (also against `paging.styles`). |
| `secrets` | string | `"mask"` | `mask` or `show` for this command's secret answer fields. |
| `sensitive` | bool | `false` | The answer holds secrets: the request reaches `Send` with `Request.Sensitive` set, so the app's sender knows not to log the answer. |

Group aliases go under the special key `$groups`: `"commands": { "$groups": { "todo": ["todos", "t"] } }`.

Table columns are bare field names or jq paths, or objects with a title: `["id", "text", { "title": "USER", "path": ".user.name", "width": 20 }]`. A bare name's title is its words in upper case with a trailing `At` dropped (`updatedAt` gives `UPDATED`).

A confirmation on a terminal asks `[y/N]`; `--yes` (`-y`) skips it. **Without a terminal and without `--yes`, nothing is sent and the exit code is 10.**

## flags

| Key | Type | Default | Meaning |
|---|---|---|---|
| `flags.case` | string | `"kebab"` | `kebab` (`--user-id`) or `camel` (`--userId`). |
| `flags.inputObjects.flatten` | int | `1` | Depth an input object is flattened into field flags (`--text`; a field whose name clashes keeps the argument as a prefix, `--filter-limit`, and generate-commands prints a note). `0` turns flattening off. |
| `flags.inputObjects.prefix` | string | `"none"` | `none`: `--<field>`; a field whose flag would clash with another flag or a value's flag keeps its argument as a prefix (`--filter-limit`), and generate-commands prints a note naming the clash. A field named like a translation flag keeps the name, as any API argument does (the runner's flag is `--cli-<name>` there). `arg`: every field flag is `--<arg>-<field>`. |
| `flags.inputObjects.wholeFlag` | string | `"<arg>-json"` | Flag that takes the whole object as JSON, `@file` or `-`. Field flags override its fields. |
| `flags.lists.repeat` | bool | `true` | List flags repeat: `--tag a --tag b`. |
| `flags.lists.comma` | string | `"enums"` | Comma-splitting of list values: `enums` (enum lists only), `all` or `none`. |
| `flags.enums.caseInsensitive` | bool | `true` | `--role admin` is `ADMIN`. |
| `flags.time.relative` | bool | `true` | Time arguments also take ages (`24h`, `7d`) as "now minus". |
| `flags.fileRef` | string | `"@"` | `--text @notes.txt` reads a file for a flag marked `file`. `""` turns the prefix off. |

An argument whose flag would be `--limit` keeps it (the API's argument always wins its name), except on a paged command where it is the page-size argument: then `--limit` fills it. Two arguments whose flags would be one name (`user_id` and `userId` both give `--user-id`) never fail generation: the later one takes its own name (`--userId`), else a number, with a note. An argument named `help` is `--arg-help`. Translation flags are renamed, shortened or turned off by the app in Go, not here: see [Translation flags](#translation-flags).

## output

| Key | Type | Default | Meaning |
|---|---|---|---|
| `output.default.tty` | string | `table` for lists, `json` otherwise | Format on a terminal. |
| `output.default.pipe` | string | `"json"` | Format when stdout is not a terminal. Always compact, one line. |
| `output.pretty` | string | `"tty"` | Indent JSON on a terminal. `always` or `never`. |
| `output.unwrap` | bool | `true` | Print the root field's value, not `{"data":{"field":...}}`. |
| `output.listStream` | bool | `true` | With `--all` in a pipe: one JSON object per line (NDJSON) instead of one array. |
| `output.select.depth` | int | `2` | Generated default selection: every scalar and enum, plus object fields down to this depth. |
| `output.select.exclude` | string[] | `[]` | `Type.field` names never put in a default selection (expensive or secret fields). Deprecated fields are left out of default selections too. |
| `output.table.columns` | string | `"scalars"` | Default columns: the item's top-level scalars in schema order. |
| `output.table.maxColumns` | int | `8` | Most default columns. |
| `output.table.time` | string | `"relative"` | Times in tables: `relative` (`3h ago`), `local` or `rfc3339`. JSON always keeps the server's text. |
| `output.formats.<name>` | object | none | Named formats for every command, selectable with `-o <name>`. A built-in name (`json`, `yaml`, `table`) is refused: change a built-in for one command with `define`. |
| `output.yaml` | bool | `true` | Mount `-o yaml`. |

Format kinds for `output.formats.<name>.kind`:

| Kind | Keys | Writes |
|---|---|---|
| `json` | none | The answer. |
| `yaml` | none | The answer as YAML. |
| `table` | `columns`, `from` | Aligned columns with a header row (`--no-headers` drops it). |
| `keyvalue` | `from` (jq to a list), `key`, `value` (both required, jq over each item), `style` | One line per item. `style`: `dotenv` (default; the value bare when it holds only safe characters, else in single quotes when it has no `'`, else in double quotes with `\`, `"`, `$`, carriage return and line break escaped as `\\`, `\"`, `\$`, `\r`, `\n`; an empty value is `''`; readable by dotenv and compose `env_file`), `plain` (`KEY=value`; refuses a value with a line break), `json` (one object), `yaml` (`KEY: "value"`) or `shell` (`export KEY='value'`). |
| `lines` | `path` (jq over each item, required) | One value per line, for `xargs`. |
| `template` | `text` (Go `text/template`, required) | Anything; the answer is `.`. |
| `go` | `name` (default: the format's name) | A renderer registered in Go with `app.Format(name, fn)`. See [custom commands](custom-commands.md#format-a-go-renderer). |

```jsonc
"output": {
  "formats": {
    "dotenv": { "kind": "keyvalue", "key": ".id", "value": ".text" },
    "ids": { "kind": "lines", "path": ".id" },
    "summary": { "kind": "template", "text": "{{len .}} todos\n" }
  }
}
```

Against mockapi's `todos`, these print:

```
$ acme todo list -o dotenv
1='Try the ping query'
2='Create your first todo'
$ acme todo list -o ids
1
2
$ acme todo list -o summary
2 todos
```

A table shows a list as one row per item. A single object is one row; an object whose values are all objects (a map, such as counts per user) is one row per key, with a `KEY` column first.

### Per-command formats

`commands.<field>.output.define` holds formats for one command, in the same shape as `output.formats`. A name is looked up in the command's `define` first, then in `output.formats`, then among the built-ins, so `define` may reuse a built-in name: an export command whose `json` is one object of key and value, while every other command keeps plain `json`. `formatFlag` adds a flag of the command's own that sets the format, and `formatShort` a one-letter alias of it:

```jsonc
"commands": {
  "todos": {
    "output": {
      "formatFlag": "format",
      "formatShort": "f",
      "define": {
        "json": { "kind": "keyvalue", "key": ".id", "value": ".text", "style": "json" },
        "ids": { "kind": "lines", "path": ".id" }
      }
    }
  }
}
```

```
$ acme todo list -f ids
1
2
$ acme todo list -o json
{"1":"Try the ping query","2":"Create your first todo"}
$ acme user list -o json
[{"id":"1","name":"Alice","email":null,"role":"USER"},{"id":"2","name":"Bob","email":null,"role":"ADMIN"}]
```

Generation refuses the two mistakes:

```
Error: output.formats.json would replace the built-in json format for every command; define it for one command with commands.<field>.output.define
Error: commands.todos.output.formatShort needs output.formatFlag
```

Data goes to stdout only; notes, warnings and errors go to stderr. `--jq` runs before the format; `--select` replaces the selection sent to the server.

## secrets

| Key | Type | Default | Meaning |
|---|---|---|---|
| `secrets.fields` | string[] | `[]` | `Type.field` names whose values are secret in answers (`RevealedValue.value`). |
| `secrets.args` | string[] | `[]` | `field.arg` globs for secret arguments, beside `commands.<f>.args.<a>.secret`. Nothing is secret unless named here or there; the summary hints at arguments named like `password`, `secret`, `token`. |
| `secrets.mask` | string | `"••••••"` | What replaces a secret value in `json`, `yaml` and `table`. |

A secret argument has no value flag: it comes from `--<flag>-stdin` or a no-echo prompt. `--<flag> VALUE` is refused with exit 2, and the value is not echoed. A secret answer field is masked in `json`, `yaml` and `table` unless `--show-secrets` is given (renamed through `Options.Flags` like any translation flag) or the command has `"secrets": "show"`. `keyvalue`, `lines`, `template` and `go` formats exist to hand values to other programs, so they always get real values.

## paging

| Key | Type | Default | Meaning |
|---|---|---|---|
| `paging.styles` | string[] | `[]` | Styles switched on for every query whose whole shape matches (`relay`, `cursor`, `offset`). Off by default: nothing is paged unless the config says so. |
| `paging.relay` | object | `{ "first": "first", "after": "after", "pageInfo": "pageInfo", "hasNext": "hasNextPage", "end": "endCursor", "items": ["nodes","edges.node"] }` | Names in a Relay connection. |
| `paging.cursor` | object | `{ "limit": ["limit","first"], "cursor": ["after","before","cursor"], "next": ["next","nextCursor"] }` | A page object with a list and a scalar next cursor. `items` defaults to the first list field. |
| `paging.offset` | object | `{ "limit": ["limit"], "offset": ["offset","skip"] }` | Offset pages; stops on a short page. |
| `paging.pageSize` | int | `100` | Page size `--all` asks for (capped by a command's `max`). |
| `paging.maxItems` | int | `10000` | Safety stop for `--all`. Reaching it prints a note on stderr and exits 0. |

The names are used to recognise shapes (for the summary's hints, for `paging.styles` and for a per-command style given alone); a name alone never makes a command paged: each style needs its arguments and its answer shape together.

`commands.<field>.paging` pages one command. `{ "style": "relay", "max": 250 }` finds the parts by the names above (and fails, naming what is missing, when the field lacks that shape); naming any part states them all: `{ "style": "cursor", "limit": "maxResults", "cursor": "nextToken", "next": ".nextToken", "items": ".items", "max": 100 }`, `{ "style": "page", "page": "pageNo", "limit": "pageSize", "totalPages": ".totalPages", "items": ".rows", "start": 1 }` (or `"hasNext": ".hasMore"`), `{ "style": "offset", "limit": "limit", "offset": "offset" }`, `{ "style": "relay", "limit": "first", "cursor": "after", "next": ".pageInfo.endCursor", "hasNext": ".pageInfo.hasNextPage", "items": ".nodes" }`. `false` turns paging off. Argument names may be dotted input fields (`pagination.limit`); `next`, `hasNext`, `totalPages` and `items` are jq paths. Without `--all` one page is fetched with the server's defaults; `--all` follows every page; `--limit N` stops after N items. The whole story, with examples: [Paging](paging.md).

## errors

Every error is one JSON line on stderr: `{"code","message","exit","path","requestId"}` (`path` and `requestId` only when known). On a terminal a short human line comes first.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `errors.codePath` | string | `".extensions.code"` | jq path of the code in a GraphQL error. |
| `errors.exact` | object | `{}` | Code to exit: `{ "record.not_found": 5 }`. |
| `errors.segment` | object | `{}` | Matches one `.`-separated part of the code: `{ "NOT_FOUND": 5 }` matches `todo.NOT_FOUND` but not `TODO_NOT_FOUND`. |
| `errors.prefix` | object | `{}` | `{ "auth.": 3 }`; the longest prefix wins. |
| `errors.http` | object | `{ "401": 3, "403": 4, "404": 5, "409": 6, "429": 7, "5xx": 8 }` | Exit per HTTP status of a non-GraphQL answer. |
| `errors.exits` | object | `{}` | Names of the app's own exit codes, 64 to 113: `{ "70": "key_expired" }`. Listed by `describe` and `llms.txt`. |
| `errors.messages` | object | `{}` | Code to a friendlier message; `{message}` keeps the server's text. |

With `commands.HTTPSender`, an answer that is not GraphQL (a proxy, a gateway or a REST-style error page) keeps its code and message when the body is one of `{"error":{"code","message"}}`, `{"error":"message"}`, `{"code","message"}` or `{"message"}`, so `errors.exact`, `segment` and `prefix` map it like a GraphQL error code. With `"errors": { "exact": { "quota.exceeded": 7 } }`, against servers that answer with those bodies:

```
$ acme user list          # HTTP 403 {"error":{"code":"quota.exceeded","message":"monthly quota used up"}}
{"code":"quota.exceeded","message":"monthly quota used up","exit":7}
$ acme user list          # HTTP 409 {"code":"conflict.version","message":"stale version"}
{"code":"conflict.version","message":"stale version","exit":6}
$ acme user list          # HTTP 400 {"error":"bad request body"}
{"code":"api_error","message":"bad request body","exit":1}
$ acme user list          # HTTP 500 {"message":"database is down"}
{"code":"unavailable","message":"database is down","exit":8}
```

An unmapped code falls back to the HTTP status (`errors.http`), and a status with no mapping is exit 1.

Matching order: `exact`, `segment`, longest `prefix`, HTTP status, then exit 1. A mapping to an exit code that is neither a [base code](#exit-codes) nor named in `errors.exits` fails generation.

## custom

Custom commands are written in Go ([custom commands](custom-commands.md)). The config declares them so they appear in the list, `--help`, `describe` and `llms.txt`.

`custom.<name>` (the key is the full command path, `"todo stats"`):

| Key | Type | Meaning |
|---|---|---|
| `mode` | string | `add` (a new command), `replace` (takes the place of a generated command; needs `replaces: "<field>"`) or `wrap` (runs around a generated command; needs `wraps: "<command name>"`). |
| `replaces` | string | Root field of the generated command a `replace` takes over. |
| `wraps` | string | Name of the generated command a `wrap` runs around. |
| `summary`, `doc`, `examples` | | As for generated commands. |
| `args.positional` | string[] | Positional argument names for help and `describe`. |
| `args.flags.<flag>` | object | `{ "type": "string" \| "bool" \| "int" \| "strings", "doc": "...", "short": "x" }`. The runner mounts these flags; read them with `ctx.Flags`. |
| `uses` | string[] | Values the command takes; their flags are added. |
| `passthrough` | bool | Everything after `--` is handed over untouched (`ctx.Passthrough`), for `run -- cmd` style commands. |
| `hidden` | bool | As for generated commands. |

## hooks

Hooks are Go functions registered by name (`app.Hook("name", fn)`) and switched on per command here.

| Key | Type | Meaning |
|---|---|---|
| `hooks.before` | array of `{ "hook": "name", "commands": ["*"] }` | Run before each request is handed to the app's `Send` (each page, each lookup). Can change variables, or stop the call. |
| `hooks.after` | array of `{ "hook": "name", "commands": ["todo *"] }` | Run after each answer, before output. Can read or replace the data, or turn it into an error. |

`commands` takes command-name globs; `!glob` excludes; a list of only exclusions matches every other command. A hook sees variables with secrets redacted (unless registered with `commands.NeedsSecrets`). Headers and tokens are the sender's business, so a hook never sees them; a hook that must add a header belongs in the app's `Send`. A failing hook stops the command with exit 1, or the exit of the `commands.Exit` error it returns.

## agents

| Key | Type | Default | Meaning |
|---|---|---|---|
| `agents.describe` | bool | `true` | Mount `describe [--json] [--llms] [COMMAND]` (and its hidden alias `commands`). |
| `agents.llmsTxt` | string | `"llms.txt"` | File name of the agent page the generator writes next to the list. `""` turns it off. |
| `agents.rawApi` | bool | `true` | Mount `api graphql` for calls the list does not cover, sent through the same `Send`, with the same errors and exits. |

What an agent can rely on: [Agents and scripts](agents.md).

## Translation flags

The runner adds these flags to each generated command (and to a bare group that runs its list command), never to the app's root. They are the only flags it adds; `--host`, `--profile`, a token flag, `--verbose` and the like are the app's own.

| Flag | On which commands | Meaning |
|---|---|---|
| `-o, --output FORMAT` | every command | Output format: `json`, `table`, `yaml` and the config's named formats. |
| `--json` | every command | Compact JSON (same as `-o json`). |
| `--jq EXPR` | every command | jq expression over the answer. |
| `--select FIELDS` | generated commands whose answer has fields (not a scalar) | GraphQL selection that replaces the default. |
| `--dry-run` | every command | Print the request; send nothing. |
| `--all` | paged commands | Follow every page. |
| `--limit N` | paged commands | Stop after N items (and the page size). |
| `-y, --yes` | commands that confirm, custom commands | Answer yes to confirmations. |
| `--show-secrets` | commands with secret fields, custom commands | Print secret fields unmasked. |
| `--no-headers` | commands that can print a table (an object or a list of objects, or a configured `output.from`/`columns`, with a table format), custom commands | Tables without a header row. |

Each one appears only where it fits, so `ping` (a scalar answer) has no `--no-headers` or `--select`, and a plain list has no `--limit`. Nothing makes a command paged, confirmed or secret except the config ([paging](paging.md#the-rule-no-assumptions)).

**The API's own arguments keep their names.** On a command whose own argument already takes one of these names (`searchProducts(limit: Int)` as a price cap, `exportProducts(all: Boolean)`, `renderDocument(output: String)`, `approveRefund(yes: Boolean)`), the argument keeps the flag and its value is sent as given; the runner adds its own flag there as `--cli-<name>` (no short form) only where it needs one (`--cli-output`, `--cli-yes` on a command that confirms), and `generate-commands` prints a note naming the command and the flag. A paged command whose page-size argument's flag is literally `--limit` has one `--limit`: that argument. `Options.ClashPrefix` changes the `cli-` prefix. See [paging: arguments named like the runner's flags](paging.md#arguments-named-like-the-runners-flags).

The app renames, shortens or turns off any of them with `Options.Flags`, keyed by the default name (`commandspec.FlagOutput`, `FlagJSON`, `FlagJQ`, `FlagSelect`, `FlagDryRun`, `FlagAll`, `FlagLimit`, `FlagYes`, `FlagShowSecrets`, `FlagNoHeaders`):

```go
app := commands.MustMount(root, list, commands.Options{
	Send: send,
	Flags: map[string]commands.FlagName{
		commandspec.FlagOutput: {Short: "O"},        // the app uses -o itself
		commandspec.FlagYes:    {Name: "force"},     // --force instead of --yes
		commandspec.FlagJQ:     {Off: true},         // no --jq
	},
})
```

A translation flag that clashes with a flag of the app (its root's persistent flags) fails at `Mount` and names it (`todo list: translation flag -o clashes with a flag of the app; rename or turn it off with Options.Flags["output"]`); a clash with the command's own argument takes the `cli-` prefix (above), and fails only when that name is taken too, and so does a generated command or group that clashes with one of the app's commands. A key of `Options.Flags` that is not a translation flag fails too. `describe --json` (key `flags`) and `describe --llms` show the names the app chose; the `llms.txt` the generator writes shows the defaults.

## Precedence

Highest first.

| Setting | 1 | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| value | its flag | the app's `Options.Value` | `default` | `fallback` query | missing required: exit 2 |
| argument | position or its flag | bound value or resolver | `args.<a>.default` | schema default (not sent) | missing required: exit 2 |
| output format | the command's `formatFlag`, then `-o`, then `--json` | `commands.<f>.output.default` | `output.default.tty` or `.pipe` | | |

One generated command runs in this order: parse flags, resolve values, run resolvers (cached per run), build variables, read secret and file arguments, check `confirm`, run `before` hooks, hand the request to the app's `Send`, run `after` hooks, map errors, mask secrets, apply `--jq`, write the format, exit.

## Exit codes

The same for every app. `describe --json` lists them under `exitCodes`, and `llms.txt` lists them at the end.

| Exit | Name | When |
|---|---|---|
| 0 | `ok` | Success. |
| 1 | `api_error` | The API refused the request and no mapping is more specific; a hook failed; the answer is not GraphQL. |
| 2 | `usage` | An unknown flag or command, a wrong number of arguments, a bad value, a missing value, a prompt needed without a terminal, a secret given on the command line. The message never repeats the arguments' values. |
| 3 | `unauthenticated` | HTTP 401, mapped codes, or an `*commands.Error` with exit 3 from the app's `Send` (no token). |
| 4 | `forbidden` | HTTP 403, mapped codes. |
| 5 | `not_found` | Mapped codes, a resolver found nothing, a single nullable object answered `null`. |
| 6 | `conflict` | HTTP 409, mapped codes. |
| 7 | `rate_limited` | HTTP 429, mapped codes. |
| 8 | `unavailable` | The app's `Send` returned an error that is not a `*commands.Error` (server unreachable, timeout), HTTP 5xx. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`): the binary and the server disagree, or `--select` named an unknown field. |
| 10 | `confirmation_required` | A confirmation was needed and `--yes` was missing without a terminal, or the answer was no. |
| 11 | `partial` | The answer has both `data` and `errors`; the data is printed. |
| 64 to 113 | app | The app's own codes, named in `errors.exits` (a `*commands.Error` from `Send` keeps its exit too). |
| 130 | `interrupted` | Ctrl-C. |
| 128+n | | A custom command passed on the exit of a child killed by signal n (`commands.PassExit`; SIGTERM gives 143). |

Every failure writes the [one-line JSON error](#errors), except a custom command that ends with `commands.SilentExit(code)` or passes on a child's exit with `commands.PassExit`: those print nothing, because the command or the child already reported on stderr. Command-line mistakes are exit 2 and name the flag or command, never the values given:

```
$ acme --bogus-flag secretvalue ping
{"code":"usage","message":"unknown flag: --bogus-flag","exit":2}
$ acme todo get 1 2 extra
{"code":"usage","message":"todo get takes 1 argument(s), got 3","exit":2}
$ acme sum 2
{"code":"usage","message":"sum: B is required","exit":2}
```
