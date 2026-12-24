package orbit_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

func orbitFindings() []h.Step {
	doc := `mutation{login(email:"a",pin:"«pin»"){id}}`
	steps := []h.Step{
		h.Ln("F2: a text where the data should be, in the mask mode", "project get a").Mode("wrongtype").With("AGENT").Exits(1).Says("api_error").Prints(""),
		h.Ln("F2: with the piped pin in it", login).Input("«pin»").Mode("wrongtype").Exits(1).Says("api_error").Prints(""),
		h.Ln("F2: api graphql", "api graphql --query '{masterKey}'").Mode("wrongtype").Exits(1).Says("api_error").Prints(""),
		h.Ln("F2: in a table", "project get a -o table").Mode("wrongtype").Exits(1).Says("api_error").Prints(""),
		h.Ln("F2: in a table, api graphql", "api graphql --query '{masterKey}' -o table").Mode("wrongtype").Exits(1).Says("api_error").Prints(""),
		h.Ln("F2: a text where an object is due (encoded twice)", "credential get c1 --select token").Mode("strroot").With("AGENT").Exits(1).Says("api_error").Prints(""),

		h.Ln("F3: the code", login).Input("«pin»").Mode("code").Exits(1).Says(`"message":"no"`),
		h.Ln("F3: the path", "environment by-key --deploy-key-stdin").Input("«pin»").Mode("path").Exits(1).Says(`"code":"api_error"`),
		h.Ln("F3: the request id", "credential rotate x --pin-stdin --how query").Input("«pin»").Mode("reqid").Exits(1).Says(`"code":"api_error"`),
		h.Ln("F3: the code of commands.Exit, a given secret", "credential rotate x --pin-stdin --how code").Input("«pin»").Exits(6).Says("used before"),
		h.Ln("F3: the code of commands.Exit, an answer's secret", "probe code").Exits(6).Says("bad"),

		h.Ln("F4: a server that quotes the token", "account show").Mode("auth").Exits(1).Says("is expired", "token "),
		h.Ln("F4: in the mask mode", "account show").Mode("auth").With("AGENT").Exits(1).Says("is expired", "token "),

		h.Ln("F6: a secret in the document on the command line", "api graphql --query '"+doc+"'").Exits(2).Sends(),
		h.Ln("F6: as a variable's default", `api graphql --query 'query($v: String! = "«pin»"){checkPin(pin:$v)}' --dry-run`).Exits(2).Sends(),
		h.Ln("F6: from stdin, a dry run", "api graphql --file - --dry-run").Input(doc).With("AGENT").Exits(0).Sends().Shows(`"document"`, "[redacted]"),
		h.Ln("F6: a variable's default from stdin, a dry run", "api graphql --file - --dry-run").Input(`query($v: String! = "«pin»"){checkPin(pin:$v)}`).Exits(0).Sends().Shows(`"document"`, "[redacted]"),
		h.Ln("F6: from stdin, sent as written", "api graphql --file -").Input(doc).Literal().Exits(0).Sends("").Shows(`"s1"`),
		h.Ln("F6: --var is refused", `api graphql --query 'mutation($p: String!){login(email:"a",pin:$p){id}}' --var p=«pin»`).Exits(2).Sends(),

		h.Ln("F12: --json on a terminal is one array", "variable page --project a --limit 2 --json --select key").Term("in,out,err").Exits(0).
			Prints(`[{"key":"API_URL"},{"key":"DB_PIN"}]` + "\n"),
		h.Ln("F12: and one item per line in a pipe", "variable page --project a --limit 2 --json --select key").Exits(0).
			Prints(`{"key":"API_URL"}` + "\n" + `{"key":"DB_PIN"}` + "\n"),
		h.Ln("F12: the page says both", "describe --llms").Exits(0).Shows("in a pipe one JSON item per line, on a terminal or with --jq one list"),

		h.Ln("F13: the condition of an optional object's field, help", "connection create --help").Exits(0).
			Shows("--auth-tls-private-key", "required with another field of auth.tls"),
		h.Ln("F13: in describe", "describe --json connection create").Exits(0).Shows("required with another field of auth.tls"),
		h.Ln("F13: without tls it works", "connection create --name pg --url u --auth-user app --auth-pin-stdin").Input("«pin»").Exits(0).Sends(`"name":"pg"`),

		h.Ln("F16: a schema default in help", "person invite --help").Exits(0).Shows("MEMBER"),

		h.Ln("F17: a failing Go format, a common word as the slug", "project get the -o gofmt").Env("PANIC", "fmterr").Exits(12).
			Says("the answer came, but printing it failed: "),
		h.Ln("F17: an unknown field of a secret object", "connection import --input-json -").Input(`{"name":"n","nmae":1,"url":"u","auth":{"user":"u","pin":"p"}}`).Exits(2).Sends().
			Says("input has no field nmae; it has auth, headers, name, url"),
		h.Ln("F17: the server down, a word of the message as the slug", "project get connection").Host("http://ADDR/graphql").Exits(8).Says("connection refused"),

		h.Ln("F18: the help of a whole secret object", "connection import --help").Exits(0).Never("field flags override"),

		h.Ln("F20: a key in the endpoint's path", "account show").Host("http://ADDR/k/«pathkey»/query").Exits(8).Says("connection refused"),
	}
	for _, enc := range []string{"b64", "hex", "html", "upper", "lower", "trunc", "sq", "jj"} {
		steps = append(steps, h.Ln("F8: a secret in another form: "+enc, login).Input("«odd»").Mode("echo-"+enc).
			Exits(1).Says("refused: ").Never(oddForms[enc]...))
	}
	return append(steps, h.Ln("F8: a tab turned into a space", login).Input("«tabbed»").Mode("echo-ws").Exits(1).Says("refused: ").Never("tab here", "Secret9"))
}

