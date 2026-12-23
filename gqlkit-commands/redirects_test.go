package commands

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redirectWorld is a plain and a TLS server that every host name leads to,
// so a request to another host is seen, whatever its name.
type redirectWorld struct {
	mu       sync.Mutex
	got      []string // "POST https://api.example.com/graphql {body} key"
	location func(r *http.Request) string
	status   int
	cookie   string
	client   *http.Client
}

func newRedirectWorld(t *testing.T) *redirectWorld {
	t.Helper()
	w := &redirectWorld{}
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		w.mu.Lock()
		w.got = append(w.got, strings.Join([]string{r.Method, scheme + "://" + r.Host + r.URL.Path, string(body), r.Header.Get("X-Acme-Key"), r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.Header.Get("Cookie")}, " "))
		w.mu.Unlock()
		if to := w.location(r); to != "" {
			if w.cookie != "" {
				rw.Header().Set("Set-Cookie", w.cookie)
			}
			rw.Header().Set("Location", to)
			rw.WriteHeader(w.status)
			return
		}
		_, _ = rw.Write([]byte(`{"data":{"ok":true}}`))
	})
	plain, secure := httptest.NewServer(h), httptest.NewTLSServer(h)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	dial := func(to string) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, to)
		}
	}
	tr := &http.Transport{DialContext: dial(plain.Listener.Addr().String()), DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, network, secure.Listener.Addr().String()) //nolint:gosec // the test's own server
	}}
	t.Cleanup(tr.CloseIdleConnections)
	w.client = &http.Client{Transport: tr}
	return w
}

// J30: a redirect took the app's key header and the run's variables to
// whatever host the server named, and turned the POST of a mutation into a
// GET with no body on 301, 302 and 303. A redirect on the same host keeps
// method, body and headers; one to another host, or from https to http, is
// not followed.
func TestARedirectKeepsTheRequestAndTheHost(t *testing.T) {
	t.Parallel()
	const key, pass = "acme-acme-key", "acme-acme-pass"
	const secret = "/k/acme-acme-loc?token=acme-acme-loc"
	const other = " with a redirect to this host, which is not followed: it would get the request with its credentials. If it is the right server, change the endpoint"
	const plain = " with a redirect from https to http, which is not followed: the request and its credentials would go unencrypted. Change the endpoint"
	for _, tc := range []struct {
		name, endpoint, location string
		followed                 string // the URL that answers
		want                     string // the host and the reason, with {status}
	}{
		{"same host, path", "https://api.example.com/graphql", "/v2/graphql", "https://api.example.com/v2/graphql", ""},
		{"same host, whole", "https://api.example.com/graphql", "https://api.example.com/v2/graphql", "https://api.example.com/v2/graphql", ""},
		{"same host, any case", "https://api.example.com/graphql", "https://API.Example.com/v2/graphql", "https://API.Example.com/v2/graphql", ""},
		{"same host, final dot", "https://api.example.com/graphql", "https://api.example.com./v2/graphql", "https://api.example.com./v2/graphql", ""},
		{"http to https", "http://api.example.com/graphql", "https://api.example.com/graphql", "https://api.example.com/graphql", ""},
		{"other port", "http://api.example.com:8080/graphql", "http://api.example.com:9090/graphql", "http://api.example.com:9090/graphql", ""},
		{"other host", "https://api.example.com/graphql", "https://files.example.net" + secret, "", `"files.example.net": the server answered {status}` + other},
		{"other host, no scheme", "https://api.example.com/graphql", "//files.example.net:8443" + secret, "", `"files.example.net:8443": the server answered {status}` + other},
		{"other host with a user", "https://api.example.com/graphql", "https://acme-acme-loc@files.example.net" + secret, "", `"files.example.net": the server answered {status}` + other},
		{"a host below", "https://example.com/graphql", "https://api.example.com" + secret, "", `"api.example.com": the server answered {status}` + other},
		{"a host above", "https://api.example.com/graphql", "https://example.com" + secret, "", `"example.com": the server answered {status}` + other},
		{"other host, http to https", "http://api.example.com/graphql", "https://files.example.net" + secret, "", `"files.example.net": the server answered {status}` + other},
		{"downgrade", "https://api.example.com/graphql", "http://api.example.com" + secret, "", `"api.example.com": the server answered {status}` + plain},
		{"downgrade to another host", "https://api.example.com/graphql", "http://files.example.net" + secret, "", `"files.example.net": the server answered {status}` + other},
		{"loop", "https://api.example.com/graphql", "https://api.example.com/graphql", "", `"api.example.com": stopped after 10 redirects`},
		{"another scheme", "https://api.example.com/graphql", "ftp://files.example.net" + secret, "", `"files.example.net": unsupported protocol scheme "ftp"`},
	} {
		for _, status := range []int{301, 302, 303, 307, 308} {
			for _, login := range []bool{false, true} { // a login in the endpoint's URL is a header too
				label := fmt.Sprintf("%s, %d, login %v", tc.name, status, login)
				w := newRedirectWorld(t)
				w.status = status
				start, _ := url.Parse(tc.endpoint)
				w.location = func(r *http.Request) string {
					if tc.name == "loop" || r.Host == start.Host && r.URL.Path == start.Path && (r.TLS != nil) == (start.Scheme == "https") {
						return tc.location
					}
					return ""
				}
				auth := "Bearer " + pass
				if login {
					start.User = url.UserPassword("alice", pass)
					auth = "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:"+pass))
				}
				send := HTTPSenderWith(w.client, start.String(), func(r *http.Request) error {
					r.Header.Set("X-Acme-Key", key)
					if !login {
						r.Header.Set("Authorization", auth)
					}
					return nil
				})
				res, err := send(context.Background(), nil, Request{Document: "mutation { ok }", Variables: map[string]any{"password": pass}})
				sent := func(at string) string {
					return `POST ` + at + ` {"query":"mutation { ok }","variables":{"password":"` + pass + `"}} ` + key + " " + auth + " application/json "
				}
				want := []string{sent(tc.endpoint)}
				if tc.followed != "" {
					want = append(want, sent(tc.followed))
				}
				if tc.name == "loop" {
					want = strings.Split(strings.Repeat(want[0]+"\n", 9)+want[0], "\n")
				}
				if got := strings.Join(w.got, "\n"); got != strings.Join(want, "\n") {
					t.Errorf("%s: the servers got\n%s\nwant\n%s", label, got, strings.Join(want, "\n"))
				}
				if tc.followed != "" {
					if err != nil || string(res.Data) != `{"ok":true}` {
						t.Errorf("%s: %v, %v", label, res, err)
					}
					continue
				}
				said := "failed to execute request: Post " + strings.ReplaceAll(tc.want, "{status}", fmt.Sprint(status))
				if err == nil || err.Error() != said {
					t.Errorf("%s:\n got %v\nwant %s", label, err, said)
				}
			}
		}
	}
}

