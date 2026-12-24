package commands

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What the goroutines of one handler share. A Ctx may be used from several
// at once, so everything a run remembers lives behind a lock of its own:
// here, in seen (errors_seen.go) and in closedOut. A lock of these is never
// held while code of the app's runs (Send, a hook, Value) or a request is on
// its way, so calls stay parallel; the ones that are say so (keyedLock,
// waits.go).

// runFlags are what a run did so far.
type runFlags struct {
	// hooked: an after hook changed an answer, so masks look for the keys
	// it added too (output.MaskAdded).
	hooked atomic.Bool
	// jsonNamed is set when a flag named a JSON format (-o json, --json,
	// the command's format flag): the output is for a program, so the run
	// asks nothing (noInput).
	jsonNamed atomic.Bool
	// sent says a request was handed to the app's Send, asked that one was
	// more than a lookup for a value or an argument.
	sent  atomic.Bool
	asked atomic.Bool
	// open are the changes sent that may have run, changed those that ran,
	// and refused says that one after them did not (changes.go).
	open    atomic.Int32
	changed atomic.Int32
	refused atomic.Bool
}

// callTime is the one "now" of the calls being gathered: goroutines that
// gather at once share the first one's, so it never moves under a call.
type callTime struct {
	mu    sync.Mutex
	calls int
	at    time.Time
}

// hold reads the clock for one call; done ends it.
func (c *callTime) hold(now func() time.Time) (done func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls++; c.calls == 1 {
		c.at = now()
	}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.calls--
	}
}

// held is the calls' time; ok is false when no call is being gathered.
func (c *callTime) held() (at time.Time, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at, c.calls > 0
}

// choiceSets are the choices of the run's arguments, each read once however
// many words or items are matched against them.
type choiceSets struct {
	mu   sync.Mutex
	sets map[choiceKey]*commandspec.Choices
	// named reads a type's choices (commandspec.List.TypesNamed).
	named func(name string) *commandspec.InputField
}

// choiceKey is what the reading of an argument's choices hangs on: the slice
// (arguments and fields of one enum share it), the kind and the type; and the
// time, for the ages among them.
type choiceKey struct {
	first     *string
	count     int
	kind, typ string
	now       time.Time
}

func (s *choiceSets) of(l *commandspec.List, a *commandspec.Arg, now time.Time) *commandspec.Choices {
	if len(a.Choices) == 0 {
		return commandspec.ChoicesOf(l, s.named, a, now)
	}
	key := choiceKey{first: &a.Choices[0], count: len(a.Choices), kind: a.Kind, typ: commandspec.NamedType(a.Type)}
	if a.Kind == commandspec.ArgTime || a.Kind == commandspec.ArgDate {
		key.now = now
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	set := s.sets[key]
	if set == nil {
		if s.sets == nil {
			s.sets = map[choiceKey]*commandspec.Choices{}
		}
		set = commandspec.ChoicesOf(l, s.named, a, now)
		s.sets[key] = set
	}
	return set
}

// docSet is a list of documents, each once.
type docSet struct {
	mu   sync.Mutex
	docs []string
	// aliases are those of the first read documents, each once.
	aliases []alias
	read    int
}

func (d *docSet) add(docs ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, doc := range docs {
		if doc != "" && !slices.Contains(d.docs, doc) {
			d.docs = append(d.docs, doc)
		}
	}
}

func (d *docSet) all() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.docs)
}

// allAliases are the aliases of the documents, each document read once.
func (d *docSet) allAliases() []alias {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, doc := range d.docs[d.read:] {
		for _, a := range docAliases(doc) {
			if !slices.Contains(d.aliases, a) {
				d.aliases = append(d.aliases, a)
			}
		}
		d.read++
	}
	return slices.Clone(d.aliases)
}

// runCache is what a run looked up.
type runCache struct {
	mu       sync.Mutex
	values   map[string]resolvedValue
	asked    map[string]bool // values the app was asked for and has not: once
	resolved map[string]any
	// used are the values a lookup was asked with or an argument filled with,
	// and lacked those that left a lookup out: nothing was found for them.
	used, lacked map[string]bool
	// answers caches lookup answers by document and variables, so values
	// whose fallbacks share one query send it once per run.
	answers map[string]any
	lookups []dryLookup // dry-run: requests a real run would make first
	// standIns are the stand-ins a dry run gave for what it did not look up.
	standIns map[string]bool
}

func newRunCache() *runCache {
	return &runCache{values: map[string]resolvedValue{}, asked: map[string]bool{}, resolved: map[string]any{}, used: map[string]bool{}, lacked: map[string]bool{}, answers: map[string]any{}, standIns: map[string]bool{}}
}

// kept is m's entry for key, under the cache's lock.
func kept[V any](c *runCache, m map[string]V, key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := m[key]
	return v, ok
}

// keep sets m's entry for key, under the cache's lock.
func keep[V any](c *runCache, m map[string]V, key string, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m[key] = v
}

// keepValue sets a value, unless it is unset and another goroutine found
// one meanwhile.
func (c *runCache) keepValue(name string, rv resolvedValue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rv.set || !c.values[name].set {
		c.values[name] = rv
	}
}

// list adds a lookup a dry run would make.
func (c *runCache) list(l dryLookup) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lookups = append(c.lookups, l)
}

// newLookups are the lookups listed since it was last asked, so each shows
// with the first request that needs it: a real run sends it once.
func (c *runCache) newLookups() []dryLookup {
	c.mu.Lock()
	defer c.mu.Unlock()
	fresh := c.lookups
	c.lookups = nil
	return fresh
}
