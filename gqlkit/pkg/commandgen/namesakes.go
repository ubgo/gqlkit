package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lines of the summary about what a hook said of one thing and left open for
// another of the same name.

// namesakes tells the arguments and input fields that have the name of a secret
// one and are not secret themselves: their flags show the value.
func (g *generator) namesakes() []string {
	secret, open := map[string][]string{}, map[string][]string{}
	for key := range g.secretTypes {
		at := strings.LastIndex(key, ".")
		secret[key[at+1:]] = append(secret[key[at+1:]], key[:at])
	}
	add := func(place, name string) {
		if secret[name] != nil && !g.secretTypes[place+"."+name] && !slices.Contains(open[name], place) {
			open[name] = append(open[name], place)
		}
	}
	seen := map[string]bool{}
	var walk func(typeName string)
	walk = func(typeName string) {
		in := g.inputType(typeName)
		if in == nil || seen[typeName] {
			return
		}
		seen[typeName] = true
		for _, f := range in.Fields {
			if g.inputType(f.Type.Name()) == nil {
				add(in.Name, f.Name)
			}
			walk(f.Type.Name())
		}
	}
	for _, c := range g.list.Commands {
		for _, a := range c.Args {
			if a.Field != "" {
				continue
			}
			typeName := g.typeOf(c, a).Name()
			if g.inputType(typeName) == nil && has(a) {
				add(c.Kind+" "+c.Field, a.Name)
			}
			walk(typeName)
		}
	}
	var lines []string
	for _, name := range sortedKeys(open) {
		slices.Sort(secret[name])
		slices.Sort(open[name])
		lines = append(lines, fmt.Sprintf("%s is secret in %s, and not in %s: a value there is typed and shown; mark it Secret (or SecretFields) if it is one", name, joinAnd(secret[name]), joinAnd(open[name])))
	}
	return lines
}

// filledAll tells which commands each FillAll fills, and which it does not: one
// without the argument sends no scope, and the API may have renamed it.
func (g *generator) filledAll() []string {
	var lines []string
	for _, all := range g.fillAll {
		var fills, not []string
		for _, c := range g.list.Commands {
			if added(c) {
				continue
			}
			a, err := argOf("FillAll", c, all.arg)
			if err == nil && a.Fill != nil && *a.Fill == all.fill() {
				fills = append(fills, c.Name)
			} else {
				not = append(not, c.Name)
			}
		}
		line := fmt.Sprintf("FillAll(%q, %q) fills %s", all.arg, all.code, strings.Join(fills, ", "))
		if len(not) > 0 {
			line += "; not " + strings.Join(not, ", ")
		}
		lines = append(lines, line)
	}
	return lines
}

// fillAll is one call of Model.FillAll.
type fillAll struct{ arg, code string }

func (f fillAll) fill() commandspec.Fill { return commandspec.Fill{Code: f.code, All: true} }
