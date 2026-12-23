package commands

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// sentSecret is a credential of the sender's.
const sentSecret = "tok-APPAUTH-77"

// sentWay is a place a sender puts a credential: url and prepare build the
// request; kept is a word beside the secret the error line keeps.
type sentWay struct {
	name    string
	url     func(base string) string
	prepare func(r *http.Request)
	client  func(base string) *http.Client
	send    func(base string) Sender
	kept    string
}

func header(name, value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

// tripper is a client's transport that signs the request itself.
type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var sentWays = []sentWay{
	{name: "Authorization Bearer", prepare: header("Authorization", "Bearer "+sentSecret), kept: "Bearer"},
	{name: "Authorization with no scheme", prepare: header("Authorization", sentSecret)},
	{name: "Authorization, a scheme of its own", prepare: header("Authorization", "Acme-Token "+sentSecret), kept: "Acme-Token"},
	{name: "Authorization Basic, the password", prepare: func(r *http.Request) { r.SetBasicAuth("alice", sentSecret) }, kept: "Basic"},
	{name: "Authorization Basic, the user", prepare: func(r *http.Request) { r.SetBasicAuth(sentSecret, "") }, kept: "Basic"},
	{name: "Authorization pairs", prepare: header("Authorization", `Digest username="alice", response="`+sentSecret+`"`), kept: "Digest"},
	{name: "Proxy-Authorization", prepare: header("Proxy-Authorization", "Bearer "+sentSecret), kept: "Bearer"},
	{name: "X-Api-Key", prepare: header("X-Api-Key", sentSecret)},
	{name: "a header of the app's own with a scheme", prepare: header("X-Acme", "Token "+sentSecret), kept: "Token"},
	{name: "a cookie", prepare: func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "theme", Value: "dark"})
		r.AddCookie(&http.Cookie{Name: "session", Value: sentSecret})
	}, kept: "session"},
	{name: "a cookie of the client's jar", client: func(base string) *http.Client {
		jar, _ := cookiejar.New(nil)
		u, _ := url.Parse(base)
		jar.SetCookies(u, []*http.Cookie{{Name: "session", Value: sentSecret}})
		return &http.Client{Jar: jar}
	}},
	{name: "a header of the client's transport", client: func(string) *http.Client {
		return &http.Client{Transport: tripper(func(r *http.Request) (*http.Response, error) {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+sentSecret)
			return http.DefaultTransport.RoundTrip(r)
		})}
	}, kept: "Bearer"},
	{name: "the URL's user", url: func(b string) string { return strings.Replace(b, "://", "://"+sentSecret+"@", 1) + "/graphql" }},
	{name: "the URL's password", url: func(b string) string { return strings.Replace(b, "://", "://alice:"+sentSecret+"@", 1) + "/graphql" }},
	{name: "the URL's query", url: func(b string) string { return b + "/graphql?api_key=" + sentSecret }, kept: "api_key"},
	{name: "the URL's bare query", url: func(b string) string { return b + "/graphql?" + sentSecret }, kept: "graphql"},
	{name: "the URL's path", url: func(b string) string { return b + "/v2/" + sentSecret + "/graphql" }, kept: "v2"},
	{name: "a query prepare adds", prepare: func(r *http.Request) { r.URL.RawQuery = "key=" + sentSecret }},
	{name: "MarkSecret of a sender of the app's own", send: func(string) Sender {
		return func(ctx context.Context, _ *cobra.Command, _ Request) (*Response, error) {
			MarkSecret(ctx, sentSecret)
			return nil, errors.New("refused Bearer " + sentSecret)
		}
	}, kept: "Bearer"},
}

