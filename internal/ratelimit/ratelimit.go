// Package ratelimit counts attempts per key in a fixed time window. It slows down
// password guessing and mass registration; the counters live in memory, so every
// server instance counts on its own.
package ratelimit

import (
	"strings"
	"sync"
	"time"
)

// Limiter allows at most max failures per key within window. The window of a key
// starts with its first failure.
type Limiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	entries   map[string]entry
	nextSweep time.Time
}

type entry struct {
	failures  int
	windowEnd time.Time
}

// NewLimiter returns a Limiter that blocks a key after limit failures within window.
func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{max: limit, window: window, now: time.Now, entries: make(map[string]entry)}
}

// Allow reports whether key may try again and, when it may not, how long to wait.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	e, ok := l.entries[key]
	if !ok || !now.Before(e.windowEnd) || e.failures < l.max {
		return true, 0
	}
	return false, e.windowEnd.Sub(now)
}

// Fail records a failure for key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)
	e := l.entries[key]
	if !now.Before(e.windowEnd) {
		e = entry{windowEnd: now.Add(l.window)}
	}
	e.failures++
	l.entries[key] = e
}

// Reset forgets the failures of key.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// sweep drops expired entries once per window, so the map does not keep keys that
// stopped failing.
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

// Defaults of NewLoginLimiter.
const (
	LoginWindow             = 15 * time.Minute
	LoginFailuresPerAccount = 5
	LoginFailuresPerIP      = 20
)

// LoginLimiter throttles failed sign-ins. It counts failures per client IP (against
// one source trying many accounts) and per IP and email pair (against one source
// guessing one password). The pair, not the email alone, is the key, so an attacker
// cannot lock a real user out from another network.
type LoginLimiter struct {
	perIP      *Limiter
	perAccount *Limiter
}

// NewLoginLimiter returns a LoginLimiter with the default limits.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{
		perIP:      NewLimiter(LoginFailuresPerIP, LoginWindow),
		perAccount: NewLimiter(LoginFailuresPerAccount, LoginWindow),
	}
}

// Allow reports whether a sign-in from ip for email may be checked now and, when it
// may not, how long to wait.
func (l *LoginLimiter) Allow(ip, email string) (bool, time.Duration) {
	okIP, waitIP := l.perIP.Allow(ip)
	okAccount, waitAccount := l.perAccount.Allow(accountKey(ip, email))
	return okIP && okAccount, max(waitIP, waitAccount)
}

// Failed records a failed sign-in.
func (l *LoginLimiter) Failed(ip, email string) {
	l.perIP.Fail(ip)
	l.perAccount.Fail(accountKey(ip, email))
}

// Succeeded forgets the failures of this account from this IP. The IP counter stays:
// one valid account must not reset the count for guesses at other accounts.
func (l *LoginLimiter) Succeeded(ip, email string) {
	l.perAccount.Reset(accountKey(ip, email))
}

func accountKey(ip, email string) string {
	return ip + "|" + strings.ToLower(strings.TrimSpace(email))
}

// Defaults of NewRegistrationLimiter. The limit leaves room for a class or a reading
// room behind one shared address, and still stops mass account creation from it.
const (
	RegistrationWindow = time.Hour
	RegistrationsPerIP = 20
)

// RegistrationLimiter limits registrations per client IP. Each one costs a bcrypt
// hash and may create an account, and its answer shows whether an email is taken,
// so a limit slows down spam accounts, CPU load and email probing alike.
type RegistrationLimiter struct {
	perIP *Limiter
}

// NewRegistrationLimiter returns a RegistrationLimiter with the default limits.
func NewRegistrationLimiter() *RegistrationLimiter {
	return &RegistrationLimiter{perIP: NewLimiter(RegistrationsPerIP, RegistrationWindow)}
}

// Allow reports whether ip may register now and, when it may not, how long to wait.
func (l *RegistrationLimiter) Allow(ip string) (bool, time.Duration) {
	return l.perIP.Allow(ip)
}

// Attempted records a registration that reached the password hash: a new account or
// a taken email. Rejected input (a malformed email, a short password) is not counted,
// so a visitor can correct a typo.
func (l *RegistrationLimiter) Attempted(ip string) {
	l.perIP.Fail(ip)
}
