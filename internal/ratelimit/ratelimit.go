// Package ratelimit counts attempts in a fixed time window. The counters live in memory, so
// every server instance counts on its own.
package ratelimit

import (
	"sync"
	"time"
)

// pendingWait is the answer when the places are taken by attempts that are still being
// checked, for example when a whole class signs in at once. One of them can free its
// place at any moment, so the client may retry soon.
const pendingWait = time.Second

// Quota allows Max attempts of Key in a window.
type Quota struct {
	Key string
	Max int
}

// Limiter counts the attempts of each key. The window of a key starts with its first
// attempt; when it is over, the count starts again.
type Limiter struct {
	window time.Duration

	mu        sync.Mutex
	entries   map[string]entry
	nextSweep time.Time
}

type entry struct {
	counted   int // finished attempts that count until windowEnd
	pending   int // attempts that are still being checked
	windowEnd time.Time
}

// New returns a Limiter with an empty count.
func New(window time.Duration) *Limiter {
	return &Limiter{window: window, entries: make(map[string]entry)}
}

// Do runs check, which tells whether the attempt counts. When a quota is used up, Do does
// not run it and returns how long to wait.
//
// The attempt takes its place in every quota before the check, not after a failure:
// otherwise requests that arrive together would all pass, because none of them has failed
// yet. An attempt that does not count, also one with a panic, frees its place.
func (l *Limiter) Do(quotas []Quota, check func() (count bool)) (wait time.Duration) {
	if wait := l.start(quotas); wait > 0 {
		return wait
	}
	count := false
	defer func() { l.finish(quotas, count) }()
	count = check()
	return 0
}

// Forget drops everything that is counted for key.
func (l *Limiter) Forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// start takes a place in every quota, or in none of them when one is used up. Then it
// returns how long to wait.
func (l *Limiter) start(quotas []Quota) (wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.sweep(now)
	for _, q := range quotas {
		switch e := l.current(q.Key, now); {
		case e.counted >= q.Max:
			wait = max(wait, e.windowEnd.Sub(now))
		case e.counted+e.pending >= q.Max:
			wait = max(wait, pendingWait)
		}
	}
	if wait > 0 {
		return wait
	}
	for _, q := range quotas {
		e := l.current(q.Key, now)
		e.pending++
		l.entries[q.Key] = e
	}
	return 0
}

// finish ends an attempt: it counts until the window ends, or its place is free again.
func (l *Limiter) finish(quotas []Quota, count bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	for _, q := range quotas {
		e := l.current(q.Key, now)
		e.pending = max(e.pending-1, 0) // the window may have ended, or Forget was called
		if count {
			e.counted++
		}
		if e.counted+e.pending == 0 {
			delete(l.entries, q.Key)
			continue
		}
		l.entries[q.Key] = e
	}
}

// current returns the entry of key, or an empty one when it has none in this window.
func (l *Limiter) current(key string, now time.Time) entry {
	e := l.entries[key]
	if !now.Before(e.windowEnd) {
		return entry{windowEnd: now.Add(l.window)}
	}
	return e
}

// sweep drops expired entries once per window, so the map does not keep clients that
// went away.
func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	for key, e := range l.entries {
		if !now.Before(e.windowEnd) {
			delete(l.entries, key)
		}
	}
	l.nextSweep = now.Add(l.window)
}
