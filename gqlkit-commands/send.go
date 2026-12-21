package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/errmap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redacted replaces secrets in --dry-run and hook copies.
const redacted = "[redacted]"

// Request is one GraphQL request the runner asks the app to send.
type Request struct {
	// Command is the running command's name ("todo list"); "" for a lookup
	// made outside one.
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
	Message    string         `json:"message"`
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
}

// send runs one call through the before hooks, the app's Sender, the after
// hooks and the error mapping. On a GraphQL error with no usable data it
// returns an *Error; with partial data it returns the answer and an
// exit-11 *Error.
func (inv *invocation) send(c *call) (*Response, error) {
	vars := c.vars
	if err := inv.runBeforeHooks(c, &vars); err != nil {
		return nil, err
	}
	req := Request{Command: c.command, Operation: c.field, Kind: c.kind, Document: c.doc, Variables: nonNil(vars), Sensitive: c.sensitive}
	resp, err := inv.app.opts.Send(inv.ctx, inv.cmd, req)
	if err != nil {
		return nil, inv.sendError(err)
	}
	if resp == nil {
		return nil, &Error{Code: CodeAPIError, Message: "the sender returned no answer", Exit: commandspec.ExitAPIError}
	}
	return inv.finish(c, resp)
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
	data, err = inv.unwrap(cl, ans)
	if err != nil {
		return nil, nil, err
	}
	return data, partial, nil
}

// sendError maps a Sender's failure: an *Error as it is, else interrupted
// or unavailable.
func (inv *invocation) sendError(err error) error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if inv.ctx.Err() != nil {
		return &Error{Code: CodeInterrupted, Message: "interrupted", Exit: commandspec.ExitInterrupted}
	}
	msg := err.Error()
	if errors.Is(err, context.DeadlineExceeded) {
		msg = "the request timed out"
	}
	return &Error{Code: CodeUnavailable, Message: msg, Exit: commandspec.ExitUnavailable}
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// finish runs the after hooks and maps GraphQL errors.
func (inv *invocation) finish(c *call, resp *Response) (*Response, error) {
	if err := inv.runAfterHooks(c, resp); err != nil {
		return nil, err
	}
	if len(resp.Errors) == 0 {
		if resp.Status >= 300 {
			return nil, inv.mapError(resp, GraphQLError{})
		}
		return resp, nil
	}
	e := inv.mapError(resp, resp.Errors[0])
	if inv.rootValue(c, resp) {
		e.Exit, e.Code = commandspec.ExitPartial, CodePartial
		return resp, e
	}
	return nil, e
}

// rootValue reports whether the answer carries a non-null root field.
func (inv *invocation) rootValue(c *call, resp *Response) bool {
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(resp.Data, &m) != nil {
		return false
	}
	if c.field == "" {
		// A raw document (api graphql): partial only when some root field
		// has data; every field null is a plain failure, not exit 11.
		for _, v := range m {
			if string(v) != "null" {
				return true
			}
		}
		return false
	}
	v, ok := m[c.field]
	return ok && string(v) != "null"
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
		code = fmt.Sprint(v)
	}
	status := 0
	if resp.Status != 0 && resp.Status != http.StatusOK {
		status = resp.Status
	}
	exit := errmap.Code(inv.list.Errors, code, status)
	reqID := resp.RequestID
	if rid, ok := first.Extensions["requestId"].(string); ok && reqID == "" {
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
		msg = fmt.Sprintf("the server answered HTTP %d", resp.Status)
	}
	return &Error{Code: code, Message: errmap.Message(inv.list.Errors, code, msg), Exit: exit, Path: first.Path, RequestID: reqID}
}

// unwrap decodes the answer's data (ordered) and returns the root field's
// value, or the whole data object when List.Output.Unwrap is off or no field.
func (inv *invocation) unwrap(c *call, resp *Response) (any, error) {
	if resp == nil || len(resp.Data) == 0 {
		return nil, nil
	}
	data, err := output.Decode(resp.Data)
	if err != nil {
		return nil, err
	}
	if c.field == "" || !commandspec.IsTrue(inv.list.Output.Unwrap) {
		return data, nil
	}
	if o, ok := data.(*output.Object); ok {
		v, _ := o.Get(c.field)
		return v, nil
	}
	return data, nil
}

