package commands

import (
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9Counts expects a text on stdout exactly n times.
func round9Counts(text string, n int) scenExpect {
	return func(r result, _ []scenLogged, _ func(string) string) error {
		if got := strings.Count(r.stdout, text); got != n {
			return fmt.Errorf("stdout shows %q %d times, want %d: %s", text, got, n, r.stdout)
		}
		return nil
	}
}

func round9FillsProbes() []scenProbe {
	hook := func(note, fails string, f func(m *commandgen.Model) error) scenProbe {
		return scenProbe{note: note, fails: fails, builds: fails == "", opts: []commandgen.Option{commandgen.Hook(f)}}
	}
	return []scenProbe{
		hook("K18: Required taken off what the API requires", "name", func(m *commandgen.Model) error { m.Field("signIn").Arg("name").Required = false; return nil }),
		hook("K28: a lookup that does not read what it uses", "slug", func(m *commandgen.Model) error {
			m.Arguments["project"].Resolve.Query = `query($team: ID!) { projectOf(team: $team, slug: "a") { id } }`
			m.Arguments["project"].Resolve.NotFound = ""
			return nil
		}),
		hook("K5: a switch's value has a default of the argument's own", "", func(m *commandgen.Model) error { m.Values["how"].Default = commandspec.Ptr("merge"); return nil }),
		hook("ok: an unknown value", "nope", func(m *commandgen.Model) error {
			m.Field("signIn").Arg("org").Source = &commandspec.ArgSource{Value: "nope"}
			return nil
		}),
		hook("ok: a fallback that changes something", "mutation", func(m *commandgen.Model) error {
			m.Values["org"].Fallback.Query = "mutation { mk(org: \"a\") }"
			return nil
		}),
		hook("ok: a fallback that reads itself", "circle", func(m *commandgen.Model) error {
			m.Values["org"].Fallback = &commandspec.Fallback{Query: "query($org: ID!) { teamOf(org: $org) { id } }", Pick: ".teamOf.id"}
			return nil
		}),
	}
}

// round9FillsObjects are K1, K2, K3 and K17: an argument is judged once all
// that can fill it has.
func round9FillsObjects() []step {
	const app = `{"input":{"stationId":"st-app"}}`
	station := func(set func(v *commandspec.Value)) func(l *commandspec.List) {
		return func(l *commandspec.List) { set(l.Values["station"]) }
	}
	defaults := station(func(v *commandspec.Value) { v.Default = commandspec.Ptr("st1") })
	falls := station(func(v *commandspec.Value) {
		v.Fallback = &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}
	})
	looks := func(l *commandspec.List) {
		for _, name := range []string{"make-show", "make-show-req", "make-show-opt"} {
			a := l.Command(name).Arg("input.stationId")
			a.Source, a.HiddenFlag, a.Default, a.SendDefault = &commandspec.ArgSource{Resolve: "stationId"}, true, nil, false
		}
	}
	objects := []step{v("make-show"), v("make-show-req"), v("make-show-opt")}
	return []step{
		ln("K1: an object whose field the app fills", "").env("APP_station", "st-app").exits(0).sends(app).each(objects...),
		ln("K1: a value's flag", "").exits(0).sends(app).each(v("make-show --station st-app"), v("make-show-req --station st-app"), v("make-show-opt --station st-app")),
		ln("K1: a fallback", "").edited(falls).exits(0).sends("null", `{"input":{"stationId":"o1"}}`).each(objects...),
		ln("K1: a value's default", "").edited(defaults).exits(0).sends(`{"input":{"stationId":"st1"}}`).each(objects...),
		ln("K1: a lookup", "").edited(looks).exits(0).sends(`{"station":"n"}`, `{"input":{"stationId":"st-n"}}`).each(v("make-show --station n"), v("make-show-req --station n"), v("make-show-opt --station n")),
		ln("K1: a lookup whose value the app gives", "").edited(looks).env("APP_station", "n").exits(0).sends(`{"station":"n"}`, `{"input":{"stationId":"st-n"}}`).each(objects...),
		ln("K1: a flag beside what a lookup finds", "make-show --station n --title T").edited(looks).exits(0).sends(`{"station":"n"}`, `{"input":{"stationId":"st-n","title":"T"}}`),
		ln("K1: in a dry run", "make-show --dry-run").exits(0).sends().each(v("--station st-app").shows(`"variables":` + app)),
		ln("K1: with nothing the line names the value's flag", "make-show").exits(2).sends().says("input is required", "--input-json", "--station"),
		ln("K1: and the optional object is left out", "make-show-opt").exits(0).sends("null"),
		ln("K2: no page asks for what a run does without", "").edited(defaults).exits(0).never("required: this flag", `"required":true`).each(v("make-show --help"), v("describe --json make-show")),
		ln("K2: nor says less than a run needs", "make-show --help").exits(0).shows("required: this flag or its field flags, unless the app's settings or --station give it"),
		ln("K3: a hook's default where the value has nothing", "").exits(0).each(v("at-station").sends(`{"stationId":"hd"}`), v("at-station-opt").sends(`{"stationId":"hd"}`), v("make-show-req").sends(`{"input":{"stationId":"hd"}}`), v("at-station --station s").sends(`{"stationId":"s"}`)),
		ln("K3: and help says so", "at-station --help").exits(0).shows("stationId is hd without it").never("required"),
		ln("K17: SendDefault with no default", "keep").exits(0).each(v("").sends(`{"n":3}`), v("--x a").sends(`{"in":{"x":"a"},"n":3}`)),
	}
}

