package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// lockedBuffer is a buffer the connections' goroutines may write into.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// rawServer answers each request with raw bytes and tells on closed that
// the client gave the connection up, which net/http does after it logged.
func rawServer(t *testing.T, raw string) (url string, closed chan struct{}) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	closed = make(chan struct{}, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		buf := make([]byte, 64<<10)
		_, _ = c.Read(buf)
		_, _ = io.WriteString(c, raw)
		_, _ = io.Copy(io.Discard, c)
		_ = c.Close()
		closed <- struct{}{}
	}()
	return "http://" + l.Addr().String() + "/graphql", closed
}

// I85 (class guard): what net/http logs of an answer by itself × every
// sender × masked or in the mask mode × the app's logger set before the
// run or while it goes on. The text of an answer beyond its length is in
// no log line, and what the app logs itself still is. It is the one line of
// Go's that repeats bytes of an answer.
//
// Not parallel: the standard logger is the whole process's.
func TestGoLogsNoAnswer(t *testing.T) {
	was := log.Writer()
	defer log.SetOutput(was)
	const body = `{"data":{"keys":[{"id":"k1","token":"tk-under-wraps"}]}}`
	answer := func(length int, sent string) string {
		return fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", length, sent)
	}
	raws := map[string]string{
		"the body twice":    answer(len(body), body+body),
		"a length too low":  answer(20, body),
		"a second response": answer(len(body), body) + answer(len(body), body),
		"after chunks":      fmt.Sprintf("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\n\r\n%s", len(body), body, body),
	}
	own := func(url string) Sender {
		return func(ctx context.Context, _ *cobra.Command, req Request) (*Response, error) {
			b, _ := json.Marshal(map[string]any{"query": req.Document})
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
			if err != nil {
				return nil, err
			}
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				return nil, err
			}
			defer func() { _ = res.Body.Close() }()
			got, err := io.ReadAll(res.Body)
			out := &Response{}
			return out, errors.Join(err, json.Unmarshal(got, out))
		}
	}
	senders := map[string]func(url string) Sender{
		"HTTPSender":     func(url string) Sender { return HTTPSender(url, nil) },
		"HTTPSenderWith": func(url string) Sender { return HTTPSenderWith(&http.Client{Transport: &http.Transport{}}, url, nil) },
		"the app's own":  own,
	}
	l := decodeList(t, genListWith(t, `type Key { id: ID! token: String } type Query { keys: [Key!]! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Key.token"}
		m.Hooks.Before = []commandspec.HookRef{{Hook: "sets", Commands: []string{"*"}}}
		return nil
	})))
	for name, raw := range raws {
		for sname, sender := range senders {
			for _, mode := range []string{"", "mask mode", "set in the run"} {
				label := name + ", " + sname + ", " + mode
				url, closed := rawServer(t, raw)
				var logged lockedBuffer
				log.SetOutput(&logged)
				r := runModelApp(t, l, &modelServer{}, func(a *App) {
					a.Hook("sets", func(*HookCtx) error {
						if mode == "set in the run" {
							log.SetOutput(&logged)
						}
						return nil
					})
				}, func(o *Options) {
					o.Send = sender(url)
					o.MaskSecrets = func() bool { return mode == "mask mode" }
				}, "keys")
				log.Print("the app's own line")
				select {
				case <-closed:
				case <-time.After(8 * time.Second):
					t.Fatalf("%s: the connection stayed open; exit %d %s", label, r.code, r.stderr)
				}
				if out := logged.String() + r.stdout + r.stderr; strings.Contains(out, "under-wraps") {
					t.Errorf("%s: %s", label, out)
				}
				if !strings.Contains(logged.String(), "the app's own line") {
					t.Errorf("%s: the app's own line is gone: %q", label, logged.String())
				}
			}
		}
	}
}
