package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/limit"
)

const rightPassword = "correct horse"

func signInDB(t *testing.T, names ...string) *sql.DB {
	t.Helper()
	SetSecret("sign-in-test-secret")
	ResetLimits()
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

func from(address string) context.Context {
	return limit.WithClient(context.Background(), limit.Client{Address: address})
}

func TestStrangersCannotLockTheOwnerOut(t *testing.T) {
	database := signInDB(t, "robin")
	home := from("198.51.100.7")
	if _, err := SignIn(home, database, "robin", rightPassword, true); err != nil {
		t.Fatal(err)
	}
	// The laptop signed in once and has its cookie, but is somewhere new today.
	rec := httptest.NewRecorder()
	RememberDevice(rec, httptest.NewRequest(http.MethodPost, "/", nil), 1)
	travel := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(from("203.0.113.50"))
	travel.AddCookie(rec.Result().Cookies()[0])
	laptop := withDevices(travel).Context()

	// Again and again, from many addresses.
	for round := range 3 {
		for i := range 60 {
			_, err := SignIn(from("192.0.2."+string(rune('0'+i%10))), database, "robin", "a guess", true)
			if i < 20 && round == 0 && !errors.Is(err, ErrBadCredentials) {
				t.Fatalf("guess %d: %v", i, err)
			}
			if (i >= 20 || round > 0) && !errors.Is(err, ErrTooManyAttempts) {
				t.Fatalf("guess %d of round %d: %v", i, round, err)
			}
		}
	}
	if _, err := SignIn(from("203.0.113.99"), database, "robin", rightPassword, true); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("a new address during the attack: %v", err)
	}
	if _, err := SignIn(home, database, "robin", rightPassword, true); err != nil {
		t.Fatalf("the address that signed in before: %v", err)
	}
	if _, err := SignIn(laptop, database, "robin", rightPassword, true); err != nil {
		t.Fatalf("the device that signed in before: %v", err)
	}
	// Being known is not a way around the limit.
	for range 20 {
		_, _ = SignIn(home, database, "robin", "a guess", true)
	}
	if _, err := SignIn(home, database, "robin", rightPassword, true); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("a known address after 20 guesses: %v", err)
	}
}

func TestADeviceCookieBelongsToOneAccount(t *testing.T) {
	signInDB(t)
	rec := httptest.NewRecorder()
	RememberDevice(rec, httptest.NewRequest(http.MethodPost, "/", nil), 1)
	good := rec.Result().Cookies()[0]
	known := func(c *http.Cookie, userID int64) bool {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.AddCookie(c)
		return knownDevice(withDevices(r).Context(), userID) != ""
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
	for i := range 300 {
		wg.Go(func() {
			ctx := from("192.0.2." + string(rune('0'+i%10)) + string(rune('0'+i/10%10)))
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
	if _, err := SignIn(ctx, database, "robin", "a guess", true); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("signing in as Robin reset the count of robin: %v", err)
	}
}

func TestUnknownNamesAreLimitedLikeAccounts(t *testing.T) {
	database := signInDB(t)
	for i := range 20 {
		if _, err := SignIn(from("192.0.2."+string(rune('0'+i%10))), database, "nobody", "a guess", true); !errors.Is(err, ErrBadCredentials) {
			t.Fatal(err)
		}
	}
	if _, err := SignIn(from("192.0.2.77"), database, "Nobody", "a guess", true); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("an unknown name shows that it is unknown: %v", err)
	}
	if _, err := SignIn(from("192.0.2.77"), database, strings.Repeat("z", 1_000_000), "a guess", true); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("long name: %v", err)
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
