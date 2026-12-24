package commandgen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// P8: things whose Go names are one get none of them the plain name, so that a
// new one before the old cannot take its place.
func TestNamesThatAreOneInGo(t *testing.T) {
	t.Parallel()
	sdl := func(turned bool) string {
		pair := func(a, b string) string {
			if turned {
				a, b = b, a
			}
			return a + " " + b
		}
		return "enum Level { LOW " + pair("high", "HIGH") + " }\ntype Row { " + pair("userId: ID!", "userID: String!") + " " + pair("theBox: Box", "the_box: Box") + " }\ntype Box { a: Int }\ninput In { " +
			pair("ownerId: ID", "ownerID: ID") + " }\ntype Query { rows(" + pair("aB: Level", "a_b: Level") + " in: In): Row! }"
	}
	var both [2]string
	for i, turned := range []bool{false, true} {
		res := built(t, "scalar X\n"+strings.Replace(sdl(turned), "type Row {", "type Row { x: X ", 1), "X", commandspec.ArgString, func(m *Model) error {
			m.App.Name = "acme"
			m.Field("rows").Confirm = &commandspec.Confirm{If: "Asks"}
			return steps(m.Select(m.Field("rows"), "userId userID theBox { a } the_box { a }"), m.Document("Mine", "query($xY: Level, $x_y: Level) { rows(aB: $xY, a_b: $x_y) { userId userID } }"))
		})
		text := strings.Join(strings.Fields(string(res.Files["types_gen.go"])), " ")
		for _, want := range []string{`Level_HIGH Level = "HIGH"`, `Level_high Level = "high"`, `LevelLow Level = "LOW"`, `UserID_userId commands.ID`, `UserID_userID string`, `OwnerID_ownerID`, `AB_a_b`, `AB_aB`, `TheBox_the_box *RowsResultTheBox_the_box`, `XY_xY *Level`, `XY_x_y *Level`} {
			if !strings.Contains(text, want) {
				t.Errorf("nothing says %s", want)
			}
		}
		for _, plain := range []string{"LevelHigh ", " UserID ", " OwnerID ", " AB ", " TheBox ", "UserID2"} {
			if strings.Contains(text, plain) {
				t.Errorf("%s stands for one of two", plain)
			}
		}
		lines := strings.Split(string(res.Files["types_gen.go"]), "\n")
		slices.Sort(lines)
		both[i] = strings.Join(strings.Fields(strings.Join(lines, "\n")), " ")
	}
	if both[0] != both[1] {
		t.Error("the order in the schema changes a name")
	}
}

// P8, for what stands above the fields: commands and types.
func TestCommandsAndTypesThatAreOneInGo(t *testing.T) {
	t.Parallel()
	res := built(t, "scalar X\nenum state { ON }\nenum State { OFF }\ntype Query { x: X a(s: state): Int b(s: State): Int }", "X", commandspec.ArgString, func(m *Model) error {
		return steps(m.Rename("a", "to do"), m.Rename("b", "to-do"))
	})
	text := strings.Join(strings.Fields(string(res.Files["types_gen.go"])), " ")
	for _, want := range []string{"type ToDo_to_doVars ", "type ToDo_todoVars ", "type State_state ", "type State_State ", "State_stateOn State_state"} {
		if !strings.Contains(text, want) {
			t.Errorf("nothing says %s in\n%s", want, text)
		}
	}
}
