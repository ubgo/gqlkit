package commandgen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// packageBefore is what the describe.json of the package that is replaced says
// of the flags and words of its commands.
type packageBefore struct {
	RunnerFlags []struct{ Key, Flag string }
	Commands    []commandBefore
	Enums       map[string][]string
}

type commandBefore struct {
	Name, Kind, Operation string
	Flags, Positional     []argBefore
	RunnerFlags           []string
}

type argBefore struct {
	Flag, Arg, Type string
	Choices         []string
}

// meaning is what a flag of a command does: it gives an argument, by its name,
// or is one of the runner's, by its key.
type meaning struct{ arg, runner string }

func (m meaning) String() string {
	if m.arg != "" {
		return "argument " + m.arg
	}
	return "the runner's " + m.runner + " flag"
}

// checkMeanings refuses a flag, or a word, that would mean something else than in
// the package it replaces: the API's arguments and the runner's flags take names
// from each other, and a script would do another thing, exit 0. What a hook or
// Config.Flags names is a decision and passes, and so does an argument that takes
// the flag of one the API no longer has, as a renamed one does.
func (res *Result) checkMeanings(dir string) error {
	var before packageBefore
	b, err := os.ReadFile(filepath.Join(dir, describeFile))
	if err != nil || json.Unmarshal(b, &before) != nil {
		return nil // a first generation, or a file of another shape
	}
	g, now := res.Model.g, map[string]*commandspec.Command{}
	for _, c := range g.list.Commands {
		now[c.Name] = c
	}
	keys := map[string]string{} // of the runner's flags, by the names they had
	for _, f := range before.RunnerFlags {
		keys[f.Flag] = f.Key
	}
	documents := documentsIn(dir)
	var errs []error
	for _, old := range before.Commands {
		switch c := now[old.Name]; {
		case c == nil || old.Operation == "" || added(c):
		case c.Field != old.Operation || c.Kind != old.Kind:
			errs = append(errs, g.checkNameMeaning(c, old))
		default:
			errs = append(errs, g.checkFlagMeanings(c, old, keys), g.checkWordMeanings(c, old), g.checkChoiceMeanings(c, old, before.Enums), g.checkAnswerNames(c, documents[[2]string{old.Name, old.Operation}]))
		}
	}
	return errors.Join(errs...)
}

// checkNameMeaning refuses a command's name that would call another field, while
// its own is still there.
func (g *generator) checkNameMeaning(c *commandspec.Command, old commandBefore) error {
	at := slices.IndexFunc(g.list.Commands, func(x *commandspec.Command) bool { return x.Field == old.Operation && x.Kind == old.Kind })
	if at < 0 || g.nameIsHooks(c) || g.nameIsHooks(g.list.Commands[at]) {
		return nil
	}
	pin := func(kind, field string) string {
		method := "Query"
		if kind == commandspec.KindMutation {
			method = "Mutation"
		}
		return fmt.Sprintf("m.%s(%q).Name = %q", method, field, c.Name)
	}
	return fmt.Errorf("the command %q was %s %s and would be %s, so a script that types it would call another; settle it in a hook. The old meaning: %s. The new one: %s",
		c.Name, old.Kind, old.Operation, describeCmd(c), pin(old.Kind, old.Operation), pin(c.Kind, c.Field))
}

// clashNumber ends a name that ClashPrefix alone did not make free.
var clashNumber = regexp.MustCompile(`-\d+$`)

// meaningsOf are a command's flags as describe.json has them.
func meaningsOf(old commandBefore, keys map[string]string) map[string]meaning {
	out := map[string]meaning{}
	for _, f := range old.Flags {
		if f.Arg != "" {
			out[f.Flag] = meaning{arg: f.Arg}
		}
	}
	for _, name := range old.RunnerFlags {
		// One an argument had taken stands there as cli-limit, or cli-limit-2.
		plain := strings.TrimPrefix(name, commandspec.ClashPrefix)
		for _, was := range []string{name, plain, clashNumber.ReplaceAllString(plain, "")} {
			if key := keys[was]; key != "" {
				out[name] = meaning{runner: key}
				break
			}
		}
	}
	return out
}

