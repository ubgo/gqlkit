package commandgen

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
  keep: Plain
  many: [Saved!]!
  flag: Boolean!
  raw: JSON
  act: Actor!
}
type Saved {
  id: ID! name: String! count: Int! price: Float! size: Long! ok: Boolean! state: State! at: DateTime! note: String deletedAt: String pin: Int!
  tags: [String!]! meta: JSON owner: Owner! parent: Owner errors: [Fault!]!
}
type Plain {
  id: ID! name: String! count: Int! price: Float! size: Long! ok: Boolean! state: State! at: DateTime! note: String deletedAt: String pin: Int!
  tags: [String!]! owner: Owner! parent: Owner errors: [Fault!]!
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
	`.`, `.id`, `.name`, `.owner.name`, `.tags[]`, `.tags[0]`, `.tags[1]`, `.tags[-1]`, `.tags | length`, `.tags | join(",")`, `.tags | first`, `.tags | last`, `.tags | sort`, `.tags | reverse`,
	`keys`, `to_entries`, `to_entries | map(.key)`, `with_entries(select(.value != null))`, `del(.meta)`, `{id, name}`, `{id, owner: .owner.name}`, `[.id, .name]`, `[.id, .name] | @csv`, `[.id, .name] | @tsv`, `[.id, .count] | @sh`,
	`"\(.id) \(.name)"`, `.id + " " + .name`, `.name | ascii_downcase`, `.name | ascii_upcase`, `.name | length`, `.name | test("^ORD")`, `.name | startswith("ORD")`, `.name | ltrimstr("ORD-")`, `.name | split(":")[0]`, `.name | split(":")[1] | ltrimstr(" ")`,
	`.name | split("-")[1] | split(":")[0] | tonumber`, `.name | capture("(?<n>[0-9]+)").n | tonumber`, `.name | [scan("[0-9]+")][0] | tonumber`, `.name | sub("ORD"; "X")`, `.name | gsub("[^0-9]+"; "") | tonumber`, `.name[4:6] | tonumber`, `.name | explode | implode`, `.name | @base64`, `.name | @uri`, `.name | tojson | fromjson`,
	`.tags[0] | tonumber`, `.tags[2] | fromjson`, `.tags[2] | fromjson | .k[1]`, `.tags[2] | fromjson | .k | add`, `.tags[1] | split(":")[1] | tonumber + 1`, `.owner.id | tonumber`,
	`.count + 1`, `.count * .price`, `.count | tostring`, `.count > 10`, `100 / .count`, `100 % .count`, `100 / (.count - 7)`, `.price | floor`, `.price | round`, `[range(.count)] | length`, `.size | tostring`, `.count | todate`,
	`.at`, `.at | fromdate`, `.at | fromdate | todate`, `.at[0:10]`, `.at | strptime("%Y-%m-%dT%H:%M:%SZ") | mktime`, `.at | split("T")[0]`,
	`.ok`, `.ok | not`, `if .ok then . else error("x") end`, `if .count > 10 then .id else error("few") end`, `if .name == "ORD-42: Blue" then .id else error("other") end`, `if .deletedAt then error("deleted") else .id end`, `select(.ok)`, `select(.ok) | .id`, `select(.state == "OPEN") | .id`, `select(.ok | not) | error("bad")`, `select(.deletedAt) | error("deleted")`, `(.count > 10) or error("few")`, `{"OPEN": 1, "CLOSED": 2}[.state]`,
	`.errors[] | error(.message)`, `.errors[] | .message`, `.errors | map(.message)`, `.errors[0].message`, `.errors | length == 0`, `.errors | map(error(.message))`, `first(.errors[]) | error(.message)`,
	`.note // "none"`, `.note // .name | ascii_downcase`, `.owner.name // error("none") | length`, `.parent.name`, `.parent.email?`, `try error("x") catch .`, `try (.name | keys) catch "none"`, `.owner.email | split("@")[1]`,
	`.meta`, `.meta.a.b[0]`, `.meta.a.b | join("-")`, `.meta | keys`, `.meta.json | fromjson | .k + 1`, `.meta | to_entries[] | .key`, `.meta.a.b[1] | ascii_upcase`,
	`limit(2; .tags[])`, `first(.tags[])`, `[.tags[] | select(test("^b"))][0] | split(":")[1]`, `.tags | any(. == "12")`, `.tags | index("12")`, `reduce .tags[] as $t (0; . + 1)`, `[.. | strings] | length`, `[paths] | length`, `.pin | length`, `until(true; .)`, `.count | until(. > 100; . * 2)`, `type`, `tojson`, `@json`, `@text`, `empty`, `.id, .name`,

	// With if, //, and, or, select: a part that fails is no proof while another may run.
	`if .count > 100 then .name | keys else .id end`, `if .count > 10 then .id else .name | keys end`, `if .ok then .id end`, `if .ok then .name elif .note then .note else .id end`, `if .count == 0 then "none" elif .count == 1 then "one" else "many" end`, `if .owner then .owner.name else "nobody" end`, `if .parent then .parent.name | ascii_upcase else null end`, `if .deletedAt == null then .id else error("deleted") end`, `if .ok and .count > 3 then .id else .name end`, `if (.tags | length) > 2 then .tags[2] else empty end`,
	`if .name | startswith("ORD") then .name[4:] else error("no order") end`, `if .count > 100 then error("many") elif .count > 50 then error("some") else . end | .id`, `.tags[] | if . == "12" then tonumber else . end`, `[.tags[] | if test("^b") then split(":")[1] else . end]`, `.tags | map(if length > 2 then .[0:2] else . end)`, `.[]? | if type == "string" then ascii_upcase else . end`, `.[] | if type == "object" then .name? elif type == "array" then length else tostring end`, `if has("nope") then "x" else .id end`,
	`.note // .name`, `.note // .owner.email // "x"`, `(.note // "x") | ascii_upcase`, `.owner.email // empty`, `.errors[0].message // "fine"`, `.meta.a // {} | keys`, `.meta.x.y // 1`, `(.parent // .owner).name`, `(.parent.name // .owner.name) | length`, `[.note, .deletedAt] | map(. // "-") | join(" ")`, `.name // error("no name")`, `(.name | keys)? // .id`, `.deletedAt // .at | fromdate`, `.tags[5] // "none"`,
	`.ok and .count > 3`, `.ok or .note`, `(.ok and (.name | test("^ORD"))) or .count == 0`, `(.count > 3 and .price < 10) | not`, `[.ok, .count > 1] | all`, `.note == null or (.note | length) > 1`, `.note != null and (.note | test("a"))`, `(.parent == null) or .parent.name == "x"`,
	`select(.count > 3) | .name | ascii_downcase`, `select(.ok and .count > 3)`, `select(.ok or .note) | {id, name}`, `.tags[] | select(startswith("b"))`, `.tags | map(select(. != "12"))`, `[.tags[] | select(length > 2) | ascii_upcase]`, `.tags | map(select(test("[0-9]"))) | length`, `.errors[] | select(.field == "name") | .message`, `[.errors[] | select(.field) | .field | ascii_downcase]`, `to_entries[] | select(.key == "name") | .value | ascii_upcase`,
	`to_entries | map(select(.value == null) | .key)`, `with_entries(select(.key | test("^n")))`, `[.. | select(type == "string") | ascii_downcase]`, `[.. | select(type == "object") | .id?]`, `.. | objects | select(has("email")) | .email`, `[.[] | select(type == "number") | . + 1]`, `.owner | select(.name == "Alice") | .id | tonumber`, `map_values(select(. != null))`, `select(.name | test("x") | not) | .tags | join(",")`, `[.[] | strings | select(length > 3)] | first`,
	`def big: .count > 10; if big then .id else .name end`, `.count as $n | if $n > 1 then .tags[:$n] else [] end`, `[limit(1; .tags[] | select(. != ""))]`, `first(.tags[] | select(. == "nope")) // "none"`, `reduce .tags[] as $t (0; if $t == "12" then . + 1 else . end)`, `.meta | if type == "object" then keys else . end`, `.extra = .id`, `.owner.extra = 1 | .owner.extra`, `.name |= (if . == "" then "x" else . end)`,
}