// The error line of a run says the same, as exit 8.
func TestARefusedRedirectIsExit8(t *testing.T) {
	t.Parallel()
	w := newRedirectWorld(t)
	w.status, w.location = http.StatusPermanentRedirect, func(*http.Request) string { return "https://files.example.net/k?token=acme-acme-loc" }
	var out, errOut bytes.Buffer
	a, err := Mount(appRoot(), decodeList(t, genList(t, shopSDL, shop...)), Options{Send: HTTPSenderWith(w.client, "https://api.example.com/graphql", nil), Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	code := a.Run([]string{"order", "get", "10"})
	got := result{code: code, stderr: errOut.String()}.errLine(t)
	if code != commandspec.ExitUnavailable || !strings.Contains(got.Message, `Post "files.example.net": the server answered 308 with a redirect to this host, which is not followed`) || strings.Contains(errOut.String(), "acme-acme") || len(w.got) != 1 {
		t.Errorf("exit %d: %s\n%q", code, errOut.String(), w.got)
	}
}

// A chain is held to the host at every step, a client's own rule is kept,
// the client given is not changed, a cookie the server sets on the way goes
// along, and a body that can not be read again is not sent as an empty one.
func TestRedirectsBesideTheRule(t *testing.T) {
	t.Parallel()
	send := func(w *redirectWorld, prepare func(*http.Request) error) (*Response, error) {
		return HTTPSenderWith(w.client, "http://api.example.com/graphql", prepare)(context.Background(), nil, Request{Document: "{ ok }"})
	}
	t.Run("chain", func(t *testing.T) {
		t.Parallel()
		w := newRedirectWorld(t)
		w.status = http.StatusFound
		w.location = func(r *http.Request) string {
			if r.TLS == nil {
				return "https://api.example.com/graphql"
			}
			return "http://api.example.com/graphql"
		}
		if _, err := send(w, nil); err == nil || !strings.Contains(err.Error(), "from https to http") || len(w.got) != 2 {
			t.Errorf("%v, %q", err, w.got)
		}
	})
	t.Run("own rule", func(t *testing.T) {
		t.Parallel()
		w := newRedirectWorld(t)
		w.status = http.StatusTemporaryRedirect
		w.location = func(r *http.Request) string {
			if r.Host == "api.example.com" {
				return "http://files.example.net/graphql"
			}
			return ""
		}
		w.client.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
		if res, err := send(w, nil); err != nil || res == nil || len(w.got) != 2 {
			t.Errorf("the client's own rule is not kept: %v, %q", err, w.got)
		}
		w.client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("redirects are off") }
		if _, err := send(w, nil); err == nil || !strings.HasSuffix(err.Error(), "redirects are off") {
			t.Error(err)
		}
	})
	t.Run("client and cookies", func(t *testing.T) {
		t.Parallel()
		w := newRedirectWorld(t)
		w.status, w.cookie = http.StatusFound, "route=blue; Path=/"
		w.location = func(r *http.Request) string {
			if r.TLS == nil {
				return "https://api.example.com/graphql"
			}
			return ""
		}
		w.client.Jar, _ = cookiejar.New(nil)
		_, err := send(w, func(r *http.Request) error { r.Header.Set("Cookie", "team=acme"); return nil })
		if err != nil || len(w.got) != 2 || !strings.HasSuffix(w.got[1], " team=acme; route=blue") {
			t.Errorf("%v, %q", err, w.got)
		}
		if w.client.CheckRedirect != nil || http.DefaultClient.CheckRedirect != nil {
			t.Error("the app's client was changed")
		}
	})
	t.Run("body that is read once", func(t *testing.T) {
		t.Parallel()
		for _, status := range []int{301, 302, 303, 307, 308} {
			w := newRedirectWorld(t)
			w.status, w.location = status, func(*http.Request) string { return "/v2" }
			res, err := send(w, func(r *http.Request) error { r.GetBody = nil; return nil })
			if err == nil && (res == nil || res.Status != status) || len(w.got) != 1 {
				b, _ := json.Marshal(res)
				t.Errorf("%d: %s, %v, %q", status, b, err, w.got)
			}
		}
	})
}
