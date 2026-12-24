package matrix

import (
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
)

// trial is one input of one command.
type trial struct {
	hook, app, command string
	group              string // what its failures have in common with others'
	in                 input
	// ends are those of the app's functions, by their names.
	ends      map[string]string
	sources   []source
	functions map[string]string // by the paths they fill
	required  []string
	values    map[string]json.RawMessage
	secret    bool // the value typed is one, and a dry run hides it
	asks      bool
	risky     bool // --yes alone is no answer
	// question gives the texts that may be asked for what is sent.
	question func(tree) []string
}

const (
	exitUsage = 2
	exitAsks  = 10
	noAnswer  = " There is no terminal to ask"
)

func (tr trial) run(more ...string) run {
	return run{App: tr.app, Command: tr.command, Args: append(append([]string{}, tr.in.args...), more...), Stdin: tr.in.stdin, Values: tr.values, Ends: tr.ends}
}

// looksUp says whether a function needs a lookup, which only a dry run shows.
func (tr trial) looksUp() bool {
	for _, end := range tr.ends {
		if end == "lookup" {
			return true
		}
	}
	return false
}

func (tr trial) expected() request {
	if tr.in.refused {
		return early
	}
	return model(tr.in.gifts, tr.sources, tr.required)
}

// jobs are the runs of every trial: as it is, as a dry run and, where the
// command asks, without an answer; each held against the model.
func jobs(trials iter.Seq[trial], report *report) iter.Seq[job] {
	return func(yield func(job) bool) {
		for tr := range trials {
			for _, j := range tr.jobs(report) {
				if !yield(j) {
					return
				}
			}
		}
	}
}

func (tr trial) jobs(report *report) (out []job) {
	add := func(r run, look func(seen)) { out = append(out, job{r, look}) }
	want := tr.expected()
	fail := func(what string, r run, s seen, expected string) {
		got := fmt.Sprintf("exit %d", s.Exit)
		for _, one := range s.Sent {
			got += " " + string(one)
		}
		if s.Err != "" {
			got += " " + s.fault()
		}
		if slices.Contains(r.Args, "--dry-run") {
			got += " " + strings.TrimSpace(s.Out)
		}
		if s.Panic != "" {
			got += " panic: " + s.Panic
		}
		mode := ""
		for _, name := range sorted(tr.ends) {
			mode += "\nfunction  " + name + " " + map[string]string{"notset": "returns commands.ErrNotSet", "nil": "returns its type's empty value", "lookup": "needs a lookup"}[tr.ends[name]]
		}
		report.add(what+" | "+tr.group, "hook      "+tr.hook+mode+"\n$ "+r.line()+"\ngot       "+got+"\nexpected  "+expected)
	}
	mayRefuse := want.refused || want.mayRefuse
	sent := "exit 2, nothing sent"
	if !want.refused {
		sent = text(want.sent)
		if want.mayRefuse {
			sent += ", or exit 2"
		}
	}
	// matches says whether a refusal, or a request, is the one expected.
	matches := func(refused bool, got json.RawMessage) bool {
		if refused {
			return mayRefuse
		}
		return !want.refused && text(value(string(got))) == text(want.sent)
	}
	if !tr.looksUp() {
		var yes []string
		if tr.asks {
			yes = []string{"--yes"}
			if tr.risky {
				yes = append(yes, "--force")
			}
		}
		r := tr.run(yes...)
		add(r, func(s seen) {
			refused := s.Exit == exitUsage && len(s.Sent) == 0
			if s.Panic != "" || !refused && (s.Exit != 0 || len(s.Sent) != 1) || !matches(refused, first(s.Sent)) {
				fail("sends", r, s, sent)
			}
			if want.early && len(s.Called) > 0 {
				fail("calls the app for a command line it refuses", r, s, "no call of "+strings.Join(s.Called, ", "))
			}
			for _, path := range want.quiet {
				if name := tr.functions[path]; slices.Contains(s.Called, name) {
					fail("calls the app for a value the person gave", r, s, "no call of "+name)
				}
			}
		})
	}
	dry := tr.run("--dry-run")
	asked := ""
	if tr.asks && !tr.looksUp() {
		var half []string
		if tr.risky { // no more than nothing at all
			half = []string{"--yes"}
		}
		r := tr.run(half...)
		add(r, func(s seen) {
			if s.Exit == exitUsage && mayRefuse {
				return
			}
			question, _, ends := strings.Cut(s.fault(), noAnswer)
			asked = question
			switch {
			case want.refused:
			case s.Exit != exitAsks || len(s.Sent) > 0 || !ends:
				fail("asks", r, s, "exit 10 and nothing sent")
			case !slices.Contains(tr.question(want.sent), question):
				fail("asks", r, s, strings.Join(tr.question(want.sent), " or ")+", before it sends "+sent)
			}
		})
	}
	add(dry, func(s seen) {
		var line struct {
			Variables     json.RawMessage
			Confirm       string
			ConfirmUnsure bool
		}
		refused := s.Exit == exitUsage
		if !refused && json.Unmarshal([]byte(s.Out), &line) != nil || len(s.Sent) > 0 || s.Panic != "" || !refused && s.Exit != 0 || !matches(refused, hiddenAs(line.Variables, tr.secret)) {
			fail("prints on a dry run", dry, s, sent)
			return
		}
		if refused || !tr.asks {
			return
		}
		if asked != "" && line.Confirm != asked {
			fail("prints another question than the run asks", dry, s, asked)
		} else if !slices.Contains(tr.question(want.sent), line.Confirm) {
			fail("prints the question", dry, s, strings.Join(tr.question(want.sent), " or "))
		}
	})
	return out
}

func first(sent []json.RawMessage) json.RawMessage {
	if len(sent) == 0 {
		return nil
	}
	return sent[0]
}

const hiddenText = "[redacted]"

// hiddenAs puts a secret's own text where a dry run rightly hides it.
func hiddenAs(printed json.RawMessage, secret bool) json.RawMessage {
	if !secret {
		return printed
	}
	return json.RawMessage(strings.ReplaceAll(string(printed), hiddenText, fileText))
}
