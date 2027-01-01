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
	"unicode"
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

// MaxUsernameLength applies to new names. Longer ones that already exist keep
// working.
const MaxUsernameLength = 100

// UsernameTooLong reports whether a name is over the limit.
func UsernameTooLong(name string) bool {
	return len(name) > MaxUsernameLength && utf8.RuneCountInString(name) > MaxUsernameLength
}

// UsernameBadCharacter is the message for a name with a character nobody can see.
const UsernameBadCharacter = "Username must not contain control characters"

// UsernameHasControl reports whether a name has a character that is invisible
// and changes how text around it reads, such as a line break or a switch of the
// writing direction. Such a name can pass for another one.
func UsernameHasControl(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	})
}

const (
	signInWindow = 15 * time.Minute
	// signInLimit is for one device or address on one account.
	signInLimit = 20
	// knownLimit is for all devices and addresses together that signed in to an
	// account before.
	knownLimit = 100
	// strangerLimit is for everyone else together on one account. Below it,
	// attempts beyond signInLimit are only slowed down: refusing them would let
	// anyone keep the owner out at a new device. Above it guessing would no
	// longer be limited.
	strangerLimit = 200
)

// strangerGate holds sign-ins, per address. Someone known does not pass it, so
// others cannot fill it up for them. The other two hold checks of the current
// password after a wrong try, per sign-in and per account.
var (
	strangerGate   = newGate(100, 10)
	confirmOneGate = newGate(100, 2)
	confirmGate    = newGate(100, 10)
)

// strangerTurns leaves room in the queue for passwords to someone known, however
// many others are guessing.
var strangerTurns = make(chan struct{}, maxHashesWaiting-5)

// SlowDown is how long an attempt waits once there were many before it.
var SlowDown = time.Second

// Failed sign-ins are counted per account, by its id, so a changed or similar
// name shares nothing with another account. A device or an address that signed
// in to the account before has counts of its own: strangers can use up theirs
// without keeping the owner out. Names without an account are counted too, as
// they were typed, or the missing limit would tell which names exist.
var (
	knownOne    *limit.Counter // one known address or device on its account
	knownAll    *limit.Counter // all known ones of one account
	strangerOne *limit.Counter // one other address on one account
	strangerAll *limit.Counter // all others on one account
	addresses   *limit.Counter // one address on any account; only slows down
	confirmOne  *limit.Counter // one sign-in confirming its password
	confirmAll  *limit.Counter // all sign-ins of one account; only slows down
)

func init() { ResetLimits() }

// reserve takes an attempt before the password is checked, so guesses sent at
// the same time all count. It returns how to give the attempt back, whether it
// comes from someone known, and whether it has to wait first.
func reserve(ctx context.Context, database *sql.DB, user *db.UserRow, username string) (refund func(), isKnown, slow, ok bool) {
	var undo []func()
	refund = func() {
		for _, f := range undo {
			f()
		}
	}
	take := func(c *limit.Counter, key string) bool {
		if !c.Take(key) {
			return false
		}
		undo = append(undo, func() { c.Refund(key) })
		return true
	}
	both := func(one *limit.Counter, own string, all *limit.Counter, account string) bool {
		if take(one, own) && take(all, account) {
			return true
		}
		refund()
		return false
	}

	client := limit.ClientFrom(ctx)
	account := "name|" + username
	if user != nil {
		account = fmt.Sprintf("id|%d", user.ID)
		key := knownDevice(ctx, user.ID, user.TokenVersion)
		if key == "" && isKnownAddress(ctx, database, user, client) {
			key = addressHash(user, client)
		}
		if key != "" {
			return refund, true, false, both(knownOne, key, knownAll, fmt.Sprintf("%s|%d", account, user.TokenVersion))
		}
	}
	for _, address := range []string{client.Address, client.Via} {
		if address != "" && !take(addresses, limit.Network(address)) {
			slow = true
		}
	}
	slow = slow || strangerAll.Count(account) >= signInLimit
	return refund, false, slow, both(strangerOne, limit.Network(client.Address)+"|"+account, strangerAll, account)
}

// SignIn checks a username and password. passwordAllowed is false when the
// server accepts SSO only; instance admins may still use their password then,
// so a broken identity provider cannot lock the owner out.
func SignIn(ctx context.Context, database *sql.DB, username, password string, passwordAllowed bool) (*db.UserRow, error) {
	user, err := db.GetUserByUsername(ctx, database, username)
	if err != nil {
		return nil, fmt.Errorf("look up user: %w", err)
	}
	signedIn, err := signIn(ctx, database, user, username, password, passwordAllowed)
	logSignIn(ctx, user, err)
	return signedIn, err
}

