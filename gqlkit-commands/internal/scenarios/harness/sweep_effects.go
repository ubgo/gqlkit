package harness

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// tableHead is the first line of a table.
var tableHead = regexp.MustCompile(`^[A-Z][A-Z0-9 _.()#%-]+\n`)

// masks are what stands in place of a secret.
var masks = regexp.MustCompile(`•|\*\*\*|\[hidden\]|\[secret\]|\[redacted\]|XX`)

// excuse is "", nothing wrong, by a rule of allowed.
func excuse(rule string) string {
	if allowed[rule] == "" {
		panic("allowed has no rule " + rule)
	}
	return ""
}

// unless is the fault when it is not right.
func unless(right bool, fault string) string {
	if right {
		return ""
	}
	return fault
}

// unlessBy is unless, where a rule of allowed may excuse the fault too.
func unlessBy(right, excused bool, rule, fault string) string {
	if !right && excused {
		return excuse(rule)
	}
	return unless(right, fault)
}

// effect is what is wrong with what a flag that is no argument did, or "".
func (w *sweeper) effect(a typed, others []typed, o outcome) string {
	without := w.do(others)
	changed := without.r != o.r || vars(without) != vars(o) || documents(without) != documents(o)
	switch {
	case a.key == "dry-run":
		return w.dryRun(o)
	case w.c.Kind == "custom" && a.key != "" && o.r.Stdout == "" && without.r.Stdout == "":
		return excuse("silent")
	case a.key == "select":
		return unless(strings.Contains(documents(o)+o.r.Stdout, "sweptname"), "the selection is not in the request")
	case a.key == "all":
		return unlessBy(changed, a.need(others, "dry-run") || a.need(others, "limit") || slices.ContainsFunc(others, typed.number), "--all", "the pages are not followed")
	case a.key == "yes", a.key == "force":
		return w.answers(a.key, others)
	case a.key != "" && a.key != "limit":
		if a.need(others, "dry-run") {
			return excuse("dry-run")
		}
		return w.printed(a, others, o, without, changed)
	}
	return w.used(a, others, o, changed)
}

// used is whether a flag without an argument in the request did anything: one
// of a command written in Go, of the app's root, or --limit.
func (w *sweeper) used(a typed, others []typed, o outcome, changed bool) string {
	table := slices.ContainsFunc(others, func(x typed) bool { return x.key == "output" && x.mark == "table" })
	for _, rule := range []string{"dry-run", "jq"} {
		if a.need(others, rule) {
			return excuse(rule)
		}
	}
	if a.mark != "" && strings.Contains(documents(o)+o.r.Stdout+vars(o)+o.r.Stderr, a.mark) {
		return ""
	}
	return unlessBy(changed, table, "table", "nothing changes")
}

func (w *sweeper) dryRun(o outcome) string {
	if slices.ContainsFunc(o.log, func(q Request) bool { return strings.HasPrefix(strings.TrimSpace(q.Document), "mutation") }) {
		return "a dry run sends a change"
	}
	shows := strings.Contains(o.r.Stdout, `"operation":`) || strings.Contains(o.r.Stdout, `"lookups":`)
	if w.c.Kind != "custom" && (len(o.log) > 0 || !shows) {
		return fmt.Sprintf("a dry run sends %d requests and prints %q", len(o.log), o.r.Stdout)
	}
	return ""
}

// answers is whether a command asks without --yes, or --force.
func (w *sweeper) answers(key string, others []typed) string {
	if w.c.Confirm == nil || w.c.Confirm.Asks != "always" || slices.ContainsFunc(others, func(x typed) bool { return x.key == "dry-run" }) {
		return excuse("yes")
	}
	code := w.do(append(slices.Clone(others), typed{name: "no --" + key, key: key})).r.Code
	return unless(code == 10 || code == 2, fmt.Sprintf("without it nothing asks: exit %d", code))
}

// printed is whether an output flag did to stdout what it says.
func (w *sweeper) printed(a typed, others []typed, o, without outcome, changed bool) string {
	out, old := o.r.Stdout, without.r.Stdout
	switch a.key {
	case "jq":
		return unless(strings.Contains(out, "sweptjq"), "--jq did not run: "+out)
	case "json":
		return unless(jsonLines(out), "the output is no JSON: "+out)
	case "no-headers":
		return unlessBy(changed, !tableHead.MatchString(old) || w.goFormat(others), "no-headers", "the header stays")
	case "show-secrets":
		if !changed && masks.MatchString(old) && w.goFormat(others) {
			return excuse("go format")
		}
		return unlessBy(changed, !masks.MatchString(old), "show-secrets", "a secret stays masked")
	}
	if a.mark == "json" {
		return unless(jsonLines(out), "the output is no JSON: "+out)
	}
	return unlessBy(changed || w.isDefault(a.mark, others), w.plain(others) || scalar(old), "plain", "the format changes nothing")
}

// number is whether a flag gives a number, as a position of a page does.
func (a typed) number() bool {
	_, is := a.sent.(json.Number)
	return is
}

func (w *sweeper) goFormat(others []typed) bool {
	return slices.ContainsFunc(others, func(x typed) bool { return x.mark != "" && slices.Contains(w.s.GoFormats, x.mark) })
}

func documents(o outcome) string {
	var b strings.Builder
	for _, q := range o.log {
		b.WriteString(q.Document + "\n")
	}
	return b.String()
}

func jsonLines(out string) bool {
	d := json.NewDecoder(strings.NewReader(out))
	n := 0
	for d.More() {
		var v any
		if d.Decode(&v) != nil {
			return false
		}
		n++
	}
	return n > 0 || out == ""
}

// plain is whether the answer is one plain value, as true or a text.
func (w *sweeper) plain(others []typed) bool {
	if slices.ContainsFunc(others, func(x typed) bool { return x.key == "jq" }) {
		return true
	}
	name := w.runner("json")
	if name == "" {
		return false
	}
	o := w.do(append(slices.Clone(others), typed{name: "--" + name, words: []string{"--" + name}}))
	return scalar(o.r.Stdout)
}

func scalar(out string) bool {
	var v any
	if json.Unmarshal([]byte(out), &v) != nil {
		return false
	}
	_, object := v.(map[string]any)
	_, list := v.([]any)
	return !object && !list
}

// isDefault is whether a format is what the command prints anyway on a
// terminal.
func (w *sweeper) isDefault(format string, others []typed) bool {
	x := w.c.Output
	if x == nil || slices.ContainsFunc(others, func(o typed) bool { return slices.Contains([]string{"json", "jq"}, o.key) }) {
		return false
	}
	return format == x.Default || x.Default == "" && (format == x.Terminal || x.Terminal == "" && format == "json")
}
