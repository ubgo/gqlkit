// Command fakeapi serves the example's in-memory widgets API on
// localhost, so the widgets app can be tried by hand:
//
//	go run ./cmd/fakeapi            # serves http://127.0.0.1:8099/query
//	go run . widget list            # in another terminal
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"examples/commands/custom/fakeapi"
)

// readTimeout bounds how long a client may take to send its request.
const readTimeout = 10 * time.Second

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "address to listen on")
	flag.Parse()
	mux := http.NewServeMux()
	mux.Handle("/query", fakeapi.New())
	fmt.Fprintf(os.Stderr, "fake widgets API on http://%s/query\n", *addr)
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: readTimeout}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
