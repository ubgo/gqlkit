package commands_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Each command of the sample sends what was typed, and prints the answer.
func TestSampleSends(t *testing.T) {
	t.Parallel()
	item := `{"key":"DB","value":` + quoted(sentinel) + `}`
	for name, c := range map[string]struct {
		args  []string
		stdin string
		vars  string // the variables sent, as JSON
		out   string
	}{
		"get by word":    {args: []string{"widget", "get", "w1"}, vars: `{"id":"w1","workspaceId":"ws1"}`, out: widgetJSON + "\n"},
		"get by flag":    {args: []string{"widget", "get", "--id", "w1", "--workspace=w"}, vars: `{"id":"w1","workspaceId":"w"}`, out: widgetJSON + "\n"},
		"a template":     {args: []string{"widget", "get", "w1", "-o", "card"}, vars: `{"id":"w1","workspaceId":"ws1"}`, out: "Gear (w1)\n"},
		"a table":        {args: []string{"widget", "get", "w1", "-o", "table"}, vars: `{"id":"w1","workspaceId":"ws1"}`, out: "ID  NAME  COLOR  CREATED\nw1  Gear  RED    2d ago\n"},
		"--select":       {args: []string{"widget", "get", "w1", "--select", "id n: name", "-o", "table"}, vars: `{"id":"w1","workspaceId":"ws1"}`, out: "ID\nw1\n"},
		"--jq":           {args: []string{"widget", "get", "w1", "--jq", ".owner.name"}, vars: `{"id":"w1","workspaceId":"ws1"}`, out: "\"Bo\"\n"},
		"a Go format":    {args: []string{"widget", "list", "-o", "markdown"}, vars: `{"workspaceId":"ws1"}`, out: "- Gear (`w1`)\n"},
		"a Go column":    {args: []string{"widget", "list", "-o", "table"}, vars: `{"workspaceId":"ws1"}`, out: "ID  NAME  OWNER  TAGS\nw1  Gear  Bo     a,b\n"},
		"delete, sure":   {args: []string{"widget", "delete", "w1", "--force", "-y"}, vars: `{"id":"w1","force":true,"workspaceId":"ws1"}`, out: "true\n"},
		"delete a draft": {args: []string{"widget", "delete", "draft-1"}, vars: `{"id":"draft-1","workspaceId":"ws1"}`, out: "true\n"},
		"every field": {
			args:  []string{"widget", "create", "--name", "A", "--color", "blue", "--style-width", "007", "--style-border", "RED", "--signing-key-stdin", "--metadata", `{"n":1.10}`, "--parts", `{"name":"p","parts":[{"name":"q"}]}`, "--parts", `[{"name":"r"}]`},
			stdin: sentinel + "\n",
			vars:  `{"input":{"workspaceId":"ws1","name":"A","color":"BLUE","style":{"width":7,"border":"RED"},"signingKey":` + quoted(sentinel) + `,"metadata":{"n":1.10},"parts":[{"name":"p","parts":[{"name":"q"}]},{"name":"r"}],"source":"cli"}}`,
		},
		"an object from stdin": {
			args: []string{"widget", "create", "--input-json", "-", "--color", "RED"}, stdin: `{"name":"A","signingKey":` + quoted(sentinel) + `,"style":null,"metadata":null}`,
			vars: `{"input":{"workspaceId":"ws1","name":"A","color":"RED","signingKey":` + quoted(sentinel) + `,"style":null,"metadata":null,"source":"cli"}}`,
		},
		"a filter":            {args: []string{"widget", "list", "--color", "RED", "--tags", "a,b", "--tags", "[]", "--created-after", "7d"}, vars: `{"workspaceId":"ws1","filter":{"color":"RED","tags":["a,b","[]"],"createdAfter":"2026-01-03T12:00:00Z","teamId":"team1"}}`},
		"rows by jq":          {args: []string{"account", "-o", "table"}, vars: `{"workspaceId":"ws1"}`, out: "SOURCE ID  ID  NAME  CREATED\ns1         a1  One   2d ago\ns1         a2  Two   2d ago\n"},
		"a bare group":        {args: []string{"widget", "--first", "2"}, vars: `{"workspaceId":"ws1","first":2}`},
		"share, defaults":     {args: []string{"widget", "share", "w1", "--yes"}, vars: `{"id":"w1","days":7}`},
		"share, all":          {args: []string{"widget", "share", "w1", "a", "b", "--public=false", "--notify", "--days=3", "--note-file", "-", "-y"}, stdin: "hi\n", vars: `{"id":"w1","days":3,"visibility":"PRIVATE","silent":false,"note":"hi\n","tags":["a","b"]}`},
		"jobs":                {args: []string{"job", "list", "--state", "Done", "--offset", "5"}, vars: `{"workspaceId":"ws1","state":"DONE","offset":5}`, out: answers["jobs"] + "\n"},
		"a filled filter":     {args: []string{"event", "list"}, vars: `{"filter":{"workspaceId":"ws1"}}`, out: answers["events"] + "\n"},
		"events":              {args: []string{"event", "list", "--kinds", "created,SHARED", "--kinds", "deleted", "--after", "c1"}, vars: `{"filter":{"workspaceId":"ws1","kinds":["CREATED","SHARED","DELETED"]},"page":{"after":"c1"}}`},
		"an empty list":       {args: []string{"event", "list", "--kinds", "[]"}, vars: `{"filter":{"workspaceId":"ws1","kinds":[]}}`},
		"a plain value, bare": {args: []string{"report", "render", "r1", "--output", "csv", "-o", "table"}, vars: `{"id":"r1","output":"csv"}`, out: "id,name\n"},
		"output is the API's": {args: []string{"report", "render", "r1", "--output", "csv", "-o", "yaml"}, vars: `{"id":"r1","output":"csv"}`, out: "id,name\n"},
		"a group runs its list": {
			args: []string{"var", "--project", "x", "-e", "e1"}, vars: `{"projectId":"p-x","environmentId":"e1"}`,
			out: `[{"key":"URL","value":"https://example.com","secret":false},{"key":"DB","value":"••••••","secret":true}]` + "\n",
		},
		"an export":                              {args: []string{"variable", "export"}, vars: `{"projectId":"p-main"}`, out: "URL=https://example.com\nDB='" + sentinel + "'\n"},
		"-f":                                     {args: []string{"variable", "export", "-f", "shell"}, vars: `{"projectId":"p-main"}`, out: "export URL='https://example.com'\nexport DB='" + sentinel + "'\n"},
		"--jq over a list of formats of its own": {args: []string{"variable", "export", "--jq", ".[1].value"}, vars: `{"projectId":"p-main"}`, out: sentinelJSON + "\n"},
		"an import":                              {args: []string{"variable", "import", "--items", "-", "--mode", "merge"}, stdin: item, vars: `{"projectId":"p-main","mode":"MERGE","items":[` + item + `]}`},
		"set":                                    {args: []string{"variable", "set", "DB", "--value-stdin"}, stdin: sentinel, vars: `{"projectId":"p-main","key":"DB","value":` + quoted(sentinel) + `}`, out: `{"key":"DB","value":"••••••","secret":true}` + "\n"},
		"a wrapper":                              {args: []string{"whoami"}, vars: `{}`, out: `{"id":"u1","name":"Bo","apiToken":"••••••"}` + "\n"},
		"shown":                                  {args: []string{"whoami", "--show-secrets", "--jq", ".apiToken"}, vars: `{}`, out: sentinelJSON + "\n"},
		"api graphql":                            {args: []string{"api", "graphql", "--query", "query($id: ID!, $n: Int) { widget(id: $id, n: $n) { id } }", "--var", "id=12", "--var", "n=5"}, vars: `{"id":"12","n":5}`, out: `{"widget":{"id":"w1"}}` + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &session{t: t, stdin: strings.NewReader(c.stdin)}
			if code := s.run(c.args...); code != 0 {
				t.Fatalf("exit %d: %s", code, s.stderr.String())
			}
			sent := s.sent()
			if len(sent) != 1 {
				t.Fatalf("%d requests, want 1", len(sent))
			}
			if got, want := sent[0].Variables, jsonOf(t, c.vars); !reflect.DeepEqual(got, want) {
				t.Errorf("sent %v\nwant %v", got, want)
			}
			if c.out != "" && s.stdout.String() != c.out {
				t.Errorf("printed %q\nwant    %q", s.stdout.String(), c.out)
			}
			if s.stderr.Len() > 0 {
				t.Errorf("stderr: %s", s.stderr.String())
			}
		})
	}
}

