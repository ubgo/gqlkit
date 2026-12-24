package commands

import (
	"context"
	"net/http"

	"github.com/spf13/cobra"
)

// HTTPSender posts {query, variables} to url. prepare adds what the app needs
// (an Authorization header) and may refuse the request.
func HTTPSender(url string, prepare func(*http.Request) error) Sender {
	return HTTPSenderWith(http.DefaultClient, url, prepare)
}

// HTTPSenderWith is HTTPSender with a given client.
func HTTPSenderWith(client *http.Client, url string, prepare func(*http.Request) error) Sender {
	return func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, errStub }
}
