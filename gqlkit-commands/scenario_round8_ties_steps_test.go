package commands

import (
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round8TiesProbes are lookups generation refuses: no answer of the type
// fits the argument.
func round8TiesProbes() []scenProbe {
	pick := func(note, field, arg, fact, fails string) scenProbe {
		return scenProbe{note: note, fails: fails, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			round8Finds(m, "wrong", field, arg, fact)
			return nil
		})}}
	}
	return []scenProbe{
		pick("J31, J62: a number for a Boolean", "setYes", "y", "num", "argument y of set-yes is Boolean!"),
		pick("J31, J62: a Boolean for an enum", "setSize", "s", "yes", "argument s of set-size is Size!"),
		pick("ok: a Boolean for a text", "setText", "t", "yes", "argument t of set-text is String!"),
		{note: "J27: a path as the default of a file argument", fails: "body", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Field("upload").Arg("body").Source = nil
			m.Field("upload").Arg("body").Default = "./notes.txt"
			return nil
		})}},
		{note: "ok: two values that fill each other", fails: "circle", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			for a, b := range map[string]string{"egg": "hen", "hen": "egg"} {
				m.Values[a] = &commandspec.Value{Fallback: &commandspec.Fallback{Query: "query($" + b + `: ID!) { project(workspaceId: $` + b + `, slug: "s") { id } }`, Pick: ".project.id"}}
			}
			return nil
		})}},
	}
}

// round8TiesFills are J12, J13, J26, J60 and J61: an optional argument is
// filled as a required one is, and no flag that was typed is dropped.
func round8TiesFills() []step {
	const (
		key, ws      = "null", `{"workspaceId":"ws_1"}`
		docs, inDocs = `{"project":"docs","workspace":"ws_1"}`, `{"projectId":"ws_1-docs","workspaceId":"ws_1"}`
	)
	return []step{
		ln("J12, J60: a fallback for an optional argument", "").exits(0).each(
			v("todos").sends(key, ws), v("todos-req").sends(key, ws), v("purge-todos").sends(key, ws), v("todos -w ws_9").sends(`{"workspaceId":"ws_9"}`), v("todos-in").sends(key, `{"filter":{"workspaceId":"ws_1"}}`), v("todos-in --done").sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`),
			v("purge-todos --dry-run").sends().shows(`"fallback":"workspace"`, `"workspaceId":"$fallback:workspace"`), v("todos --help").shows("workspace id (looked up when left out)")),
		ln("J60, J26: a field an optional object needs", "").exits(0).each(
			v("todos-by --done").sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`), v("todos-by --done -w ws_9").sends(`{"filter":{"done":true,"workspaceId":"ws_9"}}`), v("todos-for --done").sends(key, `{"filter":{"done":true,"workspaceId":"ws_1"}}`)),
		ln("J12: a project that was named", "").exits(0).each(
			v("tasks --project docs").sends(key, docs, inDocs), v("tasks-req --project docs").sends(key, docs, inDocs), v("tasks --project docs --workspace w").sends(`{"project":"docs","workspace":"w"}`, `{"projectId":"w-docs","workspaceId":"w"}`), v("tasks").sends(key, ws),
			v("tasks --project docs --all").sends(key, docs, `"projectId":"ws_1-docs"`), v("tasks --project docs --dry-run").sends().shows(`"resolve":"projectId"`)),
		ln("J61: a flag whose lookup lacks another value", "").exits(2).sends().says("--team").each(v("purge-tasks --project x"), v("purge-tasks --project x --dry-run"), v("team-tasks --project x")),
		ln("J61: with both", "purge-tasks --team t --project x").exits(0).sends(`{"project":"x","team":"t"}`, `{"projectId":"t-x"}`),
		ln("J61: with neither", "purge-tasks").exits(0).sends("null"),
		ln("J61: and beside the id itself", "purge-tasks --team t --project x --project-id p").exits(2).sends(),
		// The hook names none of these values in Command.Values.
		ln("J13: the flag an error names", "tasks-req").each(v("").exits(2).sends().says("--project"), v("--project docs").exits(0), v("--help").exits(0).shows("--project string", "--workspace string")),
		ln("J13: and one the command has not", "who --workspace w").exits(2).says("team").never("--team"),
	}
}

