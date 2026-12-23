package commands

import (
	"bytes"
	"io"
	"log"
	"sync"
)

// Go's own log. net/http reports one thing about an answer through the
// standard logger with the answer's bytes in it: what a server sent beyond
// its Content-Length. That may be the whole answer once more, secrets and
// all, on stderr, where the mask and the error stage do not reach. The
// client offers no way to turn it off, so the line is taken out of what the
// logger writes. Every other line, the logger's own output (the app may have
// set one), its flags and its prefix stay as they are.

// unsolicited is how that line begins, after the logger's prefix.
var unsolicited = []byte("Unsolicited response received on idle HTTP channel")

// answerless is a logger's output without that line.
type answerless struct{ io.Writer }

func (a answerless) Write(p []byte) (int, error) {
	if bytes.Contains(p, unsolicited) {
		return len(p), nil
	}
	return a.Writer.Write(p)
}

var quieting sync.Mutex

// quietAnswers puts answerless before the standard logger's output. It is
// called before each request: the app may set another output at any time.
// The line may come after the run, so it stays.
func quietAnswers() {
	quieting.Lock()
	defer quieting.Unlock()
	if _, done := log.Writer().(answerless); !done {
		log.SetOutput(answerless{log.Writer()})
	}
}
