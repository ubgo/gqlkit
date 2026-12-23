package commands

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// endpointSentinel stands in the parts of an endpoint URL an error line
// may not show: user info, query string and fragment.
const endpointSentinel = "Zq9Endpoint_key"

// D8: HTTPSender put the endpoint URL, query string included, into the
// error line (`Post "http://host/x?api_key=...&/query": dial tcp ...`);
// Go stars a password but keeps the user name, the query and the
// fragment. Every kind of HTTPSender failure (connection refused, a DNS
// failure, a timeout, a TLS failure, a non-2xx HTML answer, a 200 that is
// not JSON, a server that hangs up) is run against an endpoint whose user
// name, password, query string and fragment hold the sentinel: none may
// show it, and a transport error names the endpoint as host and path.
func TestHTTPSenderNeverShowsTheEndpointSecrets(t *testing.T) {
	t.Parallel()
	s := endpointSentinel
	endpoint := func(scheme, host string) string {
		return scheme + "://" + s + "user:" + s + "@" + host + "/graphql?api_key=" + s + "&x=1#" + s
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
		name     string
		client   *http.Client
		url      string
		exit     int
		hostPath string
	}{
		{name: "connection refused", client: http.DefaultClient, url: endpoint("http", refused), exit: commandspec.ExitUnavailable, hostPath: refused + "/graphql"},
		{name: "DNS failure", client: dns, url: endpoint("http", "nowhere.example"), exit: commandspec.ExitUnavailable, hostPath: "nowhere.example/graphql"},
		{name: "timeout", client: &http.Client{Timeout: 100 * time.Millisecond}, url: endpoint("http", host(slow)), exit: commandspec.ExitUnavailable},
		{name: "TLS failure", client: http.DefaultClient, url: endpoint("https", strings.TrimPrefix(tlsSrv.URL, "https://")), exit: commandspec.ExitUnavailable, hostPath: strings.TrimPrefix(tlsSrv.URL, "https://") + "/graphql"},
		{name: "non-2xx HTML", client: http.DefaultClient, url: endpoint("http", host(echoURL(502, "text/html"))), exit: commandspec.ExitUnavailable},
		{name: "200 not JSON", client: http.DefaultClient, url: endpoint("http", host(echoURL(200, "text/plain"))), exit: commandspec.ExitAPIError},
		{name: "hang-up", client: http.DefaultClient, url: endpoint("http", host(hangUp)), exit: commandspec.ExitUnavailable, hostPath: "/graphql"},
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
			t.Errorf("%s: the endpoint's user info, query or fragment is shown: %s", tc.name, errOut.String())
		}
		if tc.hostPath != "" && !strings.Contains(errOut.String(), tc.hostPath) {
			t.Errorf("%s: the error does not name the endpoint as %q: %s", tc.name, tc.hostPath, errOut.String())
		}
	}
}

// endpointHidden says an endpoint that does not parse as nothing of it.
func TestEndpointHiddenUnparsableURL(t *testing.T) {
	t.Parallel()
	raw := "http://" + endpointSentinel + "@bad host/x?k=" + endpointSentinel
	_, err := http.NewRequest(http.MethodPost, raw, nil)
	got := endpointHidden(err).Error()
	if err == nil || strings.Contains(got, endpointSentinel) || !strings.Contains(got, "not shown") {
		t.Errorf("endpointHidden(%v) = %q", err, got)
	}
}
