# HTTPSender or a Sender of your own?

Every request of a generated command line goes through one function, `Options.Send`: the commands, the lookups of your Go, `api graphql`. The library does not know your server, token or retries; that function does.

```go
type Sender func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error)
```

| You need | Use |
|---|---|
| One address and a header | `commands.HTTPSender(url, prepare)` |
| A timeout, a proxy, your own TLS settings | `commands.HTTPSenderWith(client, url, prepare)` |
| The address from a flag, a log, a retry, an error made from the answer | your function around `HTTPSender` |
| No HTTP: a socket, an SDK, a test's memory | your function alone |

## What HTTPSender does

- One POST of `{query, variables}`, without a retry and without a timeout of its own.
- `prepare` changes the request, for example its `Authorization` header, or refuses it with an error.
- The credentials of the request, in a header or in the URL, are secrets of the run: no error line shows them.
- An answer that is not GraphQL is an error whatever its status, so a gateway's page never looks like success. A JSON error of a gateway keeps its code and message.
- A redirect to another host, or from https to http, is not followed, since it would take the credentials along.

## Around it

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

`cmd` is the running command, so its flags, the root's too, can be read there.

## Rules for a Sender of your own

- **Retry queries only.** `req.Kind` says which is a mutation; a change sent twice may happen twice.
- **Return the server's errors in `Response.Errors`**, with their `Code`: they are then mapped to exit codes. A returned Go error means that there was no answer (exit 8), unless it is a `*commands.Error`, which keeps its own code.
- **Fill `Response.Status` and `RequestID`** when you have them: the status helps to choose the exit code, the id stands in the error line.
- **Call `commands.MarkSecret(ctx, token)`** when you do not use `HTTPSender`, so that no error shows the token.
- **Do not log `req.Variables`**: they hold real secrets. `req.Sensitive` says that the answer may hold some too, also where the command masks them.
- **Respect `ctx`.** It ends on Ctrl-C.

## Related

- [The app's Go](../commands/runner.md#send-the-requests): a Sender that makes an error of a refused change.
- [How to handle secrets](commands-secrets.md)
