package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/errmap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redacted replaces secrets in --dry-run and hook copies.
const redacted = "[redacted]"

// Keys of a GraphQL error's extensions the runner reads or writes.
const (
	// requestIDExtension is read as the request id when the sender gave
	// none.
	requestIDExtension = "requestId"
	// codeExtension carries the code of a non-GraphQL error body, where
	// commandspec.DefaultCodePath reads it.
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
	// Kind is query or mutation.
	Kind      string
	Document  string
	Variables map[string]any
	// Sensitive marks a request whose answer holds secrets (export): the
	// sender should not log the answer.
	Sensitive bool
}

// Response is the server's answer.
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

// GraphQLError is one error of an answer.
type GraphQLError struct {
	Message string `json:"message"`
	// Path holds field names (string) and list indexes (a number).
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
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
	// returns is the root field's GraphQL type (Command.Returns), and leaf
	// says it takes no selection: what the answer's shape is checked with
	// beside the document.
	// types are those of the fields below it (Command.Answer), nil when
	// doc is not the command's own document.
	returns string
	leaf    bool
	types   *commandspec.AnswerTypes
	// own: doc is the command's own document, whose secret fields are at
	// secretPaths (Command.SecretPaths).
	own         bool
	secretPaths []string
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
	req := Request{Command: c.command, Operation: c.field, Kind: c.kind, Document: c.doc, Variables: nonNil(vars), Sensitive: c.sensitive}
	inv.seen.answers = append(inv.seen.answers, req.Variables)
	inv.seen.secretVars(c.vars, c.secretVars)
	inv.seen.secretVars(req.Variables, c.secretVars)
	resp, err := inv.app.opts.Send(inv.ctx, inv.cmd, req)
	if err != nil {
		return nil, inv.sendError(err)
	}
	if resp == nil {
		return nil, failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "the sender returned no answer")
	}
	inv.seen.answers = append(inv.seen.answers, resp.Data)
	// The after hooks see the variables that were sent.
	sent := *c
	sent.vars = vars
	return inv.finish(&sent, resp)
}

// call sends cl and unwraps the answer. A partial answer (exit 11) gives
// its data and the exit-11 error as partial, so the caller prints the data
// and still exits 11; every other failure is err. errors.As is used
// because a hook or a Sender may wrap the *Error it returns.
func (inv *invocation) call(cl *call) (data any, partial *Error, err error) {
	ans, err := inv.send(cl)
	if err != nil {
		if !errors.As(err, &partial) || partial.Exit != commandspec.ExitPartial || ans == nil {
			return nil, nil, err
		}
	}
	return ans.value(cl), partial, nil
}

// sendError maps a Sender's failure: an *Error as it is, else interrupted
// or unavailable.
func (inv *invocation) sendError(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if inv.ctx.Err() != nil {
		return interrupted()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(commandspec.CodeUnavailable, commandspec.ExitUnavailable, "the request timed out")
	}
	return foreign(commandspec.CodeUnavailable, commandspec.ExitUnavailable, err.Error())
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
// document does not say.
func (inv *invocation) finish(c *call, resp *Response) (*answer, error) {
	failed := len(resp.Errors) > 0 || resp.Status >= http.StatusMultipleChoices
	n := c.docNode()
	data, err := admitAnswer(c, n, resp)
	if err != nil {
		if !failed {
			return nil, err
		}
		resp.Data = json.RawMessage("null")
	}
	if len(inv.hooksFor(inv.list.Hooks.After, c.command)) > 0 {
		before := bytes.Clone(resp.Data) // a hook may write into Data itself
		if err := inv.runAfterHooks(c, resp); err != nil {
			return nil, err
		}
		if !bytes.Equal(before, resp.Data) {
			if data, err = inv.hookedAnswer(c, n, resp); err != nil {
				return nil, err
			}
		}
	}
	if len(resp.Errors) == 0 {
		if failed {
			return nil, inv.mapError(resp, GraphQLError{})
		}
		return &answer{Response: resp, data: data}, nil
	}
	e := inv.mapError(resp, resp.Errors[0])
	if ans := (&answer{Response: resp, data: data}); ans.rootValue(c) {
		e.Exit, e.Code = commandspec.ExitPartial, commandspec.CodePartial
		return ans, e
	}
	return nil, e
}

// mapError maps an error (its code at List.Errors.CodePath, else the HTTP
// status) to an exit code and a message.
func (inv *invocation) mapError(resp *Response, first GraphQLError) *Error {
	code := ""
	var plain any
	if b, err := json.Marshal(first); err == nil {
		_ = json.Unmarshal(b, &plain)
	}
	if v, ok, _ := jqx.One(inv.list.Errors.CodePath, plain, nil); ok {
		code = textOf(v)
	}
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
	msg := first.Message
	if msg == "" {
		msg = "the server answered HTTP " + strconv.Itoa(resp.Status)
	}
	// The server's message (or the list's for its code): the error line
	// replaces any value of the run in it.
	e := foreign(code, exit, errmap.Message(inv.list.Errors, code, msg))
	e.Path, e.RequestID = first.Path, reqID
	return e
}
