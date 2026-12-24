package commands_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// How a value may be written, by a flag and by --var alike.
func TestValuesAsTheyAreTyped(t *testing.T) {
	t.Parallel()
	const doc = `query($i:Int,$f:Float,$b:Boolean,$j:Any){x(i:$i,f:$f,b:$b,j:$j)}`
	for line, want := range map[string]string{
		"i=007": `{"i":7}`, "i=x": "", "i=2147483648": "", "i=null": `{"i":null}`, "f=.5": `{"f":0.5}`, "f=x": "", "b=1": `{"b":true}`, "b=F": `{"b":false}`, "b=yes": "",
		`j={"a":1}`: `{"j":{"a":1}}`, `j={"a":1`: "", `j=[1,`: "", "j=abc": `{"j":"abc"}`, "j=2025": `{"j":2025}`,
	} {
		s := &session{t: t, answer: func(asked) string { return `{"data":{"x":1}}` }}
		code := s.run("api", "graphql", "--query", doc, "--var", line)
		switch sent := s.sent(); {
		case want == "" && (code != 2 || len(sent) > 0 || !strings.Contains(s.stderr.String(), "--var "+line[:1])):
			t.Errorf("%s: exit %d, %d requests: %s", line, code, len(sent), s.stderr.String())
		case want != "" && (code != 0 || quotedJSON(t, sent[0].Variables) != want):
			t.Errorf("%s: exit %d, sent %v, want %s: %s", line, code, sent, want, s.stderr.String())
		}
	}
	for line, want := range map[string]string{"--offset= 5 ": `{"offset":5,"workspaceId":"ws1"}`, "--offset=5": `{"offset":5,"workspaceId":"ws1"}`} {
		s := &session{t: t}
		if code := s.run("job", "list", line); code != 0 || quotedJSON(t, s.sent()[0].Variables) != want {
			t.Errorf("%q: exit %d: %s", line, code, s.stderr.String())
		}
	}
	for flag, force := range map[string]bool{"--force=1": true, "--force=0": false, "--force=t": true} {
		s := &session{t: t}
		if code := s.run("widget", "delete", "draft-1", "-y", flag); code != 0 || s.sent()[0].Variables["force"] != force {
			t.Errorf("%s: exit %d: %s", flag, code, s.stderr.String())
		}
	}
}

func quotedJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A fault in JSON names the flag that gave it.
func TestAFaultNamesItsFlag(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(file, []byte(`{"parts":[{}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &session{t: t}
	if code := s.run("widget", "create", "--name", "A", "--input-json", "@"+file); code != 2 || !strings.Contains(s.failure().Message, "--input-json: input.parts[0].name is missing") {
		t.Errorf("exit %d: %s", code, s.stderr.String())
	}
}
