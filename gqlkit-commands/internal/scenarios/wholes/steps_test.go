package wholes_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// wholesFilled are K32: what nobody typed goes over an object's
// default, as help says of it.
func wholesFilled() []h.Step {
	return []h.Step{
		// Noted difference: a fill over an object with a default of its own is
		// refused in the generator, or waits until the object is given.
		h.Ln("K32: noted difference: the default object is left to the server", "purge --yes").Env("APP_team", "A").Exits(0).Sends("null"),
		h.Ln("K32: the question and the help say the same", "purge").Env("APP_team", "A").Exits(0).Sends().Each(h.V("--dry-run").Shows(`"confirm":"Purge, preview true?"`), h.V("--help").Shows("default true, or false once another field of opts is given")),
		h.Ln("K32: a field that is typed drops the default", "purge --force --yes").Env("APP_team", "A").Exits(0).Sends(`{"opts":{"force":true,"team":"A"}}`),
	}
}

// wholesTyped are K33: a field that is typed is sent, whatever the
// whole object has.
func wholesTyped() []h.Step {
	// move decides z, since its defaults send d every time.
	const both, all = `{"d":{"x":"2","y":"3"}}`, `{"d":{"x":"2","y":"3","z":2}}`
	return []h.Step{
		h.Ln("K33: field flags over a hook's default object", "").Exits(0).Each(h.V("move --x 2 --y 3").Sends(all), h.V("move-needed --x 2 --y 3").Sends(both), h.V("move-set --x 2 --y 3").Sends(both), h.V("move --z 7").Sends(`"z":7`)),
		h.Ln("K33: and its dry run", "move --x 2 --y 3 --dry-run").Exits(0).Sends().Shows(`"variables":` + all),
		h.Ln("K33: the default alone", "").Exits(0).Each(h.V("move").Sends(`{"d":{"x":"X","y":"W","z":2}}`), h.V("move-needed").Sends(`{"d":{"x":"X","y":"W"}}`)),
		h.Ln("K33: over the object's own JSON", `move --d-json '{"x":"j"}' --y 3`).Exits(0).Sends(`{"d":{"x":"j","y":"3","z":2}}`),
		h.Ln("K33: paging over a default page", "feed --jq length").Answer(`{"data":{"feed":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`).Exits(0).Each(
			h.V("--all --after 5").Sends(`"after":"5"`), h.V("--limit 8 --first 4").Sends(`"first":4`)),
	}
}
