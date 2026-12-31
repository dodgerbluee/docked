package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/limit"
)

var (
	// ErrBadCredentials is the one answer for an unknown username, a wrong
	// password, a disabled account and an account without a password.
	ErrBadCredentials = errors.New("Invalid username or password")
	// ErrPasswordSignInOff refuses a correct password while only SSO is allowed.
	ErrPasswordSignInOff = errors.New("Local login is disabled. Please sign in with single sign-on.")
	// ErrTooManyAttempts refuses someone who has been guessing.
	ErrTooManyAttempts = errors.New("Too many failed sign-ins. Try again in a few minutes.")
)

// MaxUsernameLength applies to new names, and to every name before any work is
// done for it.
const MaxUsernameLength = 100

// UsernameTooLong reports whether a name is over the limit.
func UsernameTooLong(name string) bool {
	return len(name) > MaxUsernameLength && utf8.RuneCountInString(name) > MaxUsernameLength
}

const (
	signInLimit  = 20
	signInWindow = 15 * time.Minute
)

// Failed sign-ins are counted per account, by its id, so a changed or similar
// name shares nothing with another account. A device or an address that signed
// in to the account before has a count of its own: strangers can use up theirs
// without keeping the owner out. Names without an account are counted too, or
// the missing limit would tell which names exist.
var (
	byAddress = limit.NewPerClient(signInLimit, signInWindow)
	strangers = limit.NewCounter(signInLimit, signInWindow)
	unknown   = limit.NewCounter(signInLimit, signInWindow)
	known     = limit.NewCounter(signInLimit, signInWindow)
	confirms  = limit.NewCounter(signInLimit, signInWindow)
)

// reserve takes an attempt before the password is checked, so guesses sent at
// the same time all count. It returns how to give the attempt back.
func reserve(ctx context.Context, database *sql.DB, user *db.UserRow, username string) (refund func(), ok bool) {
	client := limit.ClientFrom(ctx)
	if user != nil {
		key := knownDevice(ctx, user.ID)
		if key == "" && isKnownAddress(ctx, database, user.ID, client) {
			key = addressHash(user.ID, client)
		}
		if key != "" {
			return func() { known.Refund(key) }, known.Take(key)
		}
	}
	if client.Address != "" {
		if !byAddress.Take("", client) {
			return nil, false
		}
		refund = func() { byAddress.Refund("", client) }
	} else {
		refund = func() {}
	}
	counter, key := unknown, strings.ToLower(username)
	if user != nil {
		counter, key = strangers, strconv.FormatInt(user.ID, 10)
	}
	if !counter.Take(key) {
		refund()
		return nil, false
	}
	first := refund
	return func() { first(); counter.Refund(key) }, true
}

// SignIn checks a username and password. passwordAllowed is false when the
// server accepts SSO only; instance admins may still use their password then,
// so a broken identity provider cannot lock the owner out.
func SignIn(ctx context.Context, database *sql.DB, username, password string, passwordAllowed bool) (*db.UserRow, error) {
	if UsernameTooLong(username) {
		return nil, ErrBadCredentials
	}
	user, err := db.GetUserByUsername(ctx, database, username)
	if err != nil {
		return nil, fmt.Errorf("look up user: %w", err)
	}
	refund, ok := reserve(ctx, database, user, username)
	if !ok {
		return nil, ErrTooManyAttempts
	}
	hash := dummyHash()
	if user != nil && user.PasswordHash.String != "" {
		hash = user.PasswordHash.String
	}
	matches, err := CheckPassword(hash, password)
	if err != nil {
		refund()
		return nil, err
	}
	if !matches || user == nil || user.PasswordHash.String == "" || user.Disabled == 1 {
		return nil, ErrBadCredentials
	}
	if !passwordAllowed && user.InstanceAdmin != 1 {
		return nil, ErrPasswordSignInOff
	}
	refund()
	RememberAddress(ctx, database, user.ID)

	if NeedsRehash(hash) {
		if fresh, err := HashPassword(password); err != nil {
			slog.Warn("could not upgrade a password hash", "error", err.Error())
		} else if err := db.RehashPassword(ctx, database, user.ID, hash, fresh); err != nil {
			slog.Warn("could not upgrade a password hash", "error", err.Error())
		}
	}
	if err := db.UpdateLastLogin(ctx, database, user.Username); err != nil {
		slog.Warn("could not record the last sign-in", "error", err.Error())
	}
	return user, nil
}

// ConfirmPassword checks the current password of a signed-in user before a
// change to their account. Its limit is separate, so strangers at the sign-in
// page cannot use it up.
func ConfirmPassword(user *db.UserRow, password string) error {
	key := strconv.FormatInt(user.ID, 10)
	if !confirms.Take(key) {
		return ErrTooManyAttempts
	}
	if user.PasswordHash.String == "" {
		return errors.New("current password is incorrect")
	}
	matches, err := CheckPassword(user.PasswordHash.String, password)
	if err != nil {
		confirms.Refund(key)
		return err
	}
	if !matches {
		return errors.New("current password is incorrect")
	}
	confirms.Refund(key)
	return nil
}

// ResetLimits forgets every counted attempt. For tests.
func ResetLimits() {
	byAddress = limit.NewPerClient(signInLimit, signInWindow)
	for _, c := range []**limit.Counter{&strangers, &unknown, &known, &confirms} {
		*c = limit.NewCounter(signInLimit, signInWindow)
	}
}
