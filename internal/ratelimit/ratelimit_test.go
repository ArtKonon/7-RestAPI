package ratelimit

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is a controllable time source.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(window time.Duration) (*limiter, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l := newLimiter(window)
	l.now = clock.now
	return l, clock
}

func TestLimiterBlocksUntilTheWindowEnds(t *testing.T) {
	l, clock := newTestLimiter(time.Minute)
	k := quota{"k", 3}
	for i := 1; i <= k.max; i++ {
		if ok, _ := l.start(k); !ok {
			t.Fatalf("attempt %d was refused before the limit", i)
		}
		l.finish(true, k.key)
	}
	if ok, wait := l.start(k); ok || wait != time.Minute {
		t.Fatalf("after 3 counted attempts: %v, %v; want false, 1m", ok, wait)
	}

	clock.advance(40 * time.Second)
	if ok, wait := l.start(k); ok || wait != 20*time.Second {
		t.Fatalf("in the same window: %v, %v; want false, 20s", ok, wait)
	}
	if ok, _ := l.start(quota{"other", 3}); !ok {
		t.Fatal("another key must not be blocked")
	}

	clock.advance(20 * time.Second)
	for i := 1; i <= k.max; i++ {
		if ok, _ := l.start(k); !ok {
			t.Fatalf("attempt %d of a new window was refused", i)
		}
		l.finish(true, k.key)
	}
}

// Attempts that are still being checked take places too. The answer must then not name
// the end of the window, because nothing has failed yet.
func TestLimiterPendingAttemptsTakePlaces(t *testing.T) {
	l, _ := newTestLimiter(time.Hour)
	k := quota{"k", 2}
	l.start(k)
	l.start(k)
	if ok, wait := l.start(k); ok || wait != pendingWait {
		t.Fatalf("two attempts are pending: %v, %v; want false, %v", ok, wait, pendingWait)
	}

	l.finish(false, k.key)
	if ok, _ := l.start(k); !ok {
		t.Fatal("a canceled attempt must free its place")
	}
	l.finish(true, k.key)
	l.finish(true, k.key)
	if ok, wait := l.start(k); ok || wait != time.Hour {
		t.Fatalf("two attempts are counted: %v, %v; want false, 1h", ok, wait)
	}
}

func TestLimiterTakesAPlaceInEveryQuotaOrInNone(t *testing.T) {
	l, _ := newTestLimiter(time.Minute)
	full, open := quota{"full", 1}, quota{"open", 5}
	l.start(full, open)
	l.finish(true, full.key, open.key)

	for i := 0; i < 10; i++ {
		if ok, _ := l.start(open, full); ok {
			t.Fatal("one used-up quota must refuse the attempt")
		}
	}
	if e := l.entries[open.key]; e.counted != 1 || e.pending != 0 {
		t.Fatalf("refused attempts must not use the other quota, got %+v", e)
	}
}

func TestLimiterKeepsOnlyWhatItNeeds(t *testing.T) {
	l, clock := newTestLimiter(time.Minute)
	l.start(quota{"canceled", 5})
	l.finish(false, "canceled")
	l.start(quota{"forgotten", 5})
	l.finish(true, "forgotten")
	l.forget("forgotten")
	if len(l.entries) != 0 {
		t.Fatalf("finished attempts that do not count must leave nothing, got %v", l.entries)
	}

	l.start(quota{"counted", 5})
	l.finish(true, "counted")
	l.start(quota{"never finished", 5})
	clock.advance(2 * time.Minute)
	l.start(quota{"new", 5})
	if _, ok := l.entries["new"]; !ok || len(l.entries) != 1 {
		t.Fatalf("expired entries must be swept, got %v", l.entries)
	}
}

func TestLimiterHoldsForParallelAttempts(t *testing.T) {
	l := newLimiter(time.Minute)
	k := quota{"k", 5}
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := l.start(k); ok {
				allowed.Add(1)
				l.finish(true, k.key)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != int32(k.max) {
		t.Fatalf("%d attempts were allowed, want %d", got, k.max)
	}
}

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter()
	for i := 0; i < LoginFailuresPerAccount; i++ {
		l.Failed("10.0.0.1", "Victim@Example.com")
	}
	if ok, wait := l.Allow("10.0.0.1", " victim@example.com"); ok || wait <= pendingWait {
		t.Fatalf("the account must be blocked from this address (case and spaces ignored): %v, %v", ok, wait)
	}
	if ok, _ := l.Allow("10.0.0.2", "victim@example.com"); !ok {
		t.Fatal("the account must stay open from another address")
	}
	if ok, _ := l.Allow("10.0.0.1", "other@example.com"); !ok {
		t.Fatal("another account from the same address must stay open below its limit")
	}

	for i := 0; i < LoginFailuresPerIP; i++ {
		l.Failed("10.0.0.3", "user"+string(rune('a'+i))+"@example.com")
	}
	if ok, _ := l.Allow("10.0.0.3", "fresh@example.com"); ok {
		t.Fatal("an address that tried many accounts must be blocked for every account")
	}
}

