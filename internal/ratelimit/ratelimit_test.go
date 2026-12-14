package ratelimit

import (
	"sync"
	"testing"
	"time"
)

// fakeClock is a controllable time source.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(limit int, window time.Duration) (*Limiter, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l := NewLimiter(limit, window)
	l.now = clock.now
	return l, clock
}

func TestLimiterBlocksAfterMaxFailuresUntilWindowEnds(t *testing.T) {
	l, clock := newTestLimiter(3, time.Minute)

	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatalf("attempt %d was blocked before the limit", i+1)
		}
		l.Fail("k")
	}
	ok, wait := l.Allow("k")
	if ok || wait != time.Minute {
		t.Fatalf("Allow after 3 failures = %v, %v; want false, 1m", ok, wait)
	}

	clock.advance(40 * time.Second)
	if ok, wait := l.Allow("k"); ok || wait != 20*time.Second {
		t.Fatalf("Allow in the same window = %v, %v; want false, 20s", ok, wait)
	}
	if ok, _ := l.Allow("other"); !ok {
		t.Fatal("another key must not be blocked")
	}

	clock.advance(20 * time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("the key must be allowed again when the window ends")
	}
	l.Fail("k")
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("a failure in a new window must start a new count")
	}
}

func TestLimiterResetAndSweep(t *testing.T) {
	l, clock := newTestLimiter(1, time.Minute)
	l.Fail("k")
	l.Reset("k")
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("Reset must forget the failures")
	}

	l.Fail("old")
	clock.advance(2 * time.Minute)
	l.Fail("new")
	if _, kept := l.entries["old"]; kept {
		t.Fatal("expired entries must be swept")
	}
	if len(l.entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(l.entries))
	}
}

func TestLimiterIsSafeForConcurrentUse(t *testing.T) {
	l := NewLimiter(1000, time.Minute)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				l.Allow("k")
				l.Fail("k")
			}
		}()
	}
	wg.Wait()
	if got := l.entries["k"].failures; got != 800 {
		t.Fatalf("failures = %d, want 800", got)
	}
}

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter()

	for i := 0; i < LoginFailuresPerAccount; i++ {
		l.Failed("10.0.0.1", "Victim@Example.com")
	}
	if ok, wait := l.Allow("10.0.0.1", "victim@example.com"); ok || wait <= 0 {
		t.Fatalf("the account must be blocked from this IP (email case ignored): %v, %v", ok, wait)
	}
	if ok, _ := l.Allow("10.0.0.2", "victim@example.com"); !ok {
		t.Fatal("the account must stay open from another IP")
	}
	if ok, _ := l.Allow("10.0.0.1", "other@example.com"); !ok {
		t.Fatal("another account from the same IP must stay open below the IP limit")
	}

	for i := 0; i < LoginFailuresPerIP; i++ {
		l.Failed("10.0.0.3", "user"+string(rune('a'+i))+"@example.com")
	}
	if ok, _ := l.Allow("10.0.0.3", "fresh@example.com"); ok {
		t.Fatal("an IP that tried many accounts must be blocked for every account")
	}

	l.Failed("10.0.0.4", "me@example.com")
	l.Succeeded("10.0.0.4", "me@example.com")
	if got := l.perAccount.entries[accountKey("10.0.0.4", "me@example.com")].failures; got != 0 {
		t.Fatalf("success must reset the account counter, got %d failures", got)
	}
	if got := l.perIP.entries["10.0.0.4"].failures; got != 1 {
		t.Fatalf("success must keep the IP counter, got %d failures", got)
	}
}

func TestRegistrationLimiter(t *testing.T) {
	l := NewRegistrationLimiter()
	clock := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l.perIP.now = clock.now

	for i := 1; i <= RegistrationsPerIP; i++ {
		if ok, _ := l.Allow("192.0.2.1"); !ok {
			t.Fatalf("registration %d was blocked before the limit", i)
		}
		l.Attempted("192.0.2.1")
	}
	ok, wait := l.Allow("192.0.2.1")
	if ok || wait != RegistrationWindow {
		t.Fatalf("Allow = %v, %v; want blocked for %v", ok, wait, RegistrationWindow)
	}
	if ok, _ := l.Allow("192.0.2.2"); !ok {
		t.Fatal("another address must not be blocked")
	}

	clock.advance(RegistrationWindow)
	if ok, _ := l.Allow("192.0.2.1"); !ok {
		t.Fatal("the address must be allowed again after the window")
	}
}
