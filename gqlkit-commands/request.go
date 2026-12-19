package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/errmap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redacted replaces secrets in --trace, --dry-run and hook copies.
const redacted = "[redacted]"

// requestIDHeaders are the response headers read as the request id.
var requestIDHeaders = []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid", "Cf-Ray"}

// call is one GraphQL request.
type call struct {
	command string // command name, for hooks and messages
	field   string // root field to unwrap; "" keeps data whole
	kind    string // query or mutation
	doc     string
	vars    map[string]any
	// secretVars are variables shown as [redacted] in traces and hooks.
	secretVars map[string]bool
	sensitive  bool
	// noAuth sends no token (device login polls, public calls).
	noAuth bool
	// token overrides the resolved token (login verify).
	token string
}

// gqlError is one GraphQL error as sent.
type gqlError struct {
	Message    string         `json:"message"`
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
}

// answer is a decoded GraphQL response.
type answer struct {
	data      json.RawMessage
	errors    []gqlError
	status    int
	requestID string
}

// endpoint is the GraphQL URL; plain http only for server.insecureHosts.
func (inv *invocation) endpoint() (string, error) {
	host, err := inv.resolveHost()
	if err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimRight(host, "/") + inv.list.Server.Path)
	if err != nil || u.Host == "" {
		return "", usage("host %q is not a URL such as https://api.example.com", host)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !slices.Contains(inv.list.Server.InsecureHosts, u.Hostname()) {
			return "", usage("refusing plain http to %s: a token would travel in clear text; use https (plain http is only for %s)", u.Hostname(), strings.Join(inv.list.Server.InsecureHosts, ", "))
		}
	default:
		return "", usage("host %q must start with https://", host)
	}
	return u.String(), nil
}

// headers are the request headers: fixed ones from server.headers, the
// User-Agent and the auth header (unless noAuth).
func (inv *invocation) headers(c *call) (http.Header, error) {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Accept", "application/json")
	ua := inv.list.App.UserAgent
	if ua == "" {
		ua = inv.list.App.Name + "/" + inv.app.version + " gqlkit-commands/" + RunnerVersion
	}
	h.Set("User-Agent", ua)
	for _, k := range sortedKeys(inv.list.Server.Headers) {
		v, err := inv.expandHeader(inv.list.Server.Headers[k])
		if err != nil {
			return nil, err
		}
		h.Set(k, v)
	}
	if c.noAuth {
		return h, nil
	}
	tok := c.token
	if tok == "" {
		t, err := inv.resolveToken()
		if err != nil {
			return nil, err
		}
		tok = t
	}
	if tok != "" {
		scheme := commandspec.OrDefault(inv.list.Auth.Scheme, commandspec.DefaultAuthScheme)
		if scheme != "" {
			tok = scheme + " " + tok
		}
		h.Set(inv.list.Auth.Header, tok)
	}
	return h, nil
}

// expandHeader fills {env:NAME}, {value:NAME} and {version}.
func (inv *invocation) expandHeader(v string) (string, error) {
	var err error
	out := placeholder.ReplaceAllStringFunc(v, func(m string) string {
		inner := m[1 : len(m)-1]
		switch {
		case inner == "version":
			return inv.app.version
		case strings.HasPrefix(inner, "env:"):
			return inv.app.getenv(strings.TrimPrefix(inner, "env:"))
		case strings.HasPrefix(inner, "value:"):
			rv, e := inv.value(strings.TrimPrefix(inner, "value:"), false)
			if e != nil {
				err = e
			}
			return rv.str()
		}
		return m
	})
	return out, err
}

