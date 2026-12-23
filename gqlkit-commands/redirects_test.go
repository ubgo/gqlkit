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

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// redirectWorld is a plain and a TLS server that every host name leads to,
// so a request to another host is seen, whatever its name.
type redirectWorld struct {
	mu       sync.Mutex
	got      []string // "POST https://api.example.com/graphql {body} key"
	ran      int      // how often a server ran a mutation: it answered it, or said by a 303 that it had
	location func(r *http.Request) string
	status   int
	cookie   string
	client   *http.Client
}

// noLocation is the location of a redirect without one.
const noLocation = "none"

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
		to := w.location(r)
		if (to == "" || w.status == http.StatusSeeOther) && strings.Contains(string(body), "mutation") {
			w.ran++
		}
		w.mu.Unlock()
		if to != "" {
			if w.cookie != "" {
				rw.Header().Set("Set-Cookie", w.cookie)
			}
			if to != noLocation {
				rw.Header().Set("Location", to)
			}
			rw.WriteHeader(w.status)
			return
		}
		field := "ok"
		if strings.Contains(string(body), "pay") {
			field = "pay"
		}
		_, _ = rw.Write([]byte(`{"data":{"` + field + `":true}}`))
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
// not followed, and a 303 never is: the server has handled the request.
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
				want, followed := []string{sent(tc.endpoint)}, tc.followed
				said := "failed to execute request: Post " + strings.ReplaceAll(tc.want, "{status}", fmt.Sprint(status))
				if status == http.StatusSeeOther && tc.name != "another scheme" {
					followed = ""
					at := "a path of the server (not shown)"
					if to, _ := url.Parse(tc.location); to.Host != "" {
						at = `"` + to.Host + `"`
					}
					said = "failed to execute request: Post " + at + ": the server answered 303 with a redirect to this address, which is not followed: a 303 says that the request was handled, and sending it again could run it twice. Change the endpoint to one that answers itself"
				}
				if followed != "" {
					want = append(want, sent(tc.followed))
				}
				if tc.name == "loop" && status != http.StatusSeeOther {
					want = strings.Split(strings.Repeat(want[0]+"\n", 9)+want[0], "\n")
				}
				if got := strings.Join(w.got, "\n"); got != strings.Join(want, "\n") {
					t.Errorf("%s: the servers got\n%s\nwant\n%s", label, got, strings.Join(want, "\n"))
				}
				if w.ran > 1 {
					t.Errorf("%s: the mutation ran %d times", label, w.ran)
				}
				if followed != "" {
					if err != nil || string(res.Data) != `{"ok":true}` {
						t.Errorf("%s: %v, %v", label, res, err)
					}
					continue
				}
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

// A 303 says that the server handled the request, so a change is never sent
// again and its error says that it may have run, as for a lost answer; a
// change no server ran is not said to have. Every status x where it leads x
// whose rule: what the error says is held to how often a server ran it.
func TestARedirectNeverRunsAChangeTwice(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Query { ok: Boolean } type Mutation { pay(id: ID): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	last := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for name, location := range map[string]string{
		"same host": "/v2", "http to https": "https://api.example.com/graphql", "other port": "http://api.example.com:9090/v2", "other host": "http://files.example.net/graphql",
		"downgrade": "http://api.example.com/v2", "loop": "/graphql", "another scheme": "mailto:alice", "no location": noLocation,
	} {
		for _, status := range []int{301, 302, 303, 307, 308} {
			for _, own := range []bool{false, true} {
				for _, args := range [][]string{{"pay"}, {"ok"}} {
					label := fmt.Sprintf("%s, %d, own rule %v, %s", name, status, own, args[0])
					w := newRedirectWorld(t)
					w.status, w.location = status, func(r *http.Request) string {
						if r.URL.Path == "/graphql" && (name == "loop" || r.Host == "api.example.com" && (name != "http to https" || r.TLS == nil)) {
							return location
						}
						return ""
					}
					if own {
						w.client.CheckRedirect = last // the redirect itself is the answer
					}
					endpoint := "http://api.example.com/graphql"
					if name == "downgrade" {
						endpoint = "https://api.example.com/graphql"
					}
					var out, errOut bytes.Buffer
					a, err := Mount(appRoot(), decodeList(t, list), Options{Send: HTTPSenderWith(w.client, endpoint, nil), Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{}})
					if err != nil {
						t.Fatal(err)
					}
					r := result{code: a.Run(args)}
					r.stderr = errOut.String()
					change := args[0] == "pay"
					if w.ran > 1 || status == http.StatusSeeOther && len(w.got) != 1 {
						t.Errorf("%s: ran %d times, sent %q", label, w.ran, w.got)
					}
					if follows := !own && status != http.StatusSeeOther && (name == "same host" || name == "http to https" || name == "other port"); follows != (r.code == 0) {
						t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					}
					if !own && r.code != 0 && name != "no location" && r.code != commandspec.ExitUnavailable {
						t.Errorf("%s: exit %d %s", label, r.code, r.stderr)
					}
					if may := change && r.code != 0 && w.ran > 0; strings.Contains(r.stderr, saidMay) != may {
						t.Errorf("%s: ran %d times, but it says %s", label, w.ran, r.stderr)
					}
				}
			}
		}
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
			if status == http.StatusSeeOther {
				if err == nil || len(w.got) != 1 {
					t.Errorf("303: %v, %q", err, w.got)
				}
				continue
			}
			if err == nil && (res == nil || res.Status != status) || len(w.got) != 1 {
				b, _ := json.Marshal(res)
				t.Errorf("%d: %s, %v, %q", status, b, err, w.got)
			}
		}
	})
}
