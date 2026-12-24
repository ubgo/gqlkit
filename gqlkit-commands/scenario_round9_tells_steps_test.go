package commands

// round9TellsValues are K21: the flag of a value says what it takes, as the
// argument's own flag does.
func round9TellsValues() []step {
	return []step{
		ln("K21: help", "").exits(0).sends().each(
			v("whole --help").shows("--v-whole int"), v("power --help").shows("ON|OFF"), v("powers --help").shows("ON|OFF"), v("color --help").shows("red|blue"), v("body --help").shows("a file path, or - for stdin"),
			v("time --help").shows("RFC 3339"), v("day --help").shows("YYYY-MM-DD"), v("json --help").shows("JSON"), v("parts --help").shows("JSON"), v("texts --help").shows("--v-texts"), v("yes --help").shows("--v-yes")),
		ln("K21: describe", "describe --json").exits(0).sends().each(
			v("power").shows(`"choices":["ON","OFF"]`), v("whole").shows(`"kind":"int"`), v("body").shows(`"file":true`), v("day").shows(`"kind":"date"`)),
		ln("K21: llms.txt", "describe --llms").exits(0).sends().shows("(--v-power", "ON|OFF", "red|blue", "a file path"),
		ln("K21: completion", "__complete").exits(0).sends().each(v(`power --v-power ""`).shows("ON\n", "OFF\n"), v(`color --v-color ""`).shows("red\n", "blue\n")),
		ln("K21: and what is typed otherwise", "").exits(2).sends().each(
			v("whole --v-whole zz"), v("yes --v-yes zz"), v("power --v-power zz"), v("time --v-time zz"), v("day --v-day zz"), v("json --v-json zz"), v("powers --v-powers zz"), v("parts --v-parts zz"), v("body --v-body zz"), v("color --v-color zz")),
	}
}

// round9TellsPaths are K23: every path of a condition starts at its
// argument.
func round9TellsPaths() []step {
	return []step{
		ln("K23: an argument and a field of one name", "login --help").exits(0).shows("must hold tls.x when auth.tls is given", "must hold auth.user when o.auth is given").never("auth.user when auth is given", "when tls is given"),
		ln("K23: in describe", "describe --json login").exits(0).shows(`"when":"auth.tls"`, `"when":"o.auth"`).never(`"when":"tls"`),
		ln("K23: neither makes the other's field needed", "login").exits(0).each(v(`--tls x --auth-json '{"user":"u"}'`).sends(`"tls":"x"`), v(`--auth-json '{"user":"u"}' --o-json '{"name":"n"}'`).sends(`"name":"n"`)),
		ln("K23: but its own object does", "login").exits(2).sends().each(v(`--auth-json '{"user":"u","tls":{}}'`), v(`--o-json '{"auth":{}}'`)),
	}
}

// round9TellsNames are K29: whose flag it is where a value took one of the
// runner's.
func round9TellsNames() []step {
	return []step{
		ln("K29: -o is the value's where it is read", "drop --id 1 -o json").exits(0).sends(`{"id":"1","org":"json"}`),
		ln("K29: and the runner's elsewhere", "widget --id 1 -o yaml").exits(0).shows("id: id-1\n"),
		ln("K29: help tells the two", "").exits(0).each(v("drop --help").shows("-o, --org string").never("-o, --output"), v("widget --help").shows("-o, --output string")),
		ln("K29: as does llms.txt", "describe --llms").exits(0).shows("`tells drop` takes it as `--output`", "`--json` is value format's flag").never("`--json` is the API's argument"),
		ln("K29: a value's --json", "labels").exits(0).each(v("--json x").sends(`"format":"x"`), v("--cli-json").prints("1\n")),
	}
}
