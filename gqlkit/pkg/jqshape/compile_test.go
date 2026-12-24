package jqshape

import (
	"strings"
	"testing"

	"github.com/itchyny/gojq"
)

// TestCompileKnowsTheFormats: jq says of a format it does not have only as it
// runs, so Compile has a list of them, which must be jq's own.
func TestCompileKnowsTheFormats(t *testing.T) {
	names := []string{"@foo", "@CSV", "@base32", "@base32d", "@yaml", "@xml", "@markdown"}
	for f := range formats {
		names = append(names, f)
	}
	for _, f := range names {
		for _, text := range []string{f, f + ` "\(.)"`, `if . then ` + f + ` else 1 end`, `def f: [` + f + `]; f`, `{a: ` + f + `}`, `.[(` + f + `)]?`, `reduce . as $x (1; ` + f + `)`, `"\(` + f + `)"`} {
			q, err := gojq.Parse(text)
			if err != nil {
				t.Fatal(text, err)
			}
			_, err = Compile(q, nil)
			if (err == nil) != KnownFormat(f) || err != nil && !strings.Contains(err.Error(), "format not defined: "+f) {
				t.Errorf("%s: %v", text, err)
			}
		}
		q, _ := gojq.Parse(f)
		out, _ := q.Run("YQ==").Next()
		if err, _ := out.(error); (err != nil && strings.Contains(err.Error(), "format not defined")) == KnownFormat(f) {
			t.Errorf("%s: jq says %v, the list has it %v", f, out, KnownFormat(f))
		}
	}
}
