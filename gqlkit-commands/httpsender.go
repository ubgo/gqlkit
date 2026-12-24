package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// HTTPSender posts {query, variables} to url, once and without a timeout of its
// own. prepare adds what the app needs (an Authorization header) and may refuse
// the request; a refusal that is a *Error keeps its exit code. The credentials
// of the request, in a header or the URL, are secrets of the run.
//
// An answer that is not GraphQL is an error whatever its status, so a gateway's
// page never reads as done. {"error":{"code","message"}}, {"error":"..."} and
// {"code","message"} keep their code and message. A redirect to the same host
// gets the same request again. One to another host or from https to http is not
// followed, since it would get the credentials, and neither is a 303, which
// says that the request was handled.
func HTTPSender(url string, prepare func(*http.Request) error) Sender {
	return HTTPSenderWith(http.DefaultClient, url, prepare)
}

// HTTPSenderWith is HTTPSender with a given client. One with a CheckRedirect of
// its own keeps that rule.
func HTTPSenderWith(client *http.Client, url string, prepare func(*http.Request) error) Sender {
	held := *client
	if held.CheckRedirect == nil {
		held.CheckRedirect = sameHost
	}
	return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
		r, sent, err := httpRequest(ctx, url, req)
		if err == nil && prepare != nil {
			err = prepare(r)
		}
		if err != nil {
			return nil, &notSent{err}
		}
		markRequest(r)
		res, err := held.Do(r)
		if err != nil {
			err = transportError(err)
			if !*sent {
				err = &notSent{err}
			}
			return nil, err
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return nil, fmt.Errorf("the answer of %s broke off", r.URL.Host)
		}
		return readAnswer(res, body)
	}
}

// notSent is an error of a request that never left, so no change can have run.
type notSent struct{ error }

func (e *notSent) Unwrap() error { return e.error }

// httpRequest is the request; sent tells later whether a server got its headers.
func httpRequest(ctx context.Context, url string, req Request) (r *http.Request, sent *bool, err error) {
	vars := req.Variables
	if vars == nil {
		vars = map[string]any{}
	}
	body, err := output.Marshal(map[string]any{"query": req.Document, "variables": vars})
	if err != nil {
		return nil, nil, err
	}
	sent = new(bool)
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteHeaders: func() { *sent = true },
		// A client's own transport or its cookie jar may add credentials.
		WroteHeaderField: func(name string, values []string) { MarkSecret(ctx, headerSecrets(name, values)...) },
	})
	r, err = http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, nil, errors.New("the endpoint is not a URL") // the error quotes it, and it may hold a key
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/graphql-response+json, application/json")
	return r, sent, nil
}

// requestIDs are the response headers read as the request id.
var requestIDs = []string{"X-Request-Id", "Request-Id", "X-Amzn-Requestid", "Cf-Ray"}

func readAnswer(res *http.Response, body []byte) (*Response, error) {
	out := &Response{Status: res.StatusCode}
	for _, name := range requestIDs {
		if out.RequestID == "" {
			out.RequestID = res.Header.Get(name)
		}
	}
	var answer struct {
		Data       json.RawMessage `json:"data"`
		Errors     []GraphQLError  `json:"errors"`
		Extensions map[string]any  `json:"extensions"`
	}
	if json.Unmarshal(body, &answer) == nil && (len(answer.Errors) > 0 || len(answer.Data) > 0 && string(answer.Data) != "null") {
		out.Data, out.Errors, out.Extensions = answer.Data, answer.Errors, answer.Extensions
		return out, nil
	}
	if e := plainError(body); e != nil {
		out.Errors = []GraphQLError{*e}
		return out, nil
	}
	if res.StatusCode >= http.StatusMultipleChoices {
		return out, nil // the status says what is wrong
	}
	return nil, &Error{Code: CodeAPIError, Message: "the answer is not a GraphQL response", Exit: ExitAPIError, RequestID: out.RequestID}
}

// plainError is the usual error body of a server or a proxy that does not speak
// GraphQL, or nil.
func plainError(body []byte) *GraphQLError {
	type said struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	}
	var b struct {
		said
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &b) != nil {
		return nil
	}
	if len(b.Error) > 0 && json.Unmarshal(b.Error, &b.Message) != nil {
		var inner said
		_ = json.Unmarshal(b.Error, &inner)
		b.said = inner
	}
	if b.Message == "" && b.Code == nil {
		return nil
	}
	e := &GraphQLError{Message: b.Message}
	if b.Code != nil {
		e.Extensions = map[string]any{"code": output.Text(b.Code)}
	}
	return e
}

