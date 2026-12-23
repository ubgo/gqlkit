package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// H55: a redirect loop with a relative Location was reported as "the
// endpoint is not a URL", since net/http then names the Location as the
// server wrote it, and the person looked for a fault in the app's host
// setting. Every way a redirect fails names its true reason, whatever the
// Location, and shows nothing of the Location but a host: its path, query
// and user info may hold a key.
func TestFailedRedirectNamesTheTrueReason(t *testing.T) {
	matrix(t)
	t.Parallel()
	const s = "Zq9Kx7mPw_v2"
	const notAURL = "it is not a URL"
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(target.Close)
	hangUp := strings.TrimPrefix(target.URL, "http://")
	stop := func(*http.Request, []*http.Request) error { return errors.New("redirects are off") }
	secret := "/k/" + s + "?token=" + s + "#" + s
	for _, tc := range []struct {
		name     string
		location string // {self} is the server itself
		check    func(*http.Request, []*http.Request) error
		want     string // {self} is its host
	}{
		{"loop, path", secret, nil, `Post a path of the server (not shown): stopped after 10 redirects`},
		{"loop, relative path", "next?token=" + s, nil, `Post a path of the server (not shown): stopped after 10 redirects`},
		{"loop, query alone", "?token=" + s, nil, `Post a path of the server (not shown): stopped after 10 redirects`},
		{"loop, no scheme", "//{self}" + secret, nil, `Post "{self}": stopped after 10 redirects`},
		{"loop, absolute", "http://u:" + s + "@{self}" + secret, nil, `Post "{self}": stopped after 10 redirects`},
		{"refused, path", secret, stop, `Post a path of the server (not shown): redirects are off`},
		{"refused, absolute", "http://{self}" + secret, stop, `Post "{self}": redirects are off`},
		{"to a server that is not there", "http://127.0.0.1:1" + secret, nil, `Post "127.0.0.1:1": dial tcp 127.0.0.1:1: connect: connection refused`},
		{"to a server that hangs up", "http://" + hangUp + secret, nil, `Post "` + hangUp + `": EOF`},
		{"to another scheme", "ftp://files.example.com" + secret, nil, `Post "files.example.com": unsupported protocol scheme "ftp"`},
		{"to a scheme with no host", "mailto:" + s, nil, `Post "{self}": the server redirects to an address (not shown) that names no http or https server`},
		{"to no host", "http://" + secret, nil, `Post "{self}": the server redirects to an address (not shown) that names no http or https server`},
		{"to no URL", "http://{self}/%zz" + s, nil, `Post "{self}": the server redirects to an address (not shown) that is not a URL`},
		{"to a bad port", "http://example.com:" + s, nil, `Post "{self}": the server redirects to an address (not shown) that is not a URL`},
	} {
		for _, status := range []int{301, 302, 303, 307, 308} {
			var self string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", strings.ReplaceAll(tc.location, "{self}", self))
				w.WriteHeader(status)
			}))
			self = strings.TrimPrefix(srv.URL, "http://")
			endpoint := "http://user:" + s + "@" + self + "/q/" + s + "?k=" + s
			client := &http.Client{CheckRedirect: tc.check}
			for way, send := range map[string]Sender{
				"HTTPSenderWith": HTTPSenderWith(client, endpoint, nil),
				"own Send": func(ctx context.Context, _ *cobra.Command, _ Request) (*Response, error) {
					req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader("{}"))
					if err != nil {
						return nil, err
					}
					resp, err := client.Do(req)
					if resp != nil {
						_ = resp.Body.Close()
					}
					return nil, fmt.Errorf("failed to execute request: %w", err)
				},
			} {
				var out, errOut bytes.Buffer
				a, err := Mount(appRoot(), decodeList(t, genList(t, shopSDL, shop...)), Options{Send: send, Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{}})
				if err != nil {
					t.Fatal(err)
				}
				code := a.Run([]string{"order", "get", "10"}) // no value of the run in net/http's own words
				got := result{code: code, stderr: errOut.String()}.errLine(t)
				label := fmt.Sprintf("%s, %d, %s", tc.name, status, way)
				want := "failed to execute request: " + strings.ReplaceAll(tc.want, "{self}", self)
				if status == http.StatusSeeOther && way == "HTTPSenderWith" && tc.check == nil && !strings.Contains(tc.want, "the server redirects") && !strings.Contains(tc.want, "scheme") {
					// J30: a 303 is not followed, wherever it leads.
					at := want
					for _, end := range []string{": stopped after 10 redirects", ": EOF", ": dial tcp 127.0.0.1:1: connect: connection refused"} {
						at = strings.TrimSuffix(at, end)
					}
					want = at + ": the server answered 303 with a redirect to this address, which is not followed: a 303 says that the request was handled, and sending it again could run it twice. Change the endpoint to one that answers itself"
				}
				if way == "own Send" && strings.Contains(tc.want, "names no http") {
					want = got.Message // the runner does not know this endpoint: only what is hidden is checked
				}
				if got.Message != want || code != commandspec.ExitUnavailable {
					t.Errorf("%s: exit %d\n got %s\nwant %s", label, code, got.Message, want)
				}
				if strings.Contains(errOut.String(), s) || way == "HTTPSenderWith" && strings.Contains(got.Message, notAURL) {
					t.Errorf("%s: %s", label, errOut.String())
				}
			}
			srv.Close()
		}
	}
}

// An endpoint that names no server is the app's mistake, and said so.
func TestEndpointWithoutAServerIsNotAURL(t *testing.T) {
	t.Parallel()
	for _, endpoint := range []string{"localhost:8080/query", "/graphql", "graphql", "http:///graphql", "", "http://bad host/x", "://x"} {
		_, err := HTTPSender(endpoint, nil)(context.Background(), nil, Request{Document: "{ a }"})
		if err == nil || !strings.HasSuffix(err.Error(), "the endpoint (not shown): it is not a URL") {
			t.Errorf("%q: %v", endpoint, err)
		}
	}
	// What an app wraps by itself, with no request behind it.
	if got := errorText(&url.Error{Op: "Get", URL: "/token", Err: errors.New("no route")}).String(); got != "Get a path of the server (not shown): no route" {
		t.Error(got)
	}
}
