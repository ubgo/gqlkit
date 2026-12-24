package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// GraphQLError is one error of an answer. It decodes from the server's
// JSON whole: what is not a field of its own is in Fields. A number in
// Extensions and Fields is a json.Number, with the digits it came with.
type GraphQLError struct {
	Message string `json:"message"`
	// Path holds field names (string) and list indexes (a number).
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
	// Fields are the error's other fields as the server sent them (its
	// locations, a code beside the message). List.Errors.CodePath reads
	// them beside the three above.
	Fields map[string]any `json:"-"`
	// plain: the answer was no GraphQL one, and its code is in Extensions,
	// where commandspec.DefaultCodePath reads it.
	plain bool
}

// ownFields are the fields of GraphQLError with a place of their own.
var ownFields = []string{"message", "path", "extensions"}

// errorFields is a GraphQLError without its methods.
type errorFields GraphQLError

// UnmarshalJSON reads the error as the server sent it.
func (e *GraphQLError) UnmarshalJSON(b []byte) error {
	var own errorFields
	if err := json.Unmarshal(b, &own); err != nil {
		return err
	}
	var all map[string]any
	if err := decodeInto(b, &all); err != nil {
		return err
	}
	if ext, ok := all["extensions"].(map[string]any); ok {
		own.Extensions = ext // with the numbers' own digits
	}
	for _, k := range ownFields {
		delete(all, k)
	}
	if len(all) > 0 {
		own.Fields = all
	}
	*e = GraphQLError(own)
	return nil
}

// MarshalJSON writes the error as the server sent it.
func (e GraphQLError) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(errorFields(e))
	if err != nil || len(e.Fields) == 0 {
		return b, err
	}
	all := maps.Clone(e.Fields)
	for _, k := range ownFields {
		delete(all, k)
	}
	if err := decodeInto(b, &all); err != nil {
		return nil, err
	}
	return json.Marshal(all)
}

// serverCode is the code the server gave an error (at List.Errors.CodePath,
// or in a body that is not GraphQL); "" when it gave none.
func (inv *invocation) serverCode(e GraphQLError) string {
	path := inv.list.Errors.CodePath
	if e.plain {
		path = commandspec.DefaultCodePath
	}
	var sent any
	if b, err := json.Marshal(e); err == nil {
		_ = decodeInto(b, &sent)
	}
	if v, ok, _ := jqx.One(path, sent, nil); ok {
		return textOf(v)
	}
	return ""
}

// bodyKeeper keeps the body of the last answer a client got: the client of
// a GraphQL request drops the fields of an error it does not know.
type bodyKeeper struct {
	next http.RoundTripper
	body bytes.Buffer
}

// keepBody is client, and the keeper of what it gets.
func keepBody(client *http.Client) (*http.Client, *bodyKeeper) {
	k := &bodyKeeper{next: client.Transport}
	if k.next == nil {
		k.next = http.DefaultTransport
	}
	kept := *client
	kept.Transport = k
	return &kept, k
}

func (k *bodyKeeper) RoundTrip(r *http.Request) (*http.Response, error) {
	k.body.Reset()
	resp, err := k.next.RoundTrip(r)
	if resp != nil && resp.Body != nil {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(resp.Body, &k.body), resp.Body}
	}
	return resp, err
}

// errors are the errors of the answer, whole.
func (k *bodyKeeper) errors() []GraphQLError {
	var sent struct {
		Errors []GraphQLError `json:"errors"`
	}
	_ = json.Unmarshal(k.body.Bytes(), &sent)
	return sent.Errors
}
