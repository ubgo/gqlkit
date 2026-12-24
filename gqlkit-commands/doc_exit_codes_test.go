package commands

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// docExitPages are the pages whose exit-code claims are checked: every
// guide of the command line and the root llms.txt.
func docExitPages(t *testing.T) []string {
	t.Helper()
	pages, err := filepath.Glob("../docs/commands/*.md")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no docs/commands pages: %v", err)
	}
	return append(pages, "../llms.txt")
}

// exitClaim matches "exit 2", "exits 10", "exit code 5" and "exit-11".
var exitClaim = regexp.MustCompile(`\bexit(?:s|ed)?(?: code)?[ -](\d+)\b`)

// docClaim is a place a page states an exit code: the page's base name
// and a piece of the text just before the code that tells it apart from
// the page's other claims.
type docClaim struct{ page, text string }

// docExit is one documented case: the exit the pages claim for it, where
// they claim it, and the proof: a run that must end with that exit (and,
// with unsent, send nothing), or a test or a line of code elsewhere that
// does (a file and a text it must hold).
type docExit struct {
	exit   int
	claims []docClaim
	run    func(t *testing.T) (code int, sent int)
	unsent bool
	file   string
	holds  string
}

// TestDocsExitCodesMatchTheCode (C7): every exit code a page of the
// command-line docs or llms.txt states (prose, not console output, which
// the example tests compare) is bound to a case in docExits whose proof
// ends with that exit. A new claim with no case fails, as does a case
// whose claim is gone or whose run ends otherwise.
func TestDocsExitCodesMatchTheCode(t *testing.T) {
	t.Parallel()
	cases := docExits()
	used := make([]bool, len(cases))
	for _, page := range docExitPages(t) {
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		fenced := false
		for i, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				continue
			}
			if fenced {
				continue
			}
			for _, m := range exitClaim.FindAllStringSubmatchIndex(line, -1) {
				code, _ := strconv.Atoi(line[m[2]:m[3]])
				before := line[max(0, m[0]-160):m[0]]
				found := false
				for k, c := range cases {
					for _, cl := range c.claims {
						if cl.page == filepath.Base(page) && c.exit == code && strings.Contains(before, cl.text) {
							found, used[k] = true, true
						}
					}
				}
				if !found {
					t.Errorf("%s:%d states exit %d with no case in docExits: %q", filepath.Base(page), i+1, code, strings.TrimSpace(line[max(0, m[0]-80):m[1]]))
				}
			}
		}
	}
	for k, c := range cases {
		if !used[k] {
			t.Errorf("docExits case %v (exit %d) matches no claim on its pages: update it", c.claims, c.exit)
		}
		switch {
		case c.run != nil:
			code, sent := c.run(t)
			if code != c.exit || c.unsent && sent > 0 {
				t.Errorf("%v: the run ended with exit %d (sent %d), the docs say exit %d", c.claims, code, sent, c.exit)
			}
		case c.file != "":
			b, err := os.ReadFile(c.file)
			if err != nil || !strings.Contains(string(b), c.holds) {
				t.Errorf("%v: %s does not hold %q (%v)", c.claims, c.file, c.holds, err)
			}
		default:
			t.Errorf("%v: no proof", c.claims)
		}
	}
}

// docSDL is the app the doc cases run against, beside the shop app.
const docSDL = `
type Owner { name: String! }
type Box { owner: Owner! }
type Item { id: ID! name: String! }
type ItemPage { items: [Item!]! next: String }
input TagInput { name: String! }
input LoginInput { user: String! tags: [TagInput!] }
enum Color { RED BLUE }
type Query { items(color: Color): [Item!]! item(id: ID!): Item boxes: [Box!]! page(cursor: String): ItemPage }
type Mutation { signIn(password: String!, input: LoginInput): Boolean! drop(id: ID!): Boolean! }
`

