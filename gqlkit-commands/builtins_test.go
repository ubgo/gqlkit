package commands_test

import (
	"strings"
	"testing"
)

// cobra's own commands are held to the rules of the others: a word that is no
// command is exit 2, and --yes on every command is on them too.
func TestCobrasOwnCommands(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]int{
		"help nope": 2, "help widget nope": 2, "completion nope": 2, "help": 0, "help widget get": 0, "completion": 0, "completion bash": 0,
		"help -y": 0, "completion bash -y": 0,
	} {
		s := &session{t: t}
		if code := s.run(strings.Fields(line)...); code != want {
			t.Errorf("%s: exit %d, want %d: %s", line, code, want, s.stderr.String())
		}
	}
}

// A shell offers the values a flag takes, and file names only where a file may
// stand.
func TestCompletion(t *testing.T) {
	t.Parallel()
	const none = ":4\n"
	for line, want := range map[string]string{
		"widget get ":                  none,
		"widget get w1 -o ":            "card\njson\ntable\nyaml\n" + none,
		"variable export --format ":    "dotenv\njson\nshell\n" + none,
		"job list --state ":            "RUNNING\nDONE\nFAILED\n" + none,
		"widget list --created-after ": none,
		"widget list ":                 none,
		"widget share w1 --note-file ": ":0\n",
		"variable import --items ":     ":0\n",
		"api graphql --file ":          ":0\n",
		"api graphql --query ":         none,
		"widget list --created-after=": none,
	} {
		s := &session{t: t}
		if code := s.run(append([]string{"__complete"}, strings.Split(line, " ")...)...); code != 0 || s.stdout.String() != want {
			t.Errorf("%s: exit %d, offers %q, want %q", line, code, s.stdout.String(), want)
		}
	}
}

// What --jq gives is JSON on a terminal too: it has no columns.
func TestJQOnATerminal(t *testing.T) {
	t.Parallel()
	for _, line := range [][]string{{"widget", "list", "--jq", ".nodes[0].name"}, {"widget", "list", "--all", "--jq", ".[0].name"}} {
		s := &session{t: t, out: true}
		if code := s.run(line...); code != 0 || s.stdout.String() != "\"Gear\"\n" {
			t.Errorf("%v: exit %d, printed %q: %s", line, code, s.stdout.String(), s.stderr.String())
		}
	}
}

// A --jq that calls a function with an argument no value makes right sends
// nothing, a query neither.
func TestAWrongArgumentOfJQIsNotSent(t *testing.T) {
	t.Parallel()
	for expr, says := range map[string]string{".nodes[].name | splits(1)": "splits(1): it fails", ".nodes[].name | ltrimstr(1)": "ltrimstr(1): it fails", `.nodes[].name | test("(")`: "missing closing )"} {
		s := &session{t: t}
		if code := s.run("widget", "list", "--jq", expr); code != 2 || len(s.sent()) > 0 || !strings.Contains(s.failure().Message, says) {
			t.Errorf("%s: exit %d, sent %d: %s", expr, code, len(s.sent()), s.stderr.String())
		}
	}
}

// A document from stdin or a file may hold a secret: no error quotes it, and
// stdin has one reader.
func TestRawDocumentIsNotQuoted(t *testing.T) {
	t.Parallel()
	for line, says := range map[string]string{
		"api graphql --file - --var-stdin v": "both read stdin",
		"api graphql --file -":               "line 1, column 1",
	} {
		s := &session{t: t, stdin: strings.NewReader("zz7 zz7")}
		if code := s.run(strings.Fields(line)...); code != 2 || strings.Contains(s.stderr.String(), "zz7") || !strings.Contains(s.failure().Message, says) {
			t.Errorf("%s: exit %d: %s", line, code, s.stderr.String())
		}
	}
}

// What --var-stdin gives may be an object: a dry run and an error hide every
// text in it.
func TestVarStdinIsHidden(t *testing.T) {
	t.Parallel()
	const line = `api graphql --query mutation($i:X!){createWidget(input:$i){id}} --var-stdin i`
	for _, dry := range []bool{true, false} {
		s := &session{t: t, stdin: strings.NewReader(`{"name":"plain","deep":[{"key":"zz9-zz9"}]}`), answer: func(asked) string {
			return `{"errors":[{"message":"no zz9-zz9 here"}]}`
		}}
		args := strings.Fields(line)
		if dry {
			args = append(args, "--dry-run")
		}
		code := s.run(args...)
		if out := s.stdout.String() + s.stderr.String(); code == 0 != dry || strings.Contains(out, "zz9") || !strings.Contains(out, "[redacted]") {
			t.Errorf("dry run %t: exit %d, %s", dry, code, out)
		}
	}
}
