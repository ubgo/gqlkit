package commandgen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const jqSDL = `
scalar DateTime
scalar JSON
scalar Long
enum State { OPEN CLOSED }
interface Actor { id: ID! }
type Person implements Actor { id: ID! age: Int! }
type Robot implements Actor { id: ID! model: String! }
type Query { x: Int }
type Mutation {
  save(id: ID): Saved
  many: [Saved!]!
  flag: Boolean!
  raw: JSON
  act: Actor!
}
type Saved {
  id: ID! name: String! count: Int! price: Float! size: Long! ok: Boolean! state: State! at: DateTime! note: String deletedAt: String pin: Int!
  tags: [String!]! meta: JSON owner: Owner! parent: Owner errors: [Fault!]!
}
type Owner { id: ID! name: String! email: String }
type Fault { field: String message: String! }
`

const jqMain = `package main

import (
	"context"
	"fmt"
	"os"

	"example.com/fixtures/list"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

func main() {
	root := &cobra.Command{Use: "acme", SilenceUsage: true}
	app := list.MustMount(root, list.Code{}, commands.Options{Send: func(_ context.Context, _ *cobra.Command, r commands.Request) (*commands.Response, error) {
		fmt.Fprintln(os.Stderr, "SENT")
		return &commands.Response{Data: []byte("{\"" + r.Operation + "\":" + os.Getenv("ANSWER") + "}")}, nil
	}})
	commands.End(app.Execute(os.Args[1:]))
}
`

// jqAnswer is a real answer, in which more is there than in a made-up one.
const jqAnswer = `{"id":"w-12","name":"ORD-42: Blue","count":12,"price":2.5,"size":9007199254740993,"ok":true,"state":"OPEN","at":"2026-01-31T12:00:00Z","note":null,"deletedAt":null,"pin":4711,` +
	`"tags":["12","b:7","{\"k\":[1,2]}"],"meta":{"a":{"b":["x","y"]},"json":"{\"k\":1}"},"owner":{"id":"7","name":"Alice","email":"alice@example.com"},"parent":null,"errors":[]}`

// Programs a real answer satisfies: none may be refused.
var jqUseful = []string{
	`.`, `.id`, `.name`, `.owner.name`, `.nope`, `.tags[]`, `.tags[0]`, `.tags[1]`, `.tags[-1]`, `.tags | length`, `.tags | join(",")`, `.tags | first`, `.tags | last`, `.tags | sort`, `.tags | reverse`,
	`keys`, `to_entries`, `to_entries | map(.key)`, `with_entries(select(.value != null))`, `del(.meta)`, `{id, name}`, `{id, owner: .owner.name}`, `[.id, .name]`, `[.id, .name] | @csv`, `[.id, .name] | @tsv`, `[.id, .count] | @sh`,
	`"\(.id) \(.name)"`, `.id + " " + .name`, `.name | ascii_downcase`, `.name | ascii_upcase`, `.name | length`, `.name | test("^ORD")`, `.name | startswith("ORD")`, `.name | ltrimstr("ORD-")`, `.name | split(":")[0]`, `.name | split(":")[1] | ltrimstr(" ")`,
	`.name | split("-")[1] | split(":")[0] | tonumber`, `.name | capture("(?<n>[0-9]+)").n | tonumber`, `.name | [scan("[0-9]+")][0] | tonumber`, `.name | sub("ORD"; "X")`, `.name | gsub("[^0-9]+"; "") | tonumber`, `.name[4:6] | tonumber`, `.name | explode | implode`, `.name | @base64`, `.name | @uri`, `.name | tojson | fromjson`,
	`.tags[0] | tonumber`, `.tags[2] | fromjson`, `.tags[2] | fromjson | .k[1]`, `.tags[2] | fromjson | .k | add`, `.tags[1] | split(":")[1] | tonumber + 1`, `.owner.id | tonumber`,
	`.count + 1`, `.count * .price`, `.count | tostring`, `.count > 10`, `100 / .count`, `100 % .count`, `100 / (.count - 7)`, `.price | floor`, `.price | round`, `[range(.count)] | length`, `.size | tostring`, `.count | todate`,
	`.at`, `.at | fromdate`, `.at | fromdate | todate`, `.at[0:10]`, `.at | strptime("%Y-%m-%dT%H:%M:%SZ") | mktime`, `.at | split("T")[0]`,
	`.ok`, `.ok | not`, `if .ok then . else error("x") end`, `if .count > 10 then .id else error("few") end`, `if .name == "ORD-42: Blue" then .id else error("other") end`, `if .deletedAt then error("deleted") else .id end`, `select(.ok)`, `select(.ok) | .id`, `select(.state == "OPEN") | .id`, `select(.ok | not) | error("bad")`, `select(.deletedAt) | error("deleted")`, `(.count > 10) or error("few")`, `{"OPEN": 1, "CLOSED": 2}[.state]`,
	`.errors[] | error(.message)`, `.errors[] | .message`, `.errors | map(.message)`, `.errors[0].message`, `.errors | length == 0`, `.errors | map(error(.message))`, `first(.errors[]) | error(.message)`,
	`.note // "none"`, `.note // .name | ascii_downcase`, `.owner.name // error("none") | length`, `.parent.name`, `.parent.email?`, `.id.x?`, `try error("x") catch .`, `try (.name | keys) catch "none"`, `.owner.email | split("@")[1]`,
	`.meta`, `.meta.a.b[0]`, `.meta.a.b | join("-")`, `.meta | keys`, `.meta.json | fromjson | .k + 1`, `.meta | to_entries[] | .key`, `.meta.a.b[1] | ascii_upcase`,
	`limit(2; .tags[])`, `first(.tags[])`, `[.tags[] | select(test("^b"))][0] | split(":")[1]`, `.tags | any(. == "12")`, `.tags | index("12")`, `reduce .tags[] as $t (0; . + 1)`, `[.. | strings] | length`, `[paths] | length`, `.pin | length`, `until(true; .)`, `.count | until(. > 100; . * 2)`, `type`, `tojson`, `@json`, `@text`, `empty`, `.id, .name`,
}