var sentinelJSON = func() string { return strings.NewReplacer(`\u003c`, "<", `\u0026`, "&").Replace(quoted(sentinel)) }()

func jsonOf(t *testing.T, text string) map[string]any {
	t.Helper()
	var v map[string]any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// What a command line cannot mean is refused before anything is sent, lookups
// included.
func TestSampleRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		args  []string
		stdin string
		says  string
		exit  int
	}{
		"no id":                    {args: []string{"widget", "get"}, says: "missing ID (or --id)"},
		"a blank id":               {args: []string{"widget", "get", " "}, says: "ID is empty"},
		"word and flag":            {args: []string{"widget", "get", "w1", "--id", "w2"}, says: "--id and the word ID"},
		"a surplus word":           {args: []string{"widget", "get", "w1", "zzz"}, says: "takes 1 word(s), got 2"},
		"a mistyped command":       {args: []string{"widget", "lst"}, says: `unknown command "lst" for acme widget`},
		"a mistyped one, a flag":   {args: []string{"widget", "gte", "--id", "w1"}, says: `unknown command "gte" for acme widget`},
		"a mistyped root command":  {args: []string{"wdget"}, says: `unknown command "wdget"`},
		"an unknown flag":          {args: []string{"widget", "get", "w1", "--nope=zzz"}, says: "unknown flag: --nope"},
		"a flag twice":             {args: []string{"widget", "list", "--color", "RED", "--color", "BLUE"}, says: "--color is given twice"},
		"-o twice":                 {args: []string{"widget", "get", "w1", "-o", "json", "-o", "yaml"}, says: "--output is given twice"},
		"a word after a switch":    {args: []string{"widget", "delete", "--force", "false", "w1"}, says: "--force takes no word after it"},
		"a switch's own word":      {args: []string{"widget", "share", "w1", "--public", "PRIVATE"}, says: "--public takes no word"},
		"a word after --json":      {args: []string{"widget", "share", "w1", "--json", "true"}, says: "--json takes no word"},
		"a wrong int":              {args: []string{"job", "list", "--offset", "1.5"}, says: "--offset is not a whole number"},
		"a big int":                {args: []string{"job", "list", "--offset", "3000000000"}, says: "32 bits"},
		"a wrong enum":             {args: []string{"job", "list", "--state", "off"}, says: "RUNNING|DONE|FAILED"},
		"a wrong time":             {args: []string{"widget", "list", "--created-after", "9:00"}, says: "is not a time"},
		"an empty item":            {args: []string{"event", "list", "--kinds", "CREATED,"}, says: "empty item"},
		"limit 0":                  {args: []string{"job", "list", "--limit", "0"}, says: "--limit must be 1 or more"},
		"page size 0":              {args: []string{"report", "list", "--all", "--page-size", "0"}, says: "page size"},
		"no name":                  {args: []string{"widget", "create"}, says: "missing --name"},
		"both ways":                {args: []string{"widget", "create", "--input-json", "@FILE", "--name", "B"}, stdin: `{"name":"A"}`, says: "--input-json and --name both give input.name"},
		"a filled field given":     {args: []string{"widget", "create", "--input-json", "@FILE"}, stdin: `{"name":"A","workspaceId":"x"}`, says: "--input-json gives input.workspaceId, which the command itself fills"},
		"a set field given":        {args: []string{"widget", "create", "--input-json", "@FILE"}, stdin: `{"name":"A","source":"x"}`, says: "--input-json gives input.source, which the command itself fills"},
		"a filled filter given":    {args: []string{"event", "list", "--filter-json", `{"workspaceId":"x"}`}, says: "filter.workspaceId"},
		"a filled filter null":     {args: []string{"event", "list", "--filter-json", "null"}, says: "must be a JSON object"},
		"a filled team given":      {args: []string{"widget", "list", "--filter-json", `{"teamId":"t9"}`}, says: "--filter-json gives filter.teamId"},
		"a null input":             {args: []string{"widget", "create", "--input-json", "@FILE"}, stdin: "null", says: "must be a JSON object"},
		"an unknown field":         {args: []string{"widget", "create", "--input-json", "@FILE"}, stdin: `{"name":"A","nme":1}`, says: "input has no field nme"},
		"a wrong kind, deep":       {args: []string{"widget", "create", "--name", "A", "--parts", `{"name":"p","parts":[{"name":7}]}`}, says: "input.parts[0].parts[0].name must be a text"},
		"a missing nested field":   {args: []string{"widget", "create", "--name", "A", "--style-border", "RED"}, says: "input.style.width is missing"},
		"a field of a null object": {args: []string{"widget", "create", "--name", "A", "--style-json", "null", "--style-width", "1"}, says: "--style-json gives no object"},
		"a key twice":              {args: []string{"widget", "create", "--name", "A", "--metadata", `{"a":1,"a":2}`}, says: "stands twice"},
		"half an emoji":            {args: []string{"widget", "create", "--name", "A", "--metadata", `"\ud83d"`}, says: "half of a character"},
		"not UTF-8":                {args: []string{"widget", "create", "--name", "\xff"}, says: "not UTF-8"},
		"inline JSON of a secret":  {args: []string{"widget", "create", "--input-json", `{"name":"A"}`}, says: "@file or - for stdin"},
		"two readers of stdin":     {args: []string{"widget", "create", "--input-json", "-", "--signing-key-stdin"}, says: "both read stdin"},
		"a secret in argv":         {args: []string{"variable", "set", "DB", "--value", "zzz"}, says: "--value is secret"},
		"no secret":                {args: []string{"variable", "set", "DB"}, says: "pass it with --value-stdin"},
		"an empty secret":          {args: []string{"variable", "set", "DB", "--value-stdin"}, says: "stdin is empty"},
		"no header to leave out":   {args: []string{"report", "render", "r1", "--output", "csv", "--no-headers"}, says: "unknown flag: --no-headers"},
		"no such format":           {args: []string{"widget", "get", "w1", "-o", "zzz"}, says: "card, json, table, yaml"},
		"two formats":              {args: []string{"widget", "get", "w1", "-o", "yaml", "--json"}, says: "different formats"},
		"wrong jq":                 {args: []string{"widget", "get", "w1", "--jq", ".["}, says: "--jq"},
		"a wrong selection":        {args: []string{"widget", "get", "w1", "--select", "id }"}, says: "--select"},
		"--select and a template":  {args: []string{"widget", "get", "w1", "--select", "id", "-o", "card"}, says: "--select changes the fields"},
		"--jq and a template":      {args: []string{"widget", "get", "w1", "--jq", ".id", "-o", "card"}, says: "--jq changes the fields"},
		"an unused root flag":      {args: []string{"widget", "share", "w1", "-y", "--project", "x"}, says: "widget share does not use --project"},
		"a value nobody set":       {args: []string{"variable", "list", "--project", "none"}, says: "pass --project"},
		"no answer to a question":  {args: []string{"widget", "delete", "w1"}, says: "Delete w1 from Acme?", exit: 10},
		"a question always asked":  {args: []string{"widget", "share", "w1"}, says: "pass --yes", exit: 10},
		"a condition with a list":  {args: []string{"variable", "import", "--items", "@FILE", "--mode", "REPLACE"}, stdin: `[{"key":"A","value":"b"}]`, says: "Replace every variable?", exit: 10},
		"a condition by default":   {args: []string{"variable", "import", "--items", "@FILE", "--mode", "zz"}, stdin: `[{"key":"A","value":"b"}]`, says: "MERGE|REPLACE"},
		"no words of init":         {args: []string{"init", "-y"}, says: "missing --name"},
		"words before --":          {args: []string{"run", "ls"}, says: "after --"},
		"api without a document":   {args: []string{"api", "graphql"}, says: "--query or with --file"},
		"api with two operations":  {args: []string{"api", "graphql", "--query", "query A { a } query B { b }"}, says: "2 operations"},
		"api, an unknown variable": {args: []string{"api", "graphql", "--query", "{ a }", "--var", "x=1"}, says: "no variable $x"},
		"api, a secret literal":    {args: []string{"api", "graphql", "--query", `mutation { setVariable(key: "A", value: "zzz") { key } }`}, says: "--var-stdin"},
		"api, a secret variable":   {args: []string{"api", "graphql", "--query", `mutation($v: String!) { setVariable(value: $v) { key } }`, "--var", "v=zzz"}, says: "--var-stdin v"},
		"api, a secret in JSON":    {args: []string{"api", "graphql", "--query", `mutation($i: X!) { createWidget(input: $i) { id } }`, "--var", `i={"signingKey":"zzz"}`}, says: "--var-stdin i"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := tempFile(t, c.stdin)
			for i, a := range c.args {
				c.args[i] = strings.Replace(a, "@FILE", "@"+file, 1)
			}
			s := &session{t: t, stdin: strings.NewReader(c.stdin)}
			code := s.run(c.args...)
			want := c.exit
			if want == 0 {
				want = 2
				if len(s.requests) > 0 {
					t.Errorf("%d requests were sent", len(s.requests))
				}
			}
			e := s.failure()
			if code != want || e.Exit != want || !strings.Contains(e.Message, c.says) || len(s.sent()) > 0 {
				t.Errorf("exit %d: %s\nwant %d with %q and no request", code, s.stderr.String(), want, c.says)
			}
			if strings.Contains(s.stdout.String()+s.stderr.String(), "zzz") && name != "no such format" {
				t.Errorf("a value that is not to be repeated is shown: %s", s.stderr.String())
			}
		})
	}
}
