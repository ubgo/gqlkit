package harness

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// leaks are the places a secret shows where it must not: a given one or the
// token on stdout or stderr, the server's on stderr (on stdout too, unless
// the step reveals it), the token anywhere but in the Authorization header,
// a given one in a document.
func (sc *Scenario) leaks(st Step, r Result, log []Request) []string {
	var out []string
	add := func(bad bool, text string) {
		if bad {
			out = append(out, text)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sc.InSecrets)) {
		v := sc.InSecrets[name]
		add(!st.echoed && showsSecret(r.Stdout, v), "the given secret "+name+" is on stdout")
		add(showsSecret(r.Stderr, v), "the given secret "+name+" is on stderr")
		for _, l := range log {
			add(!st.inDocument && strings.Contains(l.Document, v) || strings.Contains(l.Auth, v), "the given secret "+name+" travels outside the variables")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sc.OutSecrets)) {
		v := sc.OutSecrets[name]
		add(showsSecret(r.Stderr, v), "the server's secret "+name+" is on stderr")
		add(!st.revealed && showsSecret(r.Stdout, v), "the server's secret "+name+" is on stdout, though nothing asked to show it")
	}
	if sc.Token != "" {
		add(strings.Contains(r.Stdout+r.Stderr, sc.Token), "the token is printed")
		for _, l := range log {
			add(strings.Contains(l.Body, sc.Token), "the token travels in a request's body")
		}
	}
	return out
}

// showsSecret tells whether a text holds a secret as it is or as JSON writes
// it.
func showsSecret(text, secret string) bool {
	if strings.Contains(text, secret) {
		return true
	}
	var plain strings.Builder
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(secret)
	html, _ := json.Marshal(secret)
	for _, form := range []string{strings.TrimSuffix(plain.String(), "\n"), string(html)} {
		if strings.Contains(text, form[1:len(form)-1]) {
			return true
		}
	}
	return false
}

// shaped is the scenario with its plain sentinels in another shape.
func (sc *Scenario) shaped(shape string) *Scenario {
	bend := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for name, v := range m {
			if v == Sentinel("", name) {
				v = Sentinel(shape, name)
			}
			out[name] = v
		}
		return out
	}
	other := *sc
	other.InSecrets, other.OutSecrets = bend(sc.InSecrets), bend(sc.OutSecrets)
	return &other
}

// fill puts the sentinels («name», or «name|json» inside a JSON text) and
// the run's folder («tmp») into a text.
func (sc *Scenario) fill(s, work string) string {
	for _, m := range []map[string]string{sc.InSecrets, sc.OutSecrets} {
		for name, v := range m {
			b, _ := json.Marshal(v)
			s = strings.ReplaceAll(s, "«"+name+"»", v)
			s = strings.ReplaceAll(s, "«"+name+"|json»", string(b[1:len(b)-1]))
		}
	}
	return strings.ReplaceAll(s, "«tmp»", work)
}
