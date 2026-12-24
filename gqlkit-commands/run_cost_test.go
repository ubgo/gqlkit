package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// wideRun is a command line, on a list, that both grow with n.
type wideRun struct {
	sdl  func(n int) string
	args func(n int) []string
	hook commandgen.Option
	code int // the exit code; 0 when not set
}

// each is n texts, made by format from a number, joined.
func each(n int, format, sep string) string {
	texts := make([]string, n)
	for i := range texts {
		texts[i] = strings.ReplaceAll(format, "#", fmt.Sprint(i))
	}
	return strings.Join(texts, sep)
}

// wordsOf is a command's name and n more words, made by format.
func wordsOf(format string, first ...string) func(n int) []string {
	return func(n int) []string {
		return append(append([]string{}, first...), strings.Split(each(n, format, "\n"), "\n")...)
	}
}

func only(args ...string) func(int) []string { return func(int) []string { return args } }

func wideArgs(typ string) func(int) string {
	return func(n int) string { return "type Query { find(" + each(n, "a#: "+typ, " ") + "): Int }" }
}

func wideInput(typ string) func(int) string {
	return func(n int) string {
		return "type Query { find(in: In!): Int } input In { " + each(n, "a#: "+typ, " ") + " }"
	}
}

func wideEnum(n int) string {
	return "type Query { find(e: [E!]): Int } enum E { " + each(n, "V#", " ") + " }"
}

func wideQuery(n int) string { return "type Query { " + each(n, "find#(a: Int): Int", " ") + " }" }

