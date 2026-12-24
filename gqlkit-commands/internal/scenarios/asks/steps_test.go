package asks_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// asksUnsure are K14: a dry run says what only the run knows. A lookup it does
// not send may give what the app's condition reads.
func asksUnsure() []h.Step {
	const (
		found = `{"data":{"by":{"id":"o1"},"me":{"id":"id1"}}}`
		done  = `{"data":{"rm":true}}`
		sent  = `{"i":{"force":false,"n":5,"org":"id1"},"id":"o1"}`
	)
	return []h.Step{
		h.Ln("K14: a condition beside a stand-in", "rm --slug s").Answer(found, found, done).Each(
			h.V("--dry-run").Exits(0).Sends().Shows(`"confirm":"Remove $lookup:id?","confirmUnsure":true`), h.V("").Exits(0).Sends(`"slug":"s"`, "null", sent),
			h.V("--n 4").Exits(10).Sends(`"slug":"s"`, "null").Says("Remove o1?"), h.V("--n 4 --yes").Exits(0).Sends(`"slug":"s"`, "null", `"n":4`)),
		h.Ln("K14: given, the dry run knows", "rm --id a --org q --dry-run").Exits(0).Sends().Each(h.V("").Never(`"confirm`), h.V("--n 4").Shows(`"confirm":"Remove a?"`).Never("confirmUnsure")),
		h.Ln("K14: a question that shows a stand-in", "rm-shown --slug s").Term("in,out,err").Input("n\n").Answer(found, found, done).Each(
			h.V("--dry-run").Exits(0).Sends().Shows("Remove $lookup:id?"), h.V("").Exits(10).Says("Remove o1?")),
	}
}

// asksDefaults are the lines of k67 and k68: a switch, a default
// object and a default object in one, by help, the question and the
// request.
func asksDefaults() []h.Step {
	// says is a line whose question reads so and whose request has these
	// variables.
	says := func(line, question, vars string) h.Step {
		return h.V(line).Exits(0).Sends().Shows(`"variables":` + vars + `,"confirm":"` + question + `"`)
	}
	return []h.Step{
		h.Ln("ok: switches with no default", "plan free --dry-run").Each(
			says("", "apply (none) mode (none)?", `{}`), says("--preview", "apply false mode (none)?", `{"apply":false}`), says("--preview=false --replace=false", "apply true mode MERGE?", `{"apply":true,"mode":"MERGE"}`)),
		h.Ln("ok: with the schema's", "plan set --dry-run").Each(
			says("", "apply true mode REPLACE?", `{}`), says("--preview --replace=false", "apply false mode MERGE?", `{"apply":false,"mode":"MERGE"}`)),
		h.Ln("ok: needed ones", "plan needs --dry-run").Each(h.V("--preview").Exits(2).Sends().Says("--replace"), says("--preview --replace", "apply false mode REPLACE?", `{"apply":false,"mode":"REPLACE"}`)),
		h.Ln("ok: with a default object", "plan whole --dry-run").Each(says("", "apply false mode REPLACE?", `{}`)),
		h.Ln("ok: what help says of them", "").Exits(0).Sends().Each(h.V("plan free --help"), h.V("plan set --help"), h.V("plan whole --help")),
		h.Ln("ok: a switch takes one of its words", "plan free --dry-run").Each(h.V("--replace=merge").Exits(0).Shows(`"mode":"MERGE"`), h.V("--replace=skip").Exits(2).Sends()),
		h.Ln("ok: a default object in a default object", "tune --dry-run").Each(
			says("", "n 5 wide false name d?", `{}`), says(`--in-json '{"n":3}'`, "n 3 wide false name (none)?", `{"in":{"n":3}}`), says(`--in-json '{"scope":{}}'`, "n 1 wide true name (none)?", `{"in":{"scope":{}}}`), h.V("--in-json null").Exits(2).Sends()),
		h.Ln("ok: and with none around it", "tune-bare --dry-run").Each(
			says("", "n (none) wide (none) name (none)?", `{}`), says("--n 9", "n 9 wide false name (none)?", `{"in":{"n":9}}`), says("--wide", "n 1 wide true name (none)?", `{"in":{"scope":{"wide":true}}}`)),
	}
}

// asksRuns are what a question shows of a list, a file and what is left out.
func asksRuns() []h.Step {
	return []h.Step{
		h.Ln("ok: a list, a file and what is left out", "keep --id i --phrase-stdin").Input("«given»").File("body.txt", "text").Each(
			h.V("--tags a --tags b --body «tmp»/body.txt --dry-run").Exits(0).Sends().Shows(`"confirm":"T [\"a\",\"b\"] B text N 7 on (none) ref (none)?"`), h.V("").Exits(10).Sends()),
	}
}