// Programs no answer satisfies: each is refused before the change is sent.
var jqNever = []string{
	`.name | keys`, `.id.x`, `error("x")`, `.name.x`, `.name[]`, `.owner[0]`, `.owner[] | .x`, `.tags.x`, `.tags | ascii_downcase`, `.tags | keys | .x`, `.count.x`, `.count[]`, `.count | ascii_downcase`, `.count | split(",")`, `.count | test("1")`,
	`.count | keys`, `.price | fromjson`, `.ok.x`, `.ok[]`, `.ok | length`, `.ok + 1`, `.state.x`, `.state | keys`, `.state + 1`, `.owner | ascii_downcase`, `.owner + 1`, `.owner - 1`, `.name - "a"`, `-.name`, `.name * {}`, `.owner.name.first`,
	`.owner | tonumber`, `.tags | tonumber`, `.tags - 1`, `.name | error("x")`, `error(.name)`, `error`, `.name | test("(")`, `.name | map(.x)`, `.name | to_entries`, `.name | from_entries`, `.count | join(",")`, `.pin + 1`, `.name | todate`, `.pin | floor`, `.name | has("x")`, `.tags | has("x")`, `.name | add`, `.name | sort`,
}

// TestJQIsTriedBeforeAChange: a --jq that fits no answer is refused before a
// mutation is sent, and one a real answer satisfies never is.
func TestJQIsTriedBeforeAChange(t *testing.T) {
	t.Parallel()
	bin := program(t, jqSDL, jqMain, Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Long": commandspec.ArgInt}}, func(m *Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Saved.pin"}
		if err := m.Select(m.Field("save"), "id name count price size ok state at note deletedAt pin tags meta owner { id name email } parent { id name email } errors { field message }"); err != nil {
			return err
		}
		return m.Select(m.Field("act"), "id ... on Person { age } ... on Robot { model }")
	})
	run := func(answer string, args ...string) (out string, code int) {
		cmd := exec.CommandContext(t.Context(), bin, args...)
		cmd.Env = append(os.Environ(), "ANSWER="+answer)
		text, _ := cmd.CombinedOutput()
		return string(text), cmd.ProcessState.ExitCode()
	}
	for _, program := range jqUseful {
		if out, code := run(jqAnswer, "save", "--jq", program); code != 0 || !strings.Contains(out, "SENT") {
			t.Errorf("%s is refused, or fails: exit %d\n%s", program, code, out)
		}
	}
	for _, program := range jqNever {
		if out, code := run(jqAnswer, "save", "--jq", program); code != 2 || strings.Contains(out, "SENT") || strings.Contains(out, "abc") {
			t.Errorf("%s: exit %d\n%s", program, code, out)
		}
	}
	for _, tc := range []struct {
		name, answer string
		args         []string
		code         int
	}{
		{"an answer that is a list", "[" + jqAnswer + "]", []string{"many", "--jq", ".[].name"}, 0},
		{"no field of a list", "[]", []string{"many", "--jq", ".name"}, 2},
		{"a plain answer", "true", []string{"flag", "--jq", "not"}, 0},
		{"a plain answer has no field", "true", []string{"flag", "--jq", ".id"}, 2},
		{"an answer of any shape", `[1]`, []string{"raw", "--jq", ".[0] + 1"}, 0},
		{"a field of one member of a union", `{"id":"1","model":"x"}`, []string{"act", "--jq", ".age + 1"}, 0},
		{"a number for an ID", strings.Replace(jqAnswer, `"id":"w-12"`, `"id":12`, 1), []string{"save", "--jq", ".id + 1"}, 0},
		{"a masked number", jqAnswer, []string{"save", "--jq", ".pin + 1"}, 2},
		{"and shown", jqAnswer, []string{"save", "--jq", ".pin + 1", "--show-secrets"}, 0},
		{"another selection", `{"id":"1"}`, []string{"save", "--select", "id", "--jq", ".id.x"}, 12},
		{"a dry run", jqAnswer, []string{"save", "--dry-run", "--jq", ".id.x"}, 2},
	} {
		if out, code := run(tc.answer, tc.args...); code != tc.code || strings.Contains(out, "SENT") != (code != 2) {
			t.Errorf("%s: exit %d, want %d\n%s", tc.name, code, tc.code, out)
		}
	}
	code, err := os.ReadFile(filepath.Join(filepath.Dir(bin), "list", "root_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if raw := strings.Split(string(code), "RawOp = ")[1]; strings.Contains(strings.SplitN(raw, "func ", 2)[0], "Samples") {
		t.Error("an answer of any shape has samples")
	}
}