// wideRuns are the things a run has many of.
func wideRuns() map[string]wideRun {
	fields := func(n int) string { return "{" + each(n, `"a#":1`, ",") + "}" }
	defaults := func(n int) string {
		return "type Query { find(in: In!): Int } input In { " + each(n, "a#: Int! = 3", " ") + " }"
	}
	objects := func(n int) string {
		return "type Query { find(" + each(n, "a#: In!", " ") + "): Int } input In { x: Int! y: Int = 1 }"
	}
	secretArgs := func(m *commandgen.Model) error {
		for _, a := range m.Field("find").Args {
			a.Secret = a.Kind == commandspec.ArgString
		}
		return nil
	}
	valued := func(v commandspec.Value) commandgen.Option {
		return hook(func(m *commandgen.Model) error {
			for _, a := range m.Field("find").Args {
				if a.Name == "in" {
					continue // the object whose fields have the flags
				}
				own := v
				own.Flag = commandspec.Ptr("v-" + a.Name)
				m.Values[a.Name] = &own
				if err := m.Fill(m.Field("find"), a.Name, a.Name); err != nil {
					return err
				}
			}
			return nil
		})
	}
	words := hook(func(m *commandgen.Model) error {
		for i, a := range m.Field("find").Args {
			a.Positional = i + 1
		}
		return nil
	})
	confirms := hook(func(m *commandgen.Model) error {
		m.Field("find").Confirm = &commandspec.Confirm{Message: "Find {a1} and {a2}?", When: ".a1 > 0"}
		return nil
	})
	return map[string]wideRun{
		"words given":                  {sdl: wideArgs("Int!"), args: wordsOf("1", "find"), hook: words},
		"words left out":               {sdl: wideArgs("Int!"), args: only("find"), hook: words, code: 2},
		"words in help":                {sdl: wideArgs("Int!"), args: only("find", "--help"), hook: words},
		"flags before the command":     {sdl: wideArgs("Int"), args: func(n int) []string { return append(wordsOf("--a#=1")(n), "find") }},
		"flags with their value apart": {sdl: wideArgs("Int"), args: func(n int) []string { return append([]string{"find"}, strings.Fields(each(n, "--a# 1", " "))...) }},
		"flags apart, before":          {sdl: wideArgs("Int"), args: func(n int) []string { return append(strings.Fields(each(n, "--a# 1", " ")), "find") }},
		"switches given":               {sdl: wideArgs("Boolean"), args: wordsOf("--a#", "find")},
		"defaults of fields in help":   {sdl: defaults, args: only("find", "--help")},
		"defaults of fields described": {sdl: defaults, args: only("describe", "find")},
		"fields left out of JSON":      {sdl: wideInput("Int!"), args: only("find", "--in-json", "{}"), code: 2},
		"objects given":                {sdl: objects, args: wordsOf("--a#-x=1", "find")},
		"objects left out":             {sdl: objects, args: only("find"), code: 2},
		"objects in help":              {sdl: objects, args: only("find", "--help")},
		"objects described":            {sdl: objects, args: only("describe", "find")},
		"secrets in a dry run":         {sdl: wideArgs("String"), args: only("find", "--dry-run", "--a0-stdin"), hook: hook(secretArgs)},
		"secrets left out":             {sdl: wideArgs("String!"), args: only("find"), hook: hook(secretArgs), code: 2},
		"secrets in help":              {sdl: wideArgs("String!"), args: only("find", "--help"), hook: hook(secretArgs)},
		"values given":                 {sdl: wideArgs("Int!"), args: wordsOf("--v-a#=1", "find"), hook: valued(commandspec.Value{})},
		"values left out":              {sdl: wideArgs("Int"), args: only("find"), hook: valued(commandspec.Value{})},
		"defaults of values":           {sdl: wideArgs("Int!"), args: only("find"), hook: valued(commandspec.Value{Default: commandspec.Ptr("1")})},
		"values in help":               {sdl: wideArgs("Int!"), args: only("find", "--help"), hook: valued(commandspec.Value{})},
		"values described":             {sdl: wideArgs("Int!"), args: only("describe", "find"), hook: valued(commandspec.Value{})},
		"values of fields":             {sdl: wideInput("Int!"), args: only("find"), hook: valued(commandspec.Value{Default: commandspec.Ptr("1")})},
		"arguments beside a question":  {sdl: wideArgs("Int"), args: wordsOf("--a#=1", "find", "--yes"), hook: confirms},
		"list items":                   {sdl: func(int) string { return "type Query { find(e: [Int!]): Int }" }, args: wordsOf("--e=#", "find")},
		"objects in a list":            {sdl: func(int) string { return "type Query { find(e: [In!]): Int } input In { x: Int! }" }, args: wordsOf(`--e={"x":#}`, "find")},
		"enum fields in help": {sdl: func(n int) string {
			return "type Query { find(in: In!): Int } input In { " + each(n, "a#: E", " ") + " } enum E { A B }"
		}, args: only("find", "--help")},
		"enums in help": {sdl: func(n int) string {
			return "type Query { find(in: In!): Int } input In { " + each(n, "a#: E#", " ") + " } " + each(n, "enum E# { A B }", " ")
		}, args: only("find", "--help")},
		"enums in JSON": {sdl: func(n int) string {
			return "type Query { find(in: In!): Int } input In { " + each(n, "a#: E#", " ") + " } " + each(n, "enum E# { A B }", " ")
		}, args: func(n int) []string { return []string{"find", "--in-json", "{" + each(n, `"a#":"A"`, ",") + "}"} }},
		"raw variables": {sdl: wideArgs("Int"), args: func(n int) []string {
			return append([]string{"api", "graphql", "--query", "query(" + each(n, "$a#: Int", " ") + ") { find(" + each(n, "a#: $a#", " ") + ") }"}, strings.Split(each(n, "--var=a#=1", "\n"), "\n")...)
		}},
		"raw variables of enums": {sdl: func(n int) string {
			return "type Query { find(" + each(n, "a#: E#", " ") + "): Int } " + each(n, "enum E# { A B }", " ")
		}, args: func(n int) []string {
			return append([]string{"api", "graphql", "--query", "query(" + each(n, "$a#: E#", " ") + ") { find(" + each(n, "a#: $a#", " ") + ") }"}, strings.Split(each(n, "--var=a#=A", "\n"), "\n")...)
		}},
		"groups": {sdl: wideQuery, args: only("g1", "find", "--a", "1"), hook: hook(func(m *commandgen.Model) error {
			for i, c := range m.Commands {
				c.Name = fmt.Sprintf("g%d find", i)
			}
			return nil
		})},
		"commands of one group": {sdl: wideQuery, args: only("g", "find1", "--a", "1"), hook: hook(func(m *commandgen.Model) error {
			for _, c := range m.Commands {
				c.Name = "g " + c.Name
			}
			return nil
		})},
		"commands, a flag before":    {sdl: wideQuery, args: only("--a", "1", "find1")},
		"commands on llms":           {sdl: wideQuery, args: only("describe", "--llms")},
		"commands completed":         {sdl: wideQuery, args: only("__complete", "fi")},
		"flags completed":            {sdl: wideArgs("Int"), args: only("__complete", "find", "--a")},
		"arguments given":            {sdl: wideArgs("Int"), args: wordsOf("--a#=1", "find")},
		"needed arguments given":     {sdl: wideArgs("Int!"), args: wordsOf("--a#=1", "find")},
		"arguments left out":         {sdl: wideArgs("Int"), args: only("find")},
		"defaults left out":          {sdl: wideArgs("Int = 3"), args: only("find")},
		"arguments of a dry run":     {sdl: wideArgs("Int!"), args: wordsOf("--a#=1", "find", "--dry-run")},
		"arguments in help":          {sdl: wideArgs("Int!"), args: only("find", "--help")},
		"arguments described":        {sdl: wideArgs("Int!"), args: only("describe", "find")},
		"needed fields given":        {sdl: wideInput("Int!"), args: wordsOf("--a#=1", "find")},
		"fields given":               {sdl: wideInput("Int"), args: wordsOf("--a#=1", "find")},
		"fields given in JSON":       {sdl: wideInput("Int!"), args: func(n int) []string { return []string{"find", "--in-json", fields(n)} }},
		"needed fields in help":      {sdl: wideInput("Int!"), args: only("find", "--help")},
		"needed fields described":    {sdl: wideInput("Int!"), args: only("describe", "find")},
		"needed fields left out":     {sdl: wideInput("Int!"), args: only("find"), code: 2},
		"enum items given":           {sdl: wideEnum, args: wordsOf("--e=V#", "find")},
		"enum items in another case": {sdl: wideEnum, args: wordsOf("--e=v#", "find")},
		"enum items in one flag":     {sdl: wideEnum, args: func(n int) []string { return []string{"find", "--e", each(n, "V#", ",")} }},
		"enum values in help":        {sdl: wideEnum, args: only("find", "--help")},
		"commands":                   {sdl: wideQuery, args: only("find1", "--a", "1")},
		"commands in help":           {sdl: wideQuery, args: only("--help")},
		"commands described":         {sdl: wideQuery, args: only("describe")},
	}
}