// Programs no answer satisfies: each is refused before the change is sent.
var jqNever = []string{
	`.name | keys`, `.id.x`, `error("x")`, `.name.x`, `.name[]`, `.owner[0]`, `.owner[] | .x`, `.tags.x`, `.tags | ascii_downcase`, `.tags | keys | .x`, `.count.x`, `.count[]`, `.count | ascii_downcase`, `.count | split(",")`, `.count | test("1")`,
	`.count | keys`, `.price | fromjson`, `.ok.x`, `.ok[]`, `.ok | length`, `.ok + 1`, `.state.x`, `.state | keys`, `.state + 1`, `.owner | ascii_downcase`, `.owner + 1`, `.owner - 1`, `.name - "a"`, `-.name`, `.name * {}`, `.owner.name.first`,
	`.owner | tonumber`, `.tags | tonumber`, `.tags - 1`, `.name | error("x")`, `error(.name)`, `error`, `.name | test("(")`, `.name | map(.x)`, `.name | to_entries`, `.name | from_entries`, `.count | join(",")`, `.pin + 1`, `.name | todate`, `.pin | floor`, `.name | has("x")`, `.tags | has("x")`, `.name | add`, `.name | sort`,
}

// Programs with a name no answer has: each is refused where no part of the
// answer may be any JSON.
var jqMisspelt = []string{
	`.nope`, `.nmae`, `.owner.nmae`, `{id, nmae}`, `[.id, .nmae]`, `.errors[].mesage`, `.errors | map(.mesage)`, `.parent.nmae`, `.nmae // .id`, `if .ok then .nmae else .id end`, `select(.nmae)`, `select(.ok) | .nmae`, `"\(.nmae)"`, `.name + .nmae`, `.owner | {name, emial}`, `del(.nmae)`, `.owner as $o | $o.nmae`, `.nope?`, `try .nope catch 1`, `.owner.nope? // "x"`, `.name, .nope`, `if has("name") then .nmae else 1 end`, `[.. | .nope?]`,
	`.id.x?`, `if .ok then .name.x elif .note then .id.x else .count.x end`, `if (.name.x) and .ok then 1 else .count.x end`, `[if .ok then .name else .id end | .x]`, `.name | if . == "a" then keys else .x end`, `(.owner.name | keys) // (.count | .x)`, `(.count > 1 and .ok) | .x`, `.name | select(. == "x") | .y`, `[.tags[] | select(. != "") | .x] | length`,
}