// checkFlagMeanings compares every flag a command had with what it means now.
func (g *generator) checkFlagMeanings(c *commandspec.Command, old commandBefore, keys map[string]string) error {
	now, args := map[string]meaning{}, map[string]*commandspec.Arg{}
	for _, a := range c.Args {
		args[a.Name] = a
		if a.Flag != "" && !g.isRunnerLimit(c, a) {
			now[typedFlag(a)] = meaning{arg: a.Name}
		}
	}
	for _, f := range g.runnerFlags(c) {
		now[g.runnerName(c, f.key)] = meaning{runner: f.key}
	}
	before := meaningsOf(old, keys)
	var errs []error
	for _, flag := range sortedKeys(before) {
		was := before[flag]
		is, there := now[flag]
		if !there || is == was || g.choseFlag[args[was.arg]] || g.choseFlag[args[is.arg]] {
			continue
		}
		ways := ""
		switch {
		case was.runner != "" && is.runner != "": // only Config.Flags moves one to another
		case was.arg != "" && is.arg != "":
			if args[was.arg] != nil {
				ways = fmt.Sprintf("The old meaning: c.Arg(%q).Flag = %q, and c.Arg(%q).Flag = another name. The new one: c.Arg(%q).Flag = %q, or any name but the generated one",
					was.arg, strings.TrimSuffix(flag, stdinSuffix), is.arg, was.arg, "old-"+args[is.arg].Flag)
			}
		case g.namesRunner(c, was.runner+is.runner, keys):
		case is.arg != "":
			ways = fmt.Sprintf("The old meaning: c.Arg(%q).Flag = another name. The new one: another name for the runner's, Config.Flags[%q]", is.arg, was.runner)
		case is.runner == commandspec.FlagLimit && c.Paging.Limit == was.arg: // which it writes
		case args[was.arg] != nil:
			ways = fmt.Sprintf("The old meaning: another name for the runner's, Config.Flags[%q], and c.Arg(%q).Flag = %q. The new one: c.Arg(%q).Flag = %q, or any name but the generated one",
				is.runner, was.arg, strings.TrimSuffix(flag, stdinSuffix), was.arg, "old-"+strings.TrimSuffix(flag, stdinSuffix))
		default:
			ways = fmt.Sprintf("The argument is gone. For a flag nobody knows: another name for the runner's, Config.Flags[%q]", is.runner)
		}
		if ways != "" {
			errs = append(errs, fmt.Errorf("command %s: --%s was %s and would be %s, so a script that types it would do another thing; settle it in a hook. %s; or remove %s in the output folder once",
				c.Name, flag, was, is, ways, describeFile))
		}
	}
	return errors.Join(errs...)
}

// namesRunner is whether the app itself moved a flag of the runner's: another
// name in Config.Flags than before, or NoFlags.
func (g *generator) namesRunner(c *commandspec.Command, key string, keys map[string]string) bool {
	name, _, _ := commandspec.FlagFor(g.cfg.Flags, key)
	for had, k := range keys {
		if k == key && had != name {
			return true
		}
	}
	return slices.Contains(c.NoFlags, key)
}

// checkWordMeanings compares the places of the words. A hook gives them, so the
// first that moved is told, unless its argument is gone.
func (g *generator) checkWordMeanings(c *commandspec.Command, old commandBefore) error {
	for i, a := range c.PositionalArgs() {
		if i >= len(old.Positional) || old.Positional[i].Arg == a.Name {
			continue
		}
		if was := g.argAt(c, old.Positional[i].Arg); was != nil && has(was) {
			return fmt.Errorf("command %s: the word %d was %s and would be %s, so a script would send its value elsewhere; give m.Positional the old order, or remove %s in the output folder where the new one is meant",
				c.Name, i+1, was.Name, a.Name, describeFile)
		}
	}
	return nil
}

// checkChoiceMeanings refuses a new value of an enum that is an old one in
// another case. A flag takes a value in any case, so the word sent the old one
// until now.
func (g *generator) checkChoiceMeanings(c *commandspec.Command, old commandBefore, enums map[string][]string) error {
	had := map[string][]string{}
	for _, w := range old.Positional { // one without a flag; its choices are the enum's
		had[w.Arg] = enums[commandspec.NamedType(w.Type)]
	}
	for _, f := range old.Flags {
		had[f.Arg] = f.Choices
	}
	var errs []error
	for _, a := range c.Args {
		was := had[a.Name]
		for _, v := range a.Choices {
			sent, known := commandspec.MatchChoice(was, v)
			if known && sent != v && slices.Contains(a.Choices, sent) {
				errs = append(errs, fmt.Errorf("command %s: argument %s: the word %s sent %s and would send %s, a new value beside it; settle it in a hook. The old meaning: c.Arg(%q).Choices without %s. The new one: remove %s in the output folder once",
					c.Name, a.Name, v, sent, v, a.Name, v, describeFile))
			}
		}
	}
	return errors.Join(errs...)
}