// cost is the least time, of three, to mount the list made for size n and run
// its command line.
func (w wideRun) cost(t *testing.T, list []byte, n int) time.Duration {
	t.Helper()
	args, least := w.args(n), time.Duration(0)
	for range 3 {
		l, out := decodeList(t, list), strings.Builder{}
		start := time.Now()
		a, err := Mount(&cobra.Command{Use: "acme"}, l, Options{
			Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
				return &Response{Data: json.RawMessage(`{"find":1,"find1":1}`)}, nil
			},
			Stdin: strings.NewReader("s3"), Stdout: &out, Stderr: &out, Terminal: &Terminal{},
		})
		if err != nil {
			t.Fatal(err)
		}
		code := a.Run(args)
		took := time.Since(start)
		if code != w.code {
			t.Fatalf("n %d: exit %d, not %d: %.300s", n, code, w.code, out.String())
		}
		if least == 0 || took < least {
			least = took
		}
	}
	return least
}

// Blind test 9 (K63, class guard): the time of a run grew with the square of
// the arguments, input fields and enum items: 2000 fields took seconds. For
// each thing a command line or a list has many of, eight times as many take
// about eight times as long, to generate and to run, never 24 (a square is
// 64). A few are measured at a time, since many at once share one garbage
// collector, which made linear ones look like squares. A busy machine gets
// more tries, the later ones alone, and the least time of them all counts.
func TestARunCostsItsSize(t *testing.T) {
	matrix(t)
	const few, many, most, tries, atOnce = 250, 2000, 24, 6, 6
	places, alone := make(chan struct{}, atOnce), sync.RWMutex{}
	for name, w := range wideRuns() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			made, ran := [2]time.Duration{1 << 62, 1 << 62}, [2]time.Duration{1 << 62, 1 << 62}
			measure := func(i, n int) {
				start := time.Now()
				list := w.list(t, n)
				made[i] = min(made[i], time.Since(start))
				ran[i] = min(ran[i], w.cost(t, list, n))
			}
			for try := range tries {
				func() {
					if try > 0 {
						alone.Lock()
						defer alone.Unlock()
					} else {
						places <- struct{}{}
						defer func() { <-places }()
						alone.RLock()
						defer alone.RUnlock()
					}
					measure(0, few)
					measure(1, many)
				}()
				if made[1] < most*made[0] && ran[1] < most*ran[0] {
					return
				}
			}
			t.Errorf("%d are generated in %s and run in %s, %d in %s and %s: more than %d times as long", few, made[0], ran[0], many, made[1], ran[1], most)
		})
	}
}

func (w wideRun) list(t *testing.T, n int) []byte {
	t.Helper()
	opt := w.hook
	if opt == nil {
		opt = hook(func(*commandgen.Model) error { return nil })
	}
	return genListWith(t, w.sdl(n), commandgen.Config{}, opt)
}
