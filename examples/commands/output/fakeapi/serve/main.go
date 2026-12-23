// Command serve runs the fake API on localhost, so acme-env can be tried
// by hand: go run ./fakeapi/serve, then go run . --host
// http://localhost:8094 variable list --project widgets.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"examples/commands/output/fakeapi"
)

// addr is where the fake API listens; acme-env's default host.
const addr = "localhost:8094"

func main() {
	srv := &http.Server{Addr: addr, Handler: fakeapi.New(nil), ReadHeaderTimeout: 5 * time.Second}
	fmt.Fprintln(os.Stderr, "fake API on http://"+addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "serve:", err)
		os.Exit(1)
	}
}
