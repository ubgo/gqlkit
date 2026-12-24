package commands

import (
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9AsksUnsure are K14: a dry run says what only the run knows.
func round9AsksUnsure() []step {
	const (
		found = `{"data":{"by":{"id":"o1"},"me":{"id":"id1"}}}`
		done  = `{"data":{"rm":true}}`
		sent  = `{"i":{"org":"id1"},"id":"o1"}`
	)
	asks := func(note, when string, over ...step) step {
		return ln(note, "rm --slug s").edited(round7AsksWhen("rm", when)).answer(found, found, done).each(over...)
	}
	unsure := func(line string, why ...string) step {
		return v(line).exits(0).sends().shows(`"confirmUnsure":["` + why[0] + `"`).shows(why...)
	}
	return []step{
		asks("K14: a condition over a stand-in, that is true", `.i.org == "id1"`, unsure("--dry-run", "asks"), v("").exits(10).sends(`"slug":"s"`, "null"), v("--yes").exits(0).sends(`"slug":"s"`, "null", sent)),
		asks("K14: and false", `.i.org != "id1"`, unsure("--dry-run", "asks"), v("").exits(0).sends(`"slug":"s"`, "null", sent)),
		asks("K14: over an id that was looked up", `.id != "id1"`, unsure("--dry-run", "asks"), v("").exits(10).sends(`"slug":"s"`, "null")),
		ln("K14: given, the dry run knows", "rm --id a --dry-run").edited(round7AsksWhen("rm", `.i.org == "id1"`)).exits(0).sends().each(v("--org id1").shows(`"confirm":`).never("confirmUnsure"), v("--org q").never(`"confirm`)),
		ln("K14: a question that shows a stand-in", "rm --slug s").edited(round7Asks("rm", commandspec.Confirm{Message: "Remove {id}?"})).term("in,out,err").input("n\n").answer(found, found, done).each(
			unsure("--dry-run", "text"), v("").exits(10).says("Remove o1?")),
		ln("K14: and one to type back", "rm --slug s").edited(round7Asks("rm", commandspec.Confirm{Message: "Remove?", Match: "id"})).answer(found, found, done).each(
			unsure("--dry-run --confirm other", "match"), v("--confirm other").exits(10).sends(`"slug":"s"`, "null"), v("--confirm o1").exits(0).sends(`"slug":"s"`, "null", sent)),
		ln("K14: which a dry run compares where it can", "rm --id o1 --org q --dry-run").edited(round7Asks("rm", commandspec.Confirm{Message: "Remove?", Match: "id"})).sends().each(v("--confirm other").exits(10), v("--confirm o1").exits(0).never("confirmUnsure")),
	}
}

// round9AsksDocument are K16: the document's own defaults are what help,
// describe and the question say, as the server uses them.
func round9AsksDocument() []step {
	return []step{
		ln("K16: help says the document's defaults", "purge --help").exits(0).sends().shows("(default 9)").never("(default 3)", "default true"),
		ln("K16: as does describe", "describe --json purge").exits(0).sends().shows(`"default":9`).never(`"default":3`, `"default":true`),
		ln("K16: and llms.txt", "describe --llms").exits(0).sends().shows("- `--n` int, default 9\n- `--on` bool, default false\n"),
		ln("K16: and the question", "purge --id a").each(
			v("--dry-run").exits(0).sends().shows(`"variables":{"id":"a"},"confirm":"purge a n 9 on false org (none)?"`), v("").exits(10).sends(),
			v("--n 1").exits(0).sends(`{"id":"a","n":1}`), v("--on --yes").exits(0).sends(`{"id":"a","on":true}`)),
		ln("K16: and at a terminal", "purge --id a").term("in,out,err").input("n\n").exits(10).sends().says("purge a n 9 on false org (none)?"),
	}
}

// round9AsksDefaults are the lines of k67 and k68: a switch, a default
// object and a default object in one, by help, the question and the
// request.
func round9AsksDefaults() []step {
	// says is a line whose question reads so and whose request has these
	// variables.
	says := func(line, question, vars string) step {
		return v(line).exits(0).sends().shows(`"variables":` + vars + `,"confirm":"` + question + `"`)
	}
	return []step{
		ln("ok: switches with no default", "plan free --dry-run").each(
			says("", "apply (none) mode (none)?", `{}`), says("--preview", "apply false mode (none)?", `{"apply":false}`), says("--preview=false --replace=false", "apply true mode MERGE?", `{"apply":true,"mode":"MERGE"}`)),
		ln("ok: with the schema's", "plan set --dry-run").each(
			says("", "apply true mode REPLACE?", `{}`), says("--preview --replace=false", "apply false mode MERGE?", `{"apply":false,"mode":"MERGE"}`)),
		ln("ok: needed ones", "plan needs --dry-run").each(v("--preview").exits(2).sends().says("--replace"), says("--preview --replace", "apply false mode REPLACE?", `{"apply":false,"mode":"REPLACE"}`)),
		ln("ok: with a default object", "plan whole --dry-run").each(says("", "apply false mode REPLACE?", `{}`)),
		ln("ok: what help says of them", "").exits(0).sends().each(v("plan free --help"), v("plan set --help"), v("plan whole --help")),
		ln("ok: a switch takes no word", "plan free --replace=merge").exits(2).sends(),
		ln("ok: a default object in a default object", "tune --dry-run").each(
			says("", "n 5 wide false name d?", `{}`), says(`--in-json '{"n":3}'`, "n 3 wide false name (none)?", `{"in":{"n":3}}`), says(`--in-json '{"scope":{}}'`, "n 1 wide true name (none)?", `{"in":{"scope":{}}}`), says("--in-json null", "n (none) wide (none) name (none)?", `{"in":null}`)),
		ln("ok: and with none around it", "tune-bare --dry-run").each(
			says("", "n (none) wide (none) name (none)?", `{}`), says("--n 9", "n 9 wide false name (none)?", `{"in":{"n":9}}`), says("--wide", "n 1 wide true name (none)?", `{"in":{"scope":{"wide":true}}}`)),
	}
}

// round9AsksRuns are the lines of k33: a question never shows a secret.
func round9AsksRuns() []step {
	const line = `keep --id i --password-stdin`
	asks := func(note, message string, over ...step) step {
		return ln(note, line).edited(round7Asks("keep", commandspec.Confirm{Message: message})).input("«given»").each(over...)
	}
	shows := func(words, question string) step {
		return v(words + " --dry-run").exits(0).sends().shows(`"confirm":"` + question + `"`)
	}
	return []step{
		asks("ok: a secret in the question", "P {password}?", shows("", "P [redacted]?"), v("").exits(10).sends()),
		asks("ok: one in an object", "X {in}?", shows(`--title T --in-json @«tmp»/in.json`, `X {\"pin\":\"[redacted]\",\"title\":\"T\"}?`)).file("in.json", `{"pin":"1234"}`),
		asks("ok: a list, a file and what is left out", "T {tags} B {body} N {n} on {on} ref {ref}?", shows("--tags a --tags b --body @«tmp»/body.txt", `T [\"a\",\"b\"] B text N 7 on (none) ref (none)?`)).file("body.txt", "text"),
		ln("ok: yes is no answer to a value to type back", line+" --ref R").edited(round7Asks("keep", commandspec.Confirm{Message: "R?", Match: "ref"})).input("«given»").each(
			v("--yes").exits(10).sends(), v("--confirm i").exits(10).sends(), v("--confirm R").exits(0).sends(`"ref":"R"`)),
	}
}

// round9AsksTyped are the lines of t29: a value typed back is read as its
// flag reads it, by --confirm and at a terminal.
func round9AsksTyped() []step {
	back := func(match, given string, right, wrong []string) []step {
		var byFlag, byHand []step
		for i, typed := range append(append([]string{}, right...), wrong...) {
			flag, hand := v(`'--confirm=`+typed+`'`).exits(0), v("").input(typed+"\n").exits(0)
			if i >= len(right) {
				flag, hand = v(flag.line).exits(10).sends(), v("").input(hand.stdin).exits(10).sends()
			}
			byFlag, byHand = append(byFlag, flag), append(byHand, hand)
		}
		asks := round7Asks("wipe", commandspec.Confirm{Match: match})
		return []step{
			ln("ok: typed back: "+match, "wipe "+given).edited(asks).each(byFlag...),
			ln("ok: and at a terminal", "wipe "+given).edited(asks).term("in,out,err").each(byHand...),
		}
	}
	return slices.Concat(
		back("id", "--id 'a b'", []string{"a b"}, []string{"a  b", "A b", "", "yes"}),
		back("id", "--id 007", []string{"007"}, []string{"7"}),
		back("n", "--n +7", []string{"7", "07", "+7"}, []string{"8", "7.5", "-7", "seven"}),
		back("big", "--big 9007199254740993", []string{"9007199254740993"}, []string{"9007199254740992"}),
		back("note", "--note null", []string{"null"}, []string{"", "none"}),
		back("color", "--color dark_red", []string{"DARK_RED", "dark_red"}, []string{"RED", "red"}),
		back("opt.limit", `--opt-json '{"limit":1}' --limit 7`, []string{"7", "07"}, []string{"1"}),
		back("opt.shade", `--opt-json '{"shade":"red"}'`, []string{"RED", "red"}, []string{"dark_red"}),
	)
}
