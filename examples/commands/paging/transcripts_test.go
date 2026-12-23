package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"tryit"

	"examples/commands/paging/shopapi"
)

// The pages whose transcripts the paging example backs. Their commands
// use go build, go run, wc, head, sed and a redirect, so each runs through
// sh in a copy of this module (tryit.Sandbox), as a reader types it, with
// SHOP_HOST pointed at the fake shop served on a random port.
const (
	pagingPage = "../../../docs/commands/paging.md"
	readmePage = "README.md"
)

// tagServer marks the blocks that start the fake shop by hand.
const tagServer = "server"

// fakeshopAddr is the address the fake shop serves on by default.
const fakeshopAddr = "localhost:8082"

// pageRuns reads a page's transcripts tagged tag.
func pageRuns(t *testing.T, page, tag string) []tryit.Run {
	t.Helper()
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(b), tag)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatalf("%s has no transcript tagged %q", page, tag)
	}
	return runs
}

// TestPageTranscripts runs every untagged transcript of the guide and the
// README, each page in order in a sandbox of its own, and compares the
// output with the page.
func TestPageTranscripts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the example through sh")
	}
	for _, page := range []string{pagingPage, readmePage} {
		mux := http.NewServeMux()
		mux.Handle("/query", shopapi.New(io.Discard))
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		sb := tryit.NewSandbox(t, ".")
		sb.Env = append(sb.Env, envHost+"="+srv.URL)
		for _, r := range pageRuns(t, page, "") {
			if got, _ := sb.Run(t, r); !tryit.Match(r.Want, got) {
				t.Errorf("%s: %s\n got:\n%s\nwant (the page):\n%s", page, r, got, r.Want)
			}
		}
	}
}

// TestServerTranscripts runs the blocks that start the fake shop: with
// its address taken (by this test, or by a shop already running), the
// program prints the line the page shows, then fails to listen and
// exits, so no server outlives the test.
func TestServerTranscripts(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the example through sh")
	}
	if l, err := net.Listen("tcp", fakeshopAddr); err == nil {
		t.Cleanup(func() { _ = l.Close() })
	}
	sb := tryit.NewSandbox(t, ".")
	for _, page := range []string{pagingPage, readmePage} {
		for _, r := range pageRuns(t, page, tagServer) {
			got, _ := sb.Run(t, r)
			if r.Want != "" {
				got, _, _ = strings.Cut(got, "\n")
				got += "\n"
			}
			if !tryit.Match(r.Want, got) {
				t.Errorf("%s: %s\n got:\n%s\nwant (the page):\n%s", page, r, got, r.Want)
			}
		}
	}
}
