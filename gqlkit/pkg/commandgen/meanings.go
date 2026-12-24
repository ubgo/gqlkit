package commandgen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// wordsBefore is what the describe.json of the package that is replaced says of
// a command's flags and words.
type wordsBefore struct {
	Commands []struct {
		Name, Operation   string
		Flags, Positional []struct{ Flag, Arg string }
	}
}

// checkMeanings refuses a flag, or a word, that meant one argument in the
// package it replaces and would mean another now, while the first is still
// there: a new argument of the API can take the flag of an old one, and a script
// that types it would send its value elsewhere, exit 0.
func (res *Result) checkMeanings(dir string) error {
	var before wordsBefore
	b, err := os.ReadFile(filepath.Join(dir, describeFile))
	if err != nil || json.Unmarshal(b, &before) != nil {
		return nil // a first generation, or a file of another shape
	}
	g, now := res.Model.g, map[string]*commandspec.Command{}
	for _, c := range g.list.Commands {
		if !added(c) {
			now[c.Name+"\n"+c.Field] = c
		}
	}
	var errs []error
	for _, old := range before.Commands {
		c := now[old.Name+"\n"+old.Operation]
		if c == nil {
			continue
		}
		byName, byFlag := map[string]*commandspec.Arg{}, map[string]*commandspec.Arg{}
		for _, a := range c.Args {
			byName[a.Name], byFlag[typedFlag(a)] = a, a
		}
		for _, f := range old.Flags {
			was, a := byName[f.Arg], byFlag[f.Flag]
			if was != nil && a != nil && a != was && has(was) && !g.choseFlag[a] && !g.choseFlag[was] {
				errs = append(errs, fmt.Errorf("command %s: --%s was %s and would be %s, so a script that types it would send its value elsewhere; settle it in a hook. The old meaning: c.Arg(%q).Flag = %q, and c.Arg(%q).Flag = another name. The new one: c.Arg(%q).Flag = %q, or any name but the generated --%s",
					c.Name, f.Flag, was.Name, a.Name, was.Name, strings.TrimSuffix(f.Flag, stdinSuffix), a.Name, was.Name, "old-"+a.Flag, typedFlag(was)))
			}
		}
		for i, a := range c.PositionalArgs() {
			if i >= len(old.Positional) || old.Positional[i].Arg == a.Name {
				continue
			}
			if was := byName[old.Positional[i].Arg]; was != nil && has(was) {
				errs = append(errs, fmt.Errorf("command %s: the word %d was %s and would be %s, so a script would send its value elsewhere; give m.Positional the old order, or remove %s in the output folder where the new one is meant",
					c.Name, i+1, was.Name, a.Name, describeFile))
				break
			}
		}
	}
	return errors.Join(errs...)
}
