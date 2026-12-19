# commands.config.jsonc reference

Every key `gqlkit generate-commands` accepts, section by section, with its type, its default and what it does. The config is JSONC: comments and trailing commas are allowed. A key that is not on this page fails generation (`unknown key "..." (not in the commands config spec)`), so a typo never passes silently. Durations are Go duration strings (`30s`, `2m`, `500ms`). Every default is filled into `commands.gen.json`, so the generated list shows exactly what the binary will do.

An empty config with only `app.name` works: every other key has a default.

In the tables, `<PREFIX>` is `app.envPrefix` (default: `app.name` in upper case with `-` turned into `_`, so `acme` gives `ACME`), and `<name>` is `app.name`.

## Contents

- [Top-level keys](#top-level-keys)
- [schema](#schema)
- [app](#app)
- [server](#server)
- [auth](#auth)
- [profiles](#profiles)
- [projectFile, values, arguments](#projectfile-values-arguments)
- [operations, naming, commands](#operations-naming-commands)
- [flags](#flags)
- [output](#output)
- [secrets](#secrets)
- [paging](#paging)
- [errors](#errors)
- [custom](#custom)
- [hooks](#hooks)
- [agents](#agents)
- [Global flags](#global-flags)
- [Environment variables](#environment-variables)
- [Precedence](#precedence)
- [Exit codes](#exit-codes)
- [Files on disk](#files-on-disk)

## Top-level keys

| Key | Used by | Section |
|---|---|---|
| `schema` | generator | [schema](#schema) |
| `app` | runner | [app](#app) |
| `server` | runner | [server](#server) |
| `auth` | runner | [auth](#auth) |
| `profiles` | runner | [profiles](#profiles) |
| `projectFile` | runner | [projectFile, values, arguments](#projectfile-values-arguments) |
| `values` | generator and runner | [projectFile, values, arguments](#projectfile-values-arguments) |
| `arguments` | generator and runner | [projectFile, values, arguments](#projectfile-values-arguments) |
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
| `schema.scalars` | object | built-ins | Flag kind per custom scalar: `string`, `int`, `float`, `bool`, `time`, `duration` or `json`. |

Built-in kinds: `String` and `ID` are `string`; `Int`, `Int32`, `Int64` are `int`; `Float`, `Float32`, `Float64` are `float`; `Boolean` is `bool`; `Time` and `DateTime` are `time`; `JSON` is `json`. Any other scalar is `string` unless `schema.scalars` names it.

```jsonc
"schema": {
  "files": ["schema/*.graphql"],
  "scalars": { "DateTime": "time", "Metadata": "json", "Cursor": "string" }
}
```

## app

| Key | Type | Default | Meaning |
|---|---|---|---|
| `app.name` | string | required | Binary and root command name. Lower case, `[a-z][a-z0-9-]*`. |
| `app.summary` | string | `""` | One line shown by `--help` and at the top of `llms.txt`. |
| `app.version` | string | `"dev"` | Shown by `version`. Normally set at build time with `commands.WithVersion(version)` and `-ldflags "-X main.version=v1.2.3"`. |
| `app.envPrefix` | string | `<name>` upper-cased, `-` to `_` | Prefix of every env var the app reads. |
| `app.configDir` | string | see [Files on disk](#files-on-disk) | Folder for `profiles.json` and `credentials.json`. `~/` is expanded. `<PREFIX>_CONFIG_DIR` overrides it. |
| `app.userAgent` | string | `<name>/<version> gqlkit-commands/<runner version>` | User-Agent header of every request. |
| `app.builtins` | string[] | `["login","logout","whoami","profile","describe","version","completion","api"]` | Built-in commands to mount. Leave one out to hide it. `whoami` mounts only when `auth.whoami` is set. |

## server

| Key | Type | Default | Meaning |
|---|---|---|---|
| `server.host` | string | `""` | Base URL (`https://api.example.com`). When empty, the host must come from `--host`, `<PREFIX>_HOST` or the profile; otherwise exit 2. A host given without a scheme (here, in `--host`, in the env var or at the `login` host prompt) gets `https://`. |
| `server.path` | string | `"/graphql"` | GraphQL path joined to the host. |
| `server.timeout` | duration | `"30s"` | Whole-request timeout. `--timeout` and `<PREFIX>_TIMEOUT` override it. |
| `server.connectTimeout` | duration | `"10s"` | Dial plus TLS handshake. |
| `server.retries.max` | int | `2` | Extra tries after the first. `0` turns retries off. |
| `server.retries.backoff` | duration | `"500ms"` | First wait, doubled each try, with full jitter. |
| `server.retries.maxBackoff` | duration | `"10s"` | Cap per wait. |
| `server.retries.maxWait` | duration | `"60s"` | Longest `Retry-After` honoured. A longer one fails with exit 7. |
| `server.retries.on` | string[] | `["network","429","502","503","504"]` | What is retried: `network` (the request never reached the server: dial, DNS, TLS) or an HTTP status. |
| `server.retries.mutations` | string | `"unsent"` | `unsent`: a mutation is retried only when the request never left. `always` or `never`. |
| `server.headers` | object | `{}` | Fixed headers on every request. Values may use `{env:NAME}`, `{value:NAME}` (a [value](#projectfile-values-arguments)) and `{version}`. The auth header (`auth.header`) is refused here. |
| `server.insecureHosts` | string[] | `["localhost","127.0.0.1","::1"]` | Hosts allowed over plain `http://`. Any other `http://` host is refused with exit 2, so a token never travels in clear text. |

## auth

The token comes from the first of these sources that yields one. The order is fixed:

| # | Source | How |
|---|---|---|
| 1 | `stdin` | `--token-stdin`: the first line of stdin, trimmed. There is no `--token VALUE` flag. |
| 2 | `env` | `<PREFIX>_TOKEN` (or `auth.env`). |
| 3 | `profile` | `--profile NAME` or `<PREFIX>_PROFILE`: that profile's saved login. A named profile with no saved login fails with exit 3; it does not fall through. |
| 4 | `saved` | The default profile's saved login: OS keychain, else the 0600 credentials file. |

When the env token shadows an explicit `--profile`, the runner prints `using ACME_TOKEN; --profile ignored` on stderr.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `auth.sources` | string[] | `["stdin","env","profile","saved"]` | Which sources are on. The order stays fixed; this only turns sources off. `[]` means the app never sends a token (a public API), and `login`/`logout` are not mounted. |
| `auth.env` | string | `<PREFIX>_TOKEN` | Env var of source 2. |
| `auth.header` | string | `"Authorization"` | Header the token goes in. |
| `auth.scheme` | string | `"Bearer"` | Text before the token. `""` sends the token alone (`X-Api-Key: <token>`). |
| `auth.store` | string | `"auto"` | `auto` (OS keychain, else the file), `keychain` (fail without one) or `file`. `<PREFIX>_STORE` (`auto`, `keychain` or `file`) overrides it for one run, for CI and containers without a keychain, or scripts that keep logins apart by config folder. |
| `auth.keychainService` | string | `<name>` | Keychain service name. The account is `<profile>@<host>`. |
| `auth.login.mode` | string | `"paste"` | `paste`: read the token from a no-echo prompt or `--token-stdin`. `device`: OAuth 2.0 device authorization (RFC 8628). `none`: no `login` command. |
| `auth.login.verify` | object | none | `{ "operation": "me", "select": "id name" }`: run with the new token before it is saved. A failure or a `null` answer saves nothing (exit 3). |
| `auth.login.save` | object | `{}` | Profile fields taken from the verify answer, as jq paths: `{ "workspaceId": ".workspaceId" }`. |
| `auth.login.hostPrompt` | bool | `true` when `server.host` is empty | Ask for the host on a terminal when none is known. Without a terminal, `--host` is required. |
| `auth.device.start` | string | none | Device mode: the URL that answers `device_code`, `user_code`, `verification_uri`, `verification_uri_complete`, `interval`, `expires_in`. Relative to the host. Required with `mode: "device"`. |
| `auth.device.poll` | string | none | Device mode: the token URL, polled with `grant_type=urn:ietf:params:oauth:grant-type:device_code`. Required with `mode: "device"`. |
| `auth.device.clientId` | string | `<name>` | Sent with both device calls. |
| `auth.device.scopes` | string[] | `[]` | Sent with the start call. |
| `auth.device.openBrowser` | bool | `true` | Open the verification page on a terminal. Without one, the URL and code are printed as one JSON line on stderr. |
| `auth.whoami` | object | none | `{ "operation": "me", "select": "..." }` behind the built-in `whoami`. |
| `auth.logout.revoke` | object | none | `{ "operation": "...", "select": "..." }`: a mutation run before the saved login is forgotten. |
| `auth.legacy` | object | none | One-time import of an older app's saved login: `{ "file": "{configDir}/config.json", "token": ".token", "host": ".host" }` (jq paths). Read only when no saved login exists; the file must pass the same 0600 checks; the token is copied into the new store and the old file is left in place. |

## profiles

A profile is a named set of a host, a saved login and app fields. Profiles live in `profiles.json` (mode 0600, no tokens); the token lives in the keychain or `credentials.json`.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `profiles.default` | string | `"default"` | Profile used when none is named. `profile use NAME` changes it. |
| `profiles.env` | string | `<PREFIX>_PROFILE` | Env var that names a profile. |
| `profiles.fields` | object | `{}` | Extra fields a profile may hold: `{ "workspaceId": { "doc": "...", "set": "login" } }`. `set: "login"` means only `login` writes it (from `auth.login.save`); `set: "user"` means `profile set` may write it too. |

Built-in `profile` commands: `profile list`, `profile show [NAME]`, `profile use NAME`, `profile set NAME FIELD VALUE` (refuses a token), `profile delete NAME` (asks; `--yes` without a terminal).

## projectFile, values, arguments

**Values** are named settings many commands share (a project slug, an environment, a workspace id). Each has its own sources. **Arguments** are GraphQL arguments; one can be **bound** to a value, or **resolved** from values by a lookup query. A bound or resolved argument gets no flag of its own; the value's flag is added to the command instead.

`projectFile` is a committed file in the project folder that names values (`{ "project": "acme-web", "environment": "staging" }`):

| Key | Type | Default | Meaning |
|---|---|---|---|
| `projectFile.name` | string | none (off) | File name, such as `acme.json`. JSON or JSONC. |
| `projectFile.walkUp` | bool | `true` | Look in the current folder, then each parent. |
| `projectFile.stopAt` | string | `"home"` | Where the walk stops: `home` (`$HOME`), `root` or `git` (the repo root). |
| `projectFile.denyKeys` | string[] | `["token","secret","password","apiKey","key"]` | Keys refused in the file. A project file is committed, so a secret in it is exit 2. |

`values.<name>`:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `flag` | string | kebab-case of the name | Flag added to every command that uses the value. `""` means no flag. |
| `short` | string | none | One-letter alias. |
| `env` | string | `<PREFIX>_<NAME>` | Env var. `""` means none. |
| `projectFile` | string | none | jq path in the project file (`.project`). Needs `projectFile.name`. |
| `profile` | string | none | Profile field name. |
| `default` | string | none | Last fixed fallback. |
| `fallback` | object | none | `{ "query": "...", "pick": "<jq>" }`: a query run when nothing else gave a value. The jq must yield exactly one value, else the value counts as missing. |
| `doc` | string | `""` | Help text of the flag. |

A value is taken from, first hit wins: its flag, its env var, the project file, the profile field, `default`, `fallback`. A required value that ends up missing fails with exit 2 and names every source it tried.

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
"projectFile": { "name": "acme.json" },
"values": {
  "project": { "short": "p", "projectFile": ".project", "doc": "project slug" },
  "environment": { "short": "e", "projectFile": ".environment", "default": "development" }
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

With this, every operation that takes `environmentId` gets `--project/-p` and `--environment/-e` instead, and the id is looked up once per run. In `--dry-run` the lookup is listed under `lookups` and not sent.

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
| `summary` | string | first sentence of the schema description | One line in the command list. |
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
| `args.<arg>.value`, `resolve`, `flagOverride` | | | As in [`arguments`](#projectfile-values-arguments), for this operation only. |
| `args.<arg>.doc` | string | schema description | Flag help. |
| `select` | string | generated | Default selection set, without braces. |
| `confirm` | object | `{}` for mutations named `delete*`, `remove*`, `revoke*`; none otherwise | Ask before running: `{ "message": "Delete todo {id}?", "when": "<jq over the variables>" }`. Without `message` the question is `Run <command>?`. |
| `output` | object | from `output` | `default` (format), `formatFlag` (an extra flag name that sets `-o`), `formatShort` (a one-letter alias of `formatFlag`; needs `formatFlag`), `formats` (allowed names; others exit 2), `define` (formats for this command only, see [per-command formats](#per-command-formats)), `columns`, `from` (jq to the list to show in a table). |
| `paging` | object or `false` | detected | See [paging](#paging). `false` turns paging off. |
| `secrets` | string | `"mask"` | `mask` or `show` for this command's secret answer fields. |
| `sensitive` | bool | `false` | The answer holds secrets: `--verbose` and `--trace` never print its body. |

Group aliases go under the special key `$groups`: `"commands": { "$groups": { "todo": ["todos", "t"] } }`.

Table columns are bare field names or jq paths, or objects with a title: `["id", "text", { "title": "USER", "path": ".user.name", "width": 20 }]`. A bare name's title is its words in upper case with a trailing `At` dropped (`updatedAt` gives `UPDATED`).

A confirmation on a terminal asks `[y/N]`; `--yes` (`-y`) skips it. **Without a terminal and without `--yes`, nothing is sent and the exit code is 10.**

## flags

| Key | Type | Default | Meaning |
|---|---|---|---|
| `flags.case` | string | `"kebab"` | `kebab` (`--user-id`) or `camel` (`--userId`). |
| `flags.short` | object | `{ "output": "o", "yes": "y", "profile": "", "help": "h" }` | One-letter aliases of global flags. Merged over the defaults. |
| `flags.inputObjects.flatten` | int | `1` | Depth an input object is flattened into field flags (`--text`; a field whose name clashes keeps the argument as a prefix, `--filter-limit`, and generate-commands prints a note). `0` turns flattening off. |
| `flags.inputObjects.prefix` | string | `"none"` | `none`: `--<field>`; a field whose flag would clash with another flag, a value's flag or a global flag keeps its argument as a prefix (`--filter-limit`), and generate-commands prints a note naming the clash. `arg`: every field flag is `--<arg>-<field>`. |
| `flags.inputObjects.wholeFlag` | string | `"<arg>-json"` | Flag that takes the whole object as JSON, `@file` or `-`. Field flags override its fields. |
| `flags.lists.repeat` | bool | `true` | List flags repeat: `--tag a --tag b`. |
| `flags.lists.comma` | string | `"enums"` | Comma-splitting of list values: `enums` (enum lists only), `all` or `none`. |
| `flags.enums.caseInsensitive` | bool | `true` | `--role admin` is `ADMIN`. |
| `flags.time.relative` | bool | `true` | Time arguments also take ages (`24h`, `7d`) as "now minus". |
| `flags.fileRef` | string | `"@"` | `--text @notes.txt` reads a file for a flag marked `file`. `""` turns the prefix off. |
| `flags.global` | object | all on | Turn global flags off: `{ "jq": false, "trace": false }`. Keys are global flag names. |

An argument whose flag would be `--limit` (it clashes with the global flag) takes its value from the global `--limit`.

## output

| Key | Type | Default | Meaning |
|---|---|---|---|
| `output.default.tty` | string | `table` for lists, `json` otherwise | Format on a terminal. |
| `output.default.pipe` | string | `"json"` | Format when stdout is not a terminal. Always compact, one line. |
| `output.pretty` | string | `"tty"` | Indent JSON on a terminal. `always` or `never`. |
| `output.unwrap` | bool | `true` | Print the root field's value, not `{"data":{"field":...}}`. |
| `output.listStream` | bool | `true` | With `--all` in a pipe: one JSON object per line (NDJSON) instead of one array. |
| `output.select.depth` | int | `2` | Generated default selection: every scalar and enum, plus object fields down to this depth. |
| `output.select.exclude` | string[] | `[]` | `Type.field` names never put in a default selection (expensive or secret fields). |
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
| `secrets.args` | string[] | `["*.password","*.secret","*.token"]` | `field.arg` globs for secret arguments, beside `commands.<f>.args.<a>.secret`. |
| `secrets.mask` | string | `"••••••"` | What replaces a secret value in `json`, `yaml` and `table`. |
| `secrets.showFlag` | string | `"show-secrets"` | Flag that prints the real values. |

A secret argument has no value flag: it comes from `--<flag>-stdin` or a no-echo prompt. `--<flag> VALUE` is refused with exit 2, and the value is not echoed. A secret answer field is masked in `json`, `yaml` and `table` unless `--show-secrets` is given or the command has `"secrets": "show"`. `keyvalue`, `lines`, `template` and `go` formats exist to hand values to other programs, so they always get real values.

## paging

| Key | Type | Default | Meaning |
|---|---|---|---|
| `paging.styles` | string[] | `["relay","cursor","offset"]` | Shapes detected on a list query, in this order. |
| `paging.relay` | object | `{ "first": "first", "after": "after", "pageInfo": "pageInfo", "hasNext": "hasNextPage", "end": "endCursor", "items": ["nodes","edges.node"] }` | Names in a Relay connection. |
| `paging.cursor` | object | `{ "limit": ["limit","first"], "cursor": ["after","before","cursor"], "next": ["next","nextCursor"] }` | A page object with a list and a next cursor. `items` defaults to the first list field. |
| `paging.offset` | object | `{ "limit": ["limit"], "offset": ["offset","skip"] }` | Offset pages; stops on a short page. |
| `paging.pageSize` | int | `100` | Page size `--all` asks for. |
| `paging.maxItems` | int | `10000` | Safety stop for `--all`. Reaching it prints a note on stderr and exits 0. |

`commands.<field>.paging` overrides one command: `{ "style": "cursor", "limit": "limit", "cursor": "before", "offset": "...", "next": ".next", "items": ".signIns", "max": 100 }` (`max` caps the page size), or `false` for no paging. Paging names may be dotted input fields (`pagination.limit`). Without `--all` one page is fetched with the server's defaults; `--all` follows every page; `--limit N` stops after N items, with or without `--all`.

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

An answer that is not GraphQL (a proxy, a gateway or a REST-style error page) keeps its code and message when the body is one of `{"error":{"code","message"}}`, `{"error":"message"}`, `{"code","message"}` or `{"message"}`, so `errors.exact`, `segment` and `prefix` map it like a GraphQL error code. With `"errors": { "exact": { "quota.exceeded": 7 } }`, against servers that answer with those bodies:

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
| `hooks.before` | array of `{ "hook": "name", "commands": ["*"] }` | Run before each request (each page, each retry). Can add headers, change variables, or stop the call. |
| `hooks.after` | array of `{ "hook": "name", "commands": ["todo *"] }` | Run after each answer, before output. Can read or replace the data, or turn it into an error. |

`commands` takes command-name globs; `!glob` excludes; a list of only exclusions matches every other command. A hook sees variables with secrets redacted (unless registered with `commands.NeedsSecrets`) and never sees the auth header. A failing hook stops the command with exit 1, or the exit of the `commands.Exit` error it returns.

## agents

| Key | Type | Default | Meaning |
|---|---|---|---|
| `agents.describe` | bool | `true` | Mount `describe [--json] [--llms] [COMMAND]` (and its hidden alias `commands`). |
| `agents.llmsTxt` | string | `"llms.txt"` | File name of the agent page the generator writes next to the list. `""` turns it off. |
| `agents.dryRun` | bool | `true` | Mount `--dry-run`. |
| `agents.rawApi` | bool | `true` | Mount `api graphql` for calls the list does not cover, with the same auth, errors and exits. |

What an agent can rely on: [Agents and scripts](agents.md).

## Global flags

Every command has these, unless `flags.global` turns one off:

| Flag | Meaning |
|---|---|
| `--profile NAME` | Use a saved profile. |
| `--host URL` | Server URL. |
| `--token-stdin` | Read the token from stdin. |
| `-o, --output FORMAT` | Output format: `json`, `table`, `yaml` and the config's named formats. |
| `--json` | Compact JSON (same as `-o json`). |
| `--jq EXPR` | jq expression over the answer. |
| `--select FIELDS` | GraphQL selection that replaces the default. |
| `--all` | Follow every page. |
| `--limit N` | Stop after N items. |
| `-y, --yes` | Answer yes to confirmations. |
| `--dry-run` | Print the request; send nothing. |
| `--show-secrets` | Print secret fields unmasked (name set by `secrets.showFlag`). |
| `--timeout DURATION` | Whole-request timeout. |
| `--verbose` | Log method, URL, status, size and timing to stderr. |
| `--trace` | Also log the document, variables and headers, with secrets and the auth header redacted. |
| `--no-color` | No colour (the runner prints no colour today). |
| `--no-input` | Never prompt. |
| `--no-headers` | Tables without a header row. |
| `-h, --help` | Help. |
| `-v, --version` | Version. |

## Environment variables

| Variable | Meaning |
|---|---|
| `<PREFIX>_TOKEN` | Token (name set by `auth.env`). |
| `<PREFIX>_HOST` | Server URL. |
| `<PREFIX>_PROFILE` | Profile name (name set by `profiles.env`). |
| `<PREFIX>_OUTPUT` | Output format. |
| `<PREFIX>_TIMEOUT` | Whole-request timeout. |
| `<PREFIX>_NO_INPUT` | `1`: never prompt. |
| `<PREFIX>_CONFIG_DIR` | Folder for `profiles.json` and `credentials.json`. |
| `<PREFIX>_STORE` | `auto`, `keychain` or `file`: overrides `auth.store` for one run. |
| `<PREFIX>_<VALUE>` | Each value's env var (name set by `values.<name>.env`). |

## Precedence

Highest first. A source the config turns off is skipped.

| Setting | 1 | 2 | 3 | 4 | 5 | 6 |
|---|---|---|---|---|---|---|
| token | `--token-stdin` | `<PREFIX>_TOKEN` | `--profile` / `<PREFIX>_PROFILE` saved login | default profile's saved login | `auth.legacy` import | none |
| profile | `--profile` | `<PREFIX>_PROFILE` | the one `profile use` set, else `profiles.default` | | | |
| host | `--host` | `<PREFIX>_HOST` | profile host | `server.host` | | missing: exit 2 |
| value | its flag | its env var | project file | profile field | `default` | `fallback` query |
| argument | position or its flag | bound value or resolver | `args.<a>.default` | schema default (not sent) | | missing required: exit 2 |
| output format | the command's `formatFlag`, then `-o`, then `--json` | `<PREFIX>_OUTPUT` | `commands.<f>.output.default` | `output.default.tty` or `.pipe` | | |
| timeout | `--timeout` | `<PREFIX>_TIMEOUT` | `server.timeout` | | | |
| prompts off | `--no-input` | `<PREFIX>_NO_INPUT=1` | stdin not a terminal | | | |

One generated command runs in this order: parse flags, resolve the profile and host, resolve values, run resolvers (cached per run), build variables, read secret and file arguments, check `confirm`, run `before` hooks, send (with retries), map errors, run `after` hooks, mask secrets, apply `--jq`, write the format, exit.

## Exit codes

The same for every app. `describe --json` lists them under `exitCodes`, and `llms.txt` lists them at the end.

| Exit | Name | When |
|---|---|---|
| 0 | `ok` | Success. |
| 1 | `api_error` | The API refused the request and no mapping is more specific; a hook failed. |
| 2 | `usage` | An unknown flag or command, a wrong number of arguments, a bad value, a missing value, a prompt needed without a terminal, a secret given on the command line, `http://` to a host not in `server.insecureHosts`. The message never repeats the arguments' values. |
| 3 | `unauthenticated` | No usable token, a token refused (HTTP 401), an unsafe credentials file, mapped codes. |
| 4 | `forbidden` | HTTP 403, mapped codes. |
| 5 | `not_found` | Mapped codes, a resolver found nothing. |
| 6 | `conflict` | HTTP 409, mapped codes. |
| 7 | `rate_limited` | HTTP 429 after retries, or a `Retry-After` beyond `server.retries.maxWait`. |
| 8 | `unavailable` | The server could not be reached, a timeout, HTTP 5xx after retries. |
| 9 | `schema_mismatch` | The server does not know a field or argument (`GRAPHQL_VALIDATION_FAILED`): the binary and the server disagree, or `--select` named an unknown field. |
| 10 | `confirmation_required` | A confirmation was needed and `--yes` was missing without a terminal, or the answer was no. |
| 11 | `partial` | The answer has both `data` and `errors`; the data is printed. |
| 64 to 113 | app | The app's own codes, named in `errors.exits`. |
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

## Files on disk

The config folder is, first match wins: `<PREFIX>_CONFIG_DIR`, `app.configDir`, `$XDG_CONFIG_HOME/<name>`, `%AppData%\<name>` on Windows, else `~/.config/<name>`.

| File | Holds | Mode |
|---|---|---|
| `profiles.json` | `{"current": "...", "profiles": {"<name>": {"host": "...", ...}}}`. Never a token. | 0600 |
| `credentials.json` | Saved tokens, only when the keychain is not used (`auth.store: "file"`, or `auto` without a keychain). | 0600 |

Both are written by atomic rename with mode 0600 in a 0700 folder. On read, a wider mode, another owner or a symlink is refused with exit 3 and the fix (`chmod 600 <path>`). On Windows the mode check is skipped; the symlink check stays.
