package vault_test

import (
	"fmt"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

const (
	mask = "••••••"
	// web is the lookup of the project web, dev and prod the ids it finds.
	web  = `{"slug":"web"}`
	dev  = `"environmentId":"e1","projectId":"p_web"`
	prod = `"environmentId":"e2","projectId":"p_web"`
)

func reading() []h.Step {
	return []h.Step{
		h.Ln("who", "whoami").Exits(0).Sends("null").JSON(`{"id":"u1","name":"Alice"}`),
		h.Ln("projects need no project", "project list").Exits(0).Sends("null").Each(
			h.V("--jq 'map(.slug)'").Prints(`["web","ops"]`+"\n"), h.V("--jq '.[0].environments | map(.name)'").Prints(`["dev","prod"]`+"\n")),
		h.Ln("one project", "project get").Each(
			h.V("ops --select 'id name'").Exits(0).Sends(`{"slug":"ops"}`).JSON(`{"id":"p_ops","name":"Tools"}`), h.V("nope").Exits(5).Prints(""), h.V("").Exits(2).Sends().Says("SLUG")),
		h.Ln("environments", "env list -p web").Exits(0).Sends(web, `{"projectId":"p_web"}`).JSON(`[{"id":"e1","name":"dev","color":"GRAY"},{"id":"e2","name":"prod","color":"PURPLE"}]`),
		h.Ln("variables are masked by their own field", "var list -p web").Exits(0).Each(
			h.V("").Sends(web, `{`+dev+`}`).JSON(`[{"key":"API_URL","value":"https://api.example.com","secret":false},{"key":"DB_WORD","value":"`+mask+`","secret":true},{"key":"LOG_LEVEL","value":"info","secret":false},{"key":"MAIL_WORD","value":"`+mask+`","secret":true}]`),
			h.V("-o table").Prints("KEY        VALUE                    KIND\nAPI_URL    https://api.example.com  plain\nDB_WORD    "+mask+"                   secret\nLOG_LEVEL  info                     plain\nMAIL_WORD  "+mask+"                   secret\n"),
			h.V("--prefix LOG --jq 'map(.value)'").Sends(web, `"prefix":"LOG"`).Prints(`["info"]`+"\n"),
			h.V("--select 'key value' --jq '.[0].value'").Prints(`"`+mask+`"`+"\n"), // nobody asked whether it is secret
		),
		h.Ln("a group's other name", "vars list -p web --jq length").Exits(0).Prints("4\n"),
		h.Ln("one variable", "var get -p web").Each(
			h.V("LOG_LEVEL --jq .value").Exits(0).Sends(web, `"key":"LOG_LEVEL"`).Prints(`"info"`+"\n"), h.V("DB_WORD --jq .value").Exits(0).Prints(`"`+mask+`"`+"\n"), h.V("NOPE").Exits(5).Prints("")),
		h.Ln("and shown when asked", "var get DB_WORD -p web --show-secrets --jq .value").Reveal().Exits(0).Prints(`"«db»"` + "\n"),
		h.Ln("but not to an agent", "var get DB_WORD -p web --show-secrets --jq .value").With("AGENT").Exits(0).Prints(`"` + mask + `"` + "\n"),
		h.Ln("a field of the same name that is public", "history -p web").Exits(0).Each(
			h.V("--jq '.[0].value'").Sends(web, `{`+dev+`}`).Prints(`"from debug to info"`+"\n"), h.V("--since 7d --first 5").Sends(web, `"first":5,"projectId":"p_web","since":"2026-12-16T12:00:00Z"`), h.V("-o table").Shows("from debug to info")),
		h.Ln("keys", "key list -p web").Exits(0).Sends(web, `{"projectId":"p_web"}`).JSON(`[{"id":"k1","name":"ci","role":"READER","token":null}]`),
	}
}

func changing() []h.Step {
	const file = "A=1\nB=two words\n"
	const sent = `"text":"A=1\nB=two words\n"`
	load := h.Ln("a file as a word", "var import -p web «tmp»/vars.env").File("vars.env", file)
	return []h.Step{
		h.Ln("a new name", "me rename 'Alice B'").Exits(0).Sends(`{"name":"Alice B"}`).JSON(`{"id":"u1","name":"Alice B"}`),
		h.Ln("a project with a default", "project create shop").Exits(0).Each(
			h.V("").Sends(`{"input":{"color":"GREEN","slug":"shop"}}`), h.V("--color orange --name Shop").Sends(`{"input":{"color":"ORANGE","name":"Shop","slug":"shop"}}`), h.V("--input-json '{\"color\":null}'").Sends(`{"input":{"color":null,"slug":"shop"}}`)),
		h.Ln("a switch that sends the opposite", "project archive -p web --jq .archived").Exits(0).Each(
			h.V("").Sends(web, `{"projectId":"p_web"}`).Prints("true\n"), h.V("--restore").Sends(web, `{"archived":false,"projectId":"p_web"}`).Prints("false\n"), h.V("--restore=false").Sends(web, `"archived":true`)),
		h.Ln("a question with names from a lookup", "env delete -p web -e prod").Each(
			h.V("").Exits(10).Sends(web).Says("Delete prod of Web shop?"), h.V("--yes").Exits(0).Sends(web, `{`+prod+`}`).Prints("true\n")),
		h.Ln("a secret value", "var set -p web").Input("«typed»\n").Each(
			h.V("NEW --value-stdin").Exits(0).Sends(web, `"key":"NEW","projectId":"p_web","value":"«typed»"`).JSON(`{"key":"NEW","value":"`+mask+`","secret":true}`),
			h.V("NEW --value-stdin --secret=false").Exits(0).Sends(web, `"secret":false`).Echoes().Shows("«typed»"),
			h.V("NEW --value x").Exits(2).Sends(), h.V("NEW").Exits(2).Sends().Says("--value-stdin")),
		h.Ln("an error that quotes it", "var set NEW -p web --value-stdin").Input("«typed»\n").Mode("quotes").Exits(1).Says("cannot store [redacted]"),
		h.Ln("a dry run hides it", "var set NEW -p web --value-stdin --dry-run").Input("«typed»\n").Exits(0).Sends().Shows(`"value":"[redacted]"`, `"projectId":"$lookup:projectId"`),
		h.Ln("words to the end", "var unset -p web -e prod A B").Each(
			h.V("").Exits(10).Sends(web).Says(`Remove ["A","B"] from prod?`), h.V("--yes").Exits(0).Sends(web, `{"environmentId":"e2","keys":["A","B"],"projectId":"p_web"}`).Prints("2\n")),
		load.Each(
			h.V("").Exits(0).Sends(web, `{`+dev+`,`+sent+`}`).JSON(`{"added":2,"removed":0}`),
			h.V("--replace=false").Exits(0).Sends(web, `{"environmentId":"e1","mode":"MERGE","projectId":"p_web",`+sent+`}`),
			h.V("--report").Exits(0).Sends(web, `"quiet":false`),
			h.V("--replace").Exits(10).Sends(web).Says("Replace every variable of dev in Web shop?"),
			h.V("--replace --yes").Exits(0).Sends(web, `"mode":"REPLACE"`),
			h.V("--replace true").Exits(2).Sends()),
		h.Ln("a file from stdin", "var import -p web -").Input(file).Exits(0).Sends(web, sent),
		h.Ln("no such file", "var import -p web «tmp»/none.env").Exits(2).Sends(),
		h.Ln("a key is shown once", "key create ci -p web --role writer --jq .token").Reveal().Exits(0).Sends(web, `{"name":"ci","projectId":"p_web","role":"WRITER"}`).Prints(`"«key»"` + "\n"),
		h.Ln("and never to an agent", "key create ci -p web --jq .token").With("AGENT").Exits(0).Prints(`"` + mask + `"` + "\n"),
		h.Ln("a key goes", "key revoke k1").Exits(0).Sends(`{"id":"k1"}`).Prints("true\n"),
	}
}

func exporting() []h.Step {
	return []h.Step{
		h.Ln("an export for programs", "export -p web -e prod").Reveal().Exits(0).Each(
			h.V("").Sends(web, `{`+prod+`}`).Prints("API_URL=https://api.example.com\nDB_WORD='«db»'\nLOG_LEVEL=info\nMAIL_WORD=\"«mail»\"\n"),
			h.V("-f shell").Prints("export API_URL='https://api.example.com'\nexport DB_WORD='«db»'\nexport LOG_LEVEL='info'\nexport MAIL_WORD='it'\\''s-a-lantern'\n"),
			h.V("-f json").JSON(`{"API_URL":"https://api.example.com","DB_WORD":"`+dbValue+`","LOG_LEVEL":"info","MAIL_WORD":"`+mailValue+`"}`),
			h.V("--format yaml").YAML("DB_WORD", dbValue).YAML("MAIL_WORD", mailValue).YAML("LOG_LEVEL", "info")),
		h.Ln("a table is for people", "export -p web -f table").Exits(0).Prints("KEY        VALUE\nAPI_URL    https://api.example.com\nDB_WORD    " + mask + "\nLOG_LEVEL  info\nMAIL_WORD  " + mask + "\n"),
		h.Ln("an agent gets masks", "export -p web").With("AGENT").Exits(0).Each(
			h.V("").Prints("API_URL=https://api.example.com\nDB_WORD='"+mask+"'\nLOG_LEVEL=info\nMAIL_WORD='"+mask+"'\n"), h.V("-f shell").Shows("export LOG_LEVEL='info'", mask),
			h.V("-f json").JSON(`{"API_URL":"https://api.example.com","DB_WORD":"`+mask+`","LOG_LEVEL":"info","MAIL_WORD":"`+mask+`"}`), h.V("-f yaml").YAML("DB_WORD", mask), h.V("--show-secrets").Shows(mask)),
		h.Ln("a partial answer", "export -p web -f json").Reveal().Mode("partial").Exits(11).Says("one is locked").Shows("LOG_LEVEL"),
		h.Ln("no such format", "export -p web -f xml").Exits(2).Sends(),
	}
}

func programs() []h.Step {
	const all = "API_URL=https://api.example.com\nDB_WORD=«db»\nLOG_LEVEL=info\nMAIL_WORD=«mail»\n"
	return []h.Step{
		h.Ln("a program with the variables", "run -p web").Reveal().Each(
			h.V("-- server --port 80 -e x").Exits(0).Sends(web, `{`+dev+`}`).Prints(all+"server|--port|80|-e|x\n"), h.V("-e prod -- server -- --help").Exits(0).Sends(web, `{`+prod+`}`).Prints(all+"server|--|--help\n"),
			h.V("--only LOG_LEVEL --only API_URL -- a").Exits(0).Prints("API_URL=https://api.example.com\nLOG_LEVEL=info\na\n"), h.V("--only NOPE -- a").Exits(5).Prints(""), h.V("-- fail").Exits(9).Prints("").Expect(quiet)),
		h.Ln("P1: a program has the terminal, and its end is the run's", "run -p web -- sh -c 'test -t 0 && test -t 1 && echo $LOG_LEVEL:; read x; echo got $x; exit 7'").Types("word\r").Exits(7).Sends(web, `{`+dev+`}`),
		h.Ln("P1: Ctrl-C is the program's", "run -p web -- sh -c 'trap \"echo cleaned; exit 9\" INT; echo ready:; while :; do sleep 0.05; done'").Types("\x03").Exits(9),
		h.Ln("P1: nobody types, and it ends", "run -p web -- sh -c 'exit 7'").Types("").Exits(7),
		h.Ln("no program", "run -p web").Each(h.V("").Exits(2).Sends().Says("a program after --"), h.V("server").Exits(2).Sends(), h.V("--").Exits(2).Sends()),
		h.Ln("a file, a service and words", "compose -p web stack.yml").Each(
			h.V("").Exits(0).Sends(web, `{`+dev+`}`).Prints("stack.yml: service \"\", detached false, 4 variables, []\n"), h.V("api -d -- up --build").Exits(0).Prints("stack.yml: service \"api\", detached true, 4 variables, [\"up\" \"--build\"]\n"),
			h.V("api more").Exits(2).Sends(), h.V("--dry-run -- up").Exits(0).Sends().Shows(`"lookups"`, `"variables":{"slug":"web"}`)),
		h.Ln("no file", "compose -p web -- up").Exits(2).Sends().Says("FILE"),
	}
}

// scopes are the ways to say which project and environment.
func scopes() []h.Step {
	return []h.Step{
		h.Ln("both names cost one request", "status").Env(envProject, "web").Exits(0).Each(
			h.V("").Sends(web).JSON(`{"project":"Web shop","environment":"dev"}`), h.V("-e prod").Sends(web).JSON(`{"project":"Web shop","environment":"prod"}`), h.V("-p ops -o table").Sends(`{"slug":"ops"}`).Prints("PROJECT  ENVIRONMENT\nTools    dev\n")),
		h.Ln("the environment's variable", "status --jq .environment").Env(envProject, "web").Env(envEnvironment, "prod").Exits(0).Each(h.V("").Prints(`"prod"`+"\n"), h.V("-e dev").Prints(`"dev"`+"\n")),
		h.Ln("no project", "").Exits(2).Sends().Says("pass --project or set VAULT_PROJECT", `"exit":2`).Each(h.V("var list"), h.V("status"), h.V("run -- a")),
		h.Ln("a project that is not there", "var list -p nope").Exits(5).Sends(`{"slug":"nope"}`).Says("no project nope"),
		h.Ln("an environment that is not there", "var list -p web -e nope").Exits(5).Sends(web).Says("no environment nope in Web shop"),
		h.Ln("a flag the command has no use for", "").Exits(2).Each(
			h.V("project list -p web").Sends().Says("--project"), h.V("env list -p web -e prod").Says("--env").NotSent("environments("), h.V("key revoke k1 -e prod").Sends().Says("--env")),
		h.Ln("an empty one", "var list -p ''").Env(envProject, "web").Exits(2).Sends().Says("--project"),
		h.Ln("one given twice", "var list -p web -p ops").Exits(2).Sends(),
		h.Ln("a dry run looks nothing up", "var list -p web --dry-run").Exits(0).Sends().Shows(`{"lookups":[{"document":"query($slug: String!)`, `"variables":{"environmentId":"$lookup:environmentId","projectId":"$lookup:projectId"}`),
		h.Ln("P11: a flag is no value", "").Exits(2).Sends().Each(
			h.V("var list -p --dry-run").Says("write --project=--dry-run"), h.V("var get --key -o -p web").Says("write --key=-o"), h.V("history -p web --since --first 5").Says("write --since=--first"),
			h.V("-p --jq . var list")),
		h.Ln("P32: an empty word is no command", "").Exits(2).Prints("").Sends().Says("unknown command for vault").Each(
			h.V("''"), h.V("'' ''"), h.V("'' var list -p web"), h.V("'' var"), h.V("-p web ''"), h.V("help ''"), h.V("var ''"), h.V("var '' list -p web")),
		h.Ln("P32: nor is a word after --", "").Exits(2).Prints("").Sends().Says("unknown command").Each(h.V("-- ''"), h.V("-- var"), h.V("var -- list")),
		h.Ln("P11: unless it is written with =", "var get -p web").Exits(5).Each(h.V("--key=--dry-run").Sends(web, `"key":"--dry-run"`), h.V("-- --dry-run").Sends(web, `"key":"--dry-run"`)),
		statuses(),
		h.Ln("not allowed", "var list -p web").Mode("denied").Exits(1).Says("not yours", `"code":"FORBIDDEN"`),
	}
}

// statuses are failed lookups whose answer is whole all the same (P14).
func statuses() h.Step {
	step := h.Ln("P14: a lookup's status, with data and without", "var unset -p web A --yes").Sends(web).Prints("").Says("only lookups were sent")
	for _, s := range []struct{ status, exit int }{{401, 3}, {403, 4}, {404, 5}, {409, 6}, {429, 7}, {500, 8}, {503, 8}} {
		for _, found := range []string{`null`, `{"id":"p_web","name":"Web shop","environments":[{"id":"e1","name":"dev"}]}`} {
			step = step.Also(h.V("").Mode(fmt.Sprintf(`raw %d {"data":{"projectBySlug":%s}}`, s.status, found)).Exits(s.exit))
		}
	}
	return step
}

// raw are documents a person writes: a field is known by its type.
func raw() []h.Step {
	const where = `(projectId: "p_web", environmentId: "e1")`
	return []h.Step{
		h.Ln("a raw document", "api graphql --query").Exits(0).Each(
			h.V(`'{ variables`+where+` { key value secret } }' --jq '.variables | map(.value)'`).Prints(`["https://api.example.com","`+mask+`","info","`+mask+`"]`+"\n"),
			h.V(`'{ variables`+where+` { v: value } }'`).Never("info").Shows(mask),
			// Change.value is public, a hook says so, and has the name of a secret field.
			h.V(`'{ changes`+where+` { key value } }'`).JSON(`{"changes":[{"key":"LOG_LEVEL","value":"from debug to info"}]}`)),
	}
}

// quiet expects nothing on stderr: the program that ran has said it all.
func quiet(r h.Result, _ []h.Request, _ func(string) string) error {
	if r.Stderr != "" {
		return fmt.Errorf("stderr says %q", r.Stderr)
	}
	return nil
}
