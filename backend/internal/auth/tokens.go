package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// newJTI mints a random token id (jwt.NewID was dropped in v5).
func newJTI() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand never fails on our platforms; a static fallback would
		// reintroduce the identical-token bug, so crash loudly instead.
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

// UserIDFromContext extracts the authenticated user ID from context.
// Returns 0 if not authenticated.
func UserIDFromContext(ctx context.Context) int64 {
	id, _ := UserID(ctx)
	return id
}

// TokenClaims holds the claims we embed in access/refresh tokens.
type TokenClaims struct {
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
	Role     string `json:"role"`
	// TokenVersion mirrors users.token_version at mint time. The auth
	// layers reject tokens whose version lags the user row, so a password
	// change evicts every session (access AND refresh) immediately.
	// Tokens minted before the column existed carry no claim (0), which
	// matches every pre-existing row's default version (0).
	TokenVersion int64 `json:"tokenVersion,omitempty"`
	// SessionStart is when a web session began, in unix seconds. Tokens of API
	// clients do not have it.
	SessionStart int64 `json:"sessionStart,omitempty"`
	// SignIn is the sign-in a refreshed token comes from. A token without it is
	// the first of its sign-in, or was refreshed by an earlier release.
	SignIn string `json:"signIn,omitempty"`
	jwt.RegisteredClaims
}

// RefreshClaims holds claims for refresh tokens.
type RefreshClaims struct {
	UserID       int64  `json:"userId"`
	TokenVersion int64  `json:"tokenVersion,omitempty"`
	SignIn       string `json:"signIn,omitempty"`
	// SignedInAt is when the password was given, in unix seconds. A token without
	// it was made by an earlier release.
	SignedInAt int64 `json:"signedInAt,omitempty"`
	jwt.RegisteredClaims
}

// signInMax is how long refreshing can go on after one sign-in of an API client.
// Then it has to sign in again, so a stolen refresh token does not last for ever.
// The web app has the same limit, see sessionMax.
const signInMax = 7 * 24 * time.Hour

// GenerateTokens creates an access token and a refresh token for the user.
// tokenVersion must be the user row's current token_version so that a later
// password change (which bumps the column) invalidates both tokens.
func GenerateTokens(userID int64, username, role string, tokenVersion int64) (accessToken, refreshToken string, err error) {
	return generateTokens(userID, username, role, tokenVersion, "", time.Now())
}

// RefreshTokens is GenerateTokens for a refresh token that was exchanged. The new
// tokens belong to the same sign-in.
func RefreshTokens(from *RefreshClaims, username, role string) (accessToken, refreshToken string, err error) {
	signIn := from.SignIn
	if signIn == "" { // from an earlier release
		signIn = from.ID
	}
	signedIn := time.Now()
	if from.SignedInAt != 0 {
		signedIn = time.Unix(from.SignedInAt, 0)
	} else if from.IssuedAt != nil {
		signedIn = from.IssuedAt.Time
	}
	return generateTokens(from.UserID, username, role, from.TokenVersion, signIn, signedIn)
}

func generateTokens(userID int64, username, role string, tokenVersion int64, signIn string, signedIn time.Time) (accessToken, refreshToken string, err error) {
	secret := getSecret()

	now := time.Now()
	until := func(ttl time.Duration) *jwt.NumericDate {
		end, last := now.Add(ttl), signedIn.Add(signInMax)
		if last.Before(end) {
			end = last
		}
		return jwt.NewNumericDate(end)
	}
	accessClaims := TokenClaims{
		UserID:       userID,
		Username:     username,
		Role:         role,
		TokenVersion: tokenVersion,
		SignIn:       signIn,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "docked",
			Audience:  jwt.ClaimStrings{"docked-users"},
			ExpiresAt: until(24 * time.Hour),
			IssuedAt:  jwt.NewNumericDate(now),
			// Random jti: without it, two logins in the same second produce
			// byte-identical tokens, so revoking one session (revoked_tokens
			// stores the raw string) silently kills the other.
			ID: newJTI(),
		},
	}
	accessToken, err = jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims).SignedString([]byte(secret))
	if err != nil {
		return "", "", fmt.Errorf("sign access token: %w", err)
	}

	if signIn == "" {
		signIn = accessClaims.ID
	}
	refreshClaims := RefreshClaims{
		UserID:       userID,
		TokenVersion: tokenVersion,
		SignIn:       signIn,
		SignedInAt:   signedIn.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "docked",
			// Node signs refresh tokens with the SAME audience as access
			// tokens ("docked-users") but a DIFFERENT secret. Matching that
			// keeps Go- and Node-issued tokens interchangeable across the two
			// backends while the distinct signing secret is what prevents a
			// refresh token from being replayed as an access token (and vice
			// versa).
			Audience:  jwt.ClaimStrings{"docked-users"},
			ExpiresAt: until(7 * 24 * time.Hour),
			IssuedAt:  jwt.NewNumericDate(now),
			// Random jti (same reason as the access token above).
			ID: newJTI(),
		},
	}
	refreshToken, err = jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims).SignedString([]byte(getRefreshSecret()))
	if err != nil {
		return "", "", fmt.Errorf("sign refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

// VerifyRefreshToken validates a refresh token and returns its claims.
// It uses the refresh secret (distinct from the access secret) and enforces
// the shared "docked-users" audience plus a required expiry, so an access
// token cannot be accepted here and an expired token is always rejected.
func VerifyRefreshToken(tokenString string) (*RefreshClaims, error) {
	parser := jwt.NewParser(
		jwt.WithIssuer("docked"),
		jwt.WithAudience("docked-users"),
		jwt.WithExpirationRequired(),
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithStrictDecoding(), // see Middleware: block re-encoded-token revocation bypass
	)

	token, err := parser.ParseWithClaims(tokenString, &RefreshClaims{}, func(_ *jwt.Token) (any, error) {
		return []byte(getRefreshSecret()), nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse refresh token: %w", err)
	}

	claims, ok := token.Claims.(*RefreshClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid refresh token")
	}
	return claims, nil
}

// getSecret returns the secret installed by SetSecret at startup. The old
// public fallback string is gone: config.Load always yields a real secret
// (env var or generated+persisted), so reaching this empty means a wiring
// bug, and silently signing with a known key is exactly the failure we are
// eliminating.
func getSecret() string {
	if jwtSecret == "" {
		panic("auth: JWT secret not configured — call auth.SetSecret at startup")
	}
	return jwtSecret
}

// getRefreshSecret mirrors the Node backend's refresh-secret derivation:
// JWT_REFRESH_SECRET if set, otherwise the access secret with a "-refresh"
// suffix. Keeping this identical is what lets tokens minted by either backend
// verify on the other.
func getRefreshSecret() string {
	if s := os.Getenv("JWT_REFRESH_SECRET"); s != "" {
		return s
	}
	return getSecret() + "-refresh"
}

// jwtSecret is set at startup by the server initialization.
var jwtSecret string

// SetSecret configures the JWT signing secret at application startup.
func SetSecret(secret string) {
	jwtSecret = secret
}
