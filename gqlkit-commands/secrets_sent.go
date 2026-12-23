package commands

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The secrets of the requests themselves: what a sender puts in a header
// or in the URL. A server that refuses a request likes to quote it ("token
// Bearer ... is expired"), so HTTPSender hands them to the error stage and
// a sender of the app's own does it with MarkSecret.

// carried are the credentials the run's requests carried, each secret as a
// whole. A sender's transport writes them from its own goroutine.
type carried struct {
	mu     sync.Mutex
	values []string
	// credentials are those of values that are one for sure: what the app
	// marked itself, and what stands where a credential does (isCredential).
	// The others may be a setting the app sends along (X-Area: eu-west),
	// which a hook or a dry run may show; an error line shows neither.
	credentials []string
	// has says of each value whether it is among the credentials.
	has map[string]bool
}

func (c *carried) add(credential bool, values ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.has == nil {
		c.has = map[string]bool{}
	}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if len(v) < minCarried || plainLiteral[v] {
			continue
		}
		was, known := c.has[v]
		if !known {
			c.values = append(c.values, v)
		}
		if credential && !was {
			c.credentials = append(c.credentials, v)
		}
		c.has[v] = was || credential
	}
}

// credentialsAfter are the credentials from the n-th on.
func (c *carried) credentialsAfter(n int) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.credentials[n:len(c.credentials):len(c.credentials)]
}

func (c *carried) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.values)
}

// minCarried is the shortest header or URL value that is a secret: a
// shorter one ("2", "eu") is a setting, and hiding it would only cut the
// server's words.
const minCarried = 4

// plainLiteral are the values that are switches, never credentials.
var plainLiteral = map[string]bool{"true": true, "false": true, "null": true, "none": true}

// runKey is the context key of the run's credentials: every context the
// runner gives the app's code carries them.
type runKey struct{}

// MarkSecret tells the runner that values are secrets of this run, so no
// error line, no dry run and no copy a hook gets shows one, however the
// server or a library quotes it, also when the app sends it on in a plain
// argument. HTTPSender marks what its own request carries (in a hook or a
// dry run only what a header or a query names as a credential); a
// Sender that reaches the API another way marks its token (without the
// word before it: the token of "Bearer abc" is abc). ctx is the one the
// runner gave (a Sender's, a Value's, Ctx.Context); with any other it does
// nothing. A value under 4 characters is ignored.
func MarkSecret(ctx context.Context, values ...string) {
	carry(ctx, true, values...)
}

// carry gives the run of ctx what a request carried.
func carry(ctx context.Context, credential bool, values ...string) {
	if c, ok := ctx.Value(runKey{}).(*carried); ok {
		c.add(credential, values...)
	}
}

// markRequest marks the credentials of a request: its headers and its URL.
func markRequest(r *http.Request) {
	for name, values := range r.Header {
		markHeader(r.Context(), name, values)
	}
	carry(r.Context(), false, urlSecrets(r.URL)...)
	if r.URL != nil {
		password, _ := r.URL.User.Password()
		carry(r.Context(), true, password)
		for name, values := range r.URL.Query() {
			carry(r.Context(), namesCredential(name), values...)
		}
	}
}

// markHeader marks what one header holds: a cookie by its own name, and the
// user of a Basic login with a password as no credential.
func markHeader(ctx context.Context, name string, values []string) {
	r := http.Request{Header: http.Header{http.CanonicalHeaderKey(name): values}}
	for _, c := range r.Cookies() {
		carry(ctx, namesCredential(c.Name), c.Value)
	}
	user, password, _ := r.BasicAuth()
	for _, v := range headerSecrets(name, values) {
		carry(ctx, namesCredential(name) && (password == "" || v != user), v)
	}
}

// credentialWords are the words in the name of a header, a cookie or a
// query value that say it holds a credential, beside those the generator
// hints at (commandspec.SecretName).
var credentialWords = map[string]bool{"auth": true, "authorization": true, "jwt": true, "session": true, "sid": true, "signature": true}

// namesCredential reports whether a name says so (X-Api-Key, api_key).
func namesCredential(name string) bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return strings.ContainsRune("-_. ", r) })
	return commandspec.SecretName(words) || slices.ContainsFunc(words, func(w string) bool { return credentialWords[w] })
}

// markWritten makes ctx mark every header the transport writes: those a
// RoundTripper of the app's client or its cookie jar adds after prepare.
func markWritten(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaderField: func(name string, values []string) {
		markHeader(ctx, name, values)
	}})
}

