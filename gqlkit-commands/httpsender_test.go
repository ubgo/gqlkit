package commands_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// A redirect is followed where it cannot leak the credentials or run a change
// twice.
func TestRedirects(t *testing.T) {
	t.Parallel()
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("another host got the request") }))
	defer other.Close()
	otherHost := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	for name, c := range map[string]struct {
		status   int
		location string
		says     string
	}{
		"the same host": {307, "/moved", ""},
		"a 301":         {301, "/moved", ""},
		"another host":  {307, otherHost, "not followed"},
		"a 303":         {303, "/moved", "says the request was handled"},
		"round and on":  {307, "/", "stopped after 10 redirects"},
		"no address":    {307, "::", "no URL"},
	} {
		var got []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
			if r.URL.Path == "/moved" {
				_, _ = io.WriteString(w, data("deleteWidget", "true"))
				return
			}
			w.Header().Set("Location", c.location)
			w.WriteHeader(c.status)
		}))
		s := &session{t: t}
		code := s.app(server.URL).Execute([]string{"widget", "delete", "draft-1", "--workspace", "w"})
		server.Close()
		if c.says == "" {
			if code != 0 || len(got) != 2 || strings.Replace(got[1], "/moved", "/", 1) != got[0] || !strings.HasPrefix(got[0], "POST / Bearer "+credential) {
				t.Errorf("%s: exit %d %q %s", name, code, got, s.stderr.String())
			}
			continue
		}
		if e := s.failure(); code != 8 || !strings.Contains(e.Message, c.says) || !strings.Contains(e.Message, "may have run") {
			t.Errorf("%s: exit %d %s", name, code, s.stderr.String())
		}
	}
}

// What an error says of a request: the host, never a credential in the URL, and
// nothing of a change where none was sent.
func TestTransportErrors(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.NotFoundHandler())
	dead := strings.TrimPrefix(server.URL, "http://")
	server.Close()
	login := url.URL{Scheme: "http", User: url.UserPassword("bob", "example-login"), Host: dead, Path: "/key-in-path", RawQuery: "key=query-key-1"}
	for _, endpoint := range []string{login.String(), "http://bad host/query-key-1", "nohost/query-key-1"} {
		s := &session{t: t}
		code := s.app(endpoint).Execute([]string{"widget", "delete", "draft-1", "--workspace", "w"})
		text := s.stderr.String()
		if code != 8 || strings.Contains(text, "change") {
			t.Errorf("%s: exit %d %s", endpoint, code, text)
		}
		for _, secret := range []string{"example-login", "key-in-path", "query-key-1", credential} {
			if strings.Contains(text, secret) {
				t.Errorf("%s: the error shows %s: %s", endpoint, secret, text)
			}
		}
	}
	s := &session{t: t, send: commands.HTTPSender("http://"+dead, func(*http.Request) error {
		return commands.Exit(commands.ExitUnauthenticated, commands.CodeUnauthenticated, "sign in first")
	})}
	if code := s.run("widget", "get", "w1"); code != 3 || s.failure().Message != "sign in first" {
		t.Errorf("exit %d %s", code, s.stderr.String())
	}
}