// transportError is why a request got no answer, with the host alone: the URL
// Go quotes may hold a key in its login, path or query.
func transportError(err error) error {
	var refused *redirectError
	var ue *url.Error
	switch {
	case errors.As(err, &refused):
		return refused
	case !errors.As(err, &ue):
		return err
	}
	host := "the server"
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		host = u.Host
	}
	if ue.Timeout() {
		return fmt.Errorf("%s did not answer in time", host)
	}
	if strings.Contains(ue.Err.Error(), "Location header") {
		return fmt.Errorf("%s redirects to an address that is no URL", host)
	}
	return fmt.Errorf("cannot reach %s: %w", host, ue.Err)
}

type redirectError struct{ why string }

func (e *redirectError) Error() string { return e.why }

const maxRedirects = 10

// sameHost lets a redirect on the first request's host through as the same
// request: Go would send a GET without a body after a 301 or 302.
func sameHost(next *http.Request, via []*http.Request) error {
	first, status := via[0], next.Response.StatusCode
	refuse := func(why string) error {
		return &redirectError{fmt.Sprintf("%s answered %d with a redirect %s", via[len(via)-1].URL.Host, status, why)}
	}
	switch {
	case status == http.StatusSeeOther:
		return refuse("that says the request was handled; it is not followed, since that could run it twice. Change the endpoint to one that answers itself")
	case !strings.EqualFold(next.URL.Hostname(), first.URL.Hostname()):
		return refuse("to " + next.URL.Host + ", which is not followed: it would get the request with its credentials. If it is the right server, change the endpoint")
	case via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme != "https":
		return refuse("from https to " + next.URL.Scheme + ", which is not followed: the credentials would go unencrypted. Change the endpoint")
	case len(via) >= maxRedirects:
		return refuse(fmt.Sprintf("too many: %d", maxRedirects))
	}
	if next.Body == nil && first.GetBody != nil {
		body, err := first.GetBody()
		if err != nil {
			return err
		}
		next.Body, next.GetBody, next.ContentLength = body, first.GetBody, first.ContentLength
	}
	next.Method = first.Method
	for name, values := range first.Header {
		if _, has := next.Header[name]; !has && name != "Cookie" { // the jar may have new ones
			next.Header[name] = values
		}
	}
	if next.URL.User == nil {
		next.URL.User = first.URL.User
	}
	markRequest(next)
	return nil
}

// markRequest makes the credentials of a request secrets of the run.
func markRequest(r *http.Request) {
	for name, values := range r.Header {
		MarkSecret(r.Context(), headerSecrets(name, values)...)
	}
	secrets := []string{}
	if password, ok := r.URL.User.Password(); ok {
		secrets = append(secrets, password)
	}
	for _, values := range r.URL.Query() {
		secrets = append(secrets, values...)
	}
	for _, s := range secrets {
		if len(s) >= wholeWord { // a shorter one is a setting: v=2
			MarkSecret(r.Context(), s)
		}
	}
}

// plainHeaders say how a request is sent. Any other header may be the app's
// credential, whatever its name.
const plainHeaders = " accept accept-charset accept-encoding accept-language cache-control connection content-encoding content-length content-type date expect host origin pragma te traceparent trailer transfer-encoding upgrade user-agent x-request-id request-id "

// headerSecrets are the credentials of one header: its value, and the parts of
// it that a server may quote alone.
func headerSecrets(name string, values []string) []string {
	if strings.HasPrefix(name, ":") || strings.Contains(plainHeaders, " "+strings.ToLower(name)+" ") {
		return nil
	}
	var out []string
	for _, v := range values {
		out = append(out, v)
		if _, password, ok := (&http.Request{Header: http.Header{"Authorization": {v}}}).BasicAuth(); ok {
			out = append(out, password)
		}
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(" ;,", r) }) {
			if _, value, ok := strings.Cut(part, "="); ok && strings.Trim(value, `="`) != "" {
				part = strings.Trim(value, `"`) // a cookie, or a field of a Digest
			}
			out = append(out, part)
		}
	}
	kept := out[:0]
	for _, v := range out {
		if len(v) >= wholeWord && !strings.Contains(schemes, " "+strings.ToLower(v)+" ") {
			kept = append(kept, v)
		}
	}
	return kept
}

// schemes are the words before a credential, and settings that are none.
const schemes = " apikey api-key basic bearer digest dpop key negotiate ntlm oauth signature token true false null none "