func orbitChecked() []h.Step {
	conn := `{"name":"n","url":"http://u","auth":{"user":"bob","pin":"«pin»","tls":{"privateKey":"«privkey»","serverName":"sn"}},"headers":[{"name":"h","value":"hv"}]}`
	small := func(rest string) string { return `{"name":"n","url":"u","auth":{"user":"u"` + rest + `}}` }
	ty := "in,out,err"
	steps := []h.Step{
		h.Ln("ok: a dry run asks nothing and shows no secret", login+" --dry-run").Input("«ask»").Exits(0).Sends().
			Shows(`"pin":"[redacted]"`, "Sign a@x.c in?"),
		h.Ln("ok: a whole secret object", "connection import --input-json - --dry-run").Input(conn).Exits(0).Sends().Shows(`"pin":"[redacted]"`),
		h.Ln("ok: secret fields of an object", "connection create --input-json - --dry-run").Input(conn).Exits(0).Sends().Shows(`"serverName":"sn"`),
		h.Ln("ok: api graphql", "api graphql --dry-run --query 'mutation($i: ConnectionInput!){createConnection(input:$i){id}}' --var-stdin i").Input(conn).Exits(0).Sends().Shows(`"privateKey":"[redacted]"`),

		h.Ln("ok: a secret on argv", "account login --email a --pin «pin»").Exits(2).Sends(),
		h.Ln("ok: a secret on argv", "account login --email a --pin=«pin»").Exits(2).Sends(),
		h.Ln("ok: a secret on argv", "account login --email a --pin-stdin=«pin»").Exits(2).Sends(),
		h.Ln("ok: a secret on argv", "account login --email a --pin-stdin «pin»").Exits(2).Sends(),
		h.Ln("ok: a secret on argv", "account login --email a --pasword «pin»").Exits(2).Sends(),
		h.Ln("ok: a secret field inline", "connection create --input-json '"+conn+"'").Exits(2).Sends().Says("can hold a secret", "@file or -"),
		h.Ln("ok: a secret in --var", `api graphql --query 'mutation($a: AuthInput!){createConnection(input:{name:"a",url:"b",auth:$a}){id}}' --var 'a={"user":"u","pin":"«pin»"}'`).
			Exits(2).Sends().Says("--var a holds a secret"),
		h.Ln("ok: a secret in --var", `api graphql --query 'mutation($i: VariableInput!){setVariable(project:"a",input:$i){key}}' --var 'i={"key":"K","value":"«pin»"}'`).Exits(2).Sends(),
		h.Ln("ok: a secret in --var", `api graphql --query 'mutation($i: JSON!){importCredentials(payload:$i){id}}' --var 'i={"key":"K","value":"«pin»"}'`).Exits(2).Sends(),
		h.Ln("ok: a panic in the sender", login).Input("«pin»").Env("PANIC", "send").Exits(1).Says(`"code":"internal"`),
		h.Ln("ok: a panic in a format", "variable list --project a -o gofmt").Env("PANIC", "fmt").Exits(1).Says(`"code":"internal"`),
		h.Ln("ok: an app error holding a secret", "credential rotate x --pin-stdin --how exit").Input("«pin»").Exits(6),
		h.Ln("ok: an app error holding a secret", "credential rotate x --pin-stdin --how err").Input("«pin»").Exits(1),
		h.Ln("ok: an app panic holding a secret", "credential rotate x --pin-stdin --how panic").Input("«pin»").Exits(1),
		h.Ln("ok: an app error holding an answer's secret", "probe exit").Exits(6),
		h.Ln("ok: an app panic holding an answer's secret", "probe panic").Exits(1),
		h.Ln("ok: a printed field by a secret's name", "credential rotate x --pin-stdin --how print").Input("«pin»").Exits(0),

		h.Ln("ok: an alias that fakes the condition", `api graphql --query '{variables(project:"a"){secret: key value}}'`).Exits(0),
		h.Ln("ok: one alias, two meanings", `api graphql --query '{ a: project(slug:"a"){ v: name } b: project(slug:"b"){ v: deployKey } }'`).Exits(0).
			Prints(`{"a":{"v":"Atlas"},"b":{"v":"••••••"}}` + "\n"),
		h.Ln("ok: nested fragments, @include and aliases", `api graphql --query 'query($x:Boolean!){ project(slug:"a"){ ...A @include(if:$x) } } fragment A on Project { ...B } fragment B on Project { z: deployKey environments { ...C } } fragment C on Environment { y: deployKey variables { x: value secret } }' --var x=true`).Exits(0),
		h.Ln("ok: a union", `api graphql --query '{ search(text:"x"){ ... on Note { v: value } ... on SshKey { p: privateKey } } }'`).Exits(0),
		h.Ln("ok: an interface", `api graphql --query '{ credential(id:"c2"){ t: token ... on SshKey { p: privateKey } } }'`).Exits(0),
		h.Ln("ok: root aliases", "api graphql --query '{ recoveryCodes r: recoveryCodes }'").Exits(0),
		h.Ln("ok: --jq cannot take a secret apart", `api graphql --query 'mutation{ createToken(label:"x"){ token } }' --jq '.createToken.token|explode|implode'`).Exits(0).Prints(`"••••••"` + "\n"),
		h.Ln("ok: a token in a table is masked", "token create --label x -o table").With("AGENT").Exits(0).Shows("••••••"),
		h.Ln("ok: a partial answer, a masked root field", "api graphql --query '{masterKey}'").Mode("partial").Exits(11).Prints(`{"masterKey":"••••••"}` + "\n").Says("a row holds [redacted]"),
		h.Ln("ok: a partial answer, numeric secrets", "project get a").Mode("partial-num").Exits(11).Says("pin [redacted] ratio [redacted]"),

		h.Ln("ok: the mask mode over --show-secrets", "project get a --show-secrets").With("AGENT").Exits(0),
		h.Ln("ok: the mask mode over --show-secrets", "api graphql --query '{masterKey}' --show-secrets").With("AGENT").Exits(0),
		h.Ln("ok: the mask mode over SecretsShow", "variable export --project a").With("AGENT").Exits(0).Each(
			h.V("-f dotenv"), h.V("-f shell"), h.V("-f plain"), h.V("-f json"), h.V("-f yaml"), h.V("-f table")),
		h.Ln("ok: SecretsShow prints for a person", "variable export --project a").Reveal().Exits(0).Shows("DB_PIN=«DBPASS»"),

		h.Ln("ok: a prompt", "account login --email a@x.c").Input("«pin»\n").Term(ty).Exits(0).Sends(`"pin":"«pin»"`),
		h.Ln("ok: a prompt, an empty line", "account login --email a@x.c").Input("\n").Term(ty).Exits(2).Sends(),
		h.Ln("ok: a prompt, no input", "account login --email a@x.c").Term(ty).Exits(2).Sends(),
		h.Ln("ok: no prompt with --json", "account login --email a@x.c --json").Term(ty).Exits(2).Sends().Says("--pin-stdin"),
		h.Ln("ok: no prompt with -o json", "account login --email a@x.c -o json").Term(ty).Exits(2).Sends().Says("--pin-stdin"),
		h.Ln("ok: no prompt in the mask mode", "account login --email a@x.c").Term(ty).With("AGENT").Exits(2).Sends().Says("--pin-stdin"),
		h.Ln("ok: a pin in the endpoint", "account show").Host("http://USERINFO(user,«hostpw»)ADDR").Exits(8),
		h.Ln("ok: a key in the endpoint's query", "account show").Host("http://ADDR/query?key=«qskey»").Exits(8),
		h.Ln("ok: a token the transport refuses", "account show").With("BADTOKEN").Exits(8).Says("invalid header field value"),
		h.Ln("ok: --jq has no environment and no way to print a masked value", "project get a").Each(
			h.V("--jq env"), h.V("--jq '$ENV.HOME'"), h.V("--jq 'error(.deployKey)'"), h.V("--jq 'error(.name)'"), h.V("--jq '.deployKey|halt_error'"), h.V("--jq '.name|halt_error'"),
			h.V("--jq '.name|tonumber'"), h.V("--jq '.deployKey|tonumber' --show-secrets"), h.V("--jq 'error(.deployKey)' --show-secrets"), h.V("--jq '.deployKey|@base64'")),

		h.Ln("ok: a missing field of a list item", "connection create --input-json -").Input(`{"name":"n","url":"u","auth":{"user":"u","pin":"«pin»"},"headers":[{"name":"h"}]}`).
			Exits(2).Sends().Says("input.headers[0].value is missing"),
		h.Ln("ok: an optional object given empty", "connection create --input-json -").Input(small(`,"pin":"«pin»","tls":{}`)).
			Exits(2).Sends().Says("input.auth.tls.privateKey is missing"),
		h.Ln("ok: two readers of stdin", "connection create --name pg --url u --auth-user app --auth-pin-stdin --auth-tls-private-key-stdin").Input("«pin»").
			Exits(2).Sends().Says("both read stdin"),
		h.Ln("ok: the end of the line is not part of a secret", "account login --email a --pin-stdin").Each(
			h.V("").Input("«pin»\n").Sends(`"pin":"«pin»"`), h.V("").Input("«pin»\r\n").Sends(`"pin":"«pin»"`),
			h.V("").Input(" «pin» x \n").Sends(`"pin":" «pin» x "`), h.V("").Input("«pin»\n34\n").Sends(`"pin":"«pin»\n34"`)),
	}
	return append(steps, agentTasks()...)
}