// redactVars copies variables with the secret ones replaced. Keys of
// secret are argument names: "value", or "input.password" inside an input
// object variable.
func redactVars(vars map[string]any, secret map[string]bool) map[string]any {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		out[k] = cloneAny(v)
	}
	for name := range secret {
		parts := strings.Split(name, ".")
		var cur any = out
		for i, p := range parts {
			m, ok := cur.(map[string]any)
			if !ok {
				break
			}
			if _, has := m[p]; !has {
				break
			}
			if i == len(parts)-1 {
				m[p] = redacted
				break
			}
			cur = m[p]
		}
	}
	return out
}

// cloneAny deep-copies plain maps and slices.
func cloneAny(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[k] = cloneAny(x)
		}
		return m
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = cloneAny(x)
		}
		return out
	}
	return v
}

// HTTPSender is a small default Sender for an app that only needs a plain
// POST of {query, variables} to url: prepare adds what the
// app needs to each request (an Authorization header, a User-Agent) and
// may refuse with an error (no token). It makes one attempt with the
// context's deadline; an app that wants retries or other transports
// writes its own Sender. A non-GraphQL error body ({"error":{"code",
// "message"}}, {"error":"..."}, {"code","message"}, {"message"}) keeps its
// code and message for the error mapping.
func HTTPSender(url string, prepare func(*http.Request) error) Sender {
	return HTTPSenderWith(http.DefaultClient, url, prepare)
}

// requestIDHeaders are the response headers read as the request id.
var requestIDHeaders = []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid", "Cf-Ray"}

// HTTPSenderWith is HTTPSender with a given client.
func HTTPSenderWith(client *http.Client, url string, prepare func(*http.Request) error) Sender {
	return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
		return postGraphQL(ctx, client, url, prepare, req)
	}
}

func postGraphQL(ctx context.Context, client *http.Client, url string, prepare func(*http.Request) error, req Request) (*Response, error) {
	body := map[string]any{"query": req.Document, "variables": nonNil(req.Variables)}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/json")
	if prepare != nil {
		if err := prepare(hr); err != nil {
			return nil, err
		}
	}
	res, err := client.Do(hr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	out := &Response{Status: res.StatusCode}
	for _, k := range requestIDHeaders {
		if v := res.Header.Get(k); v != "" {
			out.RequestID = v
			break
		}
	}
	if json.Unmarshal(raw, out) == nil && (len(out.Errors) > 0 || (len(out.Data) > 0 && string(out.Data) != "null")) {
		return out, nil
	}
	if res.StatusCode == http.StatusOK {
		return nil, &Error{Code: CodeAPIError, Message: "the answer is not a GraphQL response", Exit: commandspec.ExitAPIError, RequestID: out.RequestID}
	}
	code, msg := restError(raw)
	e := GraphQLError{Message: msg}
	if code != "" {
		e.Extensions = map[string]any{"code": code}
	}
	if msg == "" && code == "" {
		out.Errors = nil
		return out, nil
	}
	out.Errors = []GraphQLError{e}
	return out, nil
}

// restError reads the code and message of the usual non-GraphQL error
// bodies: {"error":{"code","message"}}, {"error":"message"},
// {"code","message"} and {"message"}. Anything else gives "", "".
func restError(raw []byte) (code, msg string) {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Code    any             `json:"code"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return "", ""
	}
	if len(body.Error) > 0 {
		var nested struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		}
		var s string
		switch {
		case json.Unmarshal(body.Error, &s) == nil:
			return "", s
		case json.Unmarshal(body.Error, &nested) == nil:
			return scalarCode(nested.Code), nested.Message
		}
	}
	return scalarCode(body.Code), body.Message
}

// scalarCode is a code field that may be a string or a number.
func scalarCode(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}
