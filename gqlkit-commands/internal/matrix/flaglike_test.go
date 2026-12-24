package matrix

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// flagLike are words that look like flags, and whether "=" is needed to give one
// as a value: a script whose variable is empty writes --name --dry-run, and must
// not make a thing of that name.
var flagLike = []struct {
	word string
	// asks says that only a command that asks has the flag.
	asks, refused bool
}{
	{"--dry-run", false, true}, {"--k", false, true}, {"--k=x", false, true}, {"--v", false, true},
	{"--nonsense", false, true}, {"--nonsense=1", false, true}, {"--", false, true}, {"---", false, true},
	{"-y", true, true}, {"-x", false, false}, {"-", false, false}, {"-yes", false, false}, {"-1", false, false},
}

// TestFlagLikeValues gives every kind each of them as the next word, behind "="
// and as a word after --, and to the runner's own flags.
func TestFlagLikeValues(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	var runs []job
	a := app{name: "flaglike", sdl: sdl(kinds, places)}
	add := func(what, command string, args []string, refused bool, sent string) {
		line := run{App: a.name, Command: command, Args: args}
		runs = append(runs, job{line, func(got seen) {
			right := got.Exit == 0 && len(got.Sent) == 1 && same(string(got.Sent[0]), sent)
			if refused {
				right = got.Exit == 2 && len(got.Sent) == 0 && got.Out == ""
			}
			if !right || got.Panic != "" {
				report.add(what, fmt.Sprintf("$ %s\ngot       exit %d %s %s\nexpected  refused %t, %s", line.line(), got.Exit, got.Sent, got.fault(), refused, sent))
			}
		}})
	}
	for _, p := range places[:2] {
		for _, k := range kinds {
			if k.word == "" {
				continue // a switch takes no word
			}
			for _, asks := range []bool{false, true} {
				name := fmt.Sprintf("%s%sAsks%t", k.name, p.name, asks)
				hows := []string{"", "Word"}
				if k.name == "j" || k.name == "p" {
					hows = hows[:1] // JSON is no word
				}
				for _, how := range hows {
					a.recipes = append(a.recipes, recipe{name + how, field(k, p), func(m *commandgen.Model, c *commandspec.Command) error {
						if asks {
							c.Confirm = &commandspec.Confirm{Message: "sure?"}
						}
						if how == "" {
							return nil
						}
						return m.Positional(c, p.path)
					}})
				}
				yes := func(args ...string) []string {
					if asks {
						return append([]string{"--yes"}, args...)
					}
					return args
				}
				for _, w := range flagLike {
					// The value it is, if it is one of the type.
					sent, no := k.wordly(p, w.word)
					what := k.name + " | " + w.word
					add(what+" as the next word", name, yes("--v", w.word), no || w.refused && (asks || !w.asks), sent)
					add(what+" behind =", name, yes("--v="+w.word), no, sent)
					if len(hows) > 1 {
						add(what+" as a word after --", name+"Word", yes("--", w.word), no, sent)
					}
				}
			}
		}
	}
	for _, flag := range []string{"--jq", "-o", "--output"} {
		for _, w := range flagLike {
			if w.refused && !w.asks {
				add(flag+" | "+w.word, "stopAskstrue", []string{"--yes", flag, w.word}, true, "")
			}
		}
	}
	program := compile(t, []app{a}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	program.play(t, slices.Values(runs))
	t.Logf("%d command lines", len(runs))
}

// wordly is what is sent for a word, or that it is no value of the kind.
func (k kind) wordly(p place, word string) (sent string, no bool) {
	text, _ := json.Marshal(word)
	v := string(text)
	switch {
	case k.is("Int"), k.is("Float"):
		v, no = word, word != "-1"
	case k.is("JSON"):
		v, no = word, !json.Valid([]byte(word))
	case k.is("Level"), k.is("DateTime"), strings.HasPrefix(k.typ, "[Level"), strings.HasPrefix(k.typ, "[Part"):
		return "", true
	case strings.HasPrefix(k.typ, "["):
		v = "[" + v + "]"
	}
	if no {
		return "", true
	}
	if p.object() {
		return `{"x":{"v":` + v + `}}`, false
	}
	return `{"v":` + v + `}`, false
}