// logSignIn names an account by its id. What was typed as a name is left out: it
// can be a password in the wrong field.
func logSignIn(ctx context.Context, user *db.UserRow, err error) {
	about := []any{"address", limit.ClientFrom(ctx).Address}
	if user != nil {
		about = append(about, "userID", user.ID)
	}
	if err != nil {
		slog.Warn("sign-in refused", append(about, "reason", err.Error())...)
		return
	}
	slog.Info("signed in", about...)
}

func signIn(ctx context.Context, database *sql.DB, user *db.UserRow, username, password string, passwordAllowed bool) (*db.UserRow, error) {
	refund, isKnown, slow, ok := reserve(ctx, database, user, username)
	if !ok {
		return nil, ErrTooManyAttempts
	}
	if !isKnown {
		leave, ok := strangerGate.enter(limit.Network(limit.ClientFrom(ctx).Address))
		if !ok {
			refund()
			return nil, ErrBusy
		}
		defer leave()
		if slow {
			if err := pause(ctx, SlowDown); err != nil {
				return nil, err
			}
		}
		select {
		case strangerTurns <- struct{}{}:
			defer func() { <-strangerTurns }()
		default:
			refund()
			return nil, ErrBusy
		}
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
	rememberAddress(ctx, database, user)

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

type identityKey struct{}

// WithIdentity names who is confirming a password without a session: the
// identity at a sign-in provider that is about to be connected. Its tries are
// its own, so it cannot use up those of someone else.
func WithIdentity(ctx context.Context, identity string) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}

// ConfirmPassword checks the current password of a signed-in user before a
// change to their account. Its limit is separate, so strangers at the sign-in
// page cannot use it up. It is counted per sign-in: whoever holds a stolen
// session must not keep the owner from changing the password, which is what ends
// it. After a wrong try the next ones of that sign-in wait, longer the more there
// were on the account, up to ten times SlowDown. The first never waits, so
// nobody else can get in its way.
func ConfirmPassword(ctx context.Context, user *db.UserRow, password string) error {
	account := strconv.FormatInt(user.ID, 10)
	key := account + "|"
	if identity, ok := ctx.Value(identityKey{}).(string); ok {
		key += "identity|" + identity
	}
	if session, ok := SessionFrom(ctx); ok {
		switch {
		case session.SignIn != "":
			key += session.SignIn
		case session.ID != "":
			key += session.ID
		default: // from before tokens had an id
			key += RawTokenFromContext(ctx)
		}
	}
	if !confirmOne.Take(key) {
		return ErrTooManyAttempts
	}
	steps := min(confirmAll.Count(account)/signInLimit, 10)
	counted := confirmAll.Take(account)
	refund := func() {
		confirmOne.Refund(key)
		if counted {
			confirmAll.Refund(account)
		}
	}
	if confirmOne.Count(key) > 1 {
		for _, room := range []struct {
			gate *gate
			key  string
		}{{confirmOneGate, key}, {confirmGate, account}} {
			leave, ok := room.gate.enter(room.key)
			if !ok {
				refund()
				return ErrBusy
			}
			defer leave()
		}
		if steps > 0 {
			if err := pause(ctx, time.Duration(steps)*SlowDown); err != nil {
				return err
			}
		}
	}
	if user.PasswordHash.String == "" {
		return errors.New("current password is incorrect")
	}
	matches, err := CheckPassword(user.PasswordHash.String, password)
	if err != nil {
		refund()
		return err
	}
	if !matches {
		return errors.New("current password is incorrect")
	}
	refund()
	return nil
}

var (
	ErrPasswordNeeded = errors.New("Enter your own current password to do this.")
	ErrNoOwnPassword  = errors.New("Your account has no password, so this cannot be confirmed. Ask another admin to set one, or use the reset-password command on the server.")
)

// ConfirmAdmin is ConfirmPassword for an admin about to make an instance admin,
// to set a password, to import accounts or to decide who vouches for people at
// sign-in: with their session alone, someone else could keep access for good. An admin without a password is refused, never waved through.
func ConfirmAdmin(ctx context.Context, admin *db.UserRow, password string) error {
	if admin.PasswordHash.String == "" {
		return ErrNoOwnPassword
	}
	if password == "" {
		return ErrPasswordNeeded
	}
	return ConfirmPassword(ctx, admin, password)
}

// ResetLimits forgets every counted attempt.
func ResetLimits() {
	knownOne = limit.NewCounter(signInLimit, signInWindow)
	knownAll = limit.NewCounter(knownLimit, signInWindow)
	strangerOne = limit.NewCounter(signInLimit, signInWindow)
	strangerAll = limit.NewCounter(strangerLimit, signInWindow)
	addresses = limit.NewCounter(signInLimit, signInWindow)
	confirmOne = limit.NewCounter(signInLimit, signInWindow)
	confirmAll = limit.NewCounter(10*signInLimit, signInWindow)
}
