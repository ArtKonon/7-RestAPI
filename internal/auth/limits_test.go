package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// signIn makes one sign-in with a wrong password and checks the answer. An email that is
// not an address needs no database, but it counts like any other.
func signIn(t *testing.T, s *Service, ip, email string, want error) {
	t.Helper()
	if _, err := s.SignIn(t.Context(), ip, email, "wrong password"); err != want {
		t.Errorf("sign in as %q from %s: got %v, want %v", email, ip, err, want)
	}
}

// An account is blocked only for the network that guesses. Otherwise anybody could lock a
// user out. synctest has a clock of its own, so the waits are exact.
func TestSignInLimitOfAnAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewService(repository.NewStore(nil), "secret")
		for i := range SignInFailuresPerAccount {
			signIn(t, s, fmt.Sprintf("2001:db8:1:2::%d", i), "Victim", ErrInvalidCredentials)
		}
		time.Sleep(time.Minute)
		signIn(t, s, "2001:db8:1:2:aaaa::1", " victim ", LimitError{"sign-in", SignInWindow - time.Minute})
		signIn(t, s, "2001:db8:1:3::1", "victim", ErrInvalidCredentials)
		signIn(t, s, "2001:db8:1:2::1", "other", ErrInvalidCredentials)

		time.Sleep(SignInWindow - time.Minute)
		signIn(t, s, "2001:db8:1:2::1", "victim", ErrInvalidCredentials)
	})
}

// Behind NAT, and in Docker Desktop, all people have one address. Typing errors of a class
// must not lock everybody out, but guesses at many accounts must stop.
func TestSignInLimitOfAnAddress(t *testing.T) {
	const ip = "192.0.2.1"
	s := NewService(repository.NewStore(nil), "secret")
	// bcrypt is slow on purpose, so most failures go to the limiter directly.
	fail := func(email string) {
		network, account := signInKeys(ip, email)
		quotas := []ratelimit.Quota{{Key: network, Max: SignInFailuresPerAddress}, {Key: account, Max: SignInFailuresPerAccount}}
		if wait := s.signIns.Do(quotas, func() bool { return true }); wait > 0 {
			t.Fatalf("%s is refused for %v after errors of others", email, wait)
		}
	}
	for i := range 30 {
		fail(fmt.Sprintf("student-%d", i))
		fail(fmt.Sprintf("student-%d", i))
	}
	for i := range SignInFailuresPerAddress - 60 - 1 {
		fail(fmt.Sprintf("guess-%d", i))
	}
	signIn(t, s, ip, "last", ErrInvalidCredentials)
	var limit LimitError
	if _, err := s.SignIn(t.Context(), ip, "fresh", "wrong password"); !errors.As(err, &limit) {
		t.Errorf("after %d failures: got %v, want a LimitError", SignInFailuresPerAddress, err)
	}
	signIn(t, s, "192.0.2.2", "fresh", ErrInvalidCredentials)
}

// The time of the answer must not tell which emails have an account. bcrypt takes more than
// 20 ms on any computer, everything else here takes much less than 1 ms.
func TestSignInWithoutAnAccountTakesTime(t *testing.T) {
	s := NewService(repository.NewStore(nil), "secret")
	signIn(t, s, "192.0.2.1", "nobody", ErrInvalidCredentials) // makes the hash for the others
	start := time.Now()
	signIn(t, s, "192.0.2.1", "nobody", ErrInvalidCredentials)
	if took := time.Since(start); took < 5*time.Millisecond {
		t.Errorf("the answer took only %v, so the server compared no password", took)
	}
}

// counted returns the number of attempts that l has for key: with a larger quota it lets an
// attempt through.
func counted(l *ratelimit.Limiter, key string) int {
	count := 0
	for l.Do([]ratelimit.Quota{{Key: key, Max: count + 1}}, func() bool { return false }) > 0 {
		count++
	}
	return count
}

// Only a wrong email or password counts. A success clears the failures of the account, but
// not of the address: a guesser with an account of his own could start again and again.
func TestSignInCountsOnlyFailures(t *testing.T) {
	const ip, email, password = "192.0.2.1", "ann@example.com", "correct horse"
	db := testdb.Schema(t)
	s := NewService(repository.NewStore(db), "secret")
	ann, err := s.Register(t.Context(), ip, email, password)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	network, account := signInKeys(ip, email)
	check := func(ofAccount, ofAddress int) {
		t.Helper()
		if a, n := counted(s.signIns, account), counted(s.signIns, network); a != ofAccount || n != ofAddress {
			t.Fatalf("%d failures of the account and %d of the address count, want %d and %d", a, n, ofAccount, ofAddress)
		}
	}

	signIn(t, s, ip, email, ErrInvalidCredentials)
	signIn(t, s, ip, email, ErrInvalidCredentials)
	check(2, 2)
	if user, err := s.SignIn(t.Context(), ip, " Ann@Example.com ", password); err != nil || user.ID != ann.ID {
		t.Fatalf("the right password: got %+v, %v; want the account %d", user, err, ann.ID)
	}
	check(0, 2)
	signIn(t, s, ip, email, ErrInvalidCredentials)
	check(1, 3)

	if err := db.Exec("DROP TABLE users CASCADE").Error; err != nil {
		t.Fatalf("break the database: %v", err)
	}
	if _, err := s.SignIn(t.Context(), ip, email, password); !strings.Contains(fmt.Sprint(err), "SQLSTATE") {
		t.Fatalf("without a table: got %v, want the error of the database", err)
	}
	check(1, 3)
}