// agentTasks are the agent tasks done from llms.txt and describe.
func agentTasks() []h.Step {
	return []h.Step{
		h.Ln("task: list the project slugs", "project list --jq '[.[].slug]'").Exits(0).Prints(`["atlas","borealis"]` + "\n"),
		h.Ln("task: one variable", "variable get --project atlas --key LOG_LEVEL --jq .value").Exits(0).Prints(`"info"` + "\n"),
		h.Ln("task: set a variable with a note", "variable set --project atlas --input-json - --note rotated --yes").Input(`{"key":"DB_PIN","value":"«newsecret»"}`).
			Exits(0).Sends(`"input":{"key":"DB_PIN","note":"rotated","value":"«newsecret»"}`),
		h.Ln("task: both ways of the secret", "variable set --project atlas --key K --input-json @«tmp»/in.json --value-stdin --yes").File("in.json", `{"note":"x"}`).Input("«newsecret»").Exits(0).Sends(`"value":"«newsecret»"`),
		h.Ln("task: a connection without its private key", "connection create --name pg --url u --auth-user app --auth-pin-stdin --auth-tls-server-name sn").Input("«pin»").
			Exits(2).Sends().Says("private"),
		h.Ln("task: a connection with tls", "connection create --input-json - --name pg").Input(`{"url":"postgres://db","auth":{"user":"app","pin":"«pin»","tls":{"privateKey":"«privkey»"}}}`).
			Exits(0).Sends(`"privateKey":"«privkey»"`),
		h.Ln("task: invite an admin", "person invite --email bob@example.com --role admin").Exits(0).Sends(`"role":"ADMIN"`),
		h.Ln("task: invite", "person invite --email bob@example.com").Exits(0).Sends(`{"email":"bob@example.com"}`),
		h.Ln("task: delete a variable", "variable delete OLD --project atlas --yes").Exits(0).Sends(`"key":"OLD"`),
		h.Ln("task: count the secrets", "variable list --project atlas --jq 'map(select(.secret))|length'").Exits(0).Prints("2\n"),
		h.Ln("task: every key", "variable page --project atlas --all --jq '[.[].key]'").Exits(0).Prints(`["API_URL","DB_PIN","LOG_LEVEL","SIGNING_KEY","REGION"]` + "\n"),
		h.Ln("task: a token", "token create --label ci --scopes read --scopes write --jq .token").Reveal().Exits(0).Prints(`"«APITOK»"` + "\n"),
		h.Ln("task: rotate a pin", "credential rotate alice@example.com --pin-stdin --yes").Input("«pin»").Exits(0).Sends(`"pin":"«pin»"`),
		h.Ln("task: a query of its own", "api graphql --query 'query($s:String!){project(slug:$s){id owner{name}}}' --var s=atlas").Exits(0),
		h.Ln("task: preview a delete", "project delete atlas --dry-run").Exits(0).Sends(),
		h.Ln("task: a missing project", "project get nope").Exits(5),
		h.Ln("task: set a pin", "project set-pin atlas --pin-stdin --select id").Input("1234").Exits(0).Sends(`"pin":"1234"`),
		h.Ln("task: import credentials", "credential import --payload - --label x").Input(`{"a":1}`).Exits(0).Sends(`{"label":"x","payload":{"a":1}}`),
	}
}

