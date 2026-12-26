// Package auth signs people in and out, creates accounts and changes passwords. The JSON API
// and the web pages use the same Service, so both follow the same rules and count the same
// attempts.
package auth

import (
	"context"
	"crypto/rand"
	"errors"

	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

// ErrInvalidCredentials is the answer to an unknown email and to a wrong password alike.
var ErrInvalidCredentials = errors.New("invalid email or password")

// Service signs people in, creates accounts, issues tokens and changes passwords.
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

// ChangePassword gives a signed-in user a new password and ends all sign-ins of the account.
// The returned account is for the next token of this client. The current password is needed:
// a stolen token of a reader or librarian must not be enough to take the account over. A
// wrong one (ErrWrongPassword) counts as a failed sign-in.
func (s *Service) ChangePassword(ctx context.Context, ip, email, current, password string) (model.User, error) {
	if err := ValidatePassword(password); err != nil {
		return model.User{}, err
	}
	user, err := s.SignIn(ctx, ip, email, current)
	if errors.Is(err, ErrInvalidCredentials) {
		return model.User{}, ErrWrongPassword
	}
	if err != nil {
		return model.User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return model.User{}, err
	}
	return s.store.SetPassword(ctx, user, hash)
}

// ResetPassword gives an account a temporary password, ends all its sign-ins and returns the
// password. Only the answer to the administrator has it. The hash takes time, so it comes
// first: then the account has almost no time to change between the read and the write.
func (s *Service) ResetPassword(ctx context.Context, id int) (string, error) {
	password := rand.Text()[:12] // letters and digits, 60 random bits
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}
	user, err := s.store.User(ctx, id)
	if err != nil {
		return "", err
	}
	_, err = s.store.SetPassword(ctx, user, hash)
	return password, err
}
