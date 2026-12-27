package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/fill/fillrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

func TestFill(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{
		"me":            fake.Data(`{"me":{"workspaceId":"w1"}}`),
		"projects":      fake.Data(`{"projects":[]}`),
		"exportProject": fake.Data(`{"exportProject":"text"}`),
	})
	r := s.Run(run, false, "", "projects", "list", "--search", "x")
	if v := s.Requests[1].Variables; r.Code != 0 || v["workspaceId"] != "w1" || v["search"] != "x" {
		t.Errorf("exit %d %s, sent %v", r.Code, r.Err, v)
	}
	if r := s.Run(run, false, "", "projects", "list", "--workspace-id", "w2"); r.Code != 2 {
		t.Errorf("a filled argument has a flag: exit %d", r.Code)
	}
	r = s.Run(run, false, "", "--project", "shop", "projects", "export")
	if v := s.Requests[len(s.Requests)-1].Variables; r.Code != 0 || v["project"] != "shop" {
		t.Errorf("exit %d %s, sent %v", r.Code, r.Err, v)
	}
	t.Setenv("ACME_PROJECT", "")
	if r := s.Run(run, false, "", "projects", "export"); r.Code != 2 || s.Requests[len(s.Requests)-1].Variables != nil {
		t.Errorf("no project: exit %d, sent %v", r.Code, s.Requests)
	}
}

// TestFilledNotUTF8: a filled text that JSON cannot carry is refused as a
// typed one is, not changed.
func TestFilledNotUTF8(t *testing.T) {
	s := fake.New(t, map[string]func(map[string]any) string{"me": fake.Data(`{"me":{"workspaceId":"w1"}}`), "exportProject": fake.Data(`{"exportProject":"text"}`)})
	if r := s.Run(run, false, "", "--project", "caf\xe9", "projects", "export"); r.Code != 2 || s.Requests[len(s.Requests)-1].Variables != nil {
		t.Errorf("exit %d %s, sent %v", r.Code, r.Err, s.Requests)
	}
}

// TestFilledText: a text that JSON cannot carry is wrong use in each kind of
// value a method gives.
func TestFilledText(t *testing.T) {
	for _, value := range []any{"caf\xe9", []string{"a", "caf\xe9"}, json.RawMessage("{\"a\":\"caf\xe9\"}"), json.RawMessage("{"), json.RawMessage("")} {
		var e *commands.Error
		if !errors.As(fillrun.Check("city", value), &e) || e.Code != commands.CodeUsage || !strings.Contains(e.Message, "city") {
			t.Errorf("%T: %v", value, e)
		}
	}
	for _, value := range []any{"café", []string(nil), []string{"é"}, json.RawMessage(nil), json.RawMessage(`"\ud800"`)} {
		if err := fillrun.Check("city", value); err != nil {
			t.Errorf("%T: %v", value, err)
		}
	}
}