// A registration counts when it costs a hash, also when the email is taken. A typo does
// not count, and the visitor can read what is wrong also when the limit is used up.
func TestRegistrationLimit(t *testing.T) {
	const ip, email, password = "192.0.2.1", "ann@example.com", "correct horse"
	s := NewService(repository.NewStore(testdb.Schema(t)), "secret")
	register := func(ip, email, password string) error {
		_, err := s.Register(t.Context(), ip, email, password)
		return err
	}
	typos := func(count int) {
		t.Helper()
		if err := register(ip, "not-an-email", password); err != ErrInvalidEmail {
			t.Errorf("malformed email: got %v, want ErrInvalidEmail", err)
		}
		if err := register(ip, email, "short"); err != ErrShortPassword {
			t.Errorf("short password: got %v, want ErrShortPassword", err)
		}
		if got := counted(s.registrations, ip); got != count {
			t.Fatalf("%d registrations count, want %d", got, count)
		}
	}

	typos(0)
	if err := register(ip, email, password); err != nil {
		t.Fatalf("Register: %v", err)
	}
	typos(1)
	for range RegistrationsPerAddress - 2 {
		s.registrations.Do([]ratelimit.Quota{{Key: ip, Max: RegistrationsPerAddress}}, func() bool { return true })
	}
	if err := register(ip, email, password); !errors.Is(err, repository.ErrEmailTaken) {
		t.Fatalf("the last registration: got %v, want ErrEmailTaken", err)
	}

	var limit LimitError
	err := register(ip, "bob@example.com", password)
	if !errors.As(err, &limit) || limit.Action != "registration" || limit.Wait > RegistrationWindow || limit.Wait < RegistrationWindow-time.Minute {
		t.Fatalf("after %d registrations: got %#v, want a LimitError for about an hour", RegistrationsPerAddress, err)
	}
	typos(RegistrationsPerAddress)
	if err := register("192.0.2.2", "bob@example.com", password); err != nil {
		t.Fatalf("another address: %v", err)
	}
}

func TestLimitErrorSaysHowLongToWait(t *testing.T) {
	for wait, want := range map[time.Duration]string{
		time.Millisecond:             "1 s",
		time.Second:                  "1 s",
		58*time.Second + 1:           "59 s",
		time.Minute:                  "1 min",
		14*time.Minute + time.Second: "15 min",
		SignInWindow:                 "15 min",
		RegistrationWindow:           "60 min",
	} {
		want = "too many sign-in attempts from your network. Try again in " + want
		if got := (LimitError{"sign-in", wait}).Error(); got != want {
			t.Errorf("%v: got %q, want %q", wait, got, want)
		}
	}
}

// The client chooses the text of the email, so the keys must not hold it: neither personal
// data nor megabytes of text.
func TestSignInKeys(t *testing.T) {
	network, account := signInKeys("192.0.2.1", strings.Repeat("a", 1<<20)+"@example.com")
	if network != "192.0.2.1" || len(account) > 100 || strings.Contains(account, "example.com") {
		t.Errorf("the keys must have a small fixed size and no email, got %q and %d bytes", network, len(account))
	}

	_, ann := signInKeys("192.0.2.1", "ann@example.com")
	if _, same := signInKeys("::ffff:192.0.2.1", " Ann@Example.COM "); same != ann {
		t.Error("the case and the spaces of an email must not make another account")
	}
	_, bob := signInKeys("192.0.2.1", "bob@example.com")
	_, elsewhere := signInKeys("192.0.2.2", "ann@example.com")
	if ann == bob || ann == elsewhere {
		t.Error("another email and another address must have keys of their own")
	}
}

// An IPv6 client can use any address of its /64 network.
func TestNetworkOf(t *testing.T) {
	for ip, want := range map[string]string{
		"192.0.2.1":              "192.0.2.1",
		"::ffff:192.0.2.1":       "192.0.2.1",
		"2001:db8:1:2::1":        "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::9":   "2001:db8:1:2::/64",
		"2001:db8:1:3::1":        "2001:db8:1:3::/64",
		"fe80::1%en0":            "fe80::/64",
		"":                       "",
		"not an address":         "not an address",
		"2001:DB8:1:2:0:0:0:abc": "2001:db8:1:2::/64",
	} {
		if got := networkOf(ip); got != want {
			t.Errorf("networkOf(%q) = %q, want %q", ip, got, want)
		}
	}
}
