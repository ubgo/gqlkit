package commands

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// optionalSDL has one command per mix of an argument a value fills (ws) and
// one a lookup of two values fills (projectId): each needed, nullable or, for
// ws, not there.
const optionalSDL = `
type P { id: ID! }
type K { ws: ID }
type Query {
  key: K
  proj(ws: ID!, slug: String!): P
  readNeeds(ws: ID!, projectId: ID!): P
  readMay(ws: ID, projectId: ID): P
  readOnly(projectId: ID): P
}
type Mutation {
  makeNeeds(ws: ID!, projectId: ID!): P
  makeMay(ws: ID, projectId: ID): P
  makeOnly(projectId: ID): P
}`

// optionalList is optionalSDL with ws and project declared as a value of
// each source, and the lookup of both on every projectId.
func optionalList(t *testing.T, ws, project string) []byte {
	t.Helper()
	value := func(flag, from string) *commandspec.Value {
		v := &commandspec.Value{Flag: commandspec.Ptr(flag)}
		switch from {
		case "default":
			v.Default = commandspec.Ptr(flag + "-default")
		case "fallback", "fallback of nothing":
			v.Fallback = &commandspec.Fallback{Query: "query { key { ws } }", Pick: ".key.ws"}
		}
		return v
	}
	return genListWith(t, optionalSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{"ws": value("ws", ws), "project": value("project", project)}
		m.Arguments = map[string]*commandspec.ListBinding{"projectId": {Resolve: &commandspec.Resolve{
			Uses: []string{"ws", "project"}, Query: "query($ws: ID!, $project: String!) { proj(ws: $ws, slug: $project) { id } }", Pick: ".proj.id",
		}}}
		for _, c := range m.Commands {
			if c.Field == "key" || c.Field == "proj" {
				continue
			}
			if c.Arg("ws") != nil {
				if err := m.Fill(c, "ws", "ws"); err != nil {
					return err
				}
			}
			a := c.Arg("projectId")
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "projectId"}, true
			c.Values = []string{"ws", "project"}
		}
		return nil
	}))
}

// TestEverySourceFillsOptionalArguments (blind test 8, J12): where a value
// comes from × needed or nullable argument × query or mutation × run or dry
// run, for an argument a value fills and one a lookup of two values fills.
// An argument is filled alike whether the schema needs it or not; what is
// left out of a nullable one because nobody set it stays out, with no lookup
// sent for it; and a flag the person typed is used, or the run is exit 2
// before anything is sent.
func TestEverySourceFillsOptionalArguments(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, ws := range []string{"flag", "app", "default", "fallback", "fallback of nothing", "none"} {
		for _, project := range []string{"flag", "app", "default", "none"} {
			t.Run(ws+"/"+project, func(t *testing.T) {
				t.Parallel()
				list := optionalList(t, ws, project)
				for _, field := range []string{"readNeeds", "readMay", "readOnly", "makeNeeds", "makeMay", "makeOnly"} {
					for _, dry := range []bool{false, true} {
						checkOptionalRun(t, list, field, ws, project, dry)
					}
				}
			})
		}
	}
}

