package errmap

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func TestCode(t *testing.T) {
	t.Parallel()
	e := commandspec.Errors{
		Exact:    map[string]int{"record.not_found": 5, "auth.api_key_refused": 4},
		Prefix:   map[string]int{"auth.": 3, "auth.key.": 6},
		Segment:  map[string]int{"rate_limited": 7},
		HTTP:     map[string]int{"401": 3, "403": 4, "5xx": 8},
		Messages: map[string]string{"x": "friendly: {message}"},
	}
	for _, tc := range []struct {
		name   string
		code   string
		status int
		want   int
	}{
		{"exact", "record.not_found", 0, 5},
		{"exact beats prefix", "auth.api_key_refused", 0, 4},
		{"segment", "billing.rate_limited.hourly", 0, 7},
		{"longest prefix", "auth.key.expired", 0, 6},
		{"short prefix", "auth.signed_out", 0, 3},
		{"validation", ValidationFailed, 422, 9},
		{"http", "", 401, 3},
		{"http 5xx", "", 503, 8},
		{"unknown", "weird", 0, 1},
		{"unknown status", "", 418, 1},
	} {
		if got := Code(e, tc.code, tc.status); got != tc.want {
			t.Errorf("%s: Code(%q, %d) = %d, want %d", tc.name, tc.code, tc.status, got, tc.want)
		}
	}
	if got := Message(e, "x", "boom"); got != "friendly: boom" {
		t.Errorf("Message = %q", got)
	}
}