// Behind NAT, and in Docker Desktop, all people have one address. Typing errors of a
// class must not lock everybody out.
func TestLoginLimiterLeavesRoomForASharedAddress(t *testing.T) {
	l := NewLoginLimiter()
	for i := 0; i < 30; i++ {
		email := fmt.Sprintf("student%d@example.com", i)
		for try := 0; try < 2; try++ {
			if ok, wait := l.Allow("10.0.0.1", email); !ok {
				t.Fatalf("%s is refused for %v after errors of others", email, wait)
			}
			l.Failed("10.0.0.1", email)
		}
	}
}

// One attempt more than the limit is possible only when an earlier one did not count.
func TestLoginLimiterOutcomes(t *testing.T) {
	const ip, email = "10.0.0.1", "me@example.com"
	tests := []struct {
		name         string
		end          func(*LoginLimiter)
		wantAccount  int // failures of the account after 2 failures and end
		wantOfClient int // failures of the address after 2 failures and end
	}{
		{"failed", func(l *LoginLimiter) { l.Failed(ip, email) }, 3, 3},
		{"succeeded", func(l *LoginLimiter) { l.Succeeded(ip, email) }, 0, 2},
		{"canceled", func(l *LoginLimiter) { l.Canceled(ip, email) }, 2, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLoginLimiter()
			l.Failed(ip, email)
			l.Failed(ip, email)
			if ok, _ := l.Allow(ip, email); !ok {
				t.Fatal("two failures must not block")
			}

			tt.end(l)

			network, account := loginKeys(ip, email)
			if got := l.attempts.entries[account]; got.counted != tt.wantAccount || got.pending != 0 {
				t.Fatalf("account: %+v, want %d counted", got, tt.wantAccount)
			}
			if got := l.attempts.entries[network]; got.counted != tt.wantOfClient || got.pending != 0 {
				t.Fatalf("address: %+v, want %d counted", got, tt.wantOfClient)
			}
		})
	}
}

// An IPv6 client can use any address of its /64 network.
func TestNetworkOf(t *testing.T) {
	tests := map[string]string{
		"192.0.2.1":              "192.0.2.1",
		"::ffff:192.0.2.1":       "192.0.2.1",
		"2001:db8:1:2::1":        "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::9":   "2001:db8:1:2::/64",
		"2001:db8:1:3::1":        "2001:db8:1:3::/64",
		"fe80::1%en0":            "fe80::/64",
		"":                       "",
		"not an address":         "not an address",
		"2001:DB8:1:2:0:0:0:abc": "2001:db8:1:2::/64",
	}
	for ip, want := range tests {
		if got := networkOf(ip); got != want {
			t.Errorf("networkOf(%q) = %q, want %q", ip, got, want)
		}
	}

	l := NewLoginLimiter()
	for i := 0; i < LoginFailuresPerAccount; i++ {
		l.Failed("2001:db8:1:2::"+string(rune('1'+i)), "victim@example.com")
	}
	if ok, _ := l.Allow("2001:db8:1:2:aaaa::1", "victim@example.com"); ok {
		t.Fatal("a new address in the same network must not give new guesses")
	}
	if ok, _ := l.Allow("2001:db8:1:3::1", "victim@example.com"); !ok {
		t.Fatal("another network must not be blocked")
	}
}

// The client chooses the text of the email, so the limiter must not store it: neither
// personal data nor megabytes of text.
func TestLoginLimiterDoesNotStoreTheEmail(t *testing.T) {
	l := NewLoginLimiter()
	email := strings.Repeat("a", 1<<20) + "@example.com"
	l.Failed("10.0.0.1", email)
	for key := range l.attempts.entries {
		if len(key) > 100 || strings.Contains(key, "example.com") {
			t.Fatalf("the key must have a small fixed size, got %d bytes", len(key))
		}
	}
}

func TestRegistrationLimiter(t *testing.T) {
	const ip = "192.0.2.1"
	l := NewRegistrationLimiter()
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l.attempts.now = clock.now

	for i := 1; i <= RegistrationsPerIP; i++ {
		l.Allow(ip)
		l.Canceled(ip) // a typo
		if ok, _ := l.Allow(ip); !ok {
			t.Fatalf("registration %d was refused before the limit", i)
		}
		l.Attempted(ip)
	}
	if ok, wait := l.Allow(ip); ok || wait != RegistrationWindow {
		t.Fatalf("Allow = %v, %v; want refused for %v", ok, wait, RegistrationWindow)
	}
	if ok, _ := l.Allow("192.0.2.2"); !ok {
		t.Fatal("another address must not be blocked")
	}

	clock.advance(RegistrationWindow)
	if ok, _ := l.Allow(ip); !ok {
		t.Fatal("the address must be allowed again after the window")
	}
}

func TestNilLimitersAllowEverything(t *testing.T) {
	var logins *LoginLimiter
	var registrations *RegistrationLimiter
	for i := 0; i <= LoginFailuresPerIP; i++ {
		okLogin, _ := logins.Allow("192.0.2.1", "a@example.com")
		okRegistration, _ := registrations.Allow("192.0.2.1")
		if !okLogin || !okRegistration {
			t.Fatal("a nil limiter must allow every attempt")
		}
		logins.Failed("192.0.2.1", "a@example.com")
		logins.Succeeded("192.0.2.1", "a@example.com")
		logins.Canceled("192.0.2.1", "a@example.com")
		registrations.Attempted("192.0.2.1")
		registrations.Canceled("192.0.2.1")
	}
}