// send runs one call with retries, hooks and error mapping. On a GraphQL
// error with no usable data it returns an *Error; with partial data it
// returns the answer and an exit-11 *Error.
func (inv *invocation) send(c *call) (*answer, error) {
	endpoint, err := inv.endpoint()
	if err != nil {
		return nil, err
	}
	base, err := inv.headers(c)
	if err != nil {
		return nil, err
	}
	r := inv.list.Server.Retries
	maxTries := 1 + *r.Max
	backoff := r.Backoff.Duration
	timeout := inv.list.Server.Timeout.Duration
	if inv.g.timeout > 0 {
		timeout = inv.g.timeout
	} else if t := inv.app.getenv(inv.app.prefixed(commandspec.EnvTimeout)); t != "" {
		if d, err := time.ParseDuration(t); err == nil {
			timeout = d
		}
	}

	var lastErr error
	for attempt := 0; attempt < maxTries; attempt++ {
		h := base.Clone()
		vars := c.vars
		if err := inv.runBeforeHooks(c, h, &vars); err != nil {
			return nil, err
		}
		ans, sent, retryAfter, err := inv.attempt(endpoint, h, c, vars, timeout)
		if err == nil {
			return inv.finish(c, ans)
		}
		lastErr = err
		if !inv.retryable(c, err, sent) || attempt == maxTries-1 {
			break
		}
		wait := time.Duration(rand.Int64N(int64(backoff) + 1)) // full jitter
		if retryAfter > 0 {
			if retryAfter > r.MaxWait.Duration {
				return nil, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("the server asks to wait %s, longer than %s", retryAfter, r.MaxWait.Duration), Exit: commandspec.ExitRateLimited}
			}
			if retryAfter > wait {
				wait = retryAfter
			}
		}
		if inv.g.verbose {
			fmt.Fprintf(inv.app.errOut, "retry %d/%d in %s\n", attempt+1, maxTries-1, wait.Round(time.Millisecond))
		}
		if err := inv.app.sleep(inv.ctx, wait); err != nil {
			return nil, err
		}
		backoff *= 2
		if backoff > r.MaxBackoff.Duration {
			backoff = r.MaxBackoff.Duration
		}
	}
	return nil, inv.mapTransportError(lastErr)
}

