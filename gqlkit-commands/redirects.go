package commands

import (
	"net/http"
	"strings"
)

// onItsHost is client with HTTPSender's rule for redirects; one that has a
// rule of its own (CheckRedirect) keeps it. Go's client would send the
// app's headers and the run's variables to any host the server names, and
// make a GET without a body of a POST that is answered 301, 302 or 303.
func onItsHost(client *http.Client) *http.Client {
	if client.CheckRedirect != nil {
		return client
	}
	held := *client
	held.CheckRedirect = sameHostRedirect
	return &held
}

// sameHostRedirect lets a redirect on the first request's host through, as
// the same request again: its method, its body and its headers. One to
// another host is refused, and so are one from https to http and a 303, after
// which the server has handled the request.
func sameHostRedirect(next *http.Request, via []*http.Request) error {
	first := via[0]
	if err := refusedNext(next, via); err != nil {
		return err
	}
	if next.Body == nil && first.Body != nil {
		if first.GetBody == nil {
			return http.ErrUseLastResponse // prepare gave a body that is read once: the redirect is the answer
		}
		body, err := first.GetBody()
		if err != nil {
			return err
		}
		next.Body, next.GetBody, next.ContentLength = body, first.GetBody, first.ContentLength
	}
	next.Method = first.Method
	for name, values := range first.Header {
		if _, ok := next.Header[name]; !ok && name != "Cookie" { // cookies are net/http's: the jar may have new ones
			next.Header[name] = values
		}
	}
	if next.URL.User == nil {
		next.URL.User = first.URL.User // the login of the endpoint's URL is sent as a header
	}
	markRequest(next)
	return nil
}

// maxRedirects is how many requests one try makes, net/http's own number.
const maxRedirects = 10

// hostName is the name a request goes to, without its port.
func hostName(r *http.Request) string {
	return strings.ToLower(strings.TrimSuffix(r.URL.Hostname(), "."))
}
