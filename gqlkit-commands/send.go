package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/errmap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redacted replaces secrets in --dry-run and hook copies.
const redacted = "[redacted]"

// Keys of a GraphQL error's extensions the runner reads or writes.
const (
	// requestIDExtension is read as the request id when the sender gave
	// none.
	requestIDExtension = "requestId"
	// codeExtension carries the code of a non-GraphQL error body
	// (GraphQLError.plain).
	codeExtension = "code"
)

// stdinPath is the argument that means "read stdin" (a file, JSON or
// api graphql --file).
const stdinPath = "-"

// apiGraphQL is the raw-document command's name.
const apiGraphQL = commandspec.BuiltinAPIGraphQL

// Request is one GraphQL request the runner asks the app to send.
type Request struct {
	// Command is the running command's name ("todo list"), "lookup" for a
	// value's fallback or a Query lookup, "resolve <key>" for a resolver,
	// "api graphql" for a raw document. Hooks match the same names.
	Command string
	// Operation is the root field ("todos"); "" for a raw document.
	Operation string
	// Kind is query or mutation: mutation when any operation of the
	// document is one, so only a query is safe to send again.
	Kind      string
	Document  string
	Variables map[string]any
	// Sensitive marks a request whose answer holds secrets (export): the
	// sender should not log the answer.
	Sensitive bool
}

// Response is the server's answer. The runner reads it and works on a copy:
// a sender may give one it keeps again, to several runs at once.
type Response struct {
	Data       json.RawMessage `json:"data,omitempty"`
	Errors     []GraphQLError  `json:"errors,omitempty"`
	Extensions map[string]any  `json:"extensions,omitempty"`
	// Status is the HTTP status when the sender knows it (0 otherwise);
	// List.Errors.HTTP maps a failed status with no GraphQL error code.
	Status int `json:"-"`
	// RequestID is shown in error lines when the sender has one.
	RequestID string `json:"-"`
}

// copy is the response as the runner's own, to change and to hand to hooks:
// the app may keep the one its sender gave.
func (r *Response) copy() *Response {
	own := *r
	own.Data = bytes.Clone(r.Data)
	own.Extensions = copyMap(r.Extensions)
	own.Errors = slices.Clone(r.Errors)
	for i := range own.Errors {
		e := &own.Errors[i]
		e.Extensions, e.Fields = copyMap(e.Extensions), copyMap(e.Fields)
		if e.Path != nil {
			e.Path = output.Clone(e.Path).([]any)
		}
	}
	return &own
}

// copyMap is copyVars that leaves nil nil.
func copyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	return copyVars(m)
}

// call is one GraphQL request with what the runner needs about it.
type call struct {
	command string // command name, for hooks and messages
	field   string // root field to unwrap; "" keeps data whole
	kind    string // query or mutation
	doc     string
	vars    map[string]any
	// secretVars are variables shown as [redacted] in --dry-run and hooks.
	secretVars map[string]bool
	sensitive  bool
	// sized says the page size --limit fills (Arg.Global) was given
	// itself, in the object's JSON or by Ctx.Call: the pages are of that
	// size.
	sized bool
	// returns is the root field's GraphQL type (Command.Returns), and leaf
	// says it takes no selection: what the answer's shape is checked with
	// beside the document.
	// types are those of the fields below it (Command.Answer), nil when
	// doc is not the command's own document.
	returns string
	leaf    bool
	types   *commandspec.AnswerTypes
	// own: the secret fields doc asks for are at secretPaths, each with its
	// condition in secretWhen (secretsAsked); false for a document written
	// by hand, whose secrets are found by name.
	own bool
	// asked is the generated command whose field the document asks for
	// (--select may have changed the rest); nil for any other document.
	asked       *commandspec.Command
	secretPaths []string
	secretWhen  map[string]string
	// lookup is what the request looks up (sendLookup), "" for one that is no
	// lookup.
	lookup specText
	// typed and filled are who gave each argument (gathered.typed): a field
	// in neither came with its object's default. sourced are the arguments a
	// value or a lookup filled, and scope the values as the call was given
	// them.
	typed, filled map[*commandspec.Arg]bool
	sourced       map[*commandspec.Arg]bool
	scope         *valueScope
}

