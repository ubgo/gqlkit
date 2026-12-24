package main

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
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
	sent := len(s.Requests)
	if r := s.Run(run, false, "", "projects", "export", "--dry-run"); r.Code != 2 || len(s.Requests) != sent {
		t.Errorf("no project: exit %d, %d sent", r.Code, len(s.Requests)-sent)
	}
}
