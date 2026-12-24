package harness

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// closedAddr is a loopback address nothing listens on: port 1 is never given
// to a listener that asks for any port.
const closedAddr = "127.0.0.1:1"

// longest is how long one line may take before it counts as blocked.
const longest = 20 * time.Second

// userinfo is USERINFO(name,word) in a step's host.
var userinfo = regexp.MustCompile(`USERINFO\(([^,]*),([^)]*)\)`)

// run runs one line of the scenario against the server, in this process
// unless it needs a real terminal.
func (p *player) run(sc *Scenario, i int, st Step, shape, work string) (Result, []Request) {
	p.t.Helper()
	p.srv.begin(st.mode, st.answers, shape)
	args, err := st.args, error(nil)
	if args == nil {
		args, err = shellWords(sc.fill(st.line, work))
	}
	if err != nil {
		p.t.Fatalf("%s: %v", st.line, err)
	}
	if st.onTerminal {
		return p.onTerminal(i, args, sc.fill(st.keys, work)), p.srv.requests()
	}
	var out, errOut bytes.Buffer
	var stdout io.Writer = &out
	switch {
	case st.closedAfter > 0:
		stdout = &failing{w: &out, left: st.closedAfter, fails: syscall.EPIPE}
	case st.fullAfter > 0:
		stdout = &failing{w: &out, left: st.fullAfter, fails: syscall.ENOSPC}
	}
	run := &Run{env: st.envs, Stderr: &errOut, URL: sc.address(st, p.srv.srv.URL, work)}
	o := sc.options(run)
	o.Stdin, o.Stdout, o.Stderr = strings.NewReader(sc.fill(st.stdin, work)), stdout, &errOut
	o.Terminal = terminal(st.tty)
	if sc.Options != nil {
		sc.Options(&o, run)
	}
	app, err := sc.mounted(st, o, run)
	if err != nil {
		return Result{Code: NotMounted, Stderr: "mount: " + err.Error() + "\n"}, p.srv.requests()
	}
	done := make(chan int, 1)
	go func() {
		defer func() {
			if x := recover(); x != nil {
				_, _ = fmt.Fprintf(&errOut, "PANIC: %v\n", x)
				done <- Panicked
			}
		}()
		done <- app.Execute(args)
	}()
	select {
	case code := <-done:
		release(app)
		return Result{Code: code, Stdout: out.String(), Stderr: errOut.String()}, p.srv.requests()
	case <-time.After(longest):
		p.t.Fatalf("%s %s did not finish: it blocks (a prompt with no input?)", sc.App, st.line)
		return Result{}, nil
	}
}

// address is where a step sends its requests.
func (sc *Scenario) address(st Step, server, work string) string {
	if st.host == "" {
		return server + "/graphql"
	}
	u := userinfo.ReplaceAllString(sc.fill(st.host, work), "$1:$2@")
	return strings.Replace(u, "ADDR", closedAddr, 1)
}

// options are what every run is mounted with, but its streams.
func (sc *Scenario) options(r *Run) commands.Options {
	return commands.Options{
		Send: commands.HTTPSender(r.URL, func(q *http.Request) error {
			if sc.Token != "" {
				q.Header.Set("Authorization", "Bearer "+sc.Token)
			}
			return nil
		}),
		MaskSecrets: func() bool { return r.Env("AGENT") == "1" },
		Version:     "v1.0.0",
		Now:         func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	}
}

// mounted is the app of one run.
func (sc *Scenario) mounted(st Step, o commands.Options, r *Run) (Executor, error) {
	root := &cobra.Command{Use: sc.App, Short: "The " + sc.App + " app"}
	root.SetContext(context.Background())
	if sc.Root != nil {
		sc.Root(root)
	}
	mount := sc.Mount
	if st.mount != nil {
		mount = st.mount
	}
	return mount(root, o, r)
}

// terminal reads a step's list of terminals.
func terminal(list string) *commands.Terminal {
	has := func(name string) bool { return strings.Contains(","+list+",", ","+name+",") }
	return &commands.Terminal{In: has("in"), Out: has("out"), Err: has("err")}
}

// failing is stdout that fails after some bytes: with EPIPE when its reader
// went away, with ENOSPC on a full disk.
type failing struct {
	w     io.Writer
	left  int
	fails syscall.Errno
}

func (f *failing) Write(b []byte) (int, error) {
	n := min(len(b), f.left)
	f.left -= n
	if _, err := f.w.Write(b[:n]); err != nil {
		return 0, err
	}
	if n < len(b) {
		return n, &os.PathError{Op: "write", Path: "/dev/stdout", Err: f.fails}
	}
	return n, nil
}