func checkOptionalRun(t *testing.T, list []byte, field, ws, project string, dry bool) {
	t.Helper()
	at := fmt.Sprintf("%s, ws from %s, project from %s, dry run %v", field, ws, project, dry)
	e := newEnv(t, list)
	key := `{"ws":"ws-fallback"}`
	if ws == "fallback of nothing" {
		key = `{"ws":null}`
	}
	e.fake.on("key", key)
	e.fake.on("proj", `{"id":"p1"}`)
	e.fake.on(field, `{"id":"ok"}`)
	name := ""
	for _, c := range decodeList(t, list).Commands {
		if c.Field == field {
			name = c.Name
		}
	}
	args := strings.Fields(name)
	given := map[string]string{} // the text each value has, by its name
	for value, from := range map[string]string{"ws": ws, "project": project} {
		switch from {
		case "none", "fallback of nothing":
			continue
		case "flag":
			args = append(args, "--"+value, value+"-flag")
		case "app":
			e.appValues[value] = value + "-app"
		}
		given[value] = value + "-" + from
	}
	if dry {
		args = append(args, "--dry-run")
		if strings.HasPrefix(ws, "fallback") {
			given["ws"] = "$fallback:ws" // whether it finds one, only the API knows
		}
	}
	needs, own := strings.HasSuffix(field, "Needs"), !strings.HasSuffix(field, "Only")
	want := map[string]any{}
	if own && given["ws"] != "" {
		want["ws"] = given["ws"]
	}
	complete := given["ws"] != "" && given["project"] != ""
	if complete {
		want["projectId"] = "p1"
		if dry {
			want["projectId"] = "$resolved:projectId"
		}
	}
	refused := !complete && (needs || project == "flag" || ws == "flag" && !own)
	r := e.run("", args...)
	reqs := e.fake.requests()
	if refused {
		missing := "project is not set; give it with --project"
		if ws == "none" || given["project"] != "" {
			missing = "ws is not set; give it with --ws"
		}
		if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, missing) {
			t.Errorf("%s: exit %d, want 2 saying %q: %s", at, r.code, missing, r.stderr)
		}
		asked := 0
		if ws == "fallback of nothing" && !dry {
			asked = 1 // only its answer tells that there is none
		}
		if len(reqs) > asked {
			t.Errorf("%s: refused after %d requests, want %d", at, len(reqs), asked)
		}
		return
	}
	if r.code != 0 {
		t.Errorf("%s: exit %d: %s", at, r.code, r.stderr)
		return
	}
	// What is looked up: ws where it fills something, then the project.
	var lookups []string
	if strings.HasPrefix(ws, "fallback") && (own || project != "none") {
		lookups = append(lookups, "key")
	}
	if complete {
		lookups = append(lookups, "proj")
	}
	var got map[string]any
	var asked []string
	if dry {
		var out struct {
			Lookups   []struct{ Fallback, Resolve string }
			Variables map[string]any
		}
		if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
			t.Fatalf("%s: %v: %s", at, err, r.stdout)
		}
		got = out.Variables
		for _, l := range out.Lookups {
			asked = append(asked, map[bool]string{true: "key", false: "proj"}[l.Fallback != ""])
		}
	} else {
		got = reqs[len(reqs)-1].Variables
		for _, q := range reqs[:len(reqs)-1] {
			asked = append(asked, rootFieldRe.FindStringSubmatch(q.Query)[1])
		}
	}
	if a, b := sentJSON(got), sentJSON(want); a != b {
		t.Errorf("%s: sent %s, want %s", at, a, b)
	}
	if !slices.Equal(asked, lookups) {
		t.Errorf("%s: looked up %v, want %v", at, asked, lookups)
	}
}

// sentJSON is variables as JSON, {} for none.
func sentJSON(vars map[string]any) string {
	b, _ := json.Marshal(nonNil(vars))
	return string(b)
}

// optionalObjectSDL takes the same two arguments as fields of an optional
// input object: one that needs nothing else, one with a required field, one
// inside another, and one whose own field only a lookup gives.
const optionalObjectSDL = `
type P { id: ID! }
type K { ws: ID }
input Free { ws: ID projectId: ID name: String }
input Strict { ws: ID must: String! }
input Outer { region: String inner: Strict }
input Both { ws: ID! projectId: ID! }
type Query {
  key: K
  proj(ws: ID!, slug: String!): P
  free(in: Free): P
  strict(in: Strict): P
  outer(in: Outer): P
  both(in: Both): P
  twice(ws: ID, projectId: ID, teamId: ID): P
}`

