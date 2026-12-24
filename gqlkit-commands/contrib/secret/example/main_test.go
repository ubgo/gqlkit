package main

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
)

func TestSecret(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{
		"setVariable":    fake.Data(`{"setVariable":true}`),
		"changePin": fake.Data(`{"changePin":true}`),
		"variables":      fake.Data(`{"variables":[{"key":"A","value":"hush","history":[{"value":"older","at":"1"},{"value":null,"at":"2"}]}]}`),
	})
	last := func() map[string]any { return s.Requests[len(s.Requests)-1].Variables }

	r := s.Run(run, false, "two\nlines\r\n", "variables", "set", "--key", "A", "--value-stdin")
	if r.Code != 0 || last()["value"] != "two\nlines" {
		t.Errorf("stdin: exit %d %s, sent %q", r.Code, r.Err, last())
	}
	r = s.Run(run, false, "ignored", "variables", "set", "--key", "A", "--note", "n")
	if _, given := last()["value"]; r.Code != 0 || given {
		t.Errorf("not given: exit %d, sent %v", r.Code, last())
	}
	sent := len(s.Requests)
	if r = s.Run(run, false, "pw", "pins", "change"); r.Code != 2 || len(s.Requests) != sent {
		t.Errorf("a required secret without its flag: exit %d", r.Code)
	}
	r = s.Run(run, false, "hush", "pins", "change", "--pin-stdin", "--dry-run")
	if r.Code != 0 || r.Out != `{"document":"mutation ChangePin($pin: String!) {\n  changePin(pin: $pin)\n}","variables":{"pin":"****"}}`+"\n" {
		t.Errorf("dry run: exit %d %s", r.Code, r.Out)
	}
	r = s.Run(run, false, "", "variables", "list")
	if want := `[{"history":[{"at":"1","value":"****"},{"at":"2","value":null}],"key":"A","value":"****"}]` + "\n"; r.Out != want {
		t.Errorf("fields: %s", r.Out)
	}
}
