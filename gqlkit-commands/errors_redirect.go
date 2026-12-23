package commands

import (
	"fmt"
	"net/http"
)

// redirectError is why sameHostRedirect does not follow a redirect. The
// host stands before it, in the *url.Error around it; the rest of the
// address is never said, since it may hold a key.
type redirectError struct{ said text }

func (e *redirectError) Error() string { return e.said.String() }
func (e *redirectError) ownText() text { return e.said }

// refusedNext says why the request a redirect asks for is not sent; nil
// when it may be. An address with no http or https server is said in
// net/http's own words (see noServer).
func refusedNext(next *http.Request, via []*http.Request) error {
	status := func(why string) error {
		return &redirectError{own(fmt.Sprintf("the server answered %d with a redirect %s", next.Response.StatusCode, why))}
	}
	switch from := via[len(via)-1].URL.Scheme; {
	case next.URL.Host == "":
		return &redirectError{own("http: no Host in request URL")}
	case next.URL.Scheme != "http" && next.URL.Scheme != "https":
		return &redirectError{own(fmt.Sprintf("unsupported protocol scheme %q", next.URL.Scheme))}
	case hostName(next) != hostName(via[0]):
		return status("to this host, which is not followed: it would get the request with its credentials. If it is the right server, change the endpoint")
	case from == "https" && next.URL.Scheme == "http":
		return status("from https to http, which is not followed: the request and its credentials would go unencrypted. Change the endpoint")
	case len(via) >= maxRedirects:
		return &redirectError{own(tooManyRedirects)}
	}
	return nil
}
