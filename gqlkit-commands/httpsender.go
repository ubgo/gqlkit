package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// HTTPSender is a small default Sender for an app that only needs a plain
// POST of {query, variables} to url: prepare adds what the app needs to
// each request (an Authorization header, a User-Agent) and may refuse it.
// A refusal that is a *Error keeps its exit code (no token: exit 3 with
// commands.Exit(commandspec.ExitUnauthenticated, ...)); any other error is
// exit 8, as a transport failure. It makes one attempt with the context's
// deadline; an app that wants retries or other transports writes its own
// Sender. A non-GraphQL error body ({"error":{"code",
// "message"}}, {"error":"..."}, {"code","message"}, {"message"}) keeps its
// code and message for the error mapping.
func HTTPSender(url string, prepare func(*http.Request) error) Sender {
	return HTTPSenderWith(http.DefaultClient, url, prepare)
}

// requestIDHeaders are the response headers read as the request id.
var requestIDHeaders = []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid", "Cf-Ray"}

// HTTPSenderWith is HTTPSender with a given client.
func HTTPSenderWith(client *http.Client, url string, prepare func(*http.Request) error) Sender {
	opts := []graphqlclient.ClientOption{graphqlclient.WithHTTPClient(client)}
	if prepare != nil {
		opts = append(opts, graphqlclient.WithRequestFunc(prepare))
	}
	c := graphqlclient.NewClient(url, opts...)
	return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
		res, err := c.Do(ctx, req.Document, req.Variables)
		if res == nil {
			return nil, endpointHidden(err)
		}
		return senderResponse(res, err)
	}
}

// endpointHidden is a transport error with the endpoint said as its host
// and path only: Go's error quotes the whole URL, and its query string
// (some APIs take a key there), user info and fragment may hold a
// secret. A URL that does not parse is not shown at all. The error still
// unwraps to the same causes (a deadline stays a deadline).
func endpointHidden(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	where := "(the endpoint, not shown)"
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		where = u.Host + u.Path
	}
	msg := strings.ReplaceAll(err.Error(), strconv.Quote(ue.URL), strconv.Quote(where))
	msg = strings.ReplaceAll(msg, ue.URL, where)
	return &transportError{msg: msg, err: err}
}

// transportError is a Sender's transport failure with its text made safe
// (endpointHidden); it unwraps to the original error.
type transportError struct {
	msg string
	err error
}

func (e *transportError) Error() string { return e.msg }
func (e *transportError) Unwrap() error { return e.err }

// senderResponse is the runner's view of an answer; err is what the client
// made of a body that is not GraphQL.
func senderResponse(res *graphqlclient.Response, err error) (*Response, error) {
	out := &Response{Data: res.Data, Extensions: res.Extensions, Status: res.StatusCode}
	for _, k := range requestIDHeaders {
		if v := res.Header.Get(k); v != "" {
			out.RequestID = v
			break
		}
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, GraphQLError{Message: e.Message, Path: e.Path, Extensions: e.Extensions})
	}
	answered := len(out.Errors) > 0 || len(out.Data) > 0 && string(out.Data) != "null"
	var status *graphqlclient.HTTPError
	switch {
	case answered:
		return out, nil
	case errors.As(err, &status):
		// List.Errors.HTTP maps the status; the body may say more.
		if code, msg := restError([]byte(status.Body)); code != "" || msg != "" {
			e := GraphQLError{Message: msg}
			if code != "" {
				e.Extensions = map[string]any{codeExtension: code}
			}
			out.Errors = []GraphQLError{e}
		}
		return out, nil
	}
	e := failure(commandspec.CodeAPIError, commandspec.ExitAPIError, "the answer is not a GraphQL response")
	e.RequestID = out.RequestID
	return nil, e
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
