package main

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/example/fake"
)

// TestDryRun: the request is printed and nothing is sent, also when the server
// would refuse it.
func TestDryRun(t *testing.T) {
	const document = `{"document":"query Project($id: ID!) {\n  project(id: $id) {\n    id name\n  }\n}","variables":`
	s := fake.New(t, map[string]func(map[string]any) string{"project": fake.Data(`{"project":null}`)})
	for args, want := range map[string]string{"p<1": document + `{"id":"p<1"}}` + "\n", "": document + "{}}\n"} {
		line := []string{"projects", "get", "--dry-run"}
		if args != "" {
			line = append(line, "--id", args)
		}
		if r := s.Run(run, false, "", line...); r.Code != 0 || r.Out != want || r.Err != "" || len(s.Requests) != 0 {
			t.Errorf("exit %d %q %s, %d sent", r.Code, r.Out, r.Err, len(s.Requests))
		}
	}
	if r := s.Run(run, false, "", "projects", "get", "--id", "p1", "--dry-run=false"); r.Code != 0 || len(s.Requests) != 1 {
		t.Errorf("without it: exit %d, %d sent", r.Code, len(s.Requests))
	}
}
