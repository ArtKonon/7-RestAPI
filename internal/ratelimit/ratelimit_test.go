package ratelimit

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// try makes one attempt and checks how long the client has to wait. The check must run
// only when there is no wait. count says whether the attempt counts.
func try(t *testing.T, l *Limiter, count bool, want time.Duration, quotas ...Quota) {
	t.Helper()
	checked := false
	wait := l.Do(quotas, func() bool {
		checked = true
		return count
	})
	if wait != want || checked != (want == 0) {
		t.Fatalf("wait %v, checked %v; want the wait %v", wait, checked, want)
	}
}

// synctest.Test has a clock of its own: time.Sleep takes no time, and the waits are exact.
func TestLimiterBlocksUntilTheWindowEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Minute)
		// Another key starts earlier, so expired entries are not swept just when k expires.
		early := Quota{"early", 1}
		try(t, l, true, 0, early)
		time.Sleep(30 * time.Second)

		k := Quota{"k", 3}
		for range 2 {
			for range k.Max { // the first attempt starts the window
				try(t, l, true, 0, k)
				time.Sleep(10 * time.Second)
			}
			try(t, l, true, 30*time.Second, k)
			time.Sleep(10 * time.Second)
			try(t, l, true, 20*time.Second, k)
			try(t, l, true, 0, Quota{"other", 9})

			time.Sleep(20 * time.Second) // a new window starts
		}
	})
}

// Attempts that are still being checked take places too. The answer must then not name
// the end of the window, because nothing has failed yet.
func TestLimiterPendingAttemptsTakePlaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Hour)
		k := Quota{"k", 2}
		l.Do([]Quota{k}, func() bool {
			l.Do([]Quota{k}, func() bool {
				try(t, l, true, pendingWait, k)
				return false
			})
			try(t, l, true, 0, k) // the inner attempt did not count, so its place is free
			try(t, l, true, pendingWait, k)
			return true
		})
		try(t, l, true, time.Hour, k)
	})
}

func TestLimiterTakesAPlaceInEveryQuotaOrInNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Minute)
		full, open := Quota{"full", 1}, Quota{"open", 3}
		try(t, l, true, 0, full, open)
		for range 5 {
			try(t, l, true, time.Minute, open, full)
		}
		// The refused attempts took no place here: two of three are left.
		try(t, l, true, 0, open)
		try(t, l, true, 0, open)
		try(t, l, true, time.Minute, open)
	})
}

// With the shorter wait the client would come back too early.
func TestLimiterWaitsForTheLastQuota(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Minute)
		early, late := Quota{"early", 1}, Quota{"late", 1}
		try(t, l, true, 0, early)
		time.Sleep(20 * time.Second)
		try(t, l, true, 0, late)
		try(t, l, true, time.Minute, early, late)
		try(t, l, true, time.Minute, late, early)
	})
}

// The map must not grow with every client that ever came.
func TestLimiterKeepsOnlyWhatItNeeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Minute)
		try(t, l, false, 0, Quota{"free", 1})
		try(t, l, true, 0, Quota{"forgotten", 1})
		l.Forget("forgotten")
		try(t, l, false, 0, Quota{"forgotten", 1})
		if len(l.entries) != 0 {
			t.Fatalf("attempts that do not count must leave nothing, got %v", l.entries)
		}

		try(t, l, true, 0, Quota{"old", 1})
		l.Do([]Quota{{"slow", 1}}, func() bool {
			time.Sleep(2 * time.Minute) // longer than the window
			try(t, l, true, 0, Quota{"new", 1})
			return false
		})
		if _, ok := l.entries["new"]; !ok || len(l.entries) != 1 {
			t.Fatalf("expired entries must be swept, got %v", l.entries)
		}
	})
}

// A check sleeps until all attempts have started, so they really overlap.
func TestLimiterHoldsForParallelAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(time.Minute)
		k := Quota{"k", 5}
		var checked, refused atomic.Int32
		for range 200 {
			go func() {
				wait := l.Do([]Quota{k}, func() bool {
					checked.Add(1)
					time.Sleep(time.Second)
					return true
				})
				if wait == pendingWait {
					refused.Add(1)
				}
			}()
		}
		time.Sleep(2 * time.Second)
		if checked.Load() != 5 || refused.Load() != 195 {
			t.Fatalf("%d attempts were checked and %d refused, want 5 and 195", checked.Load(), refused.Load())
		}
	})
}

// The server recovers from a panic and goes on, so the place must not stay taken.
func TestLimiterFreesThePlaceAfterAPanic(t *testing.T) {
	l := New(time.Minute)
	k := Quota{"k", 1}
	func() {
		defer func() {
			if got := recover(); got != "boom" {
				t.Errorf("the caller got %v, want the panic of the check", got)
			}
		}()
		l.Do([]Quota{k}, func() bool { panic("boom") })
	}()
	try(t, l, true, 0, k)
}