// round9FillsFlags are K4, K5 and K22: what one flag gives.
func round9FillsFlags() []step {
	return []step{
		ln("K4: one flag for an argument and its value", "").exits(0).sends(`"zone":"z1"`).each(v("del-zone --zone z1"), v("many-zone --zone z1 --ids a"), v("zone-word z1"), v("zone-word --zone z1")),
		ln("K4: beside the app's", "del-zone").env("APP_zone", "app").exits(0).each(v("").sends(`{"zone":"app"}`), v("--zone z1").sends(`{"zone":"z1"}`)),
		ln("K4: help says it is needed", "").exits(0).each(v("many-zone --help").shows("required"), v("describe --json many-zone").shows(`"required":true`), v("del-zone --help").never("required")),
		ln("K4: as a run does", "many-zone").exits(2).sends().says("--zone"),
		ln("K5: a switch on a filled argument", "sw").exits(0).each(
			v("--replace --preview").sends(`{"apply":false,"mode":"replace"}`), v("--replace=false --preview=false").sends(`{"apply":true,"mode":"merge"}`), v("--how merge --live true").sends(`{"apply":true,"mode":"merge"}`), v("--how REPLACE --live false").sends(`{"apply":false,"mode":"replace"}`)),
		ln("K5: from the app's settings", "sw --live true").env("APP_how", "merge").exits(0).each(v("").sends(`{"apply":true,"mode":"merge"}`), v("--replace").sends(`{"apply":true,"mode":"replace"}`)),
		ln("K5: the value takes the argument's own", "sw --live true --how").exits(2).sends().each(v("true"), v("other").says("replace")),
		ln("K22: a file typed for a value is its text for every reader", "post").file("note.txt", "FILE\n").exits(0).sends(`{"text":"FILE\n"}`, `{"body":"FILE\n","owner":"u-5"}`).each(
			v("--text «tmp»/note.txt"), v("--text @«tmp»/note.txt"), v("--text -").input("FILE\n"), v("--body «tmp»/note.txt")),
	}
}

