package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// HTTPSender is a small default Sender for an app that only needs a plain
// POST of {query, variables} to url: prepare adds what the app needs to
// each request (an Authorization header, a User-Agent) and may refuse it.
// A refusal that is a *Error keeps its exit code (no token: exit 3 with
// commands.Exit(commandspec.ExitUnauthenticated, ...)); any other error is
// exit 8, as a transport failure. It makes one attempt with the context's
// deadline; an app that wants retries or other transports writes its own
// Sender. An answer that is not GraphQL is exit 1 (api_error) when its
// status is a success, whichever 2xx it is and whatever the body: a page of
// a gateway or an empty 204 never reads as done. With a failed status, a
// non-GraphQL error body ({"error":{"code",
// "message"}}, {"error":"..."}, {"code","message"}, {"message"}) keeps its
// code and message for the error mapping. The credentials the request
// carries, in a header or the URL, are secrets of the run (MarkSecret): no
// error line quotes one. A redirect to the same host name (another path or
// port, http to https) gets the same request again, a POST with its body and
// headers; one to another host, or from https to http, is not followed and is
// exit 8, naming the status and the host. So is a 303 wherever it leads: it
// says that the request was handled, so a mutation may have run.
func HTTPSender(url string, prepare func(*http.Request) error) Sender {
	return HTTPSenderWith(http.DefaultClient, url, prepare)
}

// requestIDHeaders are the response headers read as the request id.
var requestIDHeaders = []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid", "Cf-Ray"}

// HTTPSenderWith is HTTPSender with a given client. A client with its own
// CheckRedirect keeps that rule for redirects.
func HTTPSenderWith(client *http.Client, url string, prepare func(*http.Request) error) Sender {
	return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
		var refused error // what prepare said
		kept, body := keepBody(onItsHost(client))
		opts := []graphqlclient.ClientOption{graphqlclient.WithHTTPClient(kept), graphqlclient.WithRequestFunc(func(r *http.Request) error {
			if prepare != nil {
				refused = appError(prepare(r))
			}
			markRequest(r)
			return refused
		})}
		var t try
		res, err := graphqlclient.NewClient(url, opts...).Do(t.watch(markWritten(ctx)), req.Document, req.Variables)
		t.done(ctx, refused != nil || sentAway(err), err)
		switch {
		case refused != nil:
			return nil, refused
		case res == nil:
			return nil, transportFailure(url, appError(err))
		}
		return senderResponse(res, body.errors, err)
	}
}

// senderResponse is the runner's view of an answer; errs reads its errors
// whole, from the body again, so only where there are some. err is
// what the client made of a body that is not GraphQL.
func senderResponse(res *graphqlclient.Response, errs func() []GraphQLError, err error) (*Response, error) {
	out := &Response{Data: res.Data, Extensions: res.Extensions, Status: res.StatusCode}
	for _, k := range requestIDHeaders {
		if v := res.Header.Get(k); v != "" {
			out.RequestID = v
			break
		}
	}
	if len(res.Errors) > 0 { // none of a body the client could not read
		out.Errors = errs()
	}
	answered := len(out.Errors) > 0 || len(out.Data) > 0 && string(out.Data) != "null"
	var status *graphqlclient.HTTPError
	switch {
	case answered:
		return out, nil
	case errors.As(err, &status) && status.StatusCode >= http.StatusMultipleChoices:
		// List.Errors.HTTP maps the status; the body may say more.
		if code, msg := restError([]byte(status.Body)); code != "" || msg != "" {
			e := GraphQLError{Message: msg, plain: true}
			if code != "" {
				e.Extensions = map[string]any{codeExtension: code}
			}
			out.Errors = []GraphQLError{e}
		}
		return out, nil
	}
	return nil, noAnswer(out.RequestID)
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
