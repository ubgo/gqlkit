# Example walkthrough

`acme` is a whole command line for the mock API of this repository: every operation of its schema, shaped by a few hooks, with one command written in Go. This page walks through its two files and shows what they give. The code is in [`examples/commands/acme/`](../../examples/commands/acme/README.md).

## Contents

- [Run it yourself](#run-it-yourself)
- [The commands](#the-commands)
- [Paging, questions and a secret](#paging-questions-and-a-secret)
- [Flags](#flags)
- [Errors and exit codes](#errors-and-exit-codes)
- [main.go](#maingo)
- [A command written in Go](#a-command-written-in-go)
- [The tests](#the-tests)
- [Related](#related)

## Run it yourself

```sh
task mockapi:run                                  # in another terminal
cd examples/commands/acme && go build -o acme .
export ACME_TOKEN=tok_demo
```

The outputs below are those of a pipe; on a terminal a list is a table and an object is indented.

## The commands

`GroupVerb` names most of them; the hook `names` renames what it cannot name well (`upsertUser` is `user upsert`, `todosConnection` is `todo page`) and takes ids as words.

```console
$ acme todo --help | head -n 18
Commands for todo

Usage:
  acme todo [flags]
  acme todo [command]

Available Commands:
  complete-all Complete all todos
  create       Create a todo
  delete       Delete a todo
  get          Get a todo
  list         List todos
  page         List todos
  stats        Count open and done todos
  update       Update a todo

Flags:
      --all                    follow every page
```

```console
$ acme sum 2 3
5
$ acme search ping --jq length
1
$ acme todo get 1 --select 'text user { name }'
{"text":"Try the ping query","user":{"name":"Alice"}}
$ acme todo page --jq .totalCount
2
```

`acme todo` alone runs `acme todo list`. `node(id)` of the schema is no command: a filter leaves it out.

## Paging, questions and a secret

<!-- ds:block id=behaviour-smk5f986 -->
**behaviour** · [`examples/commands/acme/gen/main.go:100-126`](../../examples/commands/acme/gen/main.go#L100-L126)

```go
func behaviour(m *commandgen.Model) error {
	confirm := func(field, message string) error {
		return m.Edit(field, func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: message}
			return nil
		})
	}
	return errors.Join(
		m.Edit("todos", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "text", "done", "priority", "USER=.user.name")}
			return m.Page(c, commandspec.PagingSpec{
				Style: commandspec.PagingOffset, Limit: "pagination.limit", Offset: "pagination.offset",
			})
		}),
		m.Edit("todosConnection", func(c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{From: "[.edges[].node]", Columns: commandspec.Columns("id", "text", "done", "priority", "createdAt", "metadata")}
			return nil
		}),
		confirm("deleteTodo", "Delete todo {id}?"),
		confirm("completeAllTodos", "Mark every todo done?"),
		m.Edit("echo", func(c *commandspec.Command) error {
			message := c.Arg("message")
			message.Secret, message.Doc = true, "the message, read from stdin"
			return nil
		}),
	)
}
```
<!-- /ds:block hash=fddb11 -->

```console
$ acme todo list --limit 1 -o table
ID  TEXT                DONE   PRIORITY  USER
1   Try the ping query  false            Alice
$ acme todo complete-all
{"code":"confirmation_required","message":"Mark every todo done? There is no terminal to ask: pass --yes for yes.","exit":10}
$ echo hello | acme echo --message-stdin
"hello"
```

`todo page` shows the rows of its table from inside the answer (`From`); its JSON is the whole connection.

## Flags

<!-- ds:block id=inputs-5a9zjvkd -->
**inputs** · [`examples/commands/acme/gen/main.go:132-155`](../../examples/commands/acme/gen/main.go#L132-L155)

```go
func inputs(m *commandgen.Model) error {
	// --tags docs,demo is two tags (by default only enum lists split).
	m.Flags.Lists.Comma = commandspec.CommaAll
	return errors.Join(
		m.Edit("updateTodo", func(c *commandspec.Command) error {
			text := c.Arg("input.text")
			text.File, text.Flag, text.Doc = true, "text-file", "the new text, read from a file"
			return nil
		}),
		m.Edit("todos", func(c *commandspec.Command) error {
			// --open sends done: false.
			done := c.Arg("filter.done")
			done.Invert, done.Doc = &commandspec.Invert{Flag: "open"}, "only todos not done"
			return nil
		}),
		m.Edit("upsertUser", func(c *commandspec.Command) error {
			// A default a hook sets is sent; the schema's own (USER) is
			// only shown, the server applies it.
			c.Arg("role").Default = "GUEST"
			c.Arg("name").Short = "n"
			return nil
		}),
	)
}
```
<!-- /ds:block hash=0c6ebc -->

```console
$ acme todo list --open --dry-run
{"operation":"todos","kind":"query","document":"query($filter: TodoFilter, $pagination: PaginationInput) { todos(filter: $filter, pagination: $pagination) { id text done priority tags user { id name email role } createdAt metadata } }","variables":{"filter":{"done":false}}}
$ acme user upsert -n Zed --dry-run
{"operation":"upsertUser","kind":"mutation","document":"mutation($id: ID, $name: String!, $email: String, $role: Role) { upsertUser(id: $id, name: $name, email: $email, role: $role) { id name email role } }","variables":{"name":"Zed","role":"GUEST"}}
$ acme todo create --text Tea --user-id 1 --tags docs,demo --jq .tags
["docs","demo"]
$ echo "Buy oat milk" | acme todo update 1 --text-file - --jq .text
"Buy oat milk\n"
```

A file is sent as it is, its last line break too.

## Errors and exit codes

The hook `errorCodes` maps the API's codes ([the code](generator.md#errors-and-exit-codes)):

```console
$ acme fail --code FORBIDDEN; echo "exit $?"
{"code":"FORBIDDEN","message":"fail called","exit":4,"path":["fail"]}
exit 4
$ acme fail --code todo.NOT_FOUND; echo "exit $?"
{"code":"todo.NOT_FOUND","message":"fail called","exit":5,"path":["fail"]}
exit 5
$ acme todo get 999; echo "exit $?"
{"code":"not_found","message":"todo get found nothing","exit":5}
exit 5
```

HTTP 404 is acme's own exit 70, since it means that the address is wrong and not that a todo is missing:

<!-- tryit: wrong-endpoint -->

```console
$ acme ping; echo "exit $?"
{"code":"wrong_endpoint","message":"the server answered HTTP 404","exit":70}
exit 70
```

Ctrl-C while a request is under way:

<!-- tryit: interrupted -->

```console
$ acme ping; echo "exit $?"
{"code":"interrupted","message":"interrupted","exit":130}
exit 130
```

## main.go

The app keeps what is its own: the flag `--host`, the token, a `version` command. Its Sender reads the flag from the running command:

<!-- ds:block id=acme-sender-6t4qkz2p -->
**sender** · [`examples/commands/acme/main.go:55-77`](../../examples/commands/acme/main.go#L55-L77)

```go
func sender(getenv func(string) string) commands.Sender {
	return func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
		if getenv("ACME_TRACE") == "1" {
			// Not req.Variables: they hold real secrets here.
			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "trace: %s: %s\n", req.Command, req.Document); err != nil {
				return nil, err
			}
		}
		host, err := cmd.Flags().GetString("host")
		if err != nil {
			return nil, err
		}
		host = strings.TrimRight(cmp.Or(host, getenv("ACME_HOST"), defaultHost), "/")
		send := commands.HTTPSender(host+"/query", func(r *http.Request) error {
			r.Header.Set("X-Acme-Client", "acme-cli/"+version)
			if tok := getenv("ACME_TOKEN"); tok != "" {
				r.Header.Set("Authorization", "Bearer "+tok)
			}
			return nil
		})
		return send(ctx, cmd, req)
	}
}
```
<!-- /ds:block hash=95e6b3 -->

```console
$ ACME_TRACE=1 acme request-header X-Acme-Client
trace: request-header: query($name: String!) { requestHeader(name: $name) }
"acme-cli/dev"
```

## A command written in Go

`todo stats` reads every page of `todo list` and counts. Its [code](runner.md#send-a-request-from-go) sends the generated `TodoListOp`; the output flags come from `Output` in its declaration.

```console
$ acme todo stats
{"open":3,"done":0}
$ acme todo stats --by-user -o yaml
Alice:
  open: 2
  done: 0
Bob:
  open: 1
  done: 0
```

## The tests

| File | What it checks |
|---|---|
| `gen/main_test.go` | `cmdlist/` is fresh. |
| `e2e_test.go` | The built program against mockapi, served in the test. |
| `regression_test.go` | Every command in every output; the help pages, kept in `testdata/`; every exit code. |
| `guide_test.go` | Every command on this page and on [Agents and scripts](agents.md), with its output. |

## Related

- [Getting started](getting-started.md): the same app, smaller, step by step.
- [Shape the commands with hooks](hooks.md)
- [The app's Go](runner.md)
