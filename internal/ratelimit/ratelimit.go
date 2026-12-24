// Package ratelimit counts attempts per client in a fixed time window. It slows down
// password guessing and mass registration; the counters live in memory, so every
// server instance counts on its own.
//
// An attempt takes its place before the password is checked, not after a failure.
// Otherwise requests that arrive together would all pass the limit, because none of
// them has failed yet.
package ratelimit

import (
	"crypto/sha256"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// pendingWait is the answer when the places are taken by attempts that are still being
// checked, for example when a whole class signs in at once. One of them can succeed
// and free its place at any moment, so the client may retry soon.
const pendingWait = time.Second

// limiter counts the attempts of each key. The window of a key starts with its first
// attempt; when it is over, the count starts again.
type limiter struct {
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	entries   map[string]entry
	nextSweep time.Time
}

type entry struct {
	counted   int // finished attempts that count until windowEnd
	pending   int // attempts that are still being checked
	windowEnd time.Time
}

// quota allows max attempts of key per window.
type quota struct {
	key string
	max int
}

func newLimiter(window time.Duration) *limiter {
	return &limiter{window: window, now: time.Now, entries: make(map[string]entry)}
}

// start takes a place in every quota, or in none of them when one is used up. Then it
// also returns how long to wait. Every started attempt must be passed to finish; one
// that is forgotten keeps its place until the window ends.
func (l *limiter) start(quotas ...quota) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)
	var wait time.Duration
	for _, q := range quotas {
		switch e := l.current(q.key, now); {
		case e.counted >= q.max:
			wait = max(wait, e.windowEnd.Sub(now))
		case e.counted+e.pending >= q.max:
			wait = max(wait, pendingWait)
		}
	}
	if wait > 0 {
		return false, wait
	}
	for _, q := range quotas {
		e := l.current(q.key, now)
		e.pending++
		l.entries[q.key] = e
	}
	return true, 0
}

// finish ends one attempt of every key: it counts until the window ends, or its place
// is free again.
func (l *limiter) finish(count bool, keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	for _, key := range keys {
		e := l.current(key, now)
		e.pending = max(e.pending-1, 0)
		if count {
			e.counted++
		}
		if e.counted+e.pending == 0 {
			delete(l.entries, key)
			continue
		}
		l.entries[key] = e
	}
}

// forget drops everything that is counted for key.
func (l *limiter) forget(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// current returns the entry of key, or an empty one when it has none in this window.
func (l *limiter) current(key string, now time.Time) entry {
	e := l.entries[key]
	if !now.Before(e.windowEnd) {
		return entry{windowEnd: now.Add(l.window)}
	}
	return e
}

// sweep drops expired entries once per window, so the map does not keep clients that
// went away.
func (l *limiter) sweep(now time.Time) {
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

// networkOf returns the key of a client address. An IPv6 client usually has a whole
// /64 network and can change its address inside it at will, so the network is the
// client. An IPv4 address stays as it is, also when it is written as IPv6.
func networkOf(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	network, err := addr.Prefix(64)
	if err != nil {
		return ip
	}
	return network.String()
}

// Limits of NewLoginLimiter. Behind NAT, and in Docker Desktop, many people have one
// address, so the limit of an address is much higher than the limit of one account.
const (
	LoginWindow             = 15 * time.Minute
	LoginFailuresPerAccount = 5
	LoginFailuresPerIP      = 100
)

// LoginLimiter throttles failed sign-ins. It counts failures per client address
// (against one source trying many accounts) and per address and email pair (against
// one source guessing one password). The pair, not the email alone, is the key, so an
// attacker cannot lock a real user out from another network.
//
// Allow starts an attempt; Failed, Succeeded or Canceled ends it. A nil LoginLimiter
// allows everything.
type LoginLimiter struct {
	attempts *limiter
}

// NewLoginLimiter returns a LoginLimiter with the limits above.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{attempts: newLimiter(LoginWindow)}
}

// Allow reports whether a sign-in from ip for email may be checked now and, when it
// may not, how long to wait.
func (l *LoginLimiter) Allow(ip, email string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	network, account := loginKeys(ip, email)
	return l.attempts.start(quota{network, LoginFailuresPerIP}, quota{account, LoginFailuresPerAccount})
}

// Failed ends an attempt with a wrong email or password. Only these count.
func (l *LoginLimiter) Failed(ip, email string) {
	if l == nil {
		return
	}
	network, account := loginKeys(ip, email)
	l.attempts.finish(true, network, account)
}

// Succeeded ends an attempt with the right password and forgets the failures of this
// account from this address. The failures of the address stay: one valid account must
// not reset the count for guesses at other accounts.
func (l *LoginLimiter) Succeeded(ip, email string) {
	if l == nil {
		return
	}
	network, account := loginKeys(ip, email)
	l.attempts.finish(false, network)
	l.attempts.forget(account)
}

// Canceled ends an attempt that the server could not check, for example because the
// database did not answer.
func (l *LoginLimiter) Canceled(ip, email string) {
	if l == nil {
		return
	}
	network, account := loginKeys(ip, email)
	l.attempts.finish(false, network, account)
}

// loginKeys returns the keys of the client address and of the account. The account key
// holds a hash of the email: it has a fixed size, whatever text the client sends, and
// keeps no personal data in memory.
func loginKeys(ip, email string) (network, account string) {
	network = networkOf(ip)
	hash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return network, network + "|" + string(hash[:])
}

// Limits of NewRegistrationLimiter. They leave room for a class or a reading room
// behind one shared address, and still stop mass account creation from it.
const (
	RegistrationWindow = time.Hour
	RegistrationsPerIP = 20
)

// RegistrationLimiter limits registrations per client address. Each one costs a bcrypt
// hash and may create an account, and its answer shows whether an email is taken,
// so a limit slows down spam accounts, CPU load and email probing alike.
//
// Allow starts an attempt; Attempted or Canceled ends it. A nil RegistrationLimiter
// allows everything.
type RegistrationLimiter struct {
	attempts *limiter
}

// NewRegistrationLimiter returns a RegistrationLimiter with the limits above.
func NewRegistrationLimiter() *RegistrationLimiter {
	return &RegistrationLimiter{attempts: newLimiter(RegistrationWindow)}
}

// Allow reports whether ip may register now and, when it may not, how long to wait.
func (l *RegistrationLimiter) Allow(ip string) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	return l.attempts.start(quota{networkOf(ip), RegistrationsPerIP})
}

// Attempted ends a registration that reached the password hash: a new account, a taken
// email or a server error after it.
func (l *RegistrationLimiter) Attempted(ip string) {
	if l == nil {
		return
	}
	l.attempts.finish(true, networkOf(ip))
}

// Canceled ends a registration with rejected input (a malformed email, a short
// password). It is not counted, so a visitor can correct a typo.
func (l *RegistrationLimiter) Canceled(ip string) {
	if l == nil {
		return
	}
	l.attempts.finish(false, networkOf(ip))
}