// round9FillsUnread are K11, K20 and K64: a flag that is typed is used, or
// the run is exit 2 and sends nothing.
func round9FillsUnread() []step {
	const unread = "--org has nothing to fill"
	return []step{
		ln("K11: a flag only another value's fallback reads", "").env("APP_team", "AT").exits(2).sends().says(unread).each(v("clear --org O"), v("clear --org O --dry-run"), v("two --org O"), v("one --project P --org O")),
		ln("K11: beside the value itself", "").exits(2).sends().says(unread).each(v("two --team T --org O"), v("two --team T --org O --dry-run"), v("rm --slug s --org O --team T"), v("one --slug s --org O --team T")),
		ln("K11: through a lookup the app's settings feed", "rm --org O").env("APP_team", "AT").env("APP_slug", "AS").exits(2).sends().says(unread),
		ln("K11: and where it is read", "").exits(0).each(
			v("clear --org O").sends(`{"org":"O"}`, `{"team":"t-O"}`), v("one --slug s --org O").sends(`{"org":"O"}`, `{"slug":"s","team":"t-O"}`, `{"project":"p-t-O-s"}`), v("list --org O --team T").sends(`{"org":"O","team":"T"}`)),
		ln("K20, K64: after Source = nil the flag is the argument's own", "sign-in --name Al").exits(0).each(v("").sends(`{"name":"Al"}`), v("--org o5").sends(`{"name":"Al","org":"o5"}`), v("--org o5 --dry-run").sends().shows(`"org":"o5"`)),
		ln("K20, K64: and nothing says it is looked up", "").exits(0).each(v("sign-in --help").shows("--org string").never("looked up"), v("describe --json sign-in").shows(`"flag":"org"`).never(`"values"`)),
		ln("K20, K64: after a second Fill", "move-user --name Al").each(
			v("--org o5").exits(2).sends().says("--org"), v("").exits(0).sends(`{"name":"Al","org":"main"}`), v("--target y").exits(0).sends(`{"name":"Al","org":"y"}`), v("--help").exits(0).shows("--target").never("--org ")),
		ln("K20, K64: after another Source", "").each(
			v("save-next --name Al --org o5").exits(2).sends(), v("save-next --name Al").exits(0).sends(`{"name":"Al","org":"main"}`), v("save-found --name Al --org o5").exits(2).sends(), v("save-found --name Al --target y").exits(0).sends(`{"target":"y"}`, `{"name":"Al","org":"st-y"}`)),
		ln("K20, K64: with a flag the hook names", "save-own --name Al").each(v("--org o5").exits(2).sends(), v("--org-id o5").exits(0).sends(`{"name":"Al","org":"o5"}`)),
		ln("K20, K64: with the argument taken off", "save-bare --name Al").each(v("--org o5").exits(2).sends(), v("").exits(0).sends(`{"name":"Al"}`)),
		ln("ok: every other command's --org", "create-user --name Al").exits(0).each(v("--org o5").sends(`{"name":"Al","org":"o5"}`), v("").sends("null", `{"name":"Al","org":"o1"}`)),
		ln("ok: a flag beside the argument it fills", "one --project P --slug s").exits(2).sends().says("--slug has nothing to fill"),
	}
}

// round9FillsAsked are K12, K13 and K24: what is asked, and that a dry run
// says so.
func round9FillsAsked() []step {
	const org = `"variables":{"org":"$fallback:org"}`
	return []step{
		ln("K12: a dry run lists every lookup, with its variables", "").exits(0).each(
			v("two").sends("null", `{"org":"o1"}`, `{"team":"t-o1"}`), v("two --dry-run").sends().shows(`"fallback":"org"`, `"fallback":"team"`, org), v("two --org O --dry-run").sends().shows(`"variables":{"org":"O"}`).never(`"fallback":"org"`),
			v("one --slug s --dry-run").sends().shows(`"fallback":"org"`, org, `"resolve":"project"`, `"team":"$fallback:team"`)),
		ln("K12: a question two values share", "pair").exits(0).each(v("").sends("null", `{"org":"o1","owner":"o1"}`), v("--dry-run").sends().expect(round9Counts(`"document":"{ me { id } }"`, 1))),
		ln("K13: every command asks the same", "").exits(0).each(v("two-crew").sends("null", `{"org":"o1"}`, `{"crew":"c-o1"}`), v("list-crew").sends("null", `{"org":"o1"}`, `{"crew":"c-o1","org":"o1"}`)),
		ln("K13: in every order", "vals").exits(0).sends("null", `{"org":"o1"}`).each(v("org crew").prints("org o1 fallback\ncrew c-o1 fallback\n"), v("crew org").prints("crew c-o1 fallback\norg o1 fallback\n")),
		ln("K24: a dry run's stand-in outside a dry run", "").env("APP_org", "offline").exits(1).sends().says(`"code":"internal"`).never("$lookup").each(v("mk"), v("list"), v("vals org")),
		ln("K24: and in one", "mk --dry-run").env("APP_org", "offline").exits(0).sends().shows("$lookup:org"),
	}
}

// round9FillsRuns are lines of "Checked and right".
func round9FillsRuns() []step {
	return []step{
		ln("ok: what the app cannot answer stops the run", "").sends().each(v("mk"), v("list"), v("mk --dry-run")).env("APP_org", "locked").exits(1).says("the store is locked"),
		ln("ok: with the exit of its own error", "mk").env("APP_org", "signed-out").exits(3).sends().says("sign in first"),
		ln("ok: but not one that is not asked", "mk --org T").env("APP_org", "locked").exits(0).sends(`{"org":"T"}`),
		ln("ok: an empty flag", "").exits(2).sends().each(v("mk --org ''"), v("one --slug ''"), v("clear --org ''")),
		ln("ok: a team that is not found", "clear").answer(`{"data":{"me":{"id":"o1"}}}`, `{"data":{"t":null}}`).exits(2).sends("null", `{"org":"o1"}`).says("--team"),
	}
}