// round8TiesFinds are J27, J31, J62, J14 and J63: what an answer gives is a
// value, never a path, and is read as the argument's flag reads one.
func round8TiesFinds() []step {
	facts := func(field, value, change string) []string {
		return []string{`{"data":{"facts":{"` + field + `":` + value + `}}}`, `{"data":{"` + change + `":1}}`}
	}
	path := func(line, value, change string) step { return v(line).answer(facts("path", value, change)...) }
	found := func(line, value, change string) step { return v(line).answer(facts("text", value, change)...) }
	return []step{
		// Each names a file of this package, or stdin, that could be read.
		ln("J27: a server's answer names no file", "").input(`{"from":"stdin"}`).exits(0).each(
			path("upload", `"go.mod"`, "upload").sends("null", `{"body":"go.mod"}`), path("upload", `"@go.mod"`, "upload").sends("null", `{"body":"@go.mod"}`), path("upload", `"-"`, "upload").sends("null", `{"body":"-"}`), path("say", `"@go.mod"`, "say").sends("null", `{"text":"@go.mod"}`)),
		ln("J27: nor one for a JSON argument", "store").input(`{"from":"stdin"}`).each(
			path("", `"@testdata/describe.golden.json"`, "store").exits(2).sends("null"), path("", `"-"`, "store").exits(2).sends("null"), path("", `"{\"a\":1}"`, "store").exits(0).sends("null", `{"blob":{"a":1}}`)),
		ln("J31, J62: a text for another type", "").exits(0).each(
			found("set-num", `"12"`, "setNum").sends("null", `{"n":12}`), found("set-yes", `"true"`, "setYes").sends("null", `{"y":true}`), found("set-size", `"big"`, "setSize").sends("null", `{"s":"BIG"}`), found("set-mode", `"MERGE"`, "setMode").sends("null", `{"m":"merge"}`),
			v("set-text").sends("null", `{"t":"7"}`), v("set-slot").sends("null", `{"slot":{"n":42}}`)),
		ln("J31, J62: one that does not fit", "").exits(2).sends("null").each(
			found("set-num", `"twelve"`, "setNum").says("n (from the lookup toNum) takes a whole number").never("twelve"), found("set-yes", `"12"`, "setYes"), found("set-size", `"huge"`, "setSize").never("huge"), found("set-mode", `"wipe"`, "setMode").never("wipe")),
		ln("J14, J63: a secret a value fills", "sign-in --user ada --pin-stdin").input("«pin»\n").exits(0).sends(`{"pin":"«pin»","user":"ada"}`),
		ln("J14, J63: the same with a Source of the hook's", "sign-in-b --user ada --pin-stdin").input("«pin»\n").exits(0).sends(`{"pin":"«pin»","user":"ada"}`),
		ln("J63: and with no value", "").exits(2).sends().says("give it with --pin-stdin").never("nothing can give it").each(v("sign-in --user ada"), v("sign-in-b --user ada")),
		ln("J14: in help", "sign-in --help").exits(0).shows("--pin-stdin"),
		ln("J65: a short flag given empty", "sign-in --pin-stdin").input("«pin»\n").exits(0).each(v("-u=").sends(`"user":""`), v("--user=").sends(`"user":""`), v("-u=x").sends(`"user":"x"`), v("-ux").sends(`"user":"x"`)),
	}
}

// round8TiesRuns are lines of "Checked and right".
func round8TiesRuns() []step {
	return []step{
		ln("J47: a lookup sees the workspace a handler gives", "sweep --project docs").exits(0).sends(`{"project":"docs","workspace":"ws_2"}`, `{"id":"i1","projectId":"ws_2-docs","workspaceId":"ws_2"}`),
		ln("ok: the app answers before the API", "todos").env("APP_workspace", "ws_app").exits(0).each(v("").sends(`{"workspaceId":"ws_app"}`), v("-w ws_9").sends(`{"workspaceId":"ws_9"}`)),
		ln("ok: the app cannot answer", "todos").env("APP_workspace", "locked").each(v("").exits(1).sends().says("the store is locked"), v("-w ws_9").exits(0).sends(`{"workspaceId":"ws_9"}`)),
		ln("ok: a value's flag given empty", "todos --workspace ''").exits(2).sends(),
		ln("ok: a value is read as the argument's flag is", "count --count").each(v("007").exits(0).sends(`{"n":7}`), v("5.5").exits(2).sends(), v("''").exits(2).sends(), v("2147483648").exits(2).sends()),
		ln("ok: from the app too", "count").env("APP_count", "0x10").exits(2).sends(),
		ln("ok: nothing found", "tasks-req --project nowhere").exits(5).sends("null", `"project":"nowhere"`).says("no project "),
		ln("ok: a fallback that finds nothing", "todos-req").answer(`{"data":{"currentKey":null}}`).exits(2).sends("null").says("--workspace"),
		ln("ok: a value is asked for once", "who").exits(2).sends("null").shows("ws_1 fallback\nws_1 fallback\n"),
		ln("ok: a secret from a fallback stays hidden", "seal").answer(`{"data":{"facts":{"word":"`+round8Vault+`"}}}`, `{"data":{"seal":null},"errors":[{"message":"no `+round8Vault+` here"}]}`).sends("null", `{"word":"«vault»"}`).says("(not shown)"),
		ln("ok: and in a dry run", "seal --note n --dry-run").exits(0).sends().shows(`"note":"n"`),
		ln("ok: a mutation asks once its lookups ran", "drop --project docs --id last").exits(10).sends("null", `"project":"docs"`),
	}
}