// send runs one call through the before hooks, the app's Sender, the after
// hooks and the error mapping. On a GraphQL error with no usable data it
// returns an *Error; with partial data it returns the answer and an
// exit-11 *Error. The answer's shape is checked (admitAnswer) before any
// caller reads it.
func (inv *invocation) send(c *call) (*answer, error) {
	vars := c.vars
	if err := inv.runBeforeHooks(c, &vars); err != nil {
		return nil, err
	}
	if err := sendable(c.doc, vars); err != nil {
		return nil, err
	}
	req := Request{Command: c.command, Operation: c.field, Kind: c.kind, Document: c.doc, Variables: nonNil(vars), Sensitive: c.sensitive}
	inv.seen.answer(jsonValue(req.Variables))
	inv.seen.docs.add(req.Document)
	if inv.stops().Err() != nil {
		return nil, inv.interrupted() // before a Send that may not look at the context
	}
	mutation := c.kind == commandspec.KindMutation
	inv.did.sent.Store(true)
	if c.lookup == "" {
		inv.did.asked.Store(true)
	}
	if mutation {
		inv.did.open.Add(1)
	}
	quietAnswers()
	way := &delivery{}
	resp, err := inv.app.opts.Send(context.WithValue(inv.ctx, deliveryKey{}, way), inv.cmd, req)
	if err != nil {
		if mutation {
			inv.did.unsent(err, way)
		}
		return nil, inv.sendError(err)
	}
	if resp == nil {
		return nil, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "the sender returned no answer")
	}
	resp = resp.copy()
	got := resp.Data
	if len(inv.hooksFor(inv.list.Hooks.After, c.command)) > 0 {
		got = bytes.Clone(got) // a hook may write into it
	}
	inv.seen.answer(got)
	// The after hooks see the variables that were sent.
	sent := *c
	sent.vars = vars
	ans, err := inv.finish(&sent, resp)
	if ans != nil {
		inv.answers.add(heldAnswer{call: &sent, data: bytes.Clone(ans.Data)})
	}
	return ans, err
}

// sendable refuses a request with a variable Go cannot write as JSON (a
// channel, a json.RawMessage that is not JSON): a handler or a hook of the
// app gave it, as every value a person gives is read by the input stage.
// The app's sender would fail on it as if the server were unreachable. A
// document or a variable written in Go from text that is not UTF-8 (a word
// of the person's in Ctx.Query) is refused as the input stage refuses the
// text.
func sendable(doc string, vars map[string]any) error {
	if err := utf8Text(specText("the document"), doc); err != nil {
		return err
	}
	if err := oneOperation("the document", doc); err != nil {
		return err // where something is asked or sent first, it was refused before
	}
	for _, k := range sortedKeys(vars) {
		// First, as it ends for a value that holds itself.
		raw, err := json.Marshal(vars[k])
		if err != nil {
			return internal("the variable %s the app's code gave cannot be written as JSON", codeName(k))
		}
		if commandspec.HalfPair(raw) {
			return halfVar(k)
		}
		if err := utf8Var(k, utf8Value(vars[k])); err != nil {
			return err
		}
	}
	return nil
}

// oneOperation refuses a document (what names it) that holds two operations:
// a request names none, so no server can tell which to run.
func oneOperation(what specText, doc string) error {
	if fault := commandspec.OperationsFault(doc); fault != "" {
		return usage("%s cannot be sent: %s", what, documentText(fault))
	}
	return nil
}

// ownOperation is oneOperation for a command's own document, which Go code
// may have changed after the generator checked it.
func ownOperation(c *commandspec.Command) error {
	return oneOperation(specText("the document of "+c.Name), c.Document)
}

// utf8Value reports whether every text in a variable is UTF-8.
func utf8Value(v any) bool {
	switch v := v.(type) {
	case string:
		return utf8.ValidString(v)
	case json.RawMessage:
		return utf8.Valid(v)
	case []string:
		return !slices.ContainsFunc(v, func(s string) bool { return !utf8.ValidString(s) })
	case []any:
		return !slices.ContainsFunc(v, func(x any) bool { return !utf8Value(x) })
	case map[string]any:
		for k, x := range v {
			if !utf8.ValidString(k) || !utf8Value(x) {
				return false
			}
		}
	}
	return true
}

// call sends cl and unwraps the answer.
func (inv *invocation) call(cl *call) (data any, partial *Error, err error) {
	ans, partial, err := inv.answered(cl)
	if err != nil {
		return nil, nil, err
	}
	return ans.value(cl), partial, nil
}

