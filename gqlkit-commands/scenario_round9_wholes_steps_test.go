package commands

// round9WholesFilled are K32: what nobody typed goes over an object's
// default, as help says of it.
func round9WholesFilled() []step {
	return []step{
		ln("K32: a fallback fills a field of a default object", "purge --yes").exits(0).sends("null", `{"opts":{"preview":true,"team":"id-1"}}`),
		ln("K32: as does the app", "purge --yes").env("APP_team", "A").exits(0).sends(`{"opts":{"preview":true,"team":"A"}}`),
		ln("K32: the question and the help say the same", "purge").env("APP_team", "A").exits(0).sends().each(v("--dry-run").shows(`"confirm":"Purge, preview true?"`), v("--help").shows("default true, or false once another field of opts is given")),
		ln("K32: a field that is typed drops the default", "purge --force --yes").env("APP_team", "A").exits(0).sends(`{"opts":{"force":true,"team":"A"}}`),
	}
}

// round9WholesTyped are K33: a field that is typed is sent, whatever the
// whole object has.
func round9WholesTyped() []step {
	both := `{"d":{"x":"2","y":"3"}}`
	return []step{
		ln("K33: field flags over a hook's default object", "").exits(0).each(v("move --x 2 --y 3").sends(both), v("move-needed --x 2 --y 3").sends(both), v("move-set --x 2 --y 3").sends(both), v("move --z 7").sends(`"z":7`)),
		ln("K33: and its dry run", "move --x 2 --y 3 --dry-run").exits(0).sends().shows(`"variables":` + both),
		ln("K33: the default alone", "").exits(0).sends(`{"d":{"x":"X","y":"W"}}`).each(v("move"), v("move-needed"), v("move-set")),
		ln("K33: over the object's own JSON", `move --d-json '{"x":"j"}' --y 3`).exits(0).sends(`{"d":{"x":"j","y":"3"}}`),
		ln("K33: over an object the app gives", "move-value --x 2").env("APP_obj", `{"x":"app","y":"app"}`).exits(0).sends(`"x":"2"`),
		ln("K33: over one a value's flag gives", `move-value --obj '{"x":"o"}' --y 3`).exits(0).sends(`{"d":{"x":"o","y":"3"}}`),
		ln("K33: from Go, with a field that is typed", "move-go --x 2").exits(0).sends(`{"d":{"x":"2","y":"go"}}`),
		ln("K33: paging over a default page", "feed --jq length").answer(`{"data":{"feed":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`).exits(0).each(
			v("--all --after 5").sends(`"after":"5"`), v("--limit 8 --first 4").sends(`"first":4`)),
	}
}

// round9WholesMatch are K69: a dry run ends as the run does where there is
// nothing to type back.
func round9WholesMatch() []step {
	return []step{
		ln("K69: no value to type back", "drop --days 7").exits(2).sends().says("asks for the value of --id typed back").each(v(""), v("--dry-run"), v("--yes"), v("--confirm p1"), v("--confirm p1 --dry-run")),
		ln("K69: help says that it needs one", "drop --help").exits(0).shows("needed to confirm"),
		ln("K69: and with one", "drop --id p1").each(v("--dry-run").exits(0).sends().shows(`"confirm":"Drop p1?"`), v("--confirm p1").exits(0).sends(`{"id":"p1"}`), v("--confirm p2").exits(10).sends()),
	}
}
