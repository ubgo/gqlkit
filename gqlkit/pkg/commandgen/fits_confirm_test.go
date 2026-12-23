package commandgen

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const confirmSDL = `
enum State { OPEN CLOSED }
scalar Any
input Owner { name: String! tags: [String!] }
input Patch { title: String count: Int state: State owner: Owner owners: [Owner!] extra: Any }
type Query { ping: Boolean }
type Mutation { drop(id: ID!, force: Boolean = false, days: Int, state: State, names: [String!], input: Patch): Boolean! }`

// Blind test 6 (H1): the schema renamed the argument a Confirm.When reads
// (.force to .hard), generation passed, and the command that asked before
// ran unasked. Every variable, input field, enum value and kind of value a
// Confirm.When names is checked against the command's arguments, wherever
// in the jq it stands; what jq works out only at a run is not.
func TestConfirmWhenIsCheckedAgainstTheVariables(t *testing.T) {
	t.Parallel()
	const noHard = `the command has no variable "hard"; it has days, force, id, input, names, state`
	for _, tc := range []struct{ when, want string }{
		// Works: passes.
		{".force", ""},
		{".force == true and .days > 3", ""},
		{".days == 0 or .days == null", ""},
		{`.["force"]`, ""},
		{"has(\"force\")", ""},
		{".force | not", ""},
		{`.state == "OPEN"`, ""},
		{`.state | IN("OPEN", "CLOSED")`, ""},
		{`.names | length > 2`, ""},
		{`any(.names[]; . == "all")`, ""},
		{`.names | map(startswith("a")) | any`, ""},
		{`.names[0] == "x"`, ""},
		{".input.title != null", ""},
		{".input.owner.tags[]?", ""},
		{`.input.owners | any(.name == "x")`, ""},
		{`[.input.owners[] | select(.name == "x")] | length > 0`, ""},
		{".input.extra.anything.at.all", ""},
		{`.id == "1" or .id == 1`, ""},
		{`. as $all | $all.force`, ""},
		{`{f: .force} | .f`, ""},
		{`if .force then .days > 1 else false end`, ""},
		{`(.force // false) == true`, ""},
		{`def big: .days > 3; big`, ""},
		// Known only at a run: passes.
		{`to_entries | any(.key == "hard")`, ""},
		{`.["ha" + "rd"]`, ""},
		{`.. | .hard?`, ""},
		{`.id as $k | .[$k]`, ""},
		// Can never work: refused, naming what is there.
		{".hard", noHard},
		{`.["hard"]`, noHard},
		{`."hard"`, noHard},
		{`has("hard")`, noHard},
		{".hard?", noHard},
		{".hard // false", noHard},
		{"(.hard // .force) == true", noHard},
		{".force or .hard", noHard},
		{".hard | not", noHard},
		{".hard == null", noHard},
		{"if .hard then true else false end", noHard},
		{". as $all | $all.hard", noHard},
		{"{f: .hard} | .f", noHard},
		{`"hard" as $k | .[$k]`, noHard},
		{"[.hard] | any", noHard},
		{`"\(.hard)" == "true"`, noHard},
		{"select(.hard)", noHard},
		{"try .hard catch false", noHard},
		{"reduce .hard as $x (0; . + 1)", noHard},
		{"{f: .force} | .g", `has no "g"; it has f`},
		{".input.titel", `Patch has no field "titel"; it has title, count, state, owner, owners, extra`},
		{".input.owner.nam", `Owner has no field "nam"; it has name, tags`},
		{`.input.owners | any(.nam == "x")`, `Owner has no field "nam"`},
		{`.input.owners[].nam`, `Owner has no field "nam"`},
		{".input.owners.name", ".input.owners is a list ([Owner!])"},
		{".names.x", ".names is a list ([String!])"},
		{".days.x", ".days is a number (Int)"},
		{".days[]", ".days is a number (Int)"},
		{`.state == "OPNE"`, `State has no value "OPNE"; it has OPEN, CLOSED`},
		{`.input.state != "GONE"`, `State has no value "GONE"`},
		{`.state | IN("OPEN", "GONE")`, `State has no value "GONE"`},
		{`.days == "3"`, `.days is a number (Int), compared with "3"`},
		{`.force == "true"`, `.force is a boolean (Boolean), compared with "true"`},
		{`.names == "x"`, `.names is a list ([String!]), compared with "x"`},
		{`.input.title > 3`, `.input.title is text (String), compared with 3`},
		{`"3" == .days`, `.days is a number (Int), compared with "3"`},
	} {
		for _, flatten := range []int{0, 1, 2} {
			_, err := genWith(t, confirmSDL, Config{InputObjects: InputObjects{Flatten: &flatten}}, Hook(named), Hook(func(m *Model) error {
				m.Field("drop").Confirm = &commandspec.Confirm{When: tc.when}
				return nil
			}))
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("Flatten %d: %s: refused: %v", flatten, tc.when, err)
			case tc.want != "" && err == nil:
				t.Errorf("Flatten %d: %s: passes generation", flatten, tc.when)
			case tc.want != "" && !strings.Contains(err.Error(), tc.want), tc.want != "" && !strings.Contains(err.Error(), "command drop: Confirm.When "+tc.when):
				t.Errorf("Flatten %d: %s: error %q does not say %q", flatten, tc.when, err, tc.want)
			}
		}
	}
}
