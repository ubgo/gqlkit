package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/fake"
)

func TestCore(t *testing.T) {
	answer := func(body string) func(map[string]any) string { return func(map[string]any) string { return body } }
	s := fake.New(t, map[string]func(map[string]any) string{
		"projects":      fake.Data(`{"projects":[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]}`),
		"project":       fake.Data(`{"project":null}`),
		"createProject": fake.Data(`{"createProject":{"id":"1"}}`),
		"setSettings":   fake.Data(`{"setSettings":{"a":1}}`),
		"deleteProject": answer(`{"data":null,"errors":[{"message":"No such project.","extensions":{"code":"not_found"}},{"message":"more"}]}`),
		"report":        answer(`{"errors":[{"message":"line\u001b[2K"}]}`),
		"ping":          answer(`{}`),
	})
	file := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(file, []byte(`{"name":"from a file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args string
		code int
		out  string // all of stdout
		err  string // part of stderr
		sent string // the variables; "-": nothing was sent
	}{
		{"projects list", 0, `[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]` + "\n", "", "map[]"},
		{"projects list --kind app --ids a,b --ids c --order created,name --limit 0", 0, `[{"size":12345678901234567890.50,"name":"<b>","id":"1"}]` + "\n", "", "map[ids:[a b c] kind:APP limit:0 order:[CREATED NAME]]"},
		{"projects list --kind other", 2, "", `"--kind takes APP, GROUP"`, "-"},
		{"projects list --order name,other", 2, "", `"--order takes NAME, CREATED"`, "-"},
		{"projects list --limit many", 2, "", `"code":"usage"`, "-"},
		{"projects list more", 2, "", `"code":"usage"`, "-"},
		{"projects list --other", 2, "", `"code":"usage"`, "-"},
		{"projects secret", 2, "", `"code":"usage"`, "-"},
		{"secret", 2, "", `"code":"usage"`, "-"},
		{"projects list secret", 2, "", `"code":"usage"`, "-"},
		{"projects get", 2, "", `required flag`, "-"},
		{"projects get --id 1", 0, "null\n", "", "map[id:1]"},
		{"projects create --input-json @" + file + " --dry-up=false", 0, `{"id":"1"}` + "\n", "", "map[dryUp:false input:map[name:from a file]]"},
		{"projects create --input-json {secret", 2, "", `"--input-json is not valid JSON"`, "-"},
		{"projects create --input-json @/no/file", 2, "", `"code":"usage"`, "-"},
		{"settings set --project-id p --settings-json [1] --matrix-json [[1,2]] --ratio 0.5", 0, `{"a":1}` + "\n", "", "map[matrix:[[1 2]] projectId:p ratio:0.5 settings:[1]]"},
		{"projects delete --id 1", 5, "", `{"code":"not_found","message":"No such project.","exit":5}` + "\n", "map[id:1]"},
		{"report", 1, "", `{"code":"error","message":"line\u001b[2K","exit":1}`, "map[]"},
		{"ping", 1, "", `"code":"error"`, "map[]"},
		{"searches list --text x", 2, "", "", "-"},
		{"search list --text x", 1, "", `"code":"http_502","message":"the server answered with HTTP 502 and no GraphQL"`, "map[text:x]"},
	} {
		s.Requests = nil
		r := s.Run(run, false, "", strings.Fields(c.args)...)
		sent := "-"
		if len(s.Requests) > 0 && s.Requests[0].Variables == nil {
			sent = "map[]"
		} else if len(s.Requests) > 0 {
			sent = fmt.Sprint(s.Requests[0].Variables)
		}
		if r.Code != c.code || r.Out != c.out || !strings.Contains(r.Err, c.err) || sent != c.sent {
			t.Errorf("%s: exit %d, sent %s\nstdout %q\nstderr %q", c.args, r.Code, sent, r.Out, r.Err)
		}
		if strings.Contains(r.Err, "secret") {
			t.Errorf("%s: the error repeats what was typed: %s", c.args, r.Err)
		}
	}
}
