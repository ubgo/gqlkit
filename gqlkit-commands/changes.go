package commands

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What became of the changes (mutations) a run sent. A run that fails, or
// that Ctrl-C ends, says so (runFlags.words): a caller that reads only "the
// server cannot be reached" runs the command again, and the change with it.

// change is what became of the changes a run sent.
type change int

const (
	changeNone    change = iota // none was sent, or the server refused each
	changeSent                  // sent, and may have run
	changeRan                   // every one answered as done
	changeEarlier               // one ran, and the server refused a later one
)

// change is what a run that ends now says of its changes.
func (d *runFlags) change() change {
	switch {
	case d.open.Load() > 0:
		return changeSent
	case d.changed.Load() > 0 && d.refused.Load():
		return changeEarlier
	case d.changed.Load() > 0:
		return changeRan
	}
	return changeNone
}

// ran and turnedDown end one change that was sent (open): it ran, or the
// server never got it or refused it. One that is neither stays open.
func (d *runFlags) ran() {
	d.changed.Add(1)
	d.refused.Store(false)
	d.open.Add(-1)
}

func (d *runFlags) turnedDown() {
	d.refused.Store(true)
	d.open.Add(-1)
}

// disowned takes back that a change ran: the server answered it without an
// error, and an after hook found in the answer that it was refused.
func (d *runFlags) disowned() {
	d.refused.Store(true)
	d.changed.Add(-1)
}

// unsent ends a change whose Send failed, when that says it did not run.
// An exit that means a refusal (no sign-in, no permission, a conflict) is
// one; exit 1, 8 or one of the app's own may be a lost answer.
func (d *runFlags) unsent(err error, sent *delivery) {
	var e *Error
	refused := errors.As(err, &e) && e.Exit > commandspec.ExitAPIError && e.Exit < commandspec.ExitPartial && e.Exit != commandspec.ExitUnavailable
	if refused || sent.never(err) {
		d.turnedDown()
	}
}

// settle ends a change by its checked answer: n is its document's node and
// data the server's data, refused the API's error (nil: none). A failure of
// the server's own (HTTP 5xx, a code that maps to exit 8), a 303 (which says
// that the request was handled), an error below
// the change's own field and an error of one of several changes leave open
// whether something ran.
// It reports whether the change ran.
func (d *runFlags) settle(c *call, n *answerNode, resp *Response, data any, refused *Error) bool {
	if refused == nil || (&answer{data: data}).rootValue(c) {
		d.ran()
		return true
	}
	if resp.Status == http.StatusSeeOther || resp.Status >= http.StatusInternalServerError || refused.Exit == commandspec.ExitUnavailable {
		return false
	}
	for _, e := range resp.Errors {
		if len(e.Path) > 1 || len(e.Path) == 1 && n.width() > 1 {
			return false
		}
	}
	d.turnedDown()
	return false
}

// width is how many fields the node's selection asks for.
func (n *answerNode) width() int {
	if n == nil {
		return 0
	}
	n.kid("")
	return len(n.kids)
}

// delivery is what is known of one request's way to the server. An app's
// Sender may try HTTPSender more than once, or with other means.
type delivery struct {
	failed atomic.Bool // a try of HTTPSender ended with nothing written, or was sent away
	maybe  atomic.Bool // a try of HTTPSender may have reached the server
}

// deliveryKey is the context key of a request's delivery.
type deliveryKey struct{}

// never reports whether the request certainly did not reach the server:
// HTTPSender says so, or an app's own client could not connect.
func (d *delivery) never(err error) bool {
	if d.maybe.Load() {
		return false
	}
	var dns *net.DNSError
	var op *net.OpError
	return d.failed.Load() || errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial"
}

// try is one try of HTTPSender: a request that asked for a connection and
// wrote no header never left. A RoundTripper that reports nothing leaves it
// open.
type try struct{ asked, wrote atomic.Bool }

// watch makes ctx note what the transport does.
func (t *try) watch(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GetConn:          func(string) { t.asked.Store(true) },
		WroteHeaderField: func(string, []string) { t.wrote.Store(true) },
	})
}

// done notes how the try ended: refused by prepare or sent away by a
// redirect (refused), answered (err is nil) or failed.
func (t *try) done(ctx context.Context, refused bool, err error) {
	d, ok := ctx.Value(deliveryKey{}).(*delivery)
	if !ok {
		return // not the runner's context
	}
	if refused || err != nil && !t.wrote.Load() && (t.asked.Load() || noTransport(err)) {
		d.failed.Store(true)
		return
	}
	d.maybe.Store(true)
}

// noTransport reports whether net/http knew no way to send to the URL.
func noTransport(err error) bool {
	var ue *url.Error
	return errors.As(err, &ue) && (noServer(ue) || strings.HasPrefix(ue.Err.Error(), "unsupported protocol scheme"))
}
