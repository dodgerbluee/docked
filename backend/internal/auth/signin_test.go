package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/limit"
)

const rightPassword = "correct horse"

func signInDB(t *testing.T, names ...string) *sql.DB {
	t.Helper()
	SetSecret("sign-in-test-secret")
	ResetLimits()
	SlowDown = 0
	database, err := db.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	// bcrypt at its lowest cost keeps the test fast.
	hash, _ := bcrypt.GenerateFromPassword([]byte(rightPassword), bcrypt.MinCost)
	for _, n := range names {
		if _, err := db.CreateUser(t.Context(), database, n, string(hash), "Member", 0); err != nil {
			t.Fatal(err)
		}
	}
	return database
}

// deviceCookie returns what a new session of an account leaves in its browser.
func deviceCookie(t *testing.T, r *http.Request, userID, version int64) []*http.Cookie {
	t.Helper()
	token, _, err := GenerateTokens(userID, "robin", "Member", version)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	RememberDevice(rec, r, token)
	return rec.Result().Cookies()
}

func at(address string, cookies ...*http.Cookie) context.Context {
	r := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(from(address))
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return withDevices(r).Context()
}

func from(address string) context.Context {
	return limit.WithClient(context.Background(), limit.Client{Address: address})
}

func TestStrangersCannotLockTheOwnerOut(t *testing.T) {
	database := signInDB(t, "robin")
	guess := func(ctx context.Context, times int, want error) {
		t.Helper()
		for i := range times {
			if _, err := SignIn(ctx, database, "robin", "a guess", true); !errors.Is(err, want) {
				t.Fatalf("guess %d: %v, want %v", i, err, want)
			}
		}
	}
	signsIn := func(who string, ctx context.Context, want error) {
		t.Helper()
		if _, err := SignIn(ctx, database, "robin", rightPassword, true); !errors.Is(err, want) {
			t.Fatalf("%s: %v, want %v", who, err, want)
		}
	}
	home := from("198.51.100.7")
	signsIn("home", home, nil)
	laptop := at("203.0.113.50", deviceCookie(t, httptest.NewRequest(http.MethodPost, "/", nil), 1, 0)...)

	guess(from("192.0.2.1"), 20, ErrBadCredentials)
	guess(from("192.0.2.1"), 1, ErrTooManyAttempts)
	// One guesser does not keep out somebody new.
	signsIn("a new address", from("203.0.113.99"), nil)
	for i := range 9 {
		guess(from(fmt.Sprintf("192.0.2.%d", 10+i)), 20, ErrBadCredentials)
	}
	// Many together do in the end, or guessing would have no limit.
	guess(from("192.0.2.77"), 1, ErrTooManyAttempts)
	signsIn("a new address during the attack", from("203.0.113.98"), ErrTooManyAttempts)
	signsIn("the address that signed in before", home, nil)
	signsIn("the device that signed in before", laptop, nil)

	// Being known is not a way around the limit.
	guess(home, 20, ErrBadCredentials)
	signsIn("a known address after 20 guesses", home, ErrTooManyAttempts)
}

func TestManyGuessesAreSlowedDown(t *testing.T) {
	database := signInDB(t, "robin")
	SlowDown = 30 * time.Millisecond
	took := func(ctx context.Context, name string) time.Duration {
		start := time.Now()
		_, _ = SignIn(ctx, database, name, "a guess", true)
		return time.Since(start)
	}
	for i := range 20 {
		if _, _, slow, ok := reserve(from(fmt.Sprintf("192.0.2.%d", i)), database, &db.UserRow{ID: 1}, "robin"); slow || !ok {
			t.Fatalf("guess %d: slow %v, ok %v", i, slow, ok)
		}
	}
	if d := took(from("192.0.2.99"), "robin"); d < SlowDown {
		t.Errorf("the 21st guess took %s", d)
	}
	// Invented names behind one unconfigured proxy slow everyone there down,
	// but refuse nobody.
	proxied := func(i int) context.Context {
		return limit.WithClient(context.Background(), limit.Client{Address: fmt.Sprintf("198.51.100.%d", i), Via: "172.18.0.2"})
	}
	SlowDown = 0
	for i := range 230 {
		_, _ = SignIn(proxied(i), database, fmt.Sprintf("junk%d", i), "a guess", true)
	}
	if _, _, slow, ok := reserve(proxied(231), database, &db.UserRow{ID: 2}, "sam"); !slow || !ok {
		t.Errorf("after 230 invented names: slow %v, ok %v", slow, ok)
	}
}

