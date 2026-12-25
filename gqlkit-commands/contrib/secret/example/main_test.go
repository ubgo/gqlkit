package main

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
)

func TestSecret(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{
		"setVariable": fake.Data(`{"setVariable":true}`),
		"changePin":   fake.Data(`{"changePin":true}`),
		"variables":   fake.Data(`{"variables":[{"key":"A","value":"hush","history":[{"value":"older","at":"1"},{"value":null,"at":"2"}]}]}`),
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
	if r.Code != 0 || r.Out != `{"document":"mutation ChangePin($old: String, $pin: String!) {\n  changePin(old: $old, pin: $pin)\n}","variables":{"pin":"****"}}`+"\n" {
		t.Errorf("dry run: exit %d %s", r.Code, r.Out)
	}
	r = s.Run(run, false, "", "variables", "list")
	if want := `[{"history":[{"at":"1","value":"****"},{"at":"2","value":null}],"key":"A","value":"****"}]` + "\n"; r.Out != want {
		t.Errorf("fields: %s", r.Out)
	}
}

// TestStdinHoldsOneSecret: two secrets cannot share one pipe, and an empty
// pipe (the program before it failed) is no secret. Nothing is sent.
func TestStdinHoldsOneSecret(t *testing.T) {
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"new\nold\n", []string{"pins", "change", "--pin-stdin", "--old-stdin"}},
		{"", []string{"pins", "change", "--pin-stdin"}},
		{"\n", []string{"variables", "set", "--key", "A", "--value-stdin"}},
	} {
		s := fake.New(t, map[string]func(map[string]any) string{"setVariable": fake.Data(`{"setVariable":true}`), "changePin": fake.Data(`{"changePin":true}`)})
		if r := s.Run(run, false, c.stdin, c.args...); r.Code != 2 || len(s.Requests) != 0 {
			t.Errorf("%v with %q: exit %d, sent %v", c.args, c.stdin, r.Code, s.Requests)
		}
	}
}

// TestNotUTF8: JSON cannot carry a secret of other bytes; it is refused, not
// changed, and not shown.
func TestNotUTF8(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"changePin": fake.Data(`{"changePin":true}`)})
	if r := s.Run(run, false, "p\xe4ss", "pins", "change", "--pin-stdin"); r.Code != 2 || len(s.Requests) != 0 || strings.Contains(r.Err, "ss\"") {
		t.Errorf("exit %d, %d sent: %s", r.Code, len(s.Requests), r.Err)
	}
}

// TestMaskedShapes (37): text stays as sent beside a mask, and an answer of
// another shape than the path expects is masked whole, never printed.
func TestMaskedShapes(t *testing.T) {
	for answer, want := range map[string]string{
		`[{"history":null,"key":"<b>&","value":"x"}]`: `[{"history":null,"key":"<b>&","value":"****"}]`,
		`"hush"`:                                `"****"`,
		`["hush",null]`:                         `["****",null]`,
		`[{"history":"hush","value":null}]`:     `[{"history":"****","value":null}]`,
		`[{"history":[7],"value":null}]`:        `[{"history":["****"],"value":null}]`,
		`[{"history":[],"value":{"a":"hush"}}]`: `[{"history":[],"value":"****"}]`,
		`[{"history":[]}]`:                      ``,
	} {
		s := fake.New(t, map[string]func(map[string]any) string{"variables": fake.Data(`{"variables":` + answer + `}`)})
		if r := s.Run(run, false, "", "variables", "list"); strings.TrimSpace(r.Out) != want || want == "" && r.Code != 1 {
			t.Errorf("%s: %s", answer, r.Out)
		}
	}
}

// TestPromptFromStream (28): with the App's streams a test types the secret.
func TestPromptFromStream(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"changePin": fake.Data(`{"changePin":true}`)})
	r := s.Run(run, true, "new\r\nold\n", "pins", "change", "--old-stdin")
	if r.Code != 0 || s.Requests[0].Variables["pin"] != "new" || s.Requests[0].Variables["old"] != "old" {
		t.Errorf("exit %d %s %v", r.Code, r.Err, s.Requests)
	}
	if r := s.Run(run, true, "", "pins", "change"); r.Code != 2 {
		t.Errorf("nothing typed: exit %d", r.Code)
	}
}

// TestErrorKeepsSecret (29): a value behind the flag that takes none is not
// repeated, in any way to write it.
func TestErrorKeepsSecret(t *testing.T) {
	s := fake.New(t, nil)
	for _, args := range [][]string{{"--pin-stdin=xSECRETx"}, {"--pin-stdin", "xSECRETx"}, {"-pxSECRETx"}, {"--=xSECRETx"}, {"--dry-run=xSECRETx"}, {"--pin=xSECRETx"}, {"--pin-stdin=\"xSECRETx\""}} {
		if r := s.Run(run, false, "", append([]string{"pins", "change"}, args...)...); r.Code != 2 || strings.Contains(r.Err, "SECRET") {
			t.Errorf("%q: exit %d %s", args, r.Code, r.Err)
		}
	}
}
