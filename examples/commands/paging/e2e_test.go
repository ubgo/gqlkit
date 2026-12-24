package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"examples/commands/paging/shopapi"
)

// The end-to-end test builds the shop binary and runs every command the
// paging guide shows against the fake shop (package shopapi) served
// in-process on a random port, with a temporary HOME. Each case checks
// the exit code, what was printed and the exact requests the server got,
// so the guide's "Try it" output and request logs stay true.

// binary is the built shop program, shared by every test.
var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "shop-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "shop")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		_ = os.RemoveAll(dir)
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// result is one run of the binary and the requests the server got.
type result struct {
	code            int
	stdout, stderr  string
	requests        []string
	stdoutLineCount int
}

// shop runs the binary against a fresh fake shop and returns what it
// printed and the server's request log.
func shop(t *testing.T, args ...string) result {
	t.Helper()
	// The server writes the log; it is read only after the server closed.
	var log bytes.Buffer
	mux := http.NewServeMux()
	mux.Handle("/query", shopapi.New(&log))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	home := t.TempDir()
	cmd := exec.Command(binary, args...)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), envHost + "=" + srv.URL}
	cmd.Dir = home
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	r := result{code: code, stdout: out.String(), stderr: errOut.String()}
	if s := strings.TrimSpace(log.String()); s != "" {
		r.requests = strings.Split(s, "\n")
	}
	if s := strings.TrimSpace(r.stdout); s != "" {
		r.stdoutLineCount = len(strings.Split(s, "\n"))
	}
	return r
}

// tryIt is one command of the guide with what it must print and send.
type tryIt struct {
	args     []string
	exit     int
	lines    int    // stdout lines; -1 to skip
	stdout   string // exact stdout; "" to skip
	stderr   string // exact stderr
	requests []string
}