func TestStrangersLeaveRoomForTheOwner(t *testing.T) {
	database := signInDB(t, "robin")
	for range cap(strangerTurns) {
		strangerTurns <- struct{}{}
	}
	defer func() {
		for range cap(strangerTurns) {
			<-strangerTurns
		}
	}()
	if _, err := SignIn(from("192.0.2.1"), database, "robin", rightPassword, true); !errors.Is(err, ErrBusy) {
		t.Fatalf("one stranger too many: %v", err)
	}
	laptop := at("192.0.2.1", deviceCookie(t, httptest.NewRequest(http.MethodPost, "/", nil), 1, 0)...)
	if _, err := SignIn(laptop, database, "robin", rightPassword, true); err != nil {
		t.Fatalf("the owner: %v", err)
	}
}

func TestWaitingSignInsAreFew(t *testing.T) {
	database := signInDB(t, "robin")
	SlowDown = time.Hour
	defer func() { SlowDown = 0 }()
	for range signInLimit {
		strangerAll.Take("id|1")
	}
	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	inside := func() int {
		strangerGate.mu.Lock()
		defer strangerGate.mu.Unlock()
		return strangerGate.total
	}
	until := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); inside() != n; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d are waiting, want %d", inside(), n)
			}
		}
	}
	var wg sync.WaitGroup
	attempt := func(address string) {
		wg.Go(func() {
			_, err := SignIn(limit.WithClient(ctx, limit.Client{Address: address}), database, "robin", "a guess", true)
			if !errors.Is(err, ErrBusy) {
				t.Errorf("a waiting sign-in: %v", err)
			}
		})
	}
	for range 30 {
		attempt("192.0.2.1")
	}
	until(strangerGate.perKey)
	for i := range 150 {
		attempt(fmt.Sprintf("198.51.100.%d", i))
	}
	until(strangerGate.max)
	laptop := at("192.0.2.1", deviceCookie(t, httptest.NewRequest(http.MethodPost, "/", nil), 1, 0)...)
	if _, err := SignIn(laptop, database, "robin", rightPassword, true); err != nil {
		t.Fatalf("the owner while the most are waiting: %v", err)
	}
	// They end when the client leaves, not an hour later.
	hangUp()
	wg.Wait()
	until(0)
	if len(strangerGate.inside) != 0 {
		t.Fatal("addresses are kept after their sign-ins ended")
	}
}

func TestAStolenSessionCannotBlockThePassword(t *testing.T) {
	signInDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte(rightPassword), bcrypt.MinCost)
	user := &db.UserRow{ID: 1, PasswordHash: sql.NullString{String: string(hash), Valid: true}}
	session := func() context.Context {
		token, _, err := GenerateTokens(1, "robin", "Member", 0)
		if err != nil {
			t.Fatal(err)
		}
		return ContextWithRawToken(context.Background(), token)
	}
	thief := session()
	for range signInLimit {
		if err := ConfirmPassword(thief, user, "a guess"); err == nil || errors.Is(err, ErrTooManyAttempts) {
			t.Fatal(err)
		}
	}
	if err := ConfirmPassword(thief, user, rightPassword); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("the thief after %d tries: %v", signInLimit, err)
	}
	SlowDown = 20 * time.Millisecond
	defer func() { SlowDown = 0 }()
	other := session()
	_ = ConfirmPassword(other, user, "a guess")
	start := time.Now()
	if err := ConfirmPassword(other, user, rightPassword); err != nil {
		t.Fatalf("after one wrong try: %v", err)
	}
	if took := time.Since(start); took < SlowDown {
		t.Errorf("tries by all sessions are not slowed down: %s", took)
	}
	SlowDown = time.Hour
	if err := ConfirmPassword(session(), user, rightPassword); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	// Without a session, as when an identity is linked at sign-in, there is one count.
	SlowDown = 0
	for range signInLimit {
		_ = ConfirmPassword(context.Background(), user, "a guess")
	}
	if err := ConfirmPassword(context.Background(), user, rightPassword); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("without a session: %v", err)
	}
	if err := ConfirmPassword(session(), user, rightPassword); err != nil {
		t.Fatalf("the owner afterwards: %v", err)
	}
}

