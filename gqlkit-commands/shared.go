package commands

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// What the goroutines of one handler share. A Ctx may be used from several
// at once, so everything a run remembers lives behind a lock of its own:
// here, in seen (errors_seen.go) and in closedOut. A lock of these is never
// held while code of the app's runs (Send, a hook, Value) or a request is on
// its way, so calls stay parallel; the two that are held longer say so
// (keyedLock, invocation.printing).

// runFlags are what a run did so far.
type runFlags struct {
	// hooked: an after hook changed an answer, so masks look for the keys
	// it added too (output.MaskAdded).
	hooked atomic.Bool
	// jsonNamed is set when a flag named a JSON format (-o json, --json,
	// the command's format flag): the output is for a program, so the run
	// asks nothing (noInput).
	jsonNamed atomic.Bool
	// sent says a request was handed to the app's Send.
	sent atomic.Bool
	// open are the changes sent and not answered as done, changed says one
	// was (change).
	open    atomic.Int32
	changed atomic.Bool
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

// docSet is a list of documents, each once.
type docSet struct {
	mu   sync.Mutex
	docs []string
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

// runCache is what a run looked up.
type runCache struct {
	mu       sync.Mutex
	values   map[string]resolvedValue
	resolved map[string]any
	// answers caches lookup answers by document and variables, so values
	// whose fallbacks share one query send it once per run.
	answers map[string]any
	lookups []dryLookup // dry-run: requests a real run would make first
	// standIns are the stand-ins a dry run gave for what it did not look up.
	standIns map[string]bool

	// asking has the lookups on their way, by what they look up.
	asking keyedLock
}

func newRunCache() *runCache {
	return &runCache{values: map[string]resolvedValue{}, resolved: map[string]any{}, answers: map[string]any{}, standIns: map[string]bool{}}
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

// list adds a lookup a dry run would make.
func (c *runCache) list(l dryLookup) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lookups = append(c.lookups, l)
}

func (c *runCache) listed() []dryLookup {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.lookups)
}

// known are the values resolved so far.
func (c *runCache) known() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]any{}
	for k, rv := range c.values {
		if rv.set {
			out[k] = rv.v
		}
	}
	return out
}

// keyedLock lets one goroutine at a time look a thing up: a second one that
// needs it waits for the first and finds its answer in the cache, so a
// lookup is sent once per run however many goroutines need it. It is held
// while the request is on its way. Locks are taken in the order of the
// list (a resolver, the value it uses, that value's document), so none
// waits for itself.
type keyedLock struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// lock takes the lock of key; the result gives it back.
func (k *keyedLock) lock(key string) (unlock func()) {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*sync.Mutex{}
	}
	l := k.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		k.locks[key] = l
	}
	k.mu.Unlock()
	l.Lock()
	return l.Unlock
}