func TestTryIt(t *testing.T) {
	cases := map[string]tryIt{
		// Relay, the page size capped by Max.
		"relay one request": {
			args: []string{"product", "list", "--limit", "3"}, lines: 3,
			stdout:   `{"id":"p1","priceCents":525,"title":"Widget 1"}` + "\n" + `{"id":"p2","priceCents":550,"title":"Widget 2"}` + "\n" + `{"id":"p3","priceCents":575,"title":"Widget 3"}` + "\n",
			requests: []string{"products first=3"},
		},
		"relay limit above max": {
			args: []string{"product", "list", "--limit", "300"}, lines: 300,
			requests: []string{"products first=250", "products after=p250 first=50"},
		},
		"relay all stops at MaxItems": {
			args: []string{"product", "list", "--all"}, exit: 11, lines: 1000,
			stderr:   `{"code":"paging_capped","message":"stopped at 1000 items, the most one run collects, and more follow; pass --limit N to read up to N","exit":11}` + "\n",
			requests: []string{"products first=250", "products after=p250 first=250", "products after=p500 first=250", "products after=p750 first=250"},
		},
		"relay all from a cursor": {
			args: []string{"product", "list", "--all", "--after", "p1150"}, lines: 50,
			requests: []string{"products after=p1150 first=250"},
		},
		"relay table": {
			args: []string{"product", "list", "--limit", "3", "-o", "table"}, lines: 4,
			stdout:   "ID  TITLE     PRICE CENTS\np1  Widget 1  525\np2  Widget 2  550\np3  Widget 3  575\n",
			requests: []string{"products first=3"},
		},
		"a relay list without a limit of the server": {
			args: []string{"collection", "list", "--all"}, lines: 7,
			requests: []string{"collections first=500"},
		},
		"not paged: one request": {
			args: []string{"featured-product", "list"}, lines: 1,
			stdout:   `{"nodes":[{"id":"p1","priceCents":525,"title":"Widget 1"},{"id":"p2","priceCents":550,"title":"Widget 2"},{"id":"p3","priceCents":575,"title":"Widget 3"}],"pageInfo":{"endCursor":null,"hasNextPage":false}}` + "\n",
			requests: []string{"featuredProducts"},
		},
		// Cursors and offsets. A short page ends nothing: an empty one does.
		"cursor all": {
			args: []string{"customer", "list", "--all"}, lines: 230,
			requests: []string{"customers limit=500"},
		},
		"cursor all from a cursor in pages of 100": {
			args: []string{"customer", "list", "--all", "--after", "c100", "--limit", "100"}, lines: 100,
			requests: []string{"customers after=c100 limit=100"},
		},
		"offset all from an offset": {
			args: []string{"order", "list", "--all", "--offset", "140"}, lines: 5,
			stdout:   "{\"id\":\"o141\",\"number\":\"#1141\",\"totalCents\":6135}\n{\"id\":\"o142\",\"number\":\"#1142\",\"totalCents\":6170}\n{\"id\":\"o143\",\"number\":\"#1143\",\"totalCents\":6205}\n{\"id\":\"o144\",\"number\":\"#1144\",\"totalCents\":6240}\n{\"id\":\"o145\",\"number\":\"#1145\",\"totalCents\":6275}\n",
			requests: []string{"orders limit=500 offset=140", "orders limit=500 offset=145"},
		},
		// Page numbers from 1 and from 0.
		"page numbers from 1": {
			args: []string{"report", "list", "--all", "--page-size", "10"}, lines: 23,
			requests: []string{"reports pageNo=1 pageSize=10", "reports pageNo=2 pageSize=10", "reports pageNo=3 pageSize=10"},
		},
		"page numbers from 1, starting at 2": {
			args: []string{"report", "list", "--all", "--page-size", "10", "--page-no", "2"}, lines: 13,
			requests: []string{"reports pageNo=2 pageSize=10", "reports pageNo=3 pageSize=10"},
		},
		"page numbers from 0": {
			args: []string{"log", "list", "--all", "--per-page", "5"}, lines: 17,
			requests: []string{"logs page=0 perPage=5", "logs page=1 perPage=5", "logs page=2 perPage=5", "logs page=3 perPage=5"},
		},
		"page numbers with a limit": {
			args: []string{"log", "list", "--limit", "7", "--per-page", "5"}, lines: 7,
			requests: []string{"logs page=0 perPage=5", "logs page=1 perPage=5"},
		},
		// Cursors under the API's own names.
		"token pages": {
			args: []string{"event", "list", "--all", "--max-results", "20"}, lines: 41,
			requests: []string{"events maxResults=20", "events maxResults=20 nextToken=e20", "events maxResults=20 nextToken=e40"},
		},
		"other names": {
			args: []string{"review", "list", "--all", "--page-size", "5", "-o", "table"}, lines: 13,
			requests: []string{"reviews pageSize=5", "reviews pageSize=5 pageToken=rv5", "reviews pageSize=5 pageToken=rv10"},
		},
		// A server that misbehaves.
		"repeated cursor": {
			args: []string{"activity", "list", "--all"}, exit: 11, lines: 20,
			stderr:   `{"code":"paging_loop","message":"the server gave a next cursor it had already given; stopped after 20 items instead of reading the same pages again","exit":11}` + "\n",
			requests: []string{"activity limit=10", "activity after=a10 limit=10"},
		},
		"repeated cursor, collected output prints the items read": {
			args: []string{"activity", "list", "--all", "-o", "table"}, exit: 11, lines: 21,
			stderr:   `{"code":"paging_loop","message":"the server gave a next cursor it had already given; stopped after 20 items instead of reading the same pages again","exit":11}` + "\n",
			requests: []string{"activity limit=10", "activity after=a10 limit=10"},
		},
		"partial page": {
			args: []string{"invoice", "list", "--all"}, exit: 11, lines: 25,
			stderr:   `{"code":"INVOICE_UNREADABLE","message":"invoice inv12 could not be read","exit":11}` + "\n",
			requests: []string{"invoices limit=10 offset=0", "invoices limit=10 offset=10", "invoices limit=10 offset=20", "invoices limit=10 offset=25"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := shop(t, c.args...)
			if r.code != c.exit {
				t.Fatalf("exit %d, want %d\nstdout %s\nstderr %s", r.code, c.exit, r.stdout, r.stderr)
			}
			if c.lines >= 0 && r.stdoutLineCount != c.lines {
				t.Errorf("%d stdout lines, want %d:\n%s", r.stdoutLineCount, c.lines, r.stdout)
			}
			if c.stdout != "" && r.stdout != c.stdout {
				t.Errorf("stdout:\n%s\nwant:\n%s", r.stdout, c.stdout)
			}
			if r.stderr != c.stderr {
				t.Errorf("stderr:\n%q\nwant:\n%q", r.stderr, c.stderr)
			}
			if got, want := strings.Join(r.requests, "\n"), strings.Join(c.requests, "\n"); got != want {
				t.Errorf("requests:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestFlags checks the paging flags exist only where a hook paged.
func TestFlags(t *testing.T) {
	paged := shop(t, "product", "list", "--help").stdout
	if !strings.Contains(paged, "--all") || !strings.Contains(paged, "--limit int") {
		t.Errorf("product list --help has no --all/--limit:\n%s", paged)
	}
	if off := shop(t, "featured-product", "list", "--help").stdout; strings.Contains(off, "--all") {
		t.Errorf("featured-product list is paged:\n%s", off)
	}
}