// Someone with many sessions of their own fills neither the places of another
// account, nor those of a session without wrong tries.
func TestWaitingConfirmationsAreFewPerAccount(t *testing.T) {
	signInDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte(rightPassword), bcrypt.MinCost)
	account := func(id int64) *db.UserRow {
		return &db.UserRow{ID: id, PasswordHash: sql.NullString{String: string(hash), Valid: true}}
	}
	session := func(id int64) context.Context {
		token, _, err := GenerateTokens(id, "robin", "Member", 0)
		if err != nil {
			t.Fatal(err)
		}
		return ContextWithRawToken(context.Background(), token)
	}
	var sessions []context.Context
	for range 40 {
		s := session(1)
		_ = ConfirmPassword(s, account(1), "a guess")
		sessions = append(sessions, s)
	}
	SlowDown = time.Hour
	defer func() { SlowDown = 0 }()
	ctx, leave := context.WithCancel(context.Background())
	results := make(chan error, len(sessions))
	for _, s := range sessions {
		go func() {
			results <- ConfirmPassword(ContextWithRawToken(ctx, RawTokenFromContext(s)), account(1), "a guess")
		}()
	}
	for range len(sessions) - confirmGate.perKey {
		if err := <-results; !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	if n := confirmGate.total; n != confirmGate.perKey {
		t.Errorf("%d are waiting", n)
	}
	if err := ConfirmPassword(session(1), account(1), rightPassword); err != nil {
		t.Errorf("a new session of the same account: %v", err)
	}
	admin := session(2)
	if err := ConfirmPassword(admin, account(2), "a typo"); err == nil || errors.Is(err, ErrBusy) {
		t.Errorf("another account, a typo: %v", err)
	}
	if err := ConfirmPassword(admin, account(2), rightPassword); err != nil {
		t.Errorf("another account: %v", err)
	}
	leave()
	for range confirmGate.perKey {
		<-results
	}
	if confirmGate.total != 0 || confirmOneGate.total != 0 {
		t.Error("places are kept after the client left")
	}
}

func TestRefreshedSessionsShareTheirTries(t *testing.T) {
	signInDB(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte(rightPassword), bcrypt.MinCost)
	user := &db.UserRow{ID: 1, PasswordHash: sql.NullString{String: string(hash), Valid: true}}
	next := func(refresh string) (string, string) {
		t.Helper()
		claims, err := VerifyRefreshToken(refresh)
		if err != nil {
			t.Fatal(err)
		}
		access, refresh, err := RefreshTokens(claims, "robin", "Member")
		if err != nil {
			t.Fatal(err)
		}
		return access, refresh
	}
	guess := func(access string) error {
		return ConfirmPassword(ContextWithRawToken(context.Background(), access), user, "a guess")
	}
	access, refresh, _ := GenerateTokens(1, "robin", "Member", 0)
	for i := range signInLimit {
		if err := guess(access); errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("try %d: %v", i+1, err)
		}
		access, refresh = next(refresh)
	}
	if err := guess(access); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("a refreshed session has tries of its own: %v", err)
	}
	// The cookie of the web app keeps it too.
	w := httptest.NewRecorder()
	if _, _, ok := StartCookieSession(w, httptest.NewRequest(http.MethodPost, "/", nil), access); !ok {
		t.Fatal("no session")
	}
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(c.Name, cookiePrefix) {
			if err := guess(c.Value); !errors.Is(err, ErrTooManyAttempts) {
				t.Fatalf("the cookie: %v", err)
			}
		}
	}

	// A refresh token of an earlier release still works, and what it makes shares
	// one count.
	old, err := jwt.NewWithClaims(jwt.SigningMethodHS256, RefreshClaims{UserID: 1, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "docked", Audience: jwt.ClaimStrings{"docked-users"}, ID: newJTI(),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}}).SignedString([]byte(getRefreshSecret()))
	if err != nil {
		t.Fatal(err)
	}
	first, refresh := next(old)
	for range signInLimit {
		_ = guess(first)
	}
	second, _ := next(refresh)
	if err := guess(second); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("refreshed from an earlier release: %v", err)
	}
}

func TestOneSessionGetsOneDevice(t *testing.T) {
	database := signInDB(t, "robin")
	token, _, _ := GenerateTokens(1, "robin", "Member", 0)
	values := map[string]bool{}
	for range 30 {
		rec := httptest.NewRecorder()
		RememberDevice(rec, httptest.NewRequest(http.MethodGet, "/", nil), token)
		values[rec.Result().Cookies()[0].Value] = true
	}
	if len(values) != 1 {
		t.Fatalf("one session got %d device cookies", len(values))
	}

	// Many sessions share one limit, which strangers do not reach.
	evaluated := 0
	var device []*http.Cookie
	for range 30 {
		device = deviceCookie(t, httptest.NewRequest(http.MethodGet, "/", nil), 1, 0)
		for range 20 {
			if _, err := SignIn(at("192.0.2.1", device...), database, "robin", "a guess", true); errors.Is(err, ErrBadCredentials) {
				evaluated++
			}
		}
	}
	if evaluated != knownLimit {
		t.Fatalf("%d guesses from 30 known devices were checked, want %d", evaluated, knownLimit)
	}

	// A password change makes them strangers and gives new sessions a new count.
	hash, _ := bcrypt.GenerateFromPassword([]byte(rightPassword), bcrypt.MinCost)
	if err := db.UpdateUserPassword(t.Context(), database, 1, string(hash)); err != nil {
		t.Fatal(err)
	}
	if knownDevice(at("192.0.2.1", device...), 1, 1) != "" {
		t.Fatal("a device is still known after the password changed")
	}
	if _, err := SignIn(at("192.0.2.2", deviceCookie(t, httptest.NewRequest(http.MethodGet, "/", nil), 1, 1)...), database, "robin", rightPassword, true); err != nil {
		t.Fatalf("a new session's device after the change: %v", err)
	}
}

