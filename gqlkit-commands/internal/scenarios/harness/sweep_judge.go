package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// judge says what is wrong with a flag typed beside others, or "".
func (w *sweeper) judge(a typed, others []typed) string {
	with := append([]typed{a}, others...)
	o := w.do(with)
	if o.r.Code == 2 {
		if slices.ContainsFunc(o.log, func(q Request) bool { return strings.HasPrefix(strings.TrimSpace(q.Document), "mutation") }) {
			return "exit 2 after a change was sent: " + o.r.Stderr
		}
		if len(others) == 0 && !slices.Contains(unused.FindStringSubmatch(o.r.Stderr), a.name) { // a flag of the app's root
			if strings.Contains(o.r.Stderr, "both read stdin") {
				return excuse("stdin")
			}
			return "refused alone: " + o.r.Stderr
		}
		return ""
	}
	if a.sent != nil {
		switch waits := a.need(others, "dry-run") && !strings.Contains(o.r.Stdout, `"operation":`); {
		case w.sends(o, a):
			return ""
		case w.cut(o, a, others):
			return excuse("page size")
		case waits:
			return excuse("dry-run")
		default:
			return fmt.Sprintf("its value is not in the request: exit %d, sent %s%s", o.r.Code, vars(o), o.r.Stderr)
		}
	}
	if o.r.Code != 0 && o.r.Code != 11 {
		if o.r.Code == 12 {
			return excuse("data")
		}
		if w.do(others).r.Code == o.r.Code {
			return ""
		}
		return fmt.Sprintf("exit %d: %s", o.r.Code, o.r.Stderr)
	}
	return w.effect(a, others, o)
}

func vars(o outcome) string {
	var b strings.Builder
	for _, q := range o.log {
		b.WriteString(q.Vars + " ")
	}
	return b.String()
}

// cut is whether the paging cut a page size (allowed["page size"]).
func (w *sweeper) cut(o outcome, a typed, others []typed) bool {
	if _, object := a.sent.(map[string]any); object && w.c.Paging != nil && a.need(others, "limit") {
		return true // --page-json holds the size
	}
	n, number := a.sent.(json.Number)
	if w.c.Paging == nil || !number {
		return false
	}
	for _, q := range o.log {
		var v any
		_ = decodeExact([]byte(q.Vars), &v)
		got, is := at(v, strings.Split(a.arg, ".")).(json.Number)
		x, _ := got.Int64()
		if y, _ := n.Int64(); is && x < y && (a.need(others, "limit") || a.need(others, "all")) {
			return true
		}
	}
	return false
}

func (a typed) need(others []typed, key string) bool {
	return slices.ContainsFunc(others, func(x typed) bool { return x.key == key })
}

// sends is whether an argument's value is in a request, or in the one a dry
// run prints.
func (w *sweeper) sends(o outcome, a typed) bool {
	texts := []string{o.r.Stdout}
	for _, q := range o.log {
		texts = append(texts, `{"variables":`+q.Vars+`}`)
	}
	for _, text := range texts {
		d := json.NewDecoder(strings.NewReader(text))
		d.UseNumber()
		for {
			var plan struct{ Variables any }
			if d.Decode(&plan) != nil {
				break
			}
			if holds(at(plan.Variables, strings.Split(a.arg, ".")), a) {
				return true
			}
		}
	}
	return false
}

func at(v any, path []string) any {
	for _, name := range path {
		m, _ := v.(map[string]any)
		v = m[name]
	}
	return v
}

// holds is whether a sent value is the flag's, or has it as an item. An
// object may have more fields than were typed: defaults, and filled ones.
func holds(got any, a typed) bool {
	if a.item {
		list, _ := got.([]any)
		return slices.ContainsFunc(list, func(v any) bool { return within(a.sent, v) })
	}
	return within(a.sent, got)
}

func within(want, got any) bool {
	x, isList := want.([]any)
	if y, lists := got.([]any); isList && lists && len(x) == len(y) {
		for i := range x {
			if !within(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	m, isMap := want.(map[string]any)
	g, both := got.(map[string]any)
	if isMap && both {
		return !slices.ContainsFunc(slices.Collect(maps.Keys(m)), func(k string) bool { return !within(m[k], g[k]) })
	}
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	return bytes.Equal(a, b) || string(b) == `"[redacted]"` && want != nil
}
