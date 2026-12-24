package commands

import (
	"bytes"
	"io"
	"log"
	"sync"
)

// Go's net/http writes one thing about an answer to the standard logger, with
// the answer's bytes in it: what a server sent past its Content-Length. That may
// hold secrets, on stderr, where nothing masks them. The client cannot turn it
// off, so that line is taken out of what the logger writes. Every other line,
// and the output, flags and prefix the app gave its logger, stay.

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

// quietAnswers puts answerless before the logger's output, for each request:
// the app may set another output at any time. The line may come after the run,
// so it stays.
func quietAnswers() {
	quieting.Lock()
	defer quieting.Unlock()
	if _, done := log.Writer().(answerless); !done {
		log.SetOutput(answerless{log.Writer()})
	}
}
