package tells_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// tellsValues are K21: the flag of a value says what it takes, as the
// argument's own flag does.
func tellsValues() []h.Step {
	return []h.Step{
		h.Ln("K21: help", "").Exits(0).Sends().Each(
			h.V("whole --help").Shows("--a int"), h.V("power --help").Shows("ON|OFF"), h.V("powers --help").Shows("ON|OFF"), h.V("color --help").Shows("red|blue"), h.V("body --help").Shows("a file, or - for stdin"),
			h.V("time --help").Shows("RFC 3339"), h.V("day --help").Shows("YYYY-MM-DD"), h.V("json --help").Shows("JSON"), h.V("parts --help").Shows("JSON"), h.V("texts --help").Shows("--a"), h.V("yes --help").Shows("--a")),
		h.Ln("K21: describe", "describe --json").Exits(0).Sends().Each(
			h.V("power").Shows(`"choices":["ON","OFF"]`), h.V("whole").Shows(`"kind":"int"`), h.V("body").Shows(`"file":true`), h.V("day").Shows(`"kind":"date"`)),
		h.Ln("K21: llms.txt", "describe --llms").Exits(0).Sends().Shows("ON|OFF", "red|blue", "a file, or - for stdin"),
		h.Ln("K21: completion", "__complete").Exits(0).Sends().Each(h.V(`power --a ""`).Shows("ON\n", "OFF\n"), h.V(`color --a ""`).Shows("red\n", "blue\n")),
		h.Ln("K21: and what is typed otherwise", "").Exits(2).Sends().Each(
			h.V("whole --a zz"), h.V("yes --a zz"), h.V("power --a zz"), h.V("time --a zz"), h.V("day --a zz"), h.V("json --a zz"), h.V("powers --a zz"), h.V("parts --a zz"), h.V("body --a zz"), h.V("color --a zz")),
	}
}

// tellsPaths are K23: every path of a condition starts at its
// argument.
func tellsPaths() []h.Step {
	return []h.Step{
		h.Ln("K23: noted difference: help names only what an object must hold itself", "login --help").Exits(0).Shows("(must hold user)").Never("auth.user when auth is given", "when tls is given"),
		h.Ln("K23: in describe", "describe --json login").Exits(0).Never(`"when":"tls"`),
		h.Ln("K23: neither makes the other's field needed", "login").Exits(0).Each(h.V(`--tls x --auth-json '{"user":"u"}'`).Sends(`"tls":"x"`), h.V(`--auth-json '{"user":"u"}' --o-json '{"name":"n"}'`).Sends(`"name":"n"`)),
		h.Ln("K23: but its own object does", "login").Exits(2).Sends().Each(h.V(`--auth-json '{"user":"u","tls":{}}'`), h.V(`--o-json '{"auth":{}}'`)),
	}
}

// tellsNames are K29: whose flag it is where a value took one of the
// runner's.
func tellsNames() []h.Step {
	return []h.Step{
		h.Ln("K29: -o is the value's where it is read", "drop --id 1 -o json").Exits(0).Sends(`{"id":"1","org":"json"}`),
		h.Ln("K29: and the runner's elsewhere", "widget --id 1 -o yaml").Exits(0).Shows("id: id-1\n"),
		h.Ln("K29: help tells the two", "").Exits(0).Each(h.V("drop --help").Shows("-o, --org string").Never("-o, --output", "-o json"), h.V("widget --help").Shows("-o, --output string")),
		h.Ln("K29: as does llms.txt", "describe --llms").Exits(0).Never("`--json` is the API's argument"),
		h.Ln("K29: a value's --json", "labels").Exits(0).Each(h.V("--json x").Sends(`"format":"x"`), h.V("-o json").Prints("1\n")),
	}
}
