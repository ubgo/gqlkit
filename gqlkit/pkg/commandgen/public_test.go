package commandgen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestEveryNamesakeIsNamed: a field with the name of a secret one, which no
// hook speaks of, fails the generation. "api graphql" once showed the token of
// a second type, which was as secret.
func TestEveryNamesakeIsNamed(t *testing.T) {
	t.Parallel()
	const sdl = `type Sess { token: String } type Login { token: String } type Badge { token: Int box: Box } type Box { id: ID } type Tray { box: String }
interface Any { token: String } type Kept implements Any { token: String }
type Query { sess: Sess login: Login badge: Badge any: Any tray: Tray }`
	for name, tc := range map[string]struct{ fields, public, says []string }{
		"unnamed": {[]string{"Sess.token"}, nil, []string{
			"4 field(s) have the name of a secret one (Sess.token)",
			`m.Secrets.Fields = append(m.Secrets.Fields, "Any.token", "Badge.token", "Kept.token", "Login.token")`,
			`m.Secrets.Public = append(m.Secrets.Public, "Any.token", "Badge.token", "Kept.token", "Login.token")`,
		}},
		"one left":                       {[]string{"Sess.token", "Login.token"}, []string{"Any.token", "Kept.token"}, []string{`m.Secrets.Public = append(m.Secrets.Public, "Badge.token")`}},
		"all named":                      {[]string{"Sess.token", "Login.token"}, []string{"Any.token", "Kept.token", "Badge.token"}, nil},
		"a pattern":                      {[]string{"Sess.token", "Login.token"}, []string{"*.token"}, nil},
		"a secret through its interface": {[]string{"Any.token"}, []string{"Sess.token", "Login.token", "Badge.token"}, nil},
		"an object is no secret":         {[]string{"Tray.box"}, nil, nil},
		"both lists":                     {[]string{"Sess.token"}, []string{"*.token", "Sess.token"}, []string{"Sess.token is both in Secrets.Public and secret"}},
		"nothing of that name":           {[]string{"Sess.token"}, []string{"*.token", "*.key"}, []string{`Secrets.Public: "*.key"`}},
		"a misspelt type":                {[]string{"Sess.token"}, []string{"*.token", "Bagde.token"}, []string{`Secrets.Public: "Bagde.token"`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := front(t, sdl, Config{}, Hook(func(m *Model) error {
				m.App.Name, m.Secrets = "acme", commandspec.Secrets{Fields: tc.fields, Public: tc.public}
				return nil
			}))
			if (err != nil) != (tc.says != nil) {
				t.Fatalf("the generation said %v", err)
			}
			for _, want := range tc.says {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the message lacks %s:\n%v", want, err)
				}
			}
		})
	}
}

// TestManyNamesakes: fifty of them are one error a person can read.
func TestManyNamesakes(t *testing.T) {
	t.Parallel()
	var sdl, query strings.Builder
	for i := range 51 {
		fmt.Fprintf(&sdl, "type T%02d { value: String }\n", i)
		fmt.Fprintf(&query, " t%d: T%02d", i, i)
	}
	_, err := front(t, sdl.String()+"type Query {"+query.String()+" }", Config{}, Hook(func(m *Model) error {
		m.App.Name, m.Secrets.Fields = "acme", []string{"T00.value"}
		return nil
	}))
	if err == nil {
		t.Fatal("generated")
	}
	lines := strings.Split(err.Error(), "\n")
	for _, line := range lines[1:] {
		if len(line) > 90 {
			t.Errorf("a line of %d characters: %s", len(line), line)
		}
	}
	if n := strings.Count(err.Error(), "T50.value"); n != 2 || len(lines) > 32 {
		t.Errorf("%d lines name T50.value %d times:\n%v", len(lines), n, err)
	}
}
