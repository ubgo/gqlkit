package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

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
		return nil, &Error{Code: commandspec.CodeAPIError, Message: "the answer is not a GraphQL response", Exit: commandspec.ExitAPIError, RequestID: out.RequestID}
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
