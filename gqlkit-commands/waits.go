package commands

import (
	"bytes"
	"context"
	"maps"
	"runtime"
	"slices"
	"sync"
)

// What one goroutine of a handler does while the others wait for it: a
// lookup, which is sent once per run however many need its answer, and a
// print, which is whole before the next one starts. The app's code runs
// meanwhile (Send, a hook, Value, a Go format) and may ask for what is just
// being done. That wait would never end, so it is refused; every wait ends
// with the run (Ctrl-C).

// waitKind is what a goroutine holds, or waits for.
type waitKind int

const (
	// waitValue is a value's whole search, waitApp its question to the
	// app's Options.Value: a value asked without its fallback takes only
	// the second, so a fallback may offer a place for its own value.
	waitValue waitKind = iota
	waitApp
	waitResolver
	waitDocument
	waitPrint
)

type waitKey struct {
	kind waitKind
	name string
	// given is what a call gives instead of values it reads (valueScope.with).
	given string
}

// keyedLock has one lock per key, and knows which goroutine holds each and
// waits for which: a wait that leads back to the goroutine that asks is
// refused.
type keyedLock struct {
	mu   sync.Mutex
	held map[waitKey]heldLock
	// holds are the keys a goroutine holds, in the order it took them;
	// waits the one it waits for.
	holds map[string][]waitKey
	waits map[string]waitKey
	// stands are the goroutines that work for another one, which waits for
	// them (a print's): what they ask for, that one asks for.
	stands map[string]string
	// interrupted is the error of a wait Ctrl-C ended.
	interrupted func() error
}

type heldLock struct {
	by   string
	done chan struct{} // closed when it is given back
}

func newKeyedLock(interrupted func() error) *keyedLock {
	return &keyedLock{held: map[waitKey]heldLock{}, holds: map[string][]waitKey{}, waits: map[string]waitKey{}, stands: map[string]string{}, interrupted: interrupted}
}

// standFor makes the running goroutine work for another one until done.
func (k *keyedLock) standFor(other string) (done func()) {
	me := goroutineID()
	k.mu.Lock()
	defer k.mu.Unlock()
	if by, ok := k.stands[other]; ok {
		other = by
	}
	k.stands[me] = other
	return func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		delete(k.stands, me)
	}
}

// leave ends every standFor of a goroutine that no longer waits.
func (k *keyedLock) leave(other string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.stands, func(_, by string) bool { return by == other })
}

// lock takes the lock of a key; unlock gives it back, on the same
// goroutine. The error is a circle's (waitsForItself), or interrupted when
// ctx ends first.
func (k *keyedLock) lock(ctx context.Context, key waitKey) (unlock func(), err error) {
	me := goroutineID()
	k.mu.Lock()
	if by, ok := k.stands[me]; ok {
		me = by
	}
	k.mu.Unlock()
	for {
		k.mu.Lock()
		h, taken := k.held[key]
		if !taken {
			k.held[key] = heldLock{by: me, done: make(chan struct{})}
			k.holds[me] = append(k.holds[me], key)
			k.mu.Unlock()
			return func() { k.unlock(me, key) }, nil
		}
		if circle := k.circle(me, key); circle != nil {
			k.mu.Unlock()
			return nil, waitsForItself(circle)
		}
		k.waits[me] = key
		k.mu.Unlock()
		select {
		case <-h.done:
		case <-ctx.Done():
			err = k.interrupted()
		}
		k.mu.Lock()
		delete(k.waits, me)
		k.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
}

func (k *keyedLock) unlock(me string, key waitKey) {
	k.mu.Lock()
	defer k.mu.Unlock()
	close(k.held[key].done)
	delete(k.held, key)
	k.holds[me] = slices.DeleteFunc(k.holds[me], func(h waitKey) bool { return h == key })
	if len(k.holds[me]) == 0 {
		delete(k.holds, me)
	}
}

// circle is the way from key back to key when the goroutine me, asking for
// it, would wait for itself: what the holder of each took on the way to
// what it waits for. nil when some holder on the way is at work.
func (k *keyedLock) circle(me string, key waitKey) []waitKey {
	var way []waitKey
	for next := key; ; {
		by := k.held[next].by
		taken := k.holds[by]
		way = append(way, taken[slices.Index(taken, next):]...)
		if by == me {
			return append(way, key)
		}
		waits, ok := k.waits[by]
		if _, held := k.held[waits]; !ok || !held {
			return nil
		}
		next = waits
	}
}

// goroutineID is the number of the running goroutine, from the first line
// of its stack ("goroutine 7 [running]:"). Go has no other name for it, and
// the functions the app is called back in and calls from (Options.Value,
// Ctx.Value) hand no context on that could carry one.
func goroutineID() string {
	var buf [64]byte
	fields := bytes.Fields(buf[:runtime.Stack(buf[:], false)])
	if len(fields) < 2 {
		return ""
	}
	return string(fields[1])
}
