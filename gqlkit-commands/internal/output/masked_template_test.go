package output

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestTemplateOverMask (class guard): everything a template can do with an
// object, a list, a number or a text × the value masked, which prints the
// mask and never fails, and × the same action on an open value beside a
// mask, which gives what it gives with no mask in the answer.
func TestTemplateOverMask(t *testing.T) {
	t.Parallel()
	const open = `{"v":{"a":{"b":"x"},"n":7,"l":["p","q"],"t":"text","f":1.5}`
	run := func(text, data string) (string, error) {
		v, err := Decode([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		err = Write(&b, v, Options{Mask: "***", Format: commandspec.Format{Kind: commandspec.FormatTemplate, Text: text}})
		return b.String(), err
	}
	for text, masked := range map[string]string{
		`{{.v.a.b}}`: "***", `{{.v}}`: "***", `{{(.v.a).b}}`: "***",
		`{{with .v.a}}{{.b}}{{end}}`: "***", `{{$x := .v.a}}{{$x.b}}`: "***",
		`{{range .v.l}}[{{.}}]{{end}}`: "[***]", `{{range $i, $x := .v.l}}{{$i}}{{$x}}{{end}}`: "0***",
		`{{range .v.l}}{{.}}{{else}}none{{end}}`: "***",
		`{{index .v.l 1}}`:                       "***", `{{index .v "t"}}`: "***", `{{index .v.a "b"}}`: "***",
		`{{slice .v.t 1 3}}`: "***", `{{slice .v.l 0 1}}`: "***",
		`{{if gt .v.n 3}}big{{else}}small{{end}}`: "small", `{{if eq .v.n 7 8}}y{{else}}n{{end}}`: "n",
		`{{if ne .v.t "text"}}y{{else}}n{{end}}`: "y", `{{if lt .v.f 2.0}}y{{else}}n{{end}}`: "n",
		`{{if and .v.n (le .v.n 7)}}y{{else}}n{{end}}`: "n", `{{if ge .v.n 7}}y{{else}}n{{end}}`: "n",
		`{{printf "%d %v %s %#v %x" .v.n .v.a .v.t .v.t .v.t}}`: "*** *** *** *** ***",
		`{{.v.t | printf "%q"}}`:                                "***", `{{html .v.t}}{{js .v.t}}`: "******", `{{print .v.a}}`: "***",
		`{{define "x"}}{{range .l}}{{.}}{{end}}{{end}}{{template "x" .v}}`: "***",
	} {
		if got, err := run(text, `{"v":"***","w":1}`); err != nil || got != masked {
			t.Errorf("%s over a mask: %q %v, want %q", text, got, err, masked)
		}
		plain, plainErr := run(text, open+`}`)
		beside, besideErr := run(text, open+`,"w":"***"}`)
		if plainErr != nil || besideErr != nil || plain != beside {
			t.Errorf("%s: %q %v beside a mask, %q %v without", text, beside, besideErr, plain, plainErr)
		}
	}
	// A template that fails over an open value says so in the same words.
	for _, text := range []string{`{{index .v.l 9}}`, `{{gt .v.n "a"}}`, `{{range .v.t}}{{end}}`, `{{.v.t.x}}`} {
		_, plain := run(text, open+`}`)
		_, beside := run(text, open+`,"w":"***"}`)
		if plain == nil || beside == nil || plain.Error() != beside.Error() {
			t.Errorf("%s: %v beside a mask, %v without", text, beside, plain)
		}
	}
}