// F4: the app's own token, set in HTTPSender's prepare as the docs show,
// printed when the server's error quoted it. The sender knows what it
// sends: every place it can put a credential is crossed with every field
// of the error line, by every way the server fills it. The server quotes
// the headers and the URL it got, so a word beside the secret (the scheme)
// is checked to stay.
func TestSentCredentialsNeverShow(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, shop...)
	for _, way := range sentWays {
		for _, field := range errFields {
			t.Run(way.name+"/"+field.name, func(t *testing.T) {
				t.Parallel()
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					said := []string{"v2 graphql", r.URL.String(), sentSecret}
					for name, v := range r.Header {
						if name != "User-Agent" && name != "Accept-Encoding" {
							said = append(said, name+": "+strings.Join(v, " "))
						}
					}
					if user, pass, ok := r.BasicAuth(); ok {
						said = append(said, user+" / "+pass)
					}
					status, body, hdr := field.answer(strings.Join(said, " | "), "")
					for k, v := range hdr {
						w.Header().Set(k, v)
					}
					w.WriteHeader(status)
					_, _ = io.WriteString(w, body)
				}))
				defer srv.Close()
				endpoint, client := srv.URL+"/graphql", http.DefaultClient
				if way.url != nil {
					endpoint = way.url(srv.URL)
				}
				if way.client != nil {
					client = way.client(srv.URL)
				}
				send := HTTPSenderWith(client, endpoint, func(r *http.Request) error {
					if way.prepare != nil {
						way.prepare(r)
					}
					return nil
				})
				if way.send != nil {
					send = way.send(srv.URL)
				}
				got := runSender(t, list, send)
				basic := base64.StdEncoding.EncodeToString([]byte("alice:" + sentSecret))
				for _, s := range []string{sentSecret, basic, base64.StdEncoding.EncodeToString([]byte(sentSecret + ":"))} {
					if strings.Contains(got.stderr, s) {
						t.Errorf("stderr shows %q: %s", s, got.stderr)
					}
				}
				if got.code == 0 || way.kept != "" && field.name == "message" && !strings.Contains(got.stderr, way.kept) {
					t.Errorf("exit %d, want a failure that keeps %q: %s", got.code, way.kept, got.stderr)
				}
			})
		}
	}
}

// runSender runs one command through send.
func runSender(t *testing.T, list []byte, send Sender) result {
	t.Helper()
	var out, errOut bytes.Buffer
	a, err := Mount(appRoot(), decodeList(t, list), Options{Send: send, Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	code := a.Run([]string{"order", "get", "o_1"})
	return result{code: code, stdout: out.String(), stderr: errOut.String()}
}

// A refusal of prepare itself, after it set the header, is the app's text
// too; and what the request says of itself is no secret: the server's
// words about JSON, the client's name, the plain parts of the path, short
// settings, and the request id the app sent and the server gives back.
func TestSentRequestStaysReadable(t *testing.T) {
	t.Parallel()
	list := genList(t, shopSDL, shop...)
	got := runSender(t, list, HTTPSender("http://127.0.0.1:1/graphql", func(r *http.Request) error {
		r.Header.Set("Authorization", "Bearer "+sentSecret)
		return Exit(3, "unauthenticated", "the token "+sentSecret+" is expired")
	})).errLine(t)
	if want := "the token (not shown) is expired"; got.Message != want {
		t.Errorf("a refusal of prepare: %q, want %q", got.Message, want)
	}

	const said = "graphql v2 refused application/json of acme-cli/1 in region 2 for GraphQL, retry true"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", r.Header.Get("X-Request-Id"))
		_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": said}}})
	}))
	defer srv.Close()
	got = runSender(t, list, HTTPSender(srv.URL+"/v2/graphql?retry=true", func(r *http.Request) error {
		r.Header.Set("User-Agent", "acme-cli/1")
		r.Header.Set("X-Request-Id", "req-1234")
		r.Header.Set("X-Region", "2")
		return nil
	})).errLine(t)
	if got.Message != said || got.RequestID != "req-1234" {
		t.Errorf("message %q, request id %q, want %q and req-1234", got.Message, got.RequestID, said)
	}
}

// headerSecrets by hand: which part of a header is the secret.
func TestHeaderSecrets(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, value, want string }{
		{"Authorization", "Bearer abc.def", "abc.def"},
		{"authorization", "bearer  abc.def ", "abc.def"},
		{"Authorization", "Basic YWxpY2U6czNjcmV0", "YWxpY2U6czNjcmV0|alice:s3cret|alice|s3cret"},
		{"Authorization", "AWS4-HMAC-SHA256 Credential=AKEY/x, SignedHeaders=host, Signature=ff00", "Credential=AKEY/x, SignedHeaders=host, Signature=ff00|AKEY/x|ff00"},
		{"Authorization", "p4ss phrase", "p4ss phrase|p4ss|phrase"},
		{"X-Key", "my pass", "my pass"},
		{"Cookie", `a=one; b="two"`, "one|two"},
		{"Referer", "https://example.com/graphql?k=v1x9", "v1x9"},
		{"Content-Type", "application/json", ""},
		{":path", "/x", ""},
	} {
		found := slices.DeleteFunc(headerSecrets(tc.name, []string{tc.value}), func(s string) bool { return s == "" })
		if got := strings.Join(found, "|"); got != tc.want {
			t.Errorf("%s: %s: %q, want %q", tc.name, tc.value, got, tc.want)
		}
	}
	if got := fmt.Sprint(urlSecrets(nil)); got != "[]" {
		t.Errorf("urlSecrets(nil) = %s", got)
	}
}
