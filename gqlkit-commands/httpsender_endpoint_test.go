package commands

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// endpointSentinel stands in the parts of an endpoint URL an error line
// may not show: user info, path, query string and fragment.
const endpointSentinel = "Zq9Endpoint_key"

// D8: HTTPSender put the endpoint URL, query string included, into the
// error line (`Post "http://host/x?api_key=...&/query": dial tcp ...`);
// Go stars a password but keeps the user name, the path, the query and
// the fragment (F20: some gateways take a key in the path). Every kind of HTTPSender failure (connection refused, a DNS
// failure, a timeout, a TLS failure, a non-2xx HTML answer, a 200 that is
// not JSON, a server that hangs up) is run against an endpoint whose user
// name, password, path, query string and fragment hold the sentinel: none may
// show it, and a transport error names the endpoint as its host.
func TestHTTPSenderNeverShowsTheEndpointSecrets(t *testing.T) {
	t.Parallel()
	s := endpointSentinel
	endpoint := func(scheme, host string) string {
		return scheme + "://" + s + "user:" + s + "@" + host + "/k/" + s + "/graphql?api_key=" + s + "&x=1#" + s
	}
	serve := func(h http.HandlerFunc) *httptest.Server {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv
	}
	host := func(srv *httptest.Server) string { return strings.TrimPrefix(srv.URL, "http://") }
	refused := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		return addr
	}()
	hang := make(chan struct{})
	slow := serve(func(http.ResponseWriter, *http.Request) { <-hang })
	t.Cleanup(func() { close(hang) }) // before slow.Close (cleanups run last first)
	tlsSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"data":{}}`) }))
	tlsSrv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshake
	tlsSrv.StartTLS()
	t.Cleanup(tlsSrv.Close)
	echoURL := func(status int, ctype string) *httptest.Server {
		return serve(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ctype)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "<html>bad request to "+r.URL.String()+" "+r.Header.Get("Authorization")+"</html>")
		})
	}
	hangUp := serve(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	dns := &http.Client{Transport: &http.Transport{DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
		name, _, _ := net.SplitHostPort(addr)
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}}
	}}}
	cases := []struct {
		name   string
		client *http.Client
		url    string
		exit   int
		shown  string
	}{
		{name: "connection refused", client: http.DefaultClient, url: endpoint("http", refused), exit: commandspec.ExitUnavailable, shown: refused},
		{name: "DNS failure", client: dns, url: endpoint("http", "nowhere.example"), exit: commandspec.ExitUnavailable, shown: `nowhere.example\"`},
		{name: "timeout", client: &http.Client{Timeout: 100 * time.Millisecond}, url: endpoint("http", host(slow)), exit: commandspec.ExitUnavailable},
		{name: "TLS failure", client: http.DefaultClient, url: endpoint("https", strings.TrimPrefix(tlsSrv.URL, "https://")), exit: commandspec.ExitUnavailable, shown: strings.TrimPrefix(tlsSrv.URL, "https://")},
		{name: "non-2xx HTML", client: http.DefaultClient, url: endpoint("http", host(echoURL(502, "text/html"))), exit: commandspec.ExitUnavailable},
		{name: "200 not JSON", client: http.DefaultClient, url: endpoint("http", host(echoURL(200, "text/plain"))), exit: commandspec.ExitAPIError},
		{name: "hang-up", client: http.DefaultClient, url: endpoint("http", host(hangUp)), exit: commandspec.ExitUnavailable, shown: "Post"},
	}
	list := genList(t, shopSDL, shop...)
	for _, tc := range cases {
		var out, errOut bytes.Buffer
		a, err := Mount(appRoot(), decodeList(t, list), Options{
			Send:   HTTPSenderWith(tc.client, tc.url, nil),
			Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{},
		})
		if err != nil {
			t.Fatal(err)
		}
		code := a.Run([]string{"order", "get", "o_1"})
		if code != tc.exit {
			t.Errorf("%s: exit %d, want %d: %s", tc.name, code, tc.exit, errOut.String())
		}
		if strings.Contains(errOut.String()+out.String(), s) {
			t.Errorf("%s: the endpoint's user info, path, query or fragment is shown: %s", tc.name, errOut.String())
		}
		if tc.shown != "" && !strings.Contains(errOut.String(), tc.shown) {
			t.Errorf("%s: the error does not name the endpoint as %q: %s", tc.name, tc.shown, errOut.String())
		}
	}
}

// An endpoint that does not parse is said as nothing of it.
func TestEndpointHiddenUnparsableURL(t *testing.T) {
	t.Parallel()
	raw := "http://" + endpointSentinel + "@bad host/x?k=" + endpointSentinel
	_, err := http.NewRequest(http.MethodPost, raw, nil)
	got := errorText(err).String()
	if err == nil || strings.Contains(got, endpointSentinel) || !strings.Contains(got, "not shown") {
		t.Errorf("errorText(%v) = %q", err, got)
	}
}

// A *url.Error of the app's own (a token refresh in prepare, a Sender with
// its own client), wrapped or not, names its host alone too, and an
// endpoint with a bad escape or port is not quoted by its cause.
func TestAnyURLErrorShowsTheHostAlone(t *testing.T) {
	t.Parallel()
	s := endpointSentinel
	refresh := &url.Error{Op: "Post", URL: "https://" + s + ":" + s + "@auth.example.com/" + s + "/token?k=" + s, Err: io.EOF}
	bad := func(raw string) error { _, err := url.Parse(raw); return err }
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"as it is":   {refresh, `Post "auth.example.com": EOF`},
		"wrapped":    {fmt.Errorf("signing in: %w", refresh), `signing in: Post "auth.example.com": EOF`},
		"bad escape": {bad("http://example.com/%zz" + s), "parse the endpoint (not shown): it is not a URL"},
		"bad port":   {bad("http://example.com:" + s), "parse the endpoint (not shown): it is not a URL"},
	} {
		for way, send := range map[string]Sender{
			"prepare": HTTPSender("http://127.0.0.1:1", func(*http.Request) error { return tc.err }),
			"Send":    func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, tc.err },
		} {
			var out, errOut bytes.Buffer
			a, err := Mount(appRoot(), decodeList(t, genList(t, shopSDL, shop...)), Options{Send: send, Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{}})
			if err != nil {
				t.Fatal(err)
			}
			code := a.Run([]string{"order", "get", "o_1"})
			got := result{code: code, stderr: errOut.String()}.errLine(t)
			if got.Message != tc.want || code != commandspec.ExitUnavailable {
				t.Errorf("%s from %s: exit %d, %q, want %q", name, way, code, got.Message, tc.want)
			}
		}
	}
}
