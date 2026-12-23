package commands

import (
	"os"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// argvKind is one kind of command for the argv sweep: the words that
// reach it, a flag that takes a value, a bool flag, a short bool flag (""
// none) and whether it takes no more words.
type argvKind struct {
	name           string
	path           []string
	value, boolean string
	shortBool      string
	fixedArgs      bool
}

// C3: an unknown-flag error repeated a value given in the same argv word
// (`"--password hunter2"` gave `unknown flag: --password hunter2`). Every
// kind of command (generated, custom, api graphql, describe, a bare group)
// gets the sentinel in every argv position a usage error can come from: a
// flag and its value in one word, `--flag=VALUE` of an unknown flag, an
// unknown short flag cluster, a value given to a bool flag (both forms), a
// value of the wrong kind, a flag missing its value after a word, bad flag
// syntax, extra words. Each must be exit 2 and never repeat the sentinel.
func TestArgvValuesNeverEcho(t *testing.T) {
	t.Parallel()
	e := customEnv(t)
	s := echoSentinel
	kinds := []argvKind{
		{name: "generated", path: []string{"order", "get", "o_1"}, value: "select", boolean: "dry-run", fixedArgs: true},
		{name: "generated list", path: []string{"order", "list"}, value: "first", boolean: "all"},
		{name: "generated secret", path: []string{"var", "set", "K"}, value: "note", boolean: "value-stdin", fixedArgs: true},
		{name: "generated confirm", path: []string{"order", "cancel", "o_1"}, value: "jq", boolean: "dry-run", shortBool: "y", fixedArgs: true},
		{name: "custom", path: []string{"order", "summary"}, value: "status", boolean: "show-secrets"},
		{name: "custom secret", path: []string{"var", "rotate", "K"}, value: "env", boolean: "value-stdin", shortBool: "y"},
		{name: "api graphql", path: []string{"api", "graphql"}, value: "query", boolean: "dry-run", fixedArgs: true},
		{name: "describe", path: []string{"describe"}, value: "", boolean: "json"},
		{name: "group", path: []string{"order"}, value: "first", boolean: "all", fixedArgs: true},
		{name: "group alias", path: []string{"vars"}, value: "env", boolean: "show-secrets", fixedArgs: true},
		{name: "root", path: nil, value: "host", boolean: "version", fixedArgs: true},
	}
	for _, k := range kinds {
		var cases [][]string
		add := func(words ...string) { cases = append(cases, append(append([]string{}, k.path...), words...)) }
		// An unknown flag with its value in one word, and with =.
		add("--password " + s)
		add("--password=" + s)
		add("--password\t" + s)
		add("--password=x " + s)
		// An unknown flag that is itself a pasted value.
		add("--" + s)
		add("--" + s + "=x")
		// Unknown short flags: a cluster, -x=VALUE, a value glued on.
		add("-" + s)
		add("-Q" + s)
		add("-Q=" + s)
		// Bad flag syntax.
		add("---" + s)
		add("--=" + s)
		// A bool flag given a value.
		add("--" + k.boolean + "=" + s)
		if k.shortBool != "" {
			add("-" + k.shortBool + s)
			add("-" + k.shortBool + "=" + s)
		}
		if k.value != "" {
			// A known flag and its value in one word.
			add("--" + k.value + " " + s)
			// A flag missing its value, after a word.
			cases = append(cases, append(append([]string{}, k.path...), "--"+k.value))
		}
		if k.fixedArgs {
			add(s)
			add("--"+k.boolean, s)
		}
		for _, args := range cases {
			r := e.run("", args...)
			if r.code != commandspec.ExitUsage {
				t.Errorf("%s %q: exit %d, want %d: %s", k.name, args, r.code, commandspec.ExitUsage, r.stderr)
				continue
			}
			if strings.Contains(r.stdout+r.stderr, s) || strings.Contains(r.stdout+r.stderr, s[1:]) {
				t.Errorf("%s %q: the value is repeated: %s", k.name, args, r.stderr)
			}
		}
	}
	// The sentinel in what stdin, a file or --input-json holds, through
	// the usage errors those readers have.
	dir := t.TempDir()
	file := dir + "/in.json"
	if err := os.WriteFile(file, []byte(`{"title":`+s+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{`{"title":` + s + `}`, []string{"product", "create", "--input-json", "-"}},
		{`[` + s, []string{"product", "create", "--input-json", "-"}},
		{"", []string{"product", "create", "--input-json", "@" + file}},
		{s, []string{"var", "set", "K", "--value-stdin", "--input-json", "-"}},
		{s, []string{"var", "set", "K", "--value-stdin", "--note"}},
		{s, []string{"var", "set", "K", "--value-stdin", "--value", s}},
		{s, []string{"var", "rotate", "K", "--value-stdin", "--nope " + s}},
		{"{ " + s, []string{"api", "graphql", "--file", "-", "--var", "x=" + s, "--query", "{ me { id } }"}},
	} {
		r := e.run(c.stdin, c.args...)
		if r.code != commandspec.ExitUsage {
			t.Errorf("%q < %q: exit %d, want %d: %s", c.args, c.stdin, r.code, commandspec.ExitUsage, r.stderr)
			continue
		}
		if strings.Contains(r.stdout+r.stderr, s) {
			t.Errorf("%q < %q: the value is repeated: %s", c.args, c.stdin, r.stderr)
		}
	}
}
