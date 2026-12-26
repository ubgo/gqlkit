// Package graphqlclient provides a lightweight HTTP client for executing GraphQL
// queries and mutations against a remote endpoint. It implements the
// builder.GraphQLClient interface so it can be used directly with the generated
// SDK builders. Configuration is done via functional options (WithHTTPClient,
// WithHeader, WithAuthToken, etc.).
package graphqlclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
)

// Client sends GraphQL requests over HTTP to a single endpoint. It holds
// persistent headers (e.g. auth tokens) and an optional custom http.Client.
type Client struct {
	endpoint   string            // full URL of the GraphQL endpoint
	httpClient *http.Client      // underlying HTTP transport; defaults to http.DefaultClient
	headers    map[string]string // headers attached to every outgoing request
	prepare    []func(*http.Request) error
}

// ClientOption is a functional option for configuring a Client at creation time.
type ClientOption func(*Client)

// NewClient creates a new GraphQL client pointed at the given endpoint.
// Any number of ClientOption values can be passed to customise the client.
func NewClient(endpoint string, opts ...ClientOption) *Client {
	c := &Client{
		endpoint:   endpoint,
		httpClient: http.DefaultClient,
		headers:    make(map[string]string),
	}

	for _, opt := range opts {
		opt(c)
	}

	return c
}

// WithHTTPClient replaces http.DefaultClient — use it for timeouts, proxies,
// TLS settings or a test transport.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(c *Client) {
		c.httpClient = httpClient
	}
}

// WithHeader sets one header on every request (later options with the same
// key overwrite earlier ones).
func WithHeader(key, value string) ClientOption {
	return func(c *Client) {
		c.headers[key] = value
	}
}

// WithHeaders sets every key/value in headers on every request, with the
// same last-wins semantics as WithHeader.
func WithHeaders(headers map[string]string) ClientOption {
	return func(c *Client) {
		for key, value := range headers {
			c.headers[key] = value
		}
	}
}

// WithAuthToken sets `Authorization: Bearer <token>` on every request,
// overwriting any Authorization header set by an earlier option.
func WithAuthToken(token string) ClientOption {
	return func(c *Client) {
		c.headers["Authorization"] = "Bearer " + token
	}
}

// WithRequestFunc calls f on every request just before it is sent, after the
// headers of the other options are set: for what is only known then, such as
// a fresh token. An error from f stops the request and is returned as it is.
func WithRequestFunc(f func(*http.Request) error) ClientOption {
	return func(c *Client) {
		c.prepare = append(slices.Clip(c.prepare), f) // a copy of the client may add its own
	}
}

// graphQLRequest is the JSON body sent to the GraphQL endpoint.
type graphQLRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables,omitempty"`
}

// GraphQLError represents a single error entry returned in a GraphQL response.
type GraphQLError struct {
	Message    string                 `json:"message"`
	Locations  []GraphQLErrorLocation `json:"locations,omitempty"`
	Path       []interface{}          `json:"path,omitempty"`
	Extensions map[string]interface{} `json:"extensions,omitempty"`
}

// GraphQLErrorLocation represents the location of a GraphQL error
type GraphQLErrorLocation struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// UnmarshalJSON reads the message whatever stands beside it: PHP writes empty
// extensions as [], and a field of another shape is left empty. A message
// that is no text, or an error that is no object, is the message as it came,
// so that one odd error does not hide the others.
func (e *GraphQLError) UnmarshalJSON(b []byte) error {
	var in struct{ Message, Locations, Path, Extensions json.RawMessage }
	if err := json.Unmarshal(b, &in); err != nil {
		in.Message = b
	}
	*e = GraphQLError{}
	if len(in.Message) > 0 && json.Unmarshal(in.Message, &e.Message) != nil {
		e.Message = string(in.Message)
	}
	_ = json.Unmarshal(in.Locations, &e.Locations)
	_ = json.Unmarshal(in.Path, &e.Path)
	_ = json.Unmarshal(in.Extensions, &e.Extensions)
	return nil
}

// Error implements the error interface; the message alone, without
// locations or path.
func (e GraphQLError) Error() string {
	return e.Message
}

// GraphQLErrors is a slice of GraphQLError that implements the error interface,
// joining all messages when there are multiple errors.
type GraphQLErrors []GraphQLError

// Error implements the error interface: "" for none, the single message for
// one, and all messages joined for several.
func (e GraphQLErrors) Error() string {
	if len(e) == 0 {
		return ""
	}
	if len(e) == 1 {
		return e[0].Message
	}
	var msgs []string
	for _, err := range e {
		msgs = append(msgs, err.Message)
	}
	return fmt.Sprintf("multiple errors: %v", msgs)
}

// HTTPError is returned when the endpoint answers with a non-200 status AND
// a body that is not a GraphQL response (no `data`, no `errors`) — a proxy
// error page, a 401 from an auth gateway, a 500 HTML page. StatusCode and Body
// are kept verbatim for diagnosis.
//
// A non-200 response that DOES carry a GraphQL body is not an HTTPError: gqlgen
// and other servers answer validation failures with HTTP 422 plus
// `{"errors":[...]}`, and those errors are returned as GraphQLErrors so callers
// handle them like any other GraphQL error.
type HTTPError struct {
	StatusCode int
	Body       string
}

// Error implements the error interface.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("unexpected status code: %d, body: %s", e.StatusCode, e.Body)
}

// Response is one answer of the endpoint: the GraphQL envelope with the HTTP
// status and headers it came with (a request id, a rate limit).
type Response struct {
	Data       json.RawMessage        `json:"data"`
	Errors     GraphQLErrors          `json:"errors,omitempty"`
	Extensions map[string]interface{} `json:"extensions,omitempty"`
	StatusCode int                    `json:"-"`
	Header     http.Header            `json:"-"`
}