// docEnv is docSDL with formats, paging, a secret argument and a custom
// command whose handler is set by the case.
func docEnv(t *testing.T, edit func(m *commandgen.Model), handler Handler) *env {
	t.Helper()
	list := genListWith(t, docSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = map[string]*commandspec.Format{
			"names": {Kind: commandspec.FormatLines, Path: ".nope"},
			"env":   {Kind: commandspec.FormatKeyValue, Key: "name", Value: "id", Style: commandspec.KVShell},
			"md":    {Kind: commandspec.FormatGo},
		}
		m.Field("signIn").Arg("password").Secret = true
		m.Values = map[string]*commandspec.Value{"workspace": {Flag: commandspec.Ptr("workspace")}}
		m.Add(&commandspec.Command{Name: "run", Kind: commandspec.KindCustom, Summary: "Run a case", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"pw-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the secret from stdin"},
			"size":     {Type: commandspec.CustomFlagString, Doc: "a size", Required: true, Choices: []string{"s", "m"}},
		}}})
		if edit != nil {
			edit(m)
		}
		return m.Page(m.Field("page"), commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "cursor", Next: ".next", Items: ".items"})
	}))
	e := newEnv(t, list)
	e.fake.on("items", `[{"id":"i1","name":"a-b"}]`)
	e.fake.on("boxes", `[{"owner":{"name":"n"}}]`)
	e.setup = func(a *App) {
		if handler == nil {
			handler = func(c *Ctx) error { return nil }
		}
		a.Handle("run", handler)
		a.Format("md", func(io.Writer, any) error { return errors.New("no") })
	}
	return e
}

// runIn runs args in e and reports the exit and the requests sent.
func runIn(e *env, stdin string, args ...string) (int, int) {
	r := e.run(stdin, args...)
	return r.code, len(e.fake.requests())
}

// oddRun prints settings (odd_values_test.go) in a format.
func oddRun(rows string, partial bool, format string) func(t *testing.T) (int, int) {
	return func(t *testing.T) (int, int) {
		return runOdd(t, oddList(t), "["+rows+"]", partial, false, "settings", "-o", format).code, 1
	}
}

// docPartial runs a handler over an answer with data and an error.
func docPartial(do func(*Ctx, *Result) error) func(t *testing.T) (int, int) {
	return func(t *testing.T) (int, int) {
		e := docEnv(t, nil, func(c *Ctx) error {
			res, err := c.Call("items", nil)
			if err != nil || res == nil {
				return err
			}
			return do(c, res)
		})
		e.fake.handlers["items"] = func(gqlReq) (int, string, map[string]string) {
			return 200, `{"data":{"items":[{"id":"i1","name":"a"}]},"errors":[{"message":"one hidden","path":["items",0,"name"]}]}`, nil
		}
		return runIn(e, "", "run", "--size", "s")
	}
}

