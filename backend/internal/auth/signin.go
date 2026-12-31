package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/db"
)

var (
	// ErrBadCredentials is the one answer for an unknown username, a wrong
	// password, a disabled account and an account without a password.
	ErrBadCredentials = errors.New("Invalid username or password")
	// ErrPasswordSignInOff refuses a correct password while only SSO is allowed.
	ErrPasswordSignInOff = errors.New("Local login is disabled. Please sign in with single sign-on.")
	// ErrTooManyAttempts refuses an account that is being guessed.
	ErrTooManyAttempts = errors.New("Too many failed sign-ins for this account. Try again in a few minutes.")
)

// failures counts wrong passwords per account, on top of the limits per
// address, so guessing from many addresses is slowed too.
var failures = attemptLimiter{limit: 20, window: 15 * time.Minute}

type attemptLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	slots  map[string]*attemptSlot
}

type attemptSlot struct {
	count int
	reset time.Time
}

func (l *attemptLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.slots[key]
	return s != nil && time.Now().Before(s.reset) && s.count >= l.limit
}

func (l *attemptLimiter) fail(key string) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.slots == nil {
		l.slots = map[string]*attemptSlot{}
	}
	if len(l.slots) > 10000 {
		for k, s := range l.slots {
			if now.After(s.reset) {
				delete(l.slots, k)
			}
		}
	}
	s := l.slots[key]
	if s == nil || now.After(s.reset) {
		s = &attemptSlot{reset: now.Add(l.window)}
		l.slots[key] = s
	}
	s.count++
}

func (l *attemptLimiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.slots, key)
}

// SignIn checks a username and password. passwordAllowed is false when the
// server accepts SSO only; instance admins may still use their password then,
// so a broken identity provider cannot lock the owner out.
func SignIn(ctx context.Context, database *sql.DB, username, password string, passwordAllowed bool) (*db.UserRow, error) {
	key := strings.ToLower(username)
	if failures.blocked(key) {
		return nil, ErrTooManyAttempts
	}
	user, err := db.GetUserByUsername(ctx, database, username)
	if err != nil {
		return nil, fmt.Errorf("look up user: %w", err)
	}
	if user == nil || user.PasswordHash.String == "" {
		spendPasswordCheck(password)
		failures.fail(key)
		return nil, ErrBadCredentials
	}
	hash := user.PasswordHash.String
	if !CheckPassword(hash, password) || user.Disabled == 1 {
		failures.fail(key)
		return nil, ErrBadCredentials
	}
	failures.clear(key)
	if !passwordAllowed && user.InstanceAdmin != 1 {
		return nil, ErrPasswordSignInOff
	}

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
// change to their account.
func ConfirmPassword(user *db.UserRow, password string) error {
	key := strings.ToLower(user.Username)
	if failures.blocked(key) {
		return ErrTooManyAttempts
	}
	if user.PasswordHash.String == "" || !CheckPassword(user.PasswordHash.String, password) {
		failures.fail(key)
		return errors.New("current password is incorrect")
	}
	return nil
}
