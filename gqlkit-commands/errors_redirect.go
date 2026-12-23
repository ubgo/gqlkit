package commands

import (
	"errors"
	"fmt"
	"net/http"
)

// redirectError is why sameHostRedirect does not follow a redirect. The
// host stands before it, in the *url.Error around it; the rest of the
// address is never said, since it may hold a key.
type redirectError struct {
	said text
	// handled: the status says that the server took the request (303).
	handled bool
}

func (e *redirectError) Error() string { return e.said.String() }
func (e *redirectError) ownText() text { return e.said }

// refusedNext says why the request a redirect asks for is not sent; nil
// when it may be. An address with no http or https server is said in
// net/http's own words (see noServer).
func refusedNext(next *http.Request, via []*http.Request) error {
	handled := next.Response.StatusCode == http.StatusSeeOther
	refused := func(why string) error { return &redirectError{said: own(why), handled: handled} }
	status := func(why string) error {
		return refused(fmt.Sprintf("the server answered %d with a redirect %s", next.Response.StatusCode, why))
	}
	switch from := via[len(via)-1].URL.Scheme; {
	case next.URL.Host == "":
		return refused("http: no Host in request URL")
	case next.URL.Scheme != "http" && next.URL.Scheme != "https":
		return refused(fmt.Sprintf("unsupported protocol scheme %q", next.URL.Scheme))
	case handled:
		return status("to this address, which is not followed: a 303 says that the request was handled, and sending it again could run it twice. Change the endpoint to one that answers itself")
	case hostName(next) != hostName(via[0]):
		return status("to this host, which is not followed: it would get the request with its credentials. If it is the right server, change the endpoint")
	case from == "https" && next.URL.Scheme == "http":
		return status("from https to http, which is not followed: the request and its credentials would go unencrypted. Change the endpoint")
	case len(via) >= maxRedirects:
		return refused(tooManyRedirects)
	}
	return nil
}

// sentAway reports whether a request ended in a redirect that was not
// followed and that says no server handled it: any but a 303.
func sentAway(err error) bool {
	var e *redirectError
	return errors.As(err, &e) && !e.handled
}
