package commandgen

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEmptyValueDefault (blind test 7, I19): a value's Default "" is
// checked as any other default is: where the argument it fills refuses an
// empty text, each run without the flag was exit 2.
func TestEmptyValueDefault(t *testing.T) {
	t.Parallel()
	const sdl = `enum E { A } type Query { t(id: ID!, opt: ID, n: Int, f: Float, e: E, s: String!, tags: [String!]): Int }`
	var cases []fitCase
	for arg, refused := range map[string]string{
		"id": `Values["v"].Default`, "n": `Values["v"].Default`, "f": `Values["v"].Default`, "e": `Values["v"].Default`,
		"opt": "", "s": "", "tags": "",
	} {
		cases = append(cases, fitCase{name: arg, want: refused, set: func(m *Model) error {
			m.Values["v"] = &commandspec.Value{Default: commandspec.Ptr("")}
			return m.Fill(m.Field("t"), arg, "v")
		}})
	}
	runFits(t, sdl, cases)
}