func docExits() []docExit {
	shopRun := func(edit func(e *env), args ...string) func(t *testing.T) (int, int) {
		return func(t *testing.T) (int, int) {
			e := shopEnv(t)
			if edit != nil {
				edit(e)
			}
			return runIn(e, "", args...)
		}
	}
	docRun := func(edit func(m *commandgen.Model), handler Handler, stdin string, args ...string) func(t *testing.T) (int, int) {
		return func(t *testing.T) (int, int) {
			return runIn(docEnv(t, edit, handler), stdin, args...)
		}
	}
	pageAll := func(page string) func(t *testing.T) (int, int) {
		return func(t *testing.T) (int, int) {
			e := docEnv(t, nil, nil)
			e.fake.on("page", page)
			return runIn(e, "", "page", "--all")
		}
	}
	answer := func(field, body string) func(e *env) {
		return func(e *env) {
			e.fake.handlers[field] = func(gqlReq) (int, string, map[string]string) { return 200, body, nil }
		}
	}
	failWith := func(code string, status int) func(e *env) {
		return func(e *env) {
			e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) {
				return status, `{"errors":[{"message":"no","extensions":{"code":"` + code + `"}}]}`, nil
			}
		}
	}
	return []docExit{
		{exit: commandspec.ExitConfirmationRequired, unsent: true, run: shopRun(nil, "order", "cancel", "o1"), claims: []docClaim{
			{"README.md", "![What an agent sees: "}, {"README.md", "Confirmations (`--yes`, "}, {"agents.md", "without it they "},
			{"agents.md", "sends only lookups and "}, {"example-walkthrough.md", "`todo complete-all` "}, {"getting-started.md", "in a script.** Without a terminal it "},
			{"hooks.md", "are the arguments' values. Without a terminal it "}, {"hooks.md", "otherwise the command "}, {"llms.txt", "A command marked to confirm is not sent and "},
		}},
		{exit: commandspec.ExitConfirmationRequired, unsent: true, run: func(t *testing.T) (int, int) {
			e := docEnv(t, func(m *commandgen.Model) {
				m.Field("drop").Confirm = &commandspec.Confirm{Message: "Drop {id}?", Match: "id"}
			}, nil)
			return runIn(e, "", "drop", "--id", "i1", "--confirm", "i2")
		}, claims: []docClaim{{"flags.md", "That value, without a terminal; another is "}, {"hooks.md", "and another value is always "}}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(func(m *commandgen.Model) {
			m.Field("items").Confirm = &commandspec.Confirm{Match: "color"}
		}, nil, "", "items"), claims: []docClaim{
			{"hooks.md", "With no such value, a run that asks is "}, {"agents.md", "asking without its `match` is "}, {"generator.md", "a run without one is "},
		}},
		{exit: commandspec.ExitNotFound, run: shopRun(answer("order", `{"data":{"order":null}}`), "order", "get", "o1"), claims: []docClaim{
			{"README.md", "and a get that finds nothing ("}, {"agents.md", "a query for one object answered `null` is "}, {"agents.md", "Ask for something missing ("},
			{"example-walkthrough.md", "comes back `null` is "}, {"getting-started.md", "single nullable object that comes back `null` "}, {"llms.txt", "A single nullable object answered `null` "},
		}},
		{exit: commandspec.ExitNotFound, run: shopRun(failWith("record.not_found", 200), "order", "get", "o1"), claims: []docClaim{
			{"README.md", "a mapped error with "}, {"example-walkthrough.md", "with a `NOT_FOUND` part is "},
		}},
		{exit: commandspec.ExitAPIError, run: shopRun(failWith("MOCK_FAILURE", 200), "order", "get", "o1"), claims: []docClaim{
			{"example-walkthrough.md", "(`MOCK_FAILURE` stays "}, {"example-walkthrough.md", "`MOCK_FAILURE` is "}, {"generator.md", "(when no map named the code), then "},
		}},
		{exit: 70, run: func(t *testing.T) (int, int) {
			e := docEnv(t, func(m *commandgen.Model) {
				m.Errors.HTTP = map[string]int{"404": 70}
				m.Errors.Exits = map[string]string{"70": "wrong_endpoint"}
			}, nil)
			e.fake.handlers["items"] = func(gqlReq) (int, string, map[string]string) { return 404, `not here`, nil }
			return runIn(e, "", "items")
		}, claims: []docClaim{{"agents.md", "acme's ["}, {"example-walkthrough.md", "HTTP 404 becomes acme's own "}}},
		{exit: commandspec.ExitSchemaMismatch, run: shopRun(failWith("GRAPHQL_VALIDATION_FAILED", 200), "order", "get", "o1"), claims: []docClaim{
			{"generator.md", "then `GRAPHQL_VALIDATION_FAILED` as "}, {"example-walkthrough.md", "A field the server does not know is "},
		}},
		{exit: commandspec.ExitUnavailable, run: shopRun(func(e *env) { e.sendErr = errors.New("dial tcp: refused") }, "order", "get", "o1"), claims: []docClaim{
			{"example-walkthrough.md", "A server that cannot be reached is "}, {"runner.md", "any other error is "},
		}},
		{exit: commandspec.ExitInterrupted, file: "../examples/commands/acme/guide_test.go", holds: "code != commandspec.ExitInterrupted", claims: []docClaim{
			{"example-walkthrough.md", "the request is cancelled, and the run "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "sign-in"), claims: []docClaim{
			{"agents.md", "a needed secret is "}, {"llms.txt", "a secret not given is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "var", "set", "DB", "--value", "x"), claims: []docClaim{
			{"llms.txt", "`--<flag> VALUE` is refused with "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "order", "get", "o1", "--nope"), claims: []docClaim{
			{"agents.md", "Command-line mistakes are "}, {"llms.txt", "an unknown flag or a wrong argument count is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(func(e *env) { e.flags = map[string]FlagName{commandspec.FlagJQ: {Off: true}} }, "order", "get", "o1", "--jq", "."), claims: []docClaim{
			{"agents.md", "any other is refused with "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "api", "graphql", "--query", "query A { a } query B { b }"), claims: []docClaim{
			{"agents.md", "two operations are "},
		}},
		{exit: commandspec.ExitUsage, run: shopRun(nil, "describe", "--llms", "--json"), claims: []docClaim{
			{"agents.md", "with COMMAND or `--json`: "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, `{"user":"alice"}`, "sign-in", "--password-stdin", "--input-json", "-"), claims: []docClaim{
			{"agents.md", "Two stdin readers (`--<flag>-stdin`, `-`) are "},
		}},
		{exit: commandspec.ExitUsage, run: docRun(func(m *commandgen.Model) { m.Agents.Describe = commandspec.Ptr(false) }, nil, "", "describe"), claims: []docClaim{
			{"agents.md", "both are then unknown commands, "},
		}},
		{exit: commandspec.ExitOutputFailed, run: shopRun(answer("orders", `{"data":{"orders":{"edges":[{"node":{"id":"o1"},"cursor":"c"}],"pageInfo":{"hasNextPage":false}}}}`), "order", "list", "-o", "table", "--jq", "[.edges[].node, 1]"), claims: []docClaim{
			{"output.md", "with none, or none a named format's columns read, "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "order", "get", "o1", "--id", "o2"), claims: []docClaim{
			{"generator.md", "word or flag, not both: "}, {"hooks.md", "both at once is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "product", "create", "--price-cents", "5"), claims: []docClaim{
			{"generator.md", "| non-null with no default | Missing: "}, {"values.md", "| the schema's default (not sent) | missing and required: "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "pw", "sign-in", "--password-stdin", "--input-json", `{"user":"alice","tags":[{}]}`), claims: []docClaim{
			{"generator.md", "A call lacking one is refused with "}, {"getting-started.md", "and a call without it stops with "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: func(t *testing.T) (int, int) {
			e := docEnv(t, func(m *commandgen.Model) {
				m.Field("items").Output = &commandspec.CommandOutput{FormatFlag: "format", FormatShort: "f"}
			}, nil)
			if code, _ := runIn(e, "", "items", "-f", "json", "-o", "json"); code != 0 {
				t.Errorf("-f json -o json: exit %d, want 0 (the same format)", code)
			}
			if code, _ := runIn(e, "", "items", "--format", "yaml", "--json"); code != commandspec.ExitUsage {
				t.Errorf("--format yaml --json: exit %d, want %d", code, commandspec.ExitUsage)
			}
			before := len(e.fake.requests())
			code, sent := runIn(e, "", "items", "--format", "yaml", "-o", "json")
			return code, sent - before
		}, claims: []docClaim{
			{"generator.md", "(two naming different formats: "}, {"output.md", "(both naming different formats is "},
		}},
		{exit: commandspec.ExitAPIError, file: "stand_in_test.go", holds: "r.code != commandspec.ExitAPIError", claims: []docClaim{
			{"values.md", "Your own `ErrDryRun` in a real run is "},
		}},
		{exit: commandspec.ExitAPIError, file: "confirm_when_test.go", holds: "line.Code != commandspec.CodeInternal || r.code != commandspec.ExitAPIError", claims: []docClaim{
			{"generator.md", "failing when run is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "pw", "sign-in", "--password-stdin", "--input-json", `[1]`), claims: []docClaim{
			{"getting-started.md", "(anything else is "},
		}},
		{exit: commandspec.ExitPartial, run: func(t *testing.T) (int, int) {
			// MaxItems reached while the server says more follow.
			e := docEnv(t, func(m *commandgen.Model) { m.Paging.MaxItems = 2 }, nil)
			e.fake.on("page", `{"items":[{"id":"i1","name":"a"},{"id":"i2","name":"b"},{"id":"i3","name":"c"}],"next":"c2"}`)
			r := e.run("", "page", "--all")
			if !strings.Contains(r.stderr, `"code":"paging_capped"`) || strings.Count(r.stdout, `"id"`) != 2 {
				t.Errorf("--all at MaxItems: stdout %q stderr %q", r.stdout, r.stderr)
			}
			return r.code, 0
		}, claims: []docClaim{
			{"agents.md", "A run stopped at `MaxItems` (in `llms.txt`) is "},
			{"generator.md", "Where a run without `--limit` stops: "},
			{"paging.md", "More follow, so the run ends with `paging_capped`, "},
			{"paging.md", "until the end, or `MaxItems` with "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "run", "--size", "s", "extra"), claims: []docClaim{
			{"generator.md", "more words are refused ("},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "run", "--size", "xl"), claims: []docClaim{
			{"generator.md", "with a value outside `Choices` ("},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "items", "--select", ""), claims: []docClaim{
			{"output.md", "for one run; empty is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "boxes", "-o", "table"), claims: []docClaim{
			{"output.md", "`-o table` is refused with "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "items", "--jq", ".["), claims: []docClaim{
			{"output.md", "or a `--jq` that fails whatever the answer holds, is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "items", "--jq", ".name"), claims: []docClaim{
			{"output.md", "or a `--jq` that fails whatever the answer holds, is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "items", "-o", "names"), claims: []docClaim{
			{"output.md", "a range over one object) is refused with "},
		}},
		{exit: commandspec.ExitOutputFailed, run: docRun(nil, nil, "", "items", "-o", "names", "--jq", "map({id})"), claims: []docClaim{
			{"output.md", "what only the answer tells (a `--jq` result, `c.Print` value), "}, {"output.md", "all under `--select` or `api graphql`) is "}, {"llms.txt", "that fails over the answer is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: docRun(nil, func(c *Ctx) error { return c.Print([]any{map[string]any{"id": "i1"}}) }, "", "run", "--size", "s", "-o", "names"), claims: []docClaim{
			{"runner.md", "A format the value cannot fill is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: docRun(nil, nil, "", "items", "-o", "md"), claims: []docClaim{
			{"output.md", "data any) error`; its error is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: docRun(nil, nil, "", "items", "-o", "env"), claims: []docClaim{
			{"output.md", "A key a style cannot write is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: oddRun(`{"key":"A","value":"p1\nbed"}`, false, "lines"), claims: []docClaim{
			{"output.md", "a line break or zero byte in a value is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: oddRun(`{"key":"A","value":"x"},{"key":"A","value":"y"}`, false, "kvyaml"), claims: []docClaim{
			{"output.md", "a key twice is "},
		}},
		{exit: commandspec.ExitOutputFailed, run: oddRun(`{"key":"A","value":"x"},null`, false, "kvjson"), claims: []docClaim{
			{"output.md", "a row that is null or has no key is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: func(t *testing.T) (int, int) {
			sh := wholeShapes[1]
			r, sent := runWhole(t, wholeList(t, sh, false), sh, false, sh.cmd, "-o", "kv")
			return r.code, sent
		}, claims: []docClaim{{"output.md", "a key-value format whose key may be masked is "}}},
		{exit: commandspec.ExitPartial, run: oddRun(`{"key":"A","value":"x"},null`, true, "kvdotenv"), claims: []docClaim{
			{"output.md", "In a partial answer ("},
		}},
		{exit: commandspec.ExitPartial, run: pageAll(`{"items":[{"id":"i1","name":"a"}],"next":"same"}`), claims: []docClaim{{"paging.md", "ends the run with `paging_loop`, "}}},
		{exit: commandspec.ExitNotFound, run: pageAll(`null`), claims: []docClaim{{"paging.md", "for a nullable page object: "}}},
		{exit: commandspec.ExitAPIError, run: pageAll(`{"items":"oops","next":"c2"}`), claims: []docClaim{{"paging.md", "a fractional `TotalPages`: "}}},
		{exit: commandspec.ExitPartial, run: func(t *testing.T) (int, int) {
			e := docEnv(t, nil, func(c *Ctx) error {
				r, err := c.CallAll("page", nil)
				if err != nil {
					return err
				}
				return r.Partial()
			})
			e.fake.on("page", `{"items":[{"id":"i1","name":"a"}],"next":"same"}`)
			return runIn(e, "", "run", "--size", "s")
		}, claims: []docClaim{{"runner.md", "`Partial() error` (an answer's "}}},
		{exit: commandspec.ExitPartial, run: func(t *testing.T) (int, int) {
			e := docEnv(t, nil, nil)
			e.fake.handlers["page"] = func(gqlReq) (int, string, map[string]string) {
				return 200, `{"data":{"page":{"items":[{"id":"i1","name":"a"}],"next":null}},"errors":[{"message":"one hidden","path":["page","items",0,"name"]}]}`, nil
			}
			return runIn(e, "", "page", "--all")
		}, claims: []docClaim{{"paging.md", "the run reads on and ends with "}}},
		{exit: commandspec.ExitAPIError, run: func(t *testing.T) (int, int) {
			e := docEnv(t, func(m *commandgen.Model) {
				m.Hooks.Before = []commandspec.HookRef{{Hook: "check", Commands: []string{"*"}}}
			}, nil)
			setup := e.setup
			e.setup = func(a *App) {
				setup(a)
				a.Hook("check", func(*HookCtx) error { return errors.New("key too short") })
			}
			return runIn(e, "", "items")
		}, claims: []docClaim{{"runner.md", "stops the command with "}}},
		{exit: commandspec.ExitAPIError, run: docRun(nil, func(c *Ctx) error { _, err := c.CallAll("items", nil); return err }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "the first page's request, `nil, nil`. Not paged: "},
		}},
		{exit: commandspec.ExitUsage, run: docRun(nil, func(c *Ctx) error { _, err := c.ReadSecret("Secret:", "pw-stdin"); return err }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "(nothing typed, Ctrl-D: exit 2), else "},
		}},
		{exit: commandspec.ExitUsage, file: "prompt_pty_test.go", holds: `{"Ctrl-D", "\x04", commandspec.ExitUsage, "nothing typed for the "}`, claims: []docClaim{
			{"runner.md", "else a no-echo prompt on a terminal (nothing typed, Ctrl-D: "},
		}},
		{exit: commandspec.ExitAPIError, file: "registration_drift_test.go", holds: "el.Code != commandspec.CodeInternal", claims: []docClaim{
			{"runner.md", "a difference, or a nil function, ends every run with "},
		}},
		{exit: commandspec.ExitAPIError, run: docRun(nil, func(*Ctx) error { return errors.New("boom") }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "Any other error from a handler is "}, {"runner.md", "Codes outside 0 to 255 are "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(func(m *commandgen.Model) {
			m.Command("run").Values = []string{"workspace"}
		}, func(*Ctx) error { return nil }, "", "run", "--size", "s", "--workspace", ""), claims: []docClaim{{"values.md", "an empty flag is "}}},
		{exit: commandspec.ExitAPIError, unsent: true, run: docRun(nil, func(c *Ctx) error {
			_, err := c.Call("items", map[string]any{"color": make(chan int)})
			return err
		}, "", "run", "--size", "s"), claims: []docClaim{{"input.md", "a value that is no JSON (a channel) is "}}},
		{exit: commandspec.ExitAPIError, run: docRun(nil, func(c *Ctx) error { _, err := c.Call("nope", nil); return err }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "command, argument or value) is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(func(e *env) { e.appValues = map[string]string{} }, "var", "list"), claims: []docClaim{
			{"values.md", "(a missing required one is "}, {"values.md", "is typed is used, or the run is "}, {"values.md", "| `Fallback` query | missing and required: "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: func(t *testing.T) (int, int) {
			e := givenEnv(t, "", "", nil)
			return e.run("", "makeMove", "--from-ws-id", "A", "--to-ws-id", "B").code, len(e.fake.requests())
		}, claims: []docClaim{{"values.md", "a lookup that reads it is "}}},
		{exit: commandspec.ExitAPIError, run: shopRun(func(e *env) {
			e.value = func(_ context.Context, _ *cobra.Command, _ string) (string, bool, error) {
				_, err := Query(context.Background(), "query { me { id } }", nil)
				return "", false, err
			}
		}, "var", "list"), claims: []docClaim{{"values.md", "got:** another is "}}},
		{exit: commandspec.ExitUsage, run: docRun(func(m *commandgen.Model) {
			m.Arguments = map[string]*commandspec.ListBinding{"found": {Resolve: &commandspec.Resolve{Query: "{ boxes { owner { name } } }", Pick: ".boxes[0].owner.name"}}}
			a := m.Field("items").Arg("color")
			a.Source, a.Flag = &commandspec.ArgSource{Resolve: "found"}, ""
		}, nil, "", "items"), claims: []docClaim{{"values.md", "is 42 for an `Int`): "}}},
		{exit: commandspec.ExitNotFound, run: shopRun(nil, "var", "list", "-e", "staging"), claims: []docClaim{
			{"values.md", "A list lookup "}, {"values.md", "| `NotFound` | The "},
		}},
		{exit: commandspec.ExitUsage, run: docRun(nil, func(c *Ctx) error { _, err := c.RequireValue("workspace"); return err }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "with its source, or the "}, {"values.md", "`c.RequireValue(name)` returns the "},
		}},
		{exit: commandspec.ExitNotFound, run: func(t *testing.T) (int, int) {
			e := docEnv(t, nil, func(c *Ctx) error { _, err := c.Call("item", map[string]any{"id": "i9"}); return err })
			e.fake.on("item", "null")
			return runIn(e, "", "run", "--size", "s")
		}, claims: []docClaim{{"runner.md", "A query's `null` object is the "}}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, func(c *Ctx) error { _, err := c.Call("items", map[string]any{"color": "green"}); return err }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "a wrong one is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "", "sign-in", "--password-stdin"), claims: []docClaim{
			{"agents.md", "An empty or blank required secret or ID is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "order", "list", "--first", "1", "--first", "2"), claims: []docClaim{
			{"flags.md", "A one-value flag given twice is "}, {"input.md", "A value they refuse is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "pw", "sign-in", "--password-stdin", "--input-json", `{"user":"a","tags":[{}]}`), claims: []docClaim{
			{"generator.md", "A call lacking one is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, "pw", "sign-in", "--password-stdin", "--input-json", `{"user":"a","tags":[null]}`), claims: []docClaim{
			{"generator.md", "where the type takes none is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: func(t *testing.T) (int, int) {
			return runIn(newEnv(t, genList(t, `type Row { id: ID! live: Boolean! } type Query { rows: [Row!]! }`, commandgen.Hook(func(m *commandgen.Model) error {
				m.Field("rows").Output.From = "map(select(.live))"
				return nil
			}))), "", "row", "list", "-o", "table", "--select", "id")
		}, claims: []docClaim{{"output.md", "`{{if .live}}`) is "}}},
		{exit: commandspec.ExitUsage, unsent: true, run: func(t *testing.T) (int, int) {
			return runIn(newEnv(t, keepList(t, "conn", commandspec.PagingSpec{Style: commandspec.PagingCursor, Cursor: "after", Next: ".nodes[-1].id", Items: ".nodes"})), "", "conn", "list", "--all", "--select", "name")
		}, claims: []docClaim{{"paging.md", "without `@skip`: else "}}},
		{exit: commandspec.ExitUsage, unsent: true, run: docRun(nil, nil, strings.Repeat("x", 4<<20+1), "sign-in", "--password-stdin"), claims: []docClaim{
			{"input.md", "Longer input is "},
		}},
		{exit: commandspec.ExitUsage, unsent: true, run: shopRun(nil, "order", "list", "--first", "-2", "--all"), claims: []docClaim{
			{"paging.md", "below 1 is "},
		}},
		{exit: commandspec.ExitConfirmationRequired, run: docRun(nil, func(c *Ctx) error { return c.Confirm("Go on?") }, "", "run", "--size", "s"), claims: []docClaim{
			{"runner.md", "with neither, the "},
		}},
		{exit: commandspec.ExitAPIError, run: docRun(nil, func(*Ctx) error { panic("boom") }, "", "run", "--size", "s"), claims: []docClaim{
			{"agents.md", "A panic in the app's code "},
			{"llms.txt", "A panic in the app's code "},
		}},
		{exit: 1, file: "../gqlkit/pkg/schemagql/schemagql_test.go", holds: `"did not match any files"`, claims: []docClaim{
			{"llms.txt", "A pattern matching nothing "},
		}},
		{exit: 0, file: "../gqlkit/cmd/gqlkit/root.go", holds: "os.Exit(1)", claims: []docClaim{{"llms.txt", "Both CLIs "}}},
		{exit: commandspec.ExitPartial, run: docPartial(func(*Ctx, *Result) error { return nil }), claims: []docClaim{
			{"runner.md", "returns `nil` | the answer's error line, "},
		}},
		{exit: commandspec.ExitOK, run: docPartial(func(_ *Ctx, r *Result) error { _ = r.Partial(); return nil }), claims: []docClaim{
			{"runner.md", "| asked either, but returns `nil` | "},
		}},
		{exit: commandspec.ExitOK, run: func(t *testing.T) (int, int) {
			e := newEnv(t, genListWith(t, "type Fault { message: String } type Paid { userErrors: [Fault!] } type Mutation { pay: Paid }", commandgen.Config{},
				hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil })))
			e.fake.on("pay", `{"userErrors":[{"message":"no"}]}`)
			return runIn(e, "", "pay")
		}, claims: []docClaim{
			{"runner.md", "without a GraphQL error. The runner cannot know: that is "},
		}},
	}
}

// TestDocExitClaimPattern: the claim pattern finds each way a page states
// an exit code, and nothing else.
func TestDocExitClaimPattern(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"is exit 2 before": "2", "exits 10 without": "10", "with exit 12 (": "12", "the exit-11 error": "11", "exit code 5": "5",
		"exit codes are fixed": "", "an exit of its own": "",
	} {
		got := ""
		if m := exitClaim.FindStringSubmatch(text); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: found %q, want %q", text, got, want)
		}
	}
}

// httpStatus matches "HTTP 404" and "HTTP 5xx" in a row of the table.
var httpStatus = regexp.MustCompile(`HTTP (\d(?:\d\d|xx))`)

// TestExitTableNamesEveryStatus (blind test 7, I36): the exit table of
// agents.md has a row for every exit code the runner has, under its name,
// and each row names exactly the HTTP statuses the runner ends with it by
// default (commandspec.DefaultHTTPExits). The row of exit 5 left out HTTP
// 404, so an agent took a wrong address for "the record does not exist".
// TestDocsExitCodesMatchTheCode reads only prose that says "exit N".
func TestExitTableNamesEveryStatus(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../docs/commands/agents.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]string{} // exit -> cells
	for _, line := range strings.Split(string(b), "\n") {
		if cells := strings.Split(line, "|"); len(cells) == 6 {
			rows[strings.TrimSpace(cells[1])] = cells
		}
	}
	list := &commandspec.List{}
	commandspec.FillList(list)
	for _, e := range commandspec.ExitCodes(list) {
		cells := rows[e[0]]
		if cells == nil || strings.TrimSpace(cells[2]) != "`"+e[1]+"`" {
			t.Errorf("exit %s (%s): the table has %q", e[0], e[1], cells)
			continue
		}
		var want, got []string
		for status, exit := range commandspec.DefaultHTTPExits {
			if strconv.Itoa(exit) == e[0] {
				want = append(want, status)
			}
		}
		for _, m := range httpStatus.FindAllStringSubmatch(cells[3], -1) {
			got = append(got, m[1])
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("exit %s: the table names HTTP %v, the runner maps %v", e[0], got, want)
		}
	}
}
