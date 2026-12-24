# Send or HTTPSender: how a generated command line reaches the API

Every request of a generated command line goes through one function the app gives `commands.Mount`: `Options.Send`, a `commands.Sender`. The runner never picks a server, signs in, retries or logs; the sender does, or does not. This page helps you choose between the small default (`commands.HTTPSender`), the default with your own HTTP client (`commands.HTTPSenderWith`), a `Sender` of your own that wraps the default, and a `Sender` that needs no HTTP at all.

## Before you start

You have a generated list and a `main.go` that mounts it, as in [Getting started, Step 4](../commands/getting-started.md#step-4--write-maingo-and-build). The types are in [The runner in Go, Step 1](../commands/runner.md#step-1--mount-the-list-under-your-root-command): a `Sender` is `func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error)`.

What every option shares, because the runner does it around the sender:

- `req` holds the running command's name (`"lookup"` for a value's fallback or a `commands.Query` lookup, `"resolve <key>"` for a list lookup, `"api graphql"` for a raw document), the root field, `Kind` (`query` or `mutation`: a mutation wherever one stands in the document), the document, the real variables and `Sensitive`.
- `ctx` is the run's context, cancelled on Ctrl-C.
- `--dry-run` never reaches the sender: a generated command, `c.Call` and `c.Query` print the request and send nothing.
- Paging calls the sender once per page; a lookup once per document and variables per run (the default cache).

## Decision table