// Programs no answer satisfies that are sent all the same: they are known, and
// what hangs on a condition is not looked into.
var jqMissed = []string{
	`if .ok then .name | keys else .name | floor end`, `if .name | keys then 1 else 2 end`, `(if .ok then .id else .name end) | keys`, `.tags[] | if . == "a" then keys else floor end`,
	`(.name | keys) // .id`, `(.name // .id) | keys`, `(.count // 1) | ascii_downcase`, `(.name | keys) and .ok`, `(.name | keys) or .ok`, `(.ok and .note) | keys`, `(.ok or .note) + 1`,
	`select(.ok) | .name | keys`, `select(.count > 3) | .count | ascii_downcase`, `select(.name | keys)`, `.tags[] | select(. == "x") | keys`, `.tags | map(select(length > 2) | floor)`, `.tags | map(select(. == "a")) | ascii_downcase`, `.errors[] | select(.field) | .message | keys`,
	`.owner.count`, `.email`, `.owner.errors`, // a name that stands elsewhere in the answer
	`.extra = 1 | .nope`, `to_entries | .[0].nope`, `if has("nope") then .nope else .name | keys end`, // it makes names, or asks for one
}

// TestJQIsTriedBeforeAChange: a --jq that fits no answer is refused before a
// mutation is sent, and one a real answer satisfies never is.
func TestJQIsTriedBeforeAChange(t *testing.T) {
	t.Parallel()
	bin := program(t, jqSDL, jqMain, Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Long": commandspec.ArgInt, "DateTime": commandspec.ArgTime}}, func(m *Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"Saved.pin", "Plain.pin"}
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
	whole := regexp.MustCompile(`"meta":.*"owner":`)
	plain := whole.ReplaceAllString(jqAnswer, `"owner":`)
	for _, program := range jqUseful {
		if out, code := run(jqAnswer, "save", "--jq", program); code != 0 || !strings.Contains(out, "SENT") {
			t.Errorf("%s is refused, or fails: exit %d\n%s", program, code, out)
		}
		// Again where every name is known.
		if out, code := run(plain, "keep", "--jq", program); (code != 0 || !strings.Contains(out, "SENT")) && !strings.Contains(program, "meta") {
			t.Errorf("%s is refused, or fails, for keep: exit %d\n%s", program, code, out)
		}
	}
	for _, program := range jqMisspelt {
		if out, code := run(plain, "keep", "--jq", program); code != 2 || strings.Contains(out, "SENT") || !strings.Contains(out, "there is no field") {
			t.Errorf("%s: exit %d\n%s", program, code, out)
		}
		if out, _ := run(jqAnswer, "save", "--jq", program); strings.Contains(out, "there is no field") {
			t.Errorf("%s is misspelt, though a part may be any JSON:\n%s", program, out)
		}
	}
	for _, program := range jqMissed {
		if out, _ := run(plain, "keep", "--jq", program); !strings.Contains(out, "SENT") {
			t.Errorf("%s is refused now: move it to the others\n%s", program, out)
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
		{"a field --select leaves out", `{"id":"1"}`, []string{"keep", "--select", "id", "--jq", ".name"}, 2},
		{"and one it has", `{"id":"1","owner":{"name":"x"}}`, []string{"keep", "--select", "id owner { name }", "--jq", ".owner.name"}, 0},
		{"a name --select gives", `{"id":"1","x":"y"}`, []string{"keep", "--select", "id x: name", "--jq", ".x"}, 0},
		{"a field of the schema that may be any JSON", `{"id":"1","more":{"x":1}}`, []string{"keep", "--select", "id more", "--jq", ".more.x"}, 0},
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