func TestADeviceCookieBelongsToOneAccount(t *testing.T) {
	signInDB(t)
	good := deviceCookie(t, httptest.NewRequest(http.MethodPost, "/", nil), 1, 0)[0]
	known := func(c *http.Cookie, userID int64) bool {
		return knownDevice(at("192.0.2.1", c), userID, 0) != ""
	}
	if !known(good, 1) || known(good, 2) {
		t.Fatal("the cookie must count for its own account only")
	}
	if known(&http.Cookie{Name: good.Name, Value: "invented." + strings.Repeat("0", 64)}, 1) ||
		known(&http.Cookie{Name: deviceCookieName(2), Value: good.Value}, 2) {
		t.Fatal("an invented cookie counts")
	}
}

func TestGuessesAtTheSameTimeAreCountedFirst(t *testing.T) {
	database := signInDB(t, "robin")
	var evaluated atomic.Int32
	var wg sync.WaitGroup
	for range 300 {
		wg.Go(func() {
			ctx := from("192.0.2.1")
			if _, err := SignIn(ctx, database, "robin", "a guess", true); errors.Is(err, ErrBadCredentials) {
				evaluated.Add(1)
			}
		})
	}
	wg.Wait()
	if n := evaluated.Load(); n > 20 {
		t.Fatalf("%d of 300 guesses were evaluated, want at most 20", n)
	}
}

func TestASimilarNameSharesNoCounter(t *testing.T) {
	// Two names that differ in case exist from an earlier release.
	database := signInDB(t, "robin", "Robin")
	for range 20 {
		_, _ = SignIn(from("192.0.2.1"), database, "robin", "a guess", true)
	}
	ctx := from("192.0.2.2")
	if _, err := SignIn(ctx, database, "Robin", rightPassword, true); err != nil {
		t.Fatalf("the other account: %v", err)
	}
	if _, err := SignIn(from("192.0.2.1"), database, "robin", "a guess", true); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("signing in as Robin reset the count of robin: %v", err)
	}
}

func TestUnknownNamesAreLimitedLikeAccounts(t *testing.T) {
	database := signInDB(t, "robin")
	answers := func(name string) (out []string) {
		ResetLimits()
		for i := range strangerLimit + 1 {
			_, err := SignIn(from(fmt.Sprintf("192.0.2.%d", i%20)), database, name, "a guess", true)
			out = append(out, err.Error())
		}
		_, err := SignIn(from("192.0.2.77"), database, strings.ToUpper(name), "a guess", true)
		return append(out, err.Error())
	}
	if known, unknown := answers("robin"), answers("nobody"); !slices.Equal(known, unknown) || known[strangerLimit] != ErrTooManyAttempts.Error() {
		t.Fatal("the limit tells which names exist")
	}
}

func TestALongNameFromAnEarlierReleaseSignsIn(t *testing.T) {
	name := strings.Repeat("é", 150)
	database := signInDB(t, name)
	if _, err := SignIn(from("192.0.2.1"), database, name, rightPassword, true); err != nil {
		t.Fatal(err)
	}
	if _, err := SignIn(from("192.0.2.1"), database, name+"x", rightPassword, true); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("a long name nobody has: %v", err)
	}
	if _, err := SignIn(from("192.0.2.77"), database, strings.Repeat("z", 1_000_000), "a guess", true); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("a very long name: %v", err)
	}
}

func TestOnlyAFewPasswordsAreHashedAtOnce(t *testing.T) {
	// Hold every slot, then fill the queue.
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	var wg sync.WaitGroup
	for range maxHashesWaiting {
		wg.Go(func() {
			if _, err := CheckPassword(dummyHash(), "x"); err != nil {
				t.Error(err)
			}
		})
	}
	for deadline := time.Now().Add(5 * time.Second); hashesWaiting.Load() < maxHashesWaiting; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the queue did not fill")
		}
	}
	bcryptHash, _ := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	for _, hash := range []string{dummyHash(), string(bcryptHash)} {
		if _, err := CheckPassword(hash, "x"); !errors.Is(err, ErrBusy) {
			t.Errorf("beyond the queue: %v, want ErrBusy", err)
		}
	}
	if _, err := HashPassword("x"); !errors.Is(err, ErrBusy) {
		t.Errorf("new password beyond the queue: %v, want ErrBusy", err)
	}
	for range cap(hashSlots) {
		<-hashSlots
	}
	wg.Wait()
	if hashesWaiting.Load() != 0 {
		t.Error("the queue did not empty")
	}
}