// isGraphQL reports whether the body carried GraphQL content: errors, or a
// data member that is not JSON null.
func (r *Response) isGraphQL() bool {
	return len(r.Errors) > 0 || (len(r.Data) > 0 && string(r.Data) != "null")
}

// Do sends one GraphQL request and returns the whole answer. GraphQL errors
// are in Response.Errors, not in the returned error.
//
// Decision order (Execute, RawQuery and ExecuteWithPartialData use Do, so
// they can never disagree): a body that decodes as a GraphQL response is
// returned whatever the HTTP status; otherwise a non-200 status becomes
// *HTTPError; otherwise (200 with an undecodable body) a decode error is
// returned. Once the whole answer has arrived the Response is not nil: it has
// the status and headers, also beside an error.
func (c *Client) Do(ctx context.Context, query string, variables map[string]interface{}) (*Response, error) {
	body, err := json.Marshal(graphQLRequest{Query: query, Variables: variables})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range c.headers {
		req.Header.Set(key, value)
	}

	for _, f := range c.prepare {
		if err := f(req); err != nil {
			return nil, err
		}
	}

	// Go repeats a POST as a GET without its body after a 301, 302 or 303.
	var lost error
	client := *c.httpClient
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.Method != http.MethodPost {
			lost = fmt.Errorf("the server redirects to %s://%s%s, and a redirect of this kind loses the request: use that address", next.URL.Scheme, next.URL.Host, next.URL.Path)
			return lost
		}
		if c.httpClient.CheckRedirect != nil {
			return c.httpClient.CheckRedirect(next, via)
		}
		if len(via) >= 10 {
			lost = fmt.Errorf("the server redirects without end")
		}
		return lost
	}
	resp, err := client.Do(req)
	if lost != nil {
		return nil, lost
	}
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}
	// The body is read in full below; a Close error cannot change what was
	// already read.
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusSwitchingProtocols { // its body is the open connection
		return &Response{StatusCode: resp.StatusCode, Header: resp.Header}, &HTTPError{StatusCode: resp.StatusCode}
	}
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", &url.Error{Op: "Post", URL: req.URL.Redacted(), Err: err})
	}

	gqlResp := &Response{StatusCode: resp.StatusCode, Header: resp.Header}
	envelope := struct {
		*Response
		Extensions json.RawMessage `json:"extensions"` // [] from PHP, when empty
	}{Response: gqlResp}
	decodeErr := json.Unmarshal(respBody, &envelope)
	_ = json.Unmarshal(envelope.Extensions, &gqlResp.Extensions)
	if decodeErr == nil && gqlResp.isGraphQL() {
		return gqlResp, nil
	}
	// What a failed decode left behind is not an answer.
	answered := &Response{StatusCode: resp.StatusCode, Header: resp.Header}
	if resp.StatusCode != http.StatusOK {
		return answered, &HTTPError{StatusCode: resp.StatusCode, Body: string(respBody)}
	}
	if decodeErr != nil {
		return answered, fmt.Errorf("failed to unmarshal response: %w", decodeErr)
	}
	return gqlResp, nil
}

// answered is an error when the server answered in JSON with neither data nor
// errors: something else than GraphQL answered, and nothing ran.
func (r *Response) answered() error {
	if r.isGraphQL() {
		return nil
	}
	return fmt.Errorf("the response has neither data nor errors")
}

// Execute sends a GraphQL request (query or mutation) to the configured
// endpoint and JSON-unmarshals the response's `data` object (not the whole
// envelope) into result. GraphQL-level errors — including those a server
// sends with a non-200 status such as 422 — are returned as GraphQLErrors;
// a non-GraphQL non-200 response is returned as *HTTPError, and JSON with
// neither data nor errors is an error.
func (c *Client) Execute(ctx context.Context, query string, variables map[string]interface{}, result interface{}) error {
	gqlResp, err := c.Do(ctx, query, variables)
	if err != nil {
		return err
	}
	if len(gqlResp.Errors) > 0 {
		return gqlResp.Errors
	}
	if err := gqlResp.answered(); err != nil {
		return err
	}
	if result != nil && gqlResp.Data != nil {
		if err := json.Unmarshal(gqlResp.Data, result); err != nil {
			return fmt.Errorf("failed to unmarshal data: %w", err)
		}
	}
	return nil
}

// RawQuery executes a GraphQL query and returns the raw JSON `data` object
// (e.g. {"ping":"pong"}) without unmarshalling it into a concrete type.
// Useful for dynamic queries.
func (c *Client) RawQuery(ctx context.Context, query string, variables map[string]interface{}) (json.RawMessage, error) {
	// Execute already unwraps the envelope, so decode the data object itself
	// — wrapping it in another {data: ...} struct always yielded "".
	var data json.RawMessage
	if err := c.Execute(ctx, query, variables, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// ExecuteWithPartialData performs the request and returns the raw JSON `data`
// payload alongside any GraphQL errors. Unlike Execute, it does NOT
// short-circuit when errors are present — both can be non-nil simultaneously.
//
// This is the entry point the batch package uses so partial-success batches
// still populate the caller's destination struct even when one alias errored.
// The error return is reserved for transport, *HTTPError and decode failures
// where no usable GraphQL response exists.
func (c *Client) ExecuteWithPartialData(
	ctx context.Context,
	query string,
	variables map[string]interface{},
) (json.RawMessage, GraphQLErrors, error) {
	gqlResp, err := c.Do(ctx, query, variables)
	if err != nil {
		return nil, nil, err
	}
	return gqlResp.Data, gqlResp.Errors, gqlResp.answered()
}
