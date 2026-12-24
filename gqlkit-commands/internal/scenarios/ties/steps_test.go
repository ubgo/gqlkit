package ties_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// tiesFills are J12, J13, J26, J60 and J61: an optional argument is
// filled as a required one is, and no flag that was typed is dropped.
func tiesFills() []h.Step {
	const (
		key, ws      = "null", `{"workspaceId":"ws_1"}`
		docs, inDocs = `{"project":"docs","workspace":"ws_1"}`, `{"projectId":"ws_1-docs","workspaceId":"ws_1"}`
	)
	return []h.Step{
		h.Ln("J12, J60: a fallback for an optional argument", "").Exits(0).Each(
			h.V("todos").Sends(key, ws), h.V("todos-req").Sends(key, ws), h.V("purge-todos").Sends(key, ws), h.V("todos -w ws_9").Sends(`{"workspaceId":"ws_9"}`), h.V("todos-in").Sends(key, `{"filter":{"workspaceId":"ws_1"}}`), h.V("todos-in --done").Sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`),
			h.V("purge-todos --dry-run").Sends().Shows(`"workspaceId":"$lookup:workspaceId"`), h.V("todos --help").Shows("workspace id (looked up when left out)")),
		h.Ln("J60, J26: a field an optional object needs", "").Exits(0).Each(
			h.V("todos-by --done").Sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`), h.V("todos-by --done -w ws_9").Sends(`{"filter":{"done":true,"workspaceId":"ws_9"}}`), h.V("todos-for --done").Sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`)),
		h.Ln("J12: a project that was named", "").Exits(0).Each(
			h.V("tasks --project docs").Sends(key, docs, inDocs), h.V("tasks-req --project docs").Sends(key, docs, inDocs), h.V("tasks --project docs --workspace w").Sends(`{"project":"docs","workspace":"w"}`, `{"projectId":"w-docs","workspaceId":"w"}`), h.V("tasks").Sends(key, ws),
			h.V("tasks --project docs --all").Sends(key, docs, `"offset":0`, `"offset":2`), h.V("tasks --project docs --dry-run").Sends().Shows(`"projectId":"$lookup:projectId"`)),
		h.Ln("J61: with both", "purge-tasks --team t --project x").Exits(0).Sends(`{"project":"x","workspace":"t"}`, `{"projectId":"t-x"}`),
		h.Ln("J61: a flag whose lookup lacks another value", "").Exits(2).Sends().Says("--project").Each(h.V("purge-tasks --project x"), h.V("purge-tasks --project x --dry-run")),
		h.Ln("J61: with neither", "purge-tasks").Exits(0).Sends("null"),
	}
}

// tiesFinds are J27, J31, J62, J14 and J63: what an answer gives is a
// value, never a path, and is read as the argument's flag reads one.
func tiesFinds() []h.Step {
	facts := func(field, value, change string) []string {
		return []string{`{"data":{"facts":{"` + field + `":` + value + `}}}`, `{"data":{"` + change + `":1}}`}
	}
	path := func(line, value, change string) h.Step { return h.V(line).Answer(facts("path", value, change)...) }
	return []h.Step{
		// Each names a file of this package, or stdin, that could be read.
		h.Ln("J27: a server's answer names no file", "").Input(`{"from":"stdin"}`).Exits(0).Each(
			path("upload", `"go.mod"`, "upload").Sends("null", `{"body":"go.mod"}`), path("upload", `"@go.mod"`, "upload").Sends("null", `{"body":"@go.mod"}`), path("upload", `"-"`, "upload").Sends("null", `{"body":"-"}`), path("say", `"@go.mod"`, "say").Sends("null", `{"text":"@go.mod"}`)),
		h.Ln("J27: nor one for a JSON argument", "store").Input(`{"from":"stdin"}`).Each(
			path("", `"@testdata/describe.golden.json"`, "store").Exits(1).Sends("null").Says("no JSON"), path("", `"-"`, "store").Exits(1).Sends("null").Says("no JSON"), path("", `"{\"a\":1}"`, "store").Exits(0).Sends("null", `{"blob":{"a":1}}`)),
		h.Ln("J14, J63: a secret a value fills", "sign-in --user ada --pin-stdin").Input("«pin»\n").Exits(0).Sends(`{"pin":"«pin»","user":"ada"}`),
		h.Ln("J14, J63: the same with none", "sign-in-b --user ada --pin-stdin").Input("«pin»\n").Exits(0).Sends(`{"pin":"«pin»","user":"ada"}`),
		h.Ln("J63: and with no value", "").Exits(2).Sends().Says("--pin-stdin").Never("nothing can give it").Each(h.V("sign-in --user ada"), h.V("sign-in-b --user ada")),
		h.Ln("J14: in help", "sign-in --help").Exits(0).Shows("--pin-stdin"),
		h.Ln("J65: a short flag given empty", "sign-in --pin-stdin").Input("«pin»\n").Exits(0).Each(h.V("-u=").Sends(`"user":""`), h.V("--user=").Sends(`"user":""`), h.V("-u=x").Sends(`"user":"x"`), h.V("-ux").Sends(`"user":"x"`)),
	}
}

// tiesRuns are lines of "Checked and right".
func tiesRuns() []h.Step {
	return []h.Step{
		h.Ln("ok: the app answers before the API", "todos").Env("APP_workspace", "ws_app").Exits(0).Each(h.V("").Sends(`{"workspaceId":"ws_app"}`), h.V("-w ws_9").Sends(`{"workspaceId":"ws_9"}`)),
		h.Ln("ok: the app cannot answer", "todos").Env("APP_workspace", "locked").Each(h.V("").Exits(1).Sends().Says("the store is locked"), h.V("-w ws_9").Exits(0).Sends(`{"workspaceId":"ws_9"}`)),
		h.Ln("ok: a value's flag given empty", "todos --workspace ''").Exits(2).Sends(),
		h.Ln("ok: a value is read as the argument's flag is", "count --count").Each(h.V("007").Exits(0).Sends(`{"n":7}`), h.V("5.5").Exits(2).Sends(), h.V("''").Exits(2).Sends(), h.V("2147483648").Exits(2).Sends()),
		h.Ln("ok: nothing found", "tasks-req --project nowhere").Exits(5).Sends("null", `"project":"nowhere"`).Says("no project "),
		h.Ln("ok: a fallback that finds nothing", "todos-req").Answer(`{"data":{"currentKey":null}}`).Exits(2).Sends("null").Says("--workspace"),
		h.Ln("ok: a value is asked for once", "who").Exits(2).Sends("null").Shows("ws_1\nws_1\n"),
		h.Ln("ok: a secret from a fallback stays hidden", "seal").Answer(`{"data":{"facts":{"word":"`+Vault+`"}}}`, `{"data":{"seal":null},"errors":[{"message":"no `+Vault+` here"}]}`).Sends("null", `{"word":"«vault»"}`).Says("[redacted]"),
		h.Ln("ok: and in a dry run", "seal --note n --dry-run").Exits(0).Sends().Shows(`"note":"n"`),
		h.Ln("ok: a mutation asks once its lookups ran", "drop --project docs --id last").Exits(10).Sends("null", `"project":"docs"`),
	}
}
