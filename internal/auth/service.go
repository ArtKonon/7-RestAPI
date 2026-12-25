// Package auth signs people in and creates accounts. The JSON API and the web pages use
// the same Service, so both follow the same rules and count the same attempts.
package auth

import (
	"context"
	"errors"

	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

// ErrInvalidCredentials is the answer to an unknown email and to a wrong password alike.
var ErrInvalidCredentials = errors.New("invalid email or password")

// Service signs people in, creates accounts and issues tokens.
type Service struct {
	store         *repository.Store
	secret        []byte
	signIns       *ratelimit.Limiter
	registrations *ratelimit.Limiter
}

// NewService returns the service on store. secret signs the tokens; without one anybody could
// sign them, so NewService panics. The server needs only one service, because each one counts
// the attempts on its own.
func NewService(store *repository.Store, secret string) *Service {
	if secret == "" {
		panic("auth: the secret for the tokens is empty")
	}
	return &Service{
		store:         store,
		secret:        []byte(secret),
		signIns:       ratelimit.New(SignInWindow),
		registrations: ratelimit.New(RegistrationWindow),
	}
}

// SignIn returns the account with this email and password, or ErrInvalidCredentials. Too
// many failures from ip give a LimitError, also for the right password. Only a wrong email
// or password counts: an error of the database says nothing about them.
func (s *Service) SignIn(ctx context.Context, ip, email, password string) (user model.User, err error) {
	network, account := signInKeys(ip, email)
	wait := s.signIns.Do([]ratelimit.Quota{
		{Key: network, Max: SignInFailuresPerAddress},
		{Key: account, Max: SignInFailuresPerAccount},
	}, func() bool {
		user, err = s.checkPassword(ctx, email, password)
		return errors.Is(err, ErrInvalidCredentials)
	})
	if wait > 0 {
		return model.User{}, LimitError{"sign-in", wait}
	}
	if err == nil {
		// The failures of the address stay: one valid account must not reset the count
		// for guesses at other accounts.
		s.signIns.Forget(account)
	}
	return user, err
}

// checkPassword compares a password also when there is no account, so the response time
// does not reveal which emails have one.
func (s *Service) checkPassword(ctx context.Context, email, password string) (model.User, error) {
	var user model.User
	email, err := NormalizeEmail(email)
	if err == nil {
		user, err = s.store.UserByEmail(ctx, email)
	}
	if errors.Is(err, ErrInvalidEmail) || errors.Is(err, repository.ErrNotFound) {
		_ = ComparePassword(password, dummyHash())
		return model.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return model.User{}, err
	}
	if ComparePassword(password, user.PasswordHash) != nil {
		return model.User{}, ErrInvalidCredentials
	}
	return user, nil
}

// Register creates a reader account; only an administrator can give it another role. A
// used email gives repository.ErrEmailTaken. Every attempt counts for ip, because it costs
// a hash and tells whether the email is taken. A typo costs nothing and does not count.
func (s *Service) Register(ctx context.Context, ip, email, password string) (user model.User, err error) {
	email, err = NormalizeEmail(email)
	if err == nil {
		err = ValidatePassword(password)
	}
	if err != nil {
		return model.User{}, err
	}
	wait := s.registrations.Do([]ratelimit.Quota{{Key: networkOf(ip), Max: RegistrationsPerAddress}}, func() bool {
		var hash string
		if hash, err = HashPassword(password); err == nil {
			user, err = s.store.CreateUser(ctx, model.User{Email: email, PasswordHash: hash, Role: model.RoleReader})
		}
		return true
	})
	if wait > 0 {
		return model.User{}, LimitError{"registration", wait}
	}
	return user, err
}
