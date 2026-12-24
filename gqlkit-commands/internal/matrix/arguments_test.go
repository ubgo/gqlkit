package matrix

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// long says whether the long matrix runs: more triples, more seeds.
var long = os.Getenv("GQLKIT_MATRIX") == "long"

// typical are kinds that stand for the others in what only some get: one of
// each way to read a flag, with and without null and a default.
var typical = []string{"s", "er", "bd", "le", "j"}

func (c combo) typical() bool { return slices.Contains(typical, c.kind.name) }

// chosen are the combinations of a run: every pair, triples, and fours. Few
// fours can stand together: of 71,900 the design allows 917 (the generator
// takes 742 of them); of fives 66, and no six. The
// normal run leaves out what is one more setting beside one the type refuses
// alone, and takes only the triples of a filled argument with a flag, and of a
// question, and the allowed fours and fives, on typical kinds. The long run
// takes all, and of the fives the allowed ones.
func chosen() []combo {
	most := 5
	if raced && !long {
		most = 2
	}
	return combos(most, func(c combo) bool {
		s := c.settings
		if c.place.switchesOn() && s.size() > 2 {
			return false // the place "in" has them
		}
		switch {
		case s.size() == 5:
			return (long || c.typical()) && len(c.clashes()) == 0
		case long || s.size() < 2:
			return true
		case raced && !c.typical():
			return false
		case s.size() == 4:
			return c.typical() && len(c.clashes()) == 0
		}
		possible := true
		each(s, func(one setting) { possible = possible && fits(one, c.kind) })
		return possible && (s.size() == 2 || c.typical() && (s.has(flagName) && s.has(sources) || s.has(ask)))
	})
}