// transportError is a failed attempt: a network error or a non-GraphQL
// HTTP answer.
type transportError struct {
	status    int
	err       error
	requestID string
	// code and message come from a non-GraphQL error body (an auth gate
	// or a proxy in front of the API), when it has one of the usual shapes.
	code, message string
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

func (e *transportError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return "HTTP " + strconv.Itoa(e.status)
}

// attempt sends once. sent is false when the request never left (dial,
// DNS, TLS), the only case a mutation is retried by default.
func (inv *invocation) attempt(endpoint string, h http.Header, c *call, vars map[string]any, timeout time.Duration) (*answer, bool, time.Duration, error) {
	body, err := json.Marshal(map[string]any{"query": c.doc, "variables": nonNil(vars)})
	if err != nil {
		return nil, false, 0, err
	}
	ctx, cancel := context.WithTimeout(inv.ctx, timeout)
	defer cancel()
	sent := false
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { sent = true }})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, false, 0, err
	}
	req.Header = h
	inv.traceRequest(c, h, vars)
	start := inv.app.now()
	resp, err := inv.app.client().Do(req)
	if err != nil {
		return nil, sent, 0, &transportError{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, 0, &transportError{err: err}
	}
	reqID := ""
	for _, k := range requestIDHeaders {
		if v := resp.Header.Get(k); v != "" {
			reqID = v
			break
		}
	}
	if inv.g.verbose || inv.g.trace {
		fmt.Fprintf(inv.app.errOut, "POST %s -> %d (%d B, %s)%s\n", endpoint, resp.StatusCode, len(raw), inv.app.now().Sub(start).Round(time.Millisecond), prefixIf(" request-id ", reqID))
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if json.Unmarshal(raw, &env) == nil && (len(env.Errors) > 0 || (len(env.Data) > 0 && string(env.Data) != "null")) {
		return &answer{data: env.Data, errors: env.Errors, status: resp.StatusCode, requestID: reqID}, true, 0, nil
	}
	if resp.StatusCode == http.StatusOK {
		return nil, true, 0, &transportError{status: resp.StatusCode, err: errors.New("the answer is not a GraphQL response"), requestID: reqID}
	}
	code, msg := restError(raw)
	return nil, true, retryAfter(resp.Header.Get("Retry-After"), inv.app.now()), &transportError{status: resp.StatusCode, requestID: reqID, code: code, message: msg}
}

func prefixIf(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// retryAfter reads a Retry-After header: seconds or an HTTP date.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// retryable applies server.retries.on and the mutation rule.
func (inv *invocation) retryable(c *call, err error, sent bool) bool {
	var te *transportError
	if !errors.As(err, &te) {
		return false
	}
	r := inv.list.Server.Retries
	if c.kind == commandspec.KindMutation {
		switch r.Mutations {
		case commandspec.MutationRetryNever:
			return false
		case commandspec.MutationRetryUnsent:
			if sent {
				return false
			}
		}
	}
	if te.status == 0 {
		return slices.Contains(r.On, commandspec.RetryNetwork) && inv.ctx.Err() == nil
	}
	return slices.Contains(r.On, strconv.Itoa(te.status))
}

// mapTransportError turns the last failed attempt into an exit code.
func (inv *invocation) mapTransportError(err error) error {
	var te *transportError
	if !errors.As(err, &te) {
		return err
	}
	if te.status == 0 {
		if inv.ctx.Err() != nil {
			return &Error{Code: CodeInterrupted, Message: "interrupted", Exit: commandspec.ExitInterrupted}
		}
		msg := "the server could not be reached"
		if errors.Is(te.err, context.DeadlineExceeded) {
			msg = "the request timed out"
		}
		return &Error{Code: CodeUnavailable, Message: msg, Exit: commandspec.ExitUnavailable}
	}
	exit := errmap.Code(inv.list.Errors, te.code, te.status)
	code := te.code
	if code == "" {
		code = commandspec.ExitNames[exit]
	}
	if code == "" {
		code = inv.list.Errors.Exits[strconv.Itoa(exit)]
	}
	msg := fmt.Sprintf("the server answered HTTP %d", te.status)
	switch {
	case te.message != "":
		msg = te.message
	case te.err != nil:
		msg = te.err.Error()
	}
	return &Error{Code: code, Message: errmap.Message(inv.list.Errors, code, msg), Exit: exit, RequestID: te.requestID}
}

// finish maps GraphQL errors and runs the after hooks.
func (inv *invocation) finish(c *call, ans *answer) (*answer, error) {
	if err := inv.runAfterHooks(c, ans); err != nil {
		return nil, err
	}
	if len(ans.errors) == 0 {
		return ans, nil
	}
	e := inv.mapGraphQLError(ans)
	if inv.rootValue(c, ans) {
		e.Exit, e.Code = commandspec.ExitPartial, CodePartial
		return ans, e
	}
	return nil, e
}

// rootValue reports whether the answer carries a non-null root field.
func (inv *invocation) rootValue(c *call, ans *answer) bool {
	if len(ans.data) == 0 || string(ans.data) == "null" {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(ans.data, &m) != nil {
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

// mapGraphQLError maps the first error's code to an exit code.
func (inv *invocation) mapGraphQLError(ans *answer) *Error {
	first := ans.errors[0]
	code := ""
	var plain any
	if b, err := json.Marshal(first); err == nil {
		_ = json.Unmarshal(b, &plain)
	}
	if v, ok, _ := jqx.One(inv.list.Errors.CodePath, plain, nil); ok {
		code = fmt.Sprint(v)
	}
	status := 0
	if ans.status != http.StatusOK {
		status = ans.status
	}
	exit := errmap.Code(inv.list.Errors, code, status)
	reqID := ans.requestID
	if rid, ok := first.Extensions["requestId"].(string); ok && reqID == "" {
		reqID = rid
	}
	if code == "" {
		code = commandspec.ExitNames[exit]
	}
	return &Error{Code: code, Message: errmap.Message(inv.list.Errors, code, first.Message), Exit: exit, Path: first.Path, RequestID: reqID}
}

// unwrap decodes the answer's data (ordered) and returns the root field's
// value, or the whole data object when output.unwrap is off or no field.
func (inv *invocation) unwrap(c *call, ans *answer) (any, error) {
	if len(ans.data) == 0 {
		return nil, nil
	}
	data, err := output.Decode(ans.data)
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

// traceRequest prints the document and variables (secrets redacted) and
// the headers (auth redacted) with --trace.
func (inv *invocation) traceRequest(c *call, h http.Header, vars map[string]any) {
	if !inv.g.trace {
		return
	}
	hdr := map[string]string{}
	for k := range h {
		hdr[k] = h.Get(k)
		if strings.EqualFold(k, inv.list.Auth.Header) {
			hdr[k] = redacted
		}
	}
	_ = output.WriteJSONLine(inv.app.errOut, map[string]any{"document": c.doc, "variables": redactVars(vars, c.secretVars), "headers": hdr})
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
