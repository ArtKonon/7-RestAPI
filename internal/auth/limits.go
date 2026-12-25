package auth

import (
	"crypto/sha256"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"time"
)

// Limits of failed sign-ins. The one for an account stops guesses at one password, the one
// for an address stops guesses at many accounts. Behind NAT, and in Docker Desktop, many
// people have one address, so its limit is much higher.
const (
	SignInWindow             = 15 * time.Minute
	SignInFailuresPerAccount = 5
	SignInFailuresPerAddress = 100
)

// Limits of registrations. They leave room for a class or a reading room behind one shared
// address, and still stop mass account creation from it.
const (
	RegistrationWindow      = time.Hour
	RegistrationsPerAddress = 20
)

// LimitError means that the client made too many attempts and has to wait.
type LimitError struct {
	Action string // "sign-in" or "registration"
	Wait   time.Duration
}

func (e LimitError) Error() string {
	wait := fmt.Sprintf("%.0f min", math.Ceil(e.Wait.Minutes()))
	if e.Wait < time.Minute {
		wait = fmt.Sprintf("%.0f s", math.Ceil(e.Wait.Seconds()))
	}
	return "too many " + e.Action + " attempts from your network. Try again in " + wait
}

// signInKeys returns the keys of the client address and of the account. The account key
// holds the address too, so an attacker cannot lock a real user out from another network.
// It holds a hash of the email: the hash has a fixed size, whatever text the client sends,
// and keeps no personal data in memory.
func signInKeys(ip, email string) (network, account string) {
	network = networkOf(ip)
	hash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return network, network + "|" + string(hash[:])
}

// networkOf returns the key of a client address. An IPv6 client usually has a whole
// /64 network and can change its address inside it at will, so the network is the
// client. An IPv4 address is its own key, also when it is written as IPv6.
func networkOf(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	network, _ := addr.Prefix(64) // an IPv6 address always has one
	return network.String()
}
