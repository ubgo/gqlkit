package fills_test

import (
	"fmt"
	"strings"

	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// counts expects a text on stdout exactly n times.
func counts(text string, n int) h.Expect {
	return func(r h.Result, _ []h.Request, _ func(string) string) error {
		if got := strings.Count(r.Stdout, text); got != n {
			return fmt.Errorf("stdout shows %q %d times, want %d: %s", text, got, n, r.Stdout)
		}
		return nil
	}
}

// fillsObjects are K1, K2, K3 and K17: an argument is judged once all
// that can fill it has.
func fillsObjects() []h.Step {
	const app = `{"input":{"stationId":"st-app"}}`
	objects := []h.Step{h.V("make-show"), h.V("make-show-req"), h.V("make-show-opt")}
	return []h.Step{
		h.Ln("K1: an object whose field the app fills", "").Env("APP_station", "st-app").Exits(0).Sends(app).Each(objects...),
		h.Ln("K1: a value's flag", "").Exits(0).Sends(app).Each(h.V("make-show --station st-app"), h.V("make-show-req --station st-app"), h.V("make-show-opt --station st-app")),
		h.Ln("K1: in a dry run", "make-show --dry-run").Exits(0).Sends().Each(h.V("--station st-app").Shows(`"variables":` + app)),
		h.Ln("K1: with nothing the line names the flag", "make-show-req").Exits(2).Sends().Says("--station"),
		h.Ln("K1: and the optional object is left out", "make-show-opt").Exits(0).Sends("null"),
		h.Ln("K3: a hook's default where the value has nothing", "").Exits(0).Each(h.V("at-station").Sends(`{"stationId":"hd"}`), h.V("at-station-opt").Sends(`{"stationId":"hd"}`), h.V("at-station --station s").Sends(`{"stationId":"s"}`)),
		h.Ln("K3: and help says so", "at-station --help").Exits(0).Shows("from the app when left out").Never("required"),
	}
}

// fillsFlags are K4, K5 and K22: what one flag gives.
func fillsFlags() []h.Step {
	return []h.Step{
		h.Ln("K4: one flag for an argument and its value", "").Exits(0).Sends(`"zone":"z1"`).Each(h.V("del-zone --zone z1"), h.V("many-zone --zone z1 --ids a"), h.V("zone-word z1"), h.V("zone-word --zone z1")),
		h.Ln("K4: beside the app's", "del-zone").Env("APP_zone", "app").Exits(0).Each(h.V("").Sends(`{"zone":"app"}`), h.V("--zone z1").Sends(`{"zone":"z1"}`)),
		h.Ln("K4: as a run does", "many-zone").Exits(2).Sends().Says("--zone"),
		h.Ln("K5: switches", "sw").Exits(0).Each(
			h.V("--replace --preview").Sends(`{"apply":false,"mode":"replace"}`), h.V("--replace=false --preview=false").Sends(`{"apply":true,"mode":"merge"}`)),
	}
}

// fillsUnread are K11, K20 and K64: a flag that is typed is used, or
// the run is exit 2 and sends nothing.
func fillsUnread() []h.Step {
	const unread = "--org has nothing to fill"
	return []h.Step{
		h.Ln("K20, K64: with a flag of its own", "sign-in --name Al").Exits(0).Each(h.V("").Sends(`{"name":"Al"}`), h.V("--org-id o5").Sends(`{"name":"Al","org":"o5"}`), h.V("--org-id o5 --dry-run").Sends().Shows(`"org":"o5"`)),
		h.Ln("K20, K64: and nothing says it is looked up", "").Exits(0).Each(h.V("sign-in --help").Shows("--org-id string").Never("from the app"), h.V("describe --json sign-in").Shows(`"flag":"org-id"`)),
		h.Ln("K20, K64: after a second Fill", "move-user --name Al").Each(
			h.V("--org o5").Exits(2).Sends().Says("--org"), h.V("").Exits(0).Sends(`{"name":"Al","org":"main"}`), h.V("--target y").Exits(0).Sends(`{"name":"Al","org":"y"}`), h.V("--help").Exits(0).Shows("--target")),
		h.Ln("K20, K64: after another Source", "").Each(
			h.V("save-next --name Al --org o5").Exits(2).Sends(), h.V("save-next --name Al").Exits(0).Sends(`{"name":"Al","org":"main"}`), h.V("save-found --name Al --org o5").Exits(2).Sends(`{"slug":"main"}`).Says("--org"), h.V("save-found --name Al --target y").Exits(0).Sends(`{"slug":"y"}`, `{"name":"Al","org":"st-y"}`)),
		h.Ln("K20, K64: with a flag the hook names", "save-own --name Al").Each(h.V("--org o5").Exits(2).Sends(), h.V("--org-id o5").Exits(0).Sends(`{"name":"Al","org":"o5"}`)),
		h.Ln("K20, K64: with the argument taken off", "save-bare --name Al").Each(h.V("--org o5").Exits(2).Sends(), h.V("").Exits(0).Sends(`{"name":"Al"}`)),
		h.Ln("ok: every other command's --org", "create-user --name Al").Exits(0).Each(h.V("--org o5").Sends(`{"name":"Al","org":"o5"}`), h.V("").Sends("null", `{"name":"Al","org":"o1"}`)),
	}
}

// fillsAsked are K12, K13 and K24: what is asked, and that a dry run
// says so.
func fillsAsked() []h.Step {
	return []h.Step{
		h.Ln("K12: a dry run lists every lookup, with its variables", "").Exits(0).Each(
			h.V("two").Sends("null", `{"org":"o1"}`, `{"team":"t-o1"}`), h.V("two --dry-run").Sends().Shows("{ me { id } }", `"team":"$lookup:team"`), h.V("two --org O --dry-run").Sends().Shows(`"variables":{"org":"O"}`).Never("{ me { id } }"),
			h.V("one --slug s --dry-run").Sends().Shows("{ me { id } }", `"project":"$lookup:project"`)),
		h.Ln("K12: a question two values share", "pair").Exits(0).Each(h.V("").Sends("null", `{"org":"o1","owner":"o1"}`), h.V("--dry-run").Sends().Expect(counts(`"document":"{ me { id } }"`, 1))),
		h.Ln("K13: every command asks the same", "").Exits(0).Each(h.V("two-crew").Sends("null", `{"org":"o1"}`, `{"crew":"c-o1"}`), h.V("list-crew").Sends("null", `{"org":"o1"}`, `{"crew":"c-o1","org":"o1"}`)),
		h.Ln("K24: a dry run's stand-in outside a dry run", "").Env("APP_org", "offline").Exits(1).Sends().Says(`"code":"internal"`).Never("$lookup").Each(h.V("mk"), h.V("list")),
		h.Ln("K24: and in one", "mk --dry-run").Env("APP_org", "offline").Exits(0).Sends().Shows("$lookup:org"),
	}
}

// fillsRuns are lines of "Checked and right".
func fillsRuns() []h.Step {
	return []h.Step{
		h.Ln("ok: what the app cannot answer stops the run", "").Sends().Each(h.V("mk"), h.V("list"), h.V("mk --dry-run")).Env("APP_org", "locked").Exits(1).Says("the store is locked"),
		h.Ln("ok: with the exit of its own error", "mk").Env("APP_org", "signed-out").Exits(3).Sends().Says("sign in first"),
		h.Ln("ok: but not one that is not asked", "mk --org T").Env("APP_org", "locked").Exits(0).Sends(`{"org":"T"}`),
		h.Ln("ok: an empty flag", "").Exits(2).Sends().Each(h.V("mk --org ''"), h.V("one --slug ''"), h.V("clear --org ''")),
		h.Ln("ok: a team that is not found", "clear").Answer(`{"data":{"me":{"id":"o1"}}}`, `{"data":{"t":null}}`).Exits(2).Sends("null", `{"org":"o1"}`).Says("--team"),
	}
}