// verdicts builds each combination alone, and returns the ones to run.
func verdicts(t *testing.T, all []combo, report *report) []combo {
	dir := t.TempDir()
	for _, k := range kinds {
		for _, p := range places {
			if err := os.WriteFile(filepath.Join(dir, field(k, p)+".graphql"), []byte(sdl([]kind{k}, []place{p})), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	faults := make([]error, len(all))
	parallel(len(all), func(i int) {
		c := all[i]
		name := field(c.kind, c.place)
		defer func() {
			if p := recover(); p != nil {
				faults[i] = fmt.Errorf("panic: %v", p)
			}
		}()
		_, faults[i] = commandgen.Build(config(filepath.Join(dir, name+".graphql")), commandgen.Hook(func(m *commandgen.Model) error { return c.apply(m, m.Field(name)) }))
	})
	var accepted []combo
	for i, c := range all {
		report.verdict(c.String(), c.settings.String()+" | "+c.place.name, faults[i], c.clashes(), c.open())
		if faults[i] == nil { // one that should not be is shown for what it sends, too
			accepted = append(accepted, c)
		}
	}
	return accepted
}

func parallel(n int, f func(i int)) {
	var wait sync.WaitGroup
	next := make(chan int)
	for range min(runtime.GOMAXPROCS(0), 4) {
		wait.Go(func() {
			for i := range next {
				f(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wait.Wait()
}

// TestArguments holds one argument against every pair of settings.
func TestArguments(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	all := chosen()
	accepted := verdicts(t, all, report)
	const perApp = 400
	var apps []app
	at := make([]string, len(accepted))
	add := func(prefix string, keep func(combo) bool) {
		n := 0
		for i, c := range accepted {
			if !keep(c) {
				continue
			}
			if n%perApp == 0 {
				apps = append(apps, app{name: fmt.Sprint(prefix, n/perApp), sdl: sdl(kinds, places)})
			}
			n++
			a := &apps[len(apps)-1]
			a.recipes = append(a.recipes, recipe{fmt.Sprint("c", i), field(c.kind, c.place), c.apply})
			at[i] = a.name
		}
	}
	// A field one command marks is secret in all of its package.
	hides := func(c combo) bool { return c.settings.has(secret | marked | markedElsewhere) }
	add("plain", func(c combo) bool { return !hides(c) })
	add("hidden", hides)
	broken := map[int]bool{}
	program := compile(t, apps, func(name, why string) {
		var i int
		if _, err := fmt.Sscanf(name, "c%d", &i); err != nil {
			t.Fatalf("%s: %s", name, why)
		}
		broken[i] = true
		report.add("does not compile | "+accepted[i].settings.String(), "hook     "+accepted[i].String()+"\ncompiler "+why)
	})
	played := program.play(t, jobs(func(yield func(trial) bool) {
		for i, c := range accepted {
			if broken[i] {
				continue
			}
			for _, tr := range c.trials(at[i], fmt.Sprint("c", i)) {
				if !yield(tr) {
					return
				}
			}
		}
	}, report))
	of := map[int]int{}
	for _, c := range accepted {
		of[c.settings.size()]++
	}
	t.Logf("%d combinations, %d commands (by their number of settings: %v), %d command lines", len(all), len(accepted), of, played)
}

// trials are the command lines of one command, each with every end its
// function may have.
func (c combo) trials(app, name string) []trial {
	s, path := c.settings, c.place.path
	var required []string
	if c.place.required() {
		required = append(required, "x")
	}
	if c.kind.required() {
		required = append(required, path)
	}
	function := fillName(c.kind, c.place)
	var out []trial
	for _, end := range c.ends() {
		gives := c.kind.filled
		switch end {
		case allowed:
			gives = c.kind.fixed
		case impossible:
			gives = c.kind.impossible()
		}
		var given []source
		each(s&sources, func(how setting) {
			one := source{path: path, how: how, open: s.has(byDefault | sameDefault | flagName)}
			switch how {
			case set, byDefault:
				one.value = value(c.kind.fixed)
			case sameDefault:
				one.value = value(c.kind.schema)
			default:
				one.fill(gives, end)
				one.wrong = end == "" && s.has(choices) || end == impossible
				if end == "nil" && c.kind.name == "lr" {
					// No list for a required one: Go's nil list is also an empty
					// list, so either that is sent or the run is refused.
					one.value, one.missing, one.either = []any{}, false, true
				}
			}
			given = append(given, one)
		})
		tr := trial{
			hook: c.String(), group: (s & (sources | flagName | positional)).String() + " | " + c.place.name,
			functions: map[string]string{path: function},
			app:       app, command: name, asks: s.has(ask), question: c.question, sources: given, required: required,
			secret: s.has(secret), values: map[string]json.RawMessage{function: json.RawMessage(gives)},
		}
		if end != "" && end != allowed && end != impossible {
			tr.ends = map[string]string{function: end}
		}
		for _, tr.in = range c.inputs(long || s.size() < 2 && !raced || s.size() < 3 && c.typical()) {
			out = append(out, tr)
		}
	}
	return out
}

// allowed is the end of a function that gives one of the choices; without it the
// value is none of them. impossible is one that gives a value its type has not.
const (
	allowed    = "allowed"
	impossible = "impossible"
)

// fill sets what a function of the app gives with one of its ends.
func (s *source) fill(gives, end string) {
	switch end {
	case "", allowed, impossible:
		s.value = value(gives)
	case "lookup":
		s.value = "$lookup:" + s.path
	default:
		s.missing = true
	}
}

// ends are those of the app's function worth a run.
func (c combo) ends() []string {
	if !c.settings.has(fill | whenGiven) {
		return []string{""}
	}
	ends := []string{"", "notset", "lookup"}
	if c.settings.has(choices) {
		ends = append(ends, allowed)
	}
	if c.kind.impossible() != "" {
		ends = append(ends, impossible)
	}
	// The empty value of these types is no value.
	if slices.Contains([]string{"s", "sr", "sd", "id", "l", "lr", "le", "j", "p"}, c.kind.name) {
		ends = append(ends, "nil")
	}
	return ends
}

// question are the texts the command may ask, given what is sent.
func (c combo) question(sent tree) []string {
	var out []string
	for _, v := range words(sent, c.place.path, c.kind.schema) {
		if !c.place.object() {
			out = append(out, "v["+v+"]")
			continue
		}
		for _, n := range words(sent, strings.TrimSuffix(c.place.path, "v")+"n", c.place.near()) {
			out = append(out, "v["+v+"] n["+n+"]")
		}
	}
	return out
}