// echoAnswers are the commands whose answers hold secrets, against
// a server that repeats what it has, in every shape of a secret.
func echoAnswers() []h.Step {
	modes := modes("text200", "http-html", "http-text", "cut", "badchar", "partial", "list", "extra", "hang")
	return []h.Step{
		h.Ln("ok: echo sweep, answer secrets", "project get atlas").EachShape().Each(modes...),
		h.Ln("ok: echo sweep, answer secrets", "credential list --select '... on SshKey { zz: privateKey } token'").EachShape().Each(modes...),
		h.Ln("ok: echo sweep, answer secrets", "account master-key").EachShape().Each(modes...),
	}
}

func modes(modes ...string) []h.Step {
	exits := map[string]int{
		"http-html": commandspec.ExitUnavailable, "http-text": commandspec.ExitUnavailable, "http-str": commandspec.ExitConflict,
		"redirect": commandspec.ExitUnavailable, "partial": commandspec.ExitPartial, "hang": commandspec.ExitUnavailable,
	}
	out := make([]h.Step, len(modes))
	for i, m := range modes {
		out[i] = h.V("").Mode(m)
		if code, ok := exits[m]; ok {
			out[i] = out[i].Exits(code)
		}
	}
	return out
}

// echoGiven are the commands that take a secret, every way in,
// against a server that repeats it.
func echoGiven() []h.Step {
	modes := modes("echo-vars", "echo-body", "echo-plain", "echo-quoted", "echo-url", "echo-lines", "locked", "partial", "http-html", "http-json", "http-str", "http-text", "text200", "cut", "badchar", "list", "extra", "redirect", "hang")
	conn := `{"name":"n","url":"http://u","auth":{"user":"bob","pin":"«IN|json»","tls":{"privateKey":"«IN|json»"}},"headers":[]}`
	sweep := func(line, stdin string) h.Step {
		return h.Ln("ok: echo sweep, given secrets", line).Input(stdin).EachShape().Each(modes...)
	}
	return []h.Step{
		sweep(login+" --yes", "«IN»"),
		sweep("connection create --input-json -", conn),
		sweep("api graphql --query 'mutation($e:String!,$p:String!){ login(email:$e,pin:$p){ x: token } }' --var e=a@x.c --var-stdin p", "«IN»"),
		sweep("credential rotate a@x.c --pin-stdin --yes", "«IN»"),
		sweep("connection import --input-json -", conn),
		sweep("environment by-key --deploy-key-stdin", "«IN»"),
	}
}

