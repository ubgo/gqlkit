// Command fakeshop serves the widgets shop's fake API (package shopapi)
// at http://localhost:8082/query, for trying the shop app by hand. Each
// request is logged on stderr as its root field and variables, so every
// page the app asks for shows. SHOP_ADDR changes the address.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"examples/commands/paging/shopapi"
)

// defaultAddr is where the shop app sends requests by default.
const defaultAddr = "localhost:8082"

// readTimeout bounds how long a request may take to arrive.
const readTimeout = 10 * time.Second

func main() {
	addr := os.Getenv("SHOP_ADDR")
	if addr == "" {
		addr = defaultAddr
	}
	mux := http.NewServeMux()
	mux.Handle("/query", shopapi.New(os.Stderr))
	fmt.Fprintf(os.Stderr, "fakeshop: serving http://%s/query\n", addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: readTimeout}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "fakeshop:", err)
		os.Exit(1)
	}
}