| Situation | Use | Why | Guide | Example |
| --- | --- | --- | --- | --- |
| One fixed URL, a token from an env var or a file, nothing else | `commands.HTTPSender(url, prepare)` | One POST of `{query, variables}` with the run's context; `prepare` sets headers on each `*http.Request`. | [Getting started, Step 6](../commands/getting-started.md#step-6--send-a-token) | [`examples/commands/start/main.go`](../../examples/commands/start/main.go) |
| A fixed URL and no token (a local or test API) | `commands.HTTPSender(url, nil)` | The shortest working app. | [Paging, before you start](../commands/paging.md#before-you-start) | [`examples/commands/paging/main.go`](../../examples/commands/paging/main.go) |
| A request timeout, a proxy, client certificates or another `http.RoundTripper` | `commands.HTTPSenderWith(client, url, prepare)` | Same as `HTTPSender` with your `*http.Client`; `HTTPSender` uses `http.DefaultClient`, which has no timeout. | [The runner in Go, Step 1](../commands/runner.md#step-1--mount-the-list-under-your-root-command) | — (the same call with a client) |
| The URL or the profile comes from the app's own root flag (`--host`, `--profile`) | A `Sender` of your own that reads `cmd.Flags()` and calls `HTTPSender` | Only your sender sees the running command; the runner never reads the app's flags. | [Example walkthrough: main.go](../commands/example-walkthrough.md#maingo) | `sender` in [`examples/commands/acme/main.go`](../../examples/commands/acme/main.go) |
| A debug log of requests or answers | A `Sender` of your own around `HTTPSender` that skips `req.Sensitive` answers | The runner never logs; `Sensitive` marks answers that hold secrets on purpose. | [Output and secrets, Step 9](../commands/output.md#step-9--keep-secret-answers-out-of-your-logs) | `sender`, `logAnswer` in [`examples/commands/output/main.go`](../../examples/commands/output/main.go) |
| Retries on a flaky network or a 429 | A `Sender` of your own around `HTTPSender` that retries queries only | The runner never retries; `req.Kind` tells a safe query from a mutation. | [Agents: exit codes](../commands/agents.md#exit-codes) | — |
| Sign-in that can fail before sending (no saved token, an expired login) | `prepare` (or your `Sender`) returns `commands.Exit(3, "unauthenticated", "run <app> login first")` | An error from `prepare` comes back as it is, and a `*commands.Error` keeps its exit code and message. | [The runner in Go, Step 1](../commands/runner.md#step-1--mount-the-list-under-your-root-command) | — |
| Tests, a demo with no server, or an API reached by something other than HTTP | A `Sender` that answers in Go | The runner needs only a `*commands.Response`; GraphQL errors go in `Response.Errors`. | [Shape the generated commands](../commands/hooks.md#before-you-start) | `Store.Send` in [`examples/commands/shaping/store/store.go`](../../examples/commands/shaping/store/store.go) |

## What HTTPSender does for you

- Sends through the `gqlkit` module's `graphqlclient`; a request with no variables leaves `variables` out of the body.
- Reads a request id from `X-Request-Id`, `Request-Id`, `X-Amzn-Requestid` or `Cf-Ray`, which the error line then shows.
- Keeps the HTTP status in `Response.Status`, so `List.Errors.HTTP` maps it (401 is exit 3, 404 is 5, 429 is 7, 5xx is 8 by default; see [Generator reference: errors](../commands/generator.md#errors)).
- With a failed status, reads a non-GraphQL error body (`{"error":{"code","message"}}`, `{"error":"..."}`, `{"code","message"}`, `{"message"}`) as an error with its code and message, so the error maps still apply.
- With a 2xx status, refuses any body that is not GraphQL (a sign-in page, an empty 204, `{"ok":true}`) as exit 1 (`api_error`): the request may not have run. A `Response` of your own `Sender` with neither data nor errors ends the same way.
- Follows a redirect only on the endpoint's own host name (another path or port, http to https), with the same method, body and headers. One to another host, or from https to http, is not followed and is exit 8, `the server answered 308 with a redirect to this host, which is not followed`: change the endpoint; the request did not run. A 303 is never followed: it says that the request was handled, so it is exit 8 too, and after a mutation the message ends with `(the change was sent and may have run)`. A client with its own `CheckRedirect` (`HTTPSenderWith`) keeps its rule.

When you need more, wrap it rather than rewrite it: build the `HTTPSender` inside your `Sender`, call it, and act on the answer, as `acme` and `acme-env` do.

## If X, then Y

- **If a token is involved,** keep it off the command line: read it in `prepare` from an env var, a keychain or a saved login, and offer no token flag. An error that quotes it back shows `(not shown)`: `HTTPSender` tells the runner what its request carries. A sender that does not go through `HTTPSender` calls `commands.MarkSecret(ctx, token)` ([what an error line hides](commands-secrets.md#what-an-error-line-hides)).
- **If the sender reads the app's flags,** check `cmd` for `nil` first: a lookup made outside a running command gets no command.
- **If you retry,** retry only `req.Kind == "query"` and stop when `ctx` is done; a retried mutation can run twice.
- **If the server is slow,** give a client with `Timeout` to `HTTPSenderWith`, or a deadline on the context you pass down. Either ends as exit 8 (`unavailable`); a context deadline says "the request timed out".
- **If the API answers errors as GraphQL,** return them in `Response.Errors` with a nil error, so `List.Errors` maps them; an error returned from `Send` skips that mapping.

## Pitfalls

- **Any plain error from `Send` is exit 8 (`unavailable`).** Return a `*commands.Error` (`commands.Exit`) for anything else, such as "not signed in". After Ctrl-C it is 130.
- **`http.DefaultClient` never times out.** `HTTPSender` uses it; a server that hangs keeps the command waiting until Ctrl-C.
- **`Send` sees real values and raw answers.** Variables hold secrets and answers are not masked yet; a log of everything would hold them. Skip `req.Sensitive` answers and log only while debugging.
- **A dry run fills nothing.** Under `--dry-run` `c.Call` returns a nil `Result` and `c.Query` leaves `out` untouched; a custom command checks `c.DryRun()` before it reads either ([runner pitfalls](../commands/runner.md#pitfalls)).
- **A sender that answers in Go must honour the document.** `--select` and hooks change the document, not the root field; the shaping example's store selects the fields the document asks for.

## Related

- [The runner in Go](../commands/runner.md): `Mount`, `Request`, `Response`, errors from Go.
- [What the app owns](../commands/README.md#what-the-app-owns): why sign-in, the server and retries are the app's.
- [How to handle secrets](commands-secrets.md): tokens, secret arguments and logs.
- [Agents and scripts: exit codes](../commands/agents.md#exit-codes): what a script sees for each failure.