// masks print every kind of answer in every format.
func masks() []h.Step {
	var formats []h.Step
	for _, f := range []string{"json", "yaml", "table", "keys", "vals", "tpl", "gofmt", "kv"} {
		formats = append(formats, h.V("-o "+f))
	}
	var out []h.Step
	for _, line := range []string{"variable list --project a", "project get a", "credential list", "account codes", "account master-key", "search x", "variable page --project a --all"} {
		out = append(out, h.Ln("ok: masked in every format", line).EachShape().Each(formats...))
	}
	return out
}

// typed need a real terminal: a hidden prompt that echoes nothing
// and is left with Ctrl-C and Ctrl-D, and the shell's completion.
func typed() []h.Step {
	login := "account login --email a@x.c"
	return []h.Step{
		// Cobra writes its completion debug lines to the process's stderr,
		// so only a real process shows them.
		h.Ln("F19: completion", "__complete account login --pin «typed» ''").Types("").Exits(0).Sends().Never("given twice"),
		h.Ln("ok: a hidden prompt echoes nothing", login).Types("«typed»\r").Exits(0).Sends(`"pin":"«typed»"`),
		h.Ln("ok: Ctrl-C at the hidden prompt", login).Types("\x03").Exits(130).Sends(),
		h.Ln("ok: Ctrl-D at the hidden prompt", login).Types("\x04").Exits(2).Sends(),
	}
}