// plainHeaders are the headers that say how a request is sent, or give it
// an id the error line shows on purpose. Every other one may be the app's
// credential, whatever its name.
var plainHeaders = func() map[string]bool {
	names := map[string]bool{}
	for _, n := range append([]string{
		"Accept", "Accept-Charset", "Accept-Encoding", "Accept-Language", "Cache-Control", "Connection", "Content-Encoding", "Content-Length",
		"Content-Type", "Date", "Expect", "Host", "Origin", "Pragma", "Te", "Traceparent", "Trailer", "Transfer-Encoding", "Upgrade", "User-Agent",
	}, requestIDHeaders...) {
		names[n] = true
	}
	return names
}()

// headerSecrets are the secrets of one header.
func headerSecrets(name string, values []string) []string {
	name = http.CanonicalHeaderKey(name)
	if strings.HasPrefix(name, ":") || plainHeaders[name] {
		return nil // ":path" and its like are HTTP/2's own
	}
	var out []string
	for _, v := range values {
		switch name {
		case "Cookie":
			for _, pair := range strings.Split(v, ";") {
				_, value, _ := strings.Cut(pair, "=")
				out = append(out, strings.Trim(strings.TrimSpace(value), `"`))
			}
		case "Referer":
			if u, err := url.Parse(v); err == nil {
				out = append(out, urlSecrets(u)...)
			}
		default:
			out = append(out, credential(v, name == "Authorization" || name == "Proxy-Authorization")...)
		}
	}
	return out
}

// authSchemes are the words before a credential, in any header.
var authSchemes = map[string]bool{
	"apikey": true, "api-key": true, "aws4-hmac-sha256": true, "basic": true, "bearer": true, "digest": true, "dpop": true,
	"hawk": true, "jwt": true, "key": true, "negotiate": true, "ntlm": true, "oauth": true, "signature": true, "token": true,
}

// schemeShape is a scheme this list does not know, before the credential
// of an Authorization header.
var schemeShape = regexp.MustCompile(`^[A-Za-z]+(-[A-Za-z]+)*$`)

// credential are the secrets of a credential header's value: the token
// without its scheme word, both halves of a Basic one, and the values of
// `key="value"` pairs.
func credential(v string, auth bool) []string {
	v = strings.TrimSpace(v)
	word, rest, two := strings.Cut(v, " ")
	switch {
	case !two:
		return []string{v}
	case !authSchemes[strings.ToLower(word)] && !auth:
		return []string{v}
	case !authSchemes[strings.ToLower(word)] && !schemeShape.MatchString(word):
		return []string{v, word, rest}
	}
	rest = strings.TrimSpace(rest)
	out := []string{rest}
	if strings.ToLower(word) == "basic" {
		if raw, err := base64.StdEncoding.DecodeString(rest); err == nil {
			user, password, _ := strings.Cut(string(raw), ":")
			return append(out, string(raw), user, password)
		}
	}
	for _, m := range credentialPair.FindAllStringSubmatch(rest, -1) {
		if !plainPairs[strings.ToLower(m[1])] {
			out = append(out, m[2]+m[3])
		}
	}
	return out
}

// credentialPair is a pair of an Authorization value: response="abc",
// Signature=abc.
var credentialPair = regexp.MustCompile(`(?:^|[\s,])([A-Za-z][\w-]*)=(?:"([^"]*)"|([^\s,"=][^\s,"]*))`)

// plainPairs are the pairs that name how the credential was made.
var plainPairs = map[string]bool{"algorithm": true, "headers": true, "qop": true, "realm": true, "signedheaders": true, "uri": true}

// urlSecrets are the secrets of a URL: its user and password, the values
// of its query (a bare key too), its fragment, and each part of its path
// that is no plain word.
func urlSecrets(u *url.URL) []string {
	if u == nil {
		return nil
	}
	password, _ := u.User.Password()
	out := []string{u.User.Username(), password, u.Fragment}
	for _, pair := range strings.Split(u.RawQuery, "&") {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			value = key
		}
		if plain, err := url.QueryUnescape(value); err == nil {
			value = plain
		}
		out = append(out, value)
	}
	for _, part := range strings.Split(u.Path, "/") {
		if len(part) > maxPlainPart || !plainPart.MatchString(part) {
			out = append(out, part)
		}
	}
	return out
}

// plainPart is a part of a path that names the API: words in lower case
// (graphql, admin-api, graphql.json), GraphQL itself and a version (v2).
var plainPart = regexp.MustCompile(`^(?:[a-z]+(?:[._-][a-z]+)*|(?i:graphql)|v[0-9]+(?:\.[0-9]+)*)$`)

// maxPlainPart is the longest part of a path that can be a plain word.
const maxPlainPart = 24