// TestOptionalObjectsAndTypedFlags (blind test 8, J12): a fallback fills a
// field of an optional object, and sends the object only where it is whole:
// it never makes a run need what nobody gave. A flag the person typed that
// nothing would read is exit 2, whichever way its argument got a value.
func TestOptionalObjectsAndTypedFlags(t *testing.T) {
	t.Parallel()
	two := 2
	list := genListWith(t, optionalObjectSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &two}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{
			"ws": {Flag: commandspec.Ptr("ws"), Fallback: &commandspec.Fallback{Query: "query { key { ws } }", Pick: ".key.ws"}}, "project": {Flag: commandspec.Ptr("project")}, "team": {Flag: commandspec.Ptr("team")},
		}
		slug := func(value string) *commandspec.ListBinding {
			return &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: []string{"ws", value}, Query: "query($ws: ID!, $" + value + ": String!) { proj(ws: $ws, slug: $" + value + ") { id } }", Pick: ".proj.id"}}
		}
		m.Arguments = map[string]*commandspec.ListBinding{"projectId": slug("project"), "teamId": slug("team")}
		for _, c := range m.Commands {
			if c.Field == "key" || c.Field == "proj" {
				continue
			}
			c.Values = []string{"ws", "project"}
			for _, a := range c.Args {
				switch name := a.Name[strings.LastIndex(a.Name, ".")+1:]; name {
				case "ws":
					a.Source, a.HiddenFlag, a.Flag = &commandspec.ArgSource{Value: "ws"}, true, "ws-id"
				case "projectId", "teamId":
					a.Source, a.HiddenFlag, a.Flag = &commandspec.ArgSource{Resolve: name}, true, strings.TrimSuffix(name, "Id")+"-id"
				}
			}
			if c.Field == "twice" {
				c.Values = append(c.Values, "team")
			}
			if err := m.Rename(c.Field, c.Field); err != nil {
				return err
			}
		}
		return nil
	}))
	for _, tc := range []struct {
		line string
		want string // the variables sent, or what exit 2 says
		reqs int
	}{
		{"free", `{"in":{"ws":"wk"}}`, 2},
		{"free --name n", `{"in":{"name":"n","ws":"wk"}}`, 2},
		{"free --project docs", `{"in":{"projectId":"p1","ws":"wk"}}`, 3},
		{"free --in-json {}", `{"in":{"ws":"wk"}}`, 2},
		{"free --in-json null", `{"in":null}`, 1},
		{"strict", `{}`, 1},
		{"strict --must m", `{"in":{"must":"m","ws":"wk"}}`, 2},
		{"strict --ws w", "--must", 0},
		{"outer", `{}`, 1},
		{"outer --region eu", `{"in":{"region":"eu"}}`, 1},
		{"outer --must m", `{"in":{"inner":{"must":"m","ws":"wk"}}}`, 2},
		{"both", `{}`, 1},
		{"both --project docs", `{"in":{"projectId":"p1","ws":"wk"}}`, 3},
		{"both --ws w", "needs in.projectId", 0},
		{"twice --project docs --team red", `{"projectId":"p1","teamId":"p1","ws":"wk"}`, 4},
		{"twice --ws w --project docs", `{"projectId":"p1","ws":"w"}`, 2},
		{"twice --project docs --project-id p9", "--project has nothing to fill: projectId is given itself", 0},
		{"twice --ws w --ws-id w9", "--ws has nothing to fill: ws is given itself", 0},
		{"twice --ws w --ws-id w9 --project docs", `{"projectId":"p1","ws":"w9"}`, 2},
		{`free --in-json {"ws":"w9"} --ws w`, "--ws has nothing to fill: in.ws is given itself", 0},
		{`free --in-json {"projectId":"p9"} --project docs`, "--project has nothing to fill: in.projectId is given itself", 0},
	} {
		e := newEnv(t, list)
		e.fake.on("key", `{"ws":"wk"}`)
		for _, f := range []string{"proj", "free", "strict", "outer", "both", "twice"} {
			e.fake.on(f, `{"id":"p1"}`)
		}
		r := e.run("", strings.Fields(tc.line)...)
		reqs := e.fake.requests()
		if len(reqs) != tc.reqs {
			t.Errorf("%s: %d requests, want %d", tc.line, len(reqs), tc.reqs)
		}
		if !strings.HasPrefix(tc.want, "{") {
			if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, tc.want) {
				t.Errorf("%s: exit %d, want 2 saying %q: %s", tc.line, r.code, tc.want, r.stderr)
			}
			continue
		}
		if r.code != 0 || len(reqs) == 0 {
			t.Errorf("%s: exit %d: %s", tc.line, r.code, r.stderr)
			continue
		}
		if got := sentJSON(reqs[len(reqs)-1].Variables); got != tc.want {
			t.Errorf("%s: sent %s, want %s", tc.line, got, tc.want)
		}
	}
}