// answered sends cl. A partial answer (exit 11) gives
// its data and the exit-11 error as partial, so the caller prints the data
// and still exits 11; every other failure is err. errors.As is used
// because a hook or a Sender may wrap the *Error it returns.
func (inv *invocation) answered(cl *call) (ans *answer, partial *Error, err error) {
	ans, err = inv.send(cl)
	if err != nil {
		if !errors.As(err, &partial) || partial.Exit != commandspec.ExitPartial || ans == nil {
			return nil, nil, err
		}
	}
	return ans, partial, nil
}

// sendError maps a Sender's failure: an *Error as it is, else interrupted
// or unavailable.
func (inv *invocation) sendError(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if inv.ctx.Err() != nil {
		return inv.interrupted()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(commandspec.CodeUnavailable, commandspec.ExitUnavailable, "the request timed out")
	}
	return foreign(commandspec.CodeUnavailable, commandspec.ExitUnavailable, err)
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// finish checks the server's answer in full, runs the after hooks on it,
// checks what they made of it (hookedAnswer) and maps GraphQL errors. An
// answer with errors (or a failed status) and data of the wrong shape is
// the server's error: the hooks get null for its data, never a shape the
// document does not say. An answer with neither data nor errors is no
// GraphQL answer (the spec asks for one of them): the run must not go on as
// if the request was done or found nothing.
func (inv *invocation) finish(c *call, resp *Response) (*answer, error) {
	failed := len(resp.Errors) > 0 || resp.Status >= http.StatusMultipleChoices
	n := c.docNode()
	data, err := admitAnswer(c, n, resp, failed)
	if err != nil {
		if !failed {
			return nil, err
		}
		resp.Data = json.RawMessage("null")
	}
	if data == nil && !failed {
		return nil, noAnswer(resp.RequestID)
	}
	var refused *Error // what the API said
	if failed {
		refused = inv.mapError(resp, firstError(resp))
	}
	ran := c.kind == commandspec.KindMutation && err == nil && inv.did.settle(c, n, resp, data, refused)
	ans := &answer{Response: resp, served: data, sent: c.vars}
	if len(inv.hooksFor(inv.list.Hooks.After, c.command)) > 0 {
		before := bytes.Clone(resp.Data) // a hook may write into Data itself
		if err := inv.runAfterHooks(c, resp); err != nil {
			if ran && refused == nil && errors.As(err, new(*verdict)) {
				inv.did.disowned()
			}
			return nil, hookFailedToo(refused, err)
		}
		if !bytes.Equal(before, resp.Data) {
			ans.hooked = true
			if data, err = inv.hookedAnswer(c, n, resp); err != nil {
				return nil, hookFailedToo(refused, err)
			}
		}
	}
	ans.data = data
	if refused == nil {
		return ans, nil
	}
	if len(resp.Errors) > 0 && ans.rootValue(c) {
		failure := *refused
		refused.unread = &failure
		refused.Exit = commandspec.ExitPartial
		if inv.serverCode(resp.Errors[0]) == "" {
			refused.Code = commandspec.CodePartial
		}
		return ans, refused
	}
	return nil, refused
}

// firstError is the answer's first error, an empty one where it has none.
func firstError(resp *Response) GraphQLError {
	if len(resp.Errors) == 0 {
		return GraphQLError{}
	}
	return resp.Errors[0]
}

// noAnswer is the error of a request that got no GraphQL answer though its
// HTTP status said success (a gateway's page, an empty 204).
func noAnswer(requestID string) *Error {
	e := failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "the answer is not a GraphQL response")
	e.RequestID = requestID
	return e
}

// mapError maps an error (its code at List.Errors.CodePath, else the HTTP
// status) to an exit code and a message.
func (inv *invocation) mapError(resp *Response, first GraphQLError) *Error {
	code := inv.serverCode(first)
	status := 0
	if resp.Status != 0 && resp.Status != http.StatusOK {
		status = resp.Status
	}
	exit := errmap.Code(inv.list.Errors, code, status)
	reqID := resp.RequestID
	if rid, ok := first.Extensions[requestIDExtension].(string); ok && reqID == "" {
		reqID = rid
	}
	if code == "" {
		code = commandspec.ExitNames[exit]
	}
	if code == "" {
		code = inv.list.Errors.Exits[strconv.Itoa(exit)]
	}
	return apiFailure(inv.list.Errors, code, exit, resp.Status, first, reqID)
}
