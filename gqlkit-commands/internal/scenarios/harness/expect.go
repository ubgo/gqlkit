package harness

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// Result is what one run did. Code is an exit code, or one of the two
// below.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// NotMounted is the code of a run whose list did not mount, Panicked of one
// that ended in a panic nothing caught.
const (
	NotMounted = -1
	Panicked   = -2
)

// Expect checks one run; fill puts the sentinel values into a text.
type Expect func(r Result, log []Request, fill func(string) string) error

// finding is the note of a line that replays a finding of a round that wrote
// its expectations down: F in round 5, H in 6, I in 7, J in 8, K in 9.
var finding = regexp.MustCompile(`^[FHIJK]\d+`)

// Expect adds an expectation.
func (s Step) Expect(f Expect) Step {
	s.expects = append(slices.Clone(s.expects), f)
	return s
}

// Exits expects an exit code.
func (s Step) Exits(code int) Step {
	return s.Expect(func(r Result, _ []Request, _ func(string) string) error {
		if r.Code != code {
			return fmt.Errorf("exit %d, want %d (%s)", r.Code, code, strings.TrimSpace(r.Stderr))
		}
		return nil
	})
}

// Sends expects exactly these requests, lookups included, each one's
// variables holding the text given; none at all without arguments.
func (s Step) Sends(vars ...string) Step {
	return s.Expect(func(_ Result, log []Request, fill func(string) string) error {
		if len(log) != len(vars) {
			return fmt.Errorf("%d requests sent, want %d", len(log), len(vars))
		}
		for i, v := range vars {
			if !strings.Contains(log[i].Vars, fill(v)) {
				return fmt.Errorf("request %d has the variables %s, want %s", i+1, log[i].Vars, v)
			}
		}
		return nil
	})
}

// NotSent expects no request whose document names field.
func (s Step) NotSent(field string) Step {
	return s.Expect(func(_ Result, log []Request, _ func(string) string) error {
		for _, l := range log {
			if strings.Contains(l.Document, field) {
				return fmt.Errorf("%s was sent with %s", field, l.Vars)
			}
		}
		return nil
	})
}

// Prints expects exactly this on stdout.
func (s Step) Prints(text string) Step {
	return s.Expect(func(r Result, _ []Request, fill func(string) string) error {
		if r.Stdout != fill(text) {
			return fmt.Errorf("stdout is %q, want %q", r.Stdout, text)
		}
		return nil
	})
}

// Shows expects each text on stdout.
func (s Step) Shows(texts ...string) Step {
	return s.Expect(func(r Result, _ []Request, fill func(string) string) error {
		for _, x := range texts {
			if !strings.Contains(r.Stdout, fill(x)) {
				return fmt.Errorf("stdout does not show %q", x)
			}
		}
		return nil
	})
}

// ShowsTimes expects a text on stdout exactly n times.
func (s Step) ShowsTimes(text string, n int) Step {
	return s.Expect(func(r Result, _ []Request, _ func(string) string) error {
		if got := strings.Count(r.Stdout, text); got != n {
			return fmt.Errorf("stdout shows %q %d times, want %d: %s", text, got, n, r.Stdout)
		}
		return nil
	})
}

// Says expects each text on stderr, as written or as the error line's JSON
// reads.
func (s Step) Says(texts ...string) Step {
	return s.Expect(func(r Result, _ []Request, fill func(string) string) error {
		seen := r.Stderr + errorTexts(r.Stderr)
		for _, x := range texts {
			if !strings.Contains(seen, fill(x)) {
				return fmt.Errorf("stderr does not say %q: %s", x, strings.TrimSpace(r.Stderr))
			}
		}
		return nil
	})
}

// Never expects none of the texts on stdout or stderr, as written or as the
// error line's JSON reads.
func (s Step) Never(texts ...string) Step {
	return s.Expect(func(r Result, _ []Request, fill func(string) string) error {
		seen := r.Stdout + "\n" + r.Stderr + errorTexts(r.Stderr)
		for _, x := range texts {
			if strings.Contains(seen, fill(x)) {
				return fmt.Errorf("the output holds %q: %s%s", x, r.Stdout, strings.TrimSpace(r.Stderr))
			}
		}
		return nil
	})
}

// JSON expects stdout to be this JSON, digit for digit.
func (s Step) JSON(want string) Step {
	return s.Expect(func(r Result, _ []Request, _ func(string) string) error {
		if !sameJSON(r.Stdout, want) {
			return fmt.Errorf("stdout is %q, want the JSON %s", r.Stdout, want)
		}
		return nil
	})
}

// Shell expects stdout to be one export that a shell reads as name=value.
func (s Step) Shell(name, value string) Step {
	return s.Expect(func(r Result, _ []Request, _ func(string) string) error {
		words, err := shellWords(strings.TrimSuffix(r.Stdout, "\n"))
		if err != nil {
			return fmt.Errorf("a shell cannot read %q: %w", r.Stdout, err)
		}
		if !slices.Equal(words, []string{"export", name + "=" + value}) {
			return fmt.Errorf("a shell reads %q as %q, want %s=%q", r.Stdout, words, name, value)
		}
		return nil
	})
}

// YAML expects stdout to be a YAML object whose key reads back as value.
func (s Step) YAML(key string, value any) Step {
	return s.Expect(func(r Result, _ []Request, _ func(string) string) error {
		var got map[string]any
		if err := yaml.Unmarshal([]byte(r.Stdout), &got); err != nil {
			return fmt.Errorf("the YAML does not parse: %q", r.Stdout)
		}
		if got[key] != value {
			return fmt.Errorf("%s reads back as %#v, want %#v; printed %q", key, got[key], value, r.Stdout)
		}
		return nil
	})
}

// errorTexts is the text of every string in the JSON lines of stderr.
func errorTexts(stderr string) string {
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			b.WriteString("\n" + x)
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				walk(x[k])
			}
		}
	}
	for _, line := range strings.Split(stderr, "\n") {
		var v map[string]any
		if json.Unmarshal([]byte(line), &v) == nil {
			walk(v)
		}
	}
	return b.String()
}
