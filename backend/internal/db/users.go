package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UserRow is the raw user data from the database. The oauth_provider columns
// come from migration 0003; REST login needs oauth_provider to reject
// password sign-in for SSO-only accounts (no password_hash).
type UserRow struct {
	ID              int64
	Username        string
	PasswordHash    sql.NullString
	Role            string
	PasswordChanged int
	InstanceAdmin   int
	Email           sql.NullString
	LastLogin       sql.NullString
	CreatedAt       string
	UpdatedAt       string
	OAuthProvider   sql.NullString
	OAuthProviderID sql.NullString
	// TokenVersion is bumped whenever the password changes. Access AND
	// refresh tokens carry it; the auth layers reject tokens whose version
	// lags the row, which evicts every existing session on password
	// change (stateless JWTs alone could not be revoked before their exp).
	TokenVersion int64
	// Name is the display name; empty means the username is shown.
	Name     sql.NullString
	Disabled int
}

const userCols = `id, username, password_hash, role, password_changed, instance_admin, email, last_login, created_at, updated_at, oauth_provider, oauth_provider_id, token_version, name, disabled`

// GetUserByID fetches a single user by primary key.
func GetUserByID(ctx context.Context, database *sql.DB, id int64) (*UserRow, error) {
	row := database.QueryRowContext(ctx,
		"SELECT "+userCols+" FROM users WHERE id = ?", id)

	u, err := scanUserRow(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return u, nil
}

// GetUserByUsername fetches a single user by username.
func GetUserByUsername(ctx context.Context, database *sql.DB, username string) (*UserRow, error) {
	row := database.QueryRowContext(ctx,
		"SELECT "+userCols+" FROM users WHERE username = ?", username)

	u, err := scanUserRow(row.Scan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by username: %w", err)
	}
	return u, nil
}

// GetAllUsers returns all users (admin listing).
func GetAllUsers(ctx context.Context, database *sql.DB) ([]UserRow, error) {
	rows, err := database.QueryContext(ctx,
		"SELECT "+userCols+" FROM users ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("get all users: %w", err)
	}
	defer rows.Close()

	var users []UserRow
	for rows.Next() {
		u, err := scanUserRow(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, *u)
	}
	return users, rows.Err()
}

// SimilarUsername returns the name of another account that is the same apart from
// upper and lower case, or "". exceptID is the account being renamed, 0 for a new
// one. Only new names are held to it: accounts that already differ in case alone
// stay as they are.
func SimilarUsername(ctx context.Context, database *sql.DB, username string, exceptID int64) (string, error) {
	rows, err := database.QueryContext(ctx, "SELECT username FROM users WHERE id != ? ORDER BY username != ?", exceptID, username)
	if err != nil {
		return "", fmt.Errorf("check username: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var other string
		if err := rows.Scan(&other); err != nil {
			return "", fmt.Errorf("check username: %w", err)
		}
		if strings.EqualFold(other, username) {
			return other, nil
		}
	}
	return "", rows.Err()
}

// UsernameTaken reports whether another account has this name in any mix of
// upper and lower case.
func UsernameTaken(ctx context.Context, database *sql.DB, username string, exceptID int64) (bool, error) {
	other, err := SimilarUsername(ctx, database, username, exceptID)
	return other != "", err
}

// CreateUser inserts a new user and returns the new ID.
func CreateUser(ctx context.Context, database *sql.DB, username, passwordHash, role string, instanceAdmin int) (int64, error) {
	result, err := database.ExecContext(ctx,
		"INSERT INTO users (username, password_hash, role, instance_admin) VALUES (?, ?, ?, ?)",
		username, passwordHash, role, instanceAdmin)
	if err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}
	return result.LastInsertId()
}

// RegisterUser atomically decides the bootstrap role and inserts the user in a
// single statement. SQLite evaluates the COUNT(*) guard under the same write
// lock as the INSERT, so two concurrent first-registrations cannot both be
// minted Administrator: the second sees count=1 and becomes a Member. This
// holds across processes because Node and Go share one DB file and SQLite
// permits a single writer at a time. Returns the new id and the role actually
// persisted so the caller can mint a matching token.
//
// modernc/sqlite can return SQLITE_BUSY immediately when a write tries to take
// the lock another writer already holds, without waiting out the busy timeout.
// A failed attempt inserts nothing, so we retry a bounded number of times with
// a short backoff; the COUNT(*) guard is re-evaluated on each attempt.
//
// Deliberate deviation from the retired Node registerUser, which hardcoded
// role='Administrator' for EVERY public registration: here only the first
// user bootstraps to Administrator + instance_admin, later registrants get
// Member. Public registration must not mint admins; role changes go through
// the admin-gated user-management mutations.
func RegisterUser(ctx context.Context, database *sql.DB, username, passwordHash, email string) (id int64, role string, instanceAdmin int, err error) {
	const stmt = `INSERT INTO users (username, password_hash, email, role, instance_admin)
	             SELECT ?, ?, ?,
		            CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 'Administrator' ELSE 'Member' END,
		            CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 1 ELSE 0 END
	             RETURNING id, role, instance_admin`

	var emailArg any
	if email != "" {
		emailArg = email
	}
	for attempt := 0; ; attempt++ {
		err = database.QueryRowContext(ctx, stmt, username, passwordHash, emailArg).Scan(&id, &role, &instanceAdmin)
		if err == nil {
			return id, role, instanceAdmin, nil
		}
		if !isBusy(err) || attempt >= 20 {
			return 0, "", 0, usernameError(fmt.Errorf("register user: %w", err))
		}
		select {
		case <-ctx.Done():
			return 0, "", 0, fmt.Errorf("register user: %w", ctx.Err())
		case <-time.After(time.Duration(5*(1<<min(attempt, 5))) * time.Millisecond):
		}
	}
}

// RegisterUserWithCode atomically consumes a shared bootstrap code and inserts
// the user. If either operation fails, neither is committed.
func RegisterUserWithCode(ctx context.Context, database *sql.DB, username, passwordHash, email, storedCode string) (id int64, role string, instanceAdmin int, err error) {
	const insert = `INSERT INTO users (username, password_hash, email, role, instance_admin)
		SELECT ?, ?, ?,
			CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 'Administrator' ELSE 'Member' END,
			CASE WHEN (SELECT COUNT(*) FROM users) = 0 THEN 1 ELSE 0 END
		RETURNING id, role, instance_admin`

	var emailArg any
	if email != "" {
		emailArg = email
	}
	for attempt := 0; ; attempt++ {
		tx, beginErr := database.BeginTx(ctx, nil)
		if beginErr != nil {
			err = beginErr
		} else {
			var current string
			err = tx.QueryRowContext(ctx,
				"SELECT value FROM settings WHERE key = 'registration_code' AND value = ? LIMIT 1", storedCode).Scan(&current)
			if err == nil {
				err = tx.QueryRowContext(ctx, insert, username, passwordHash, emailArg).Scan(&id, &role, &instanceAdmin)
			}
			if err == nil {
				var result sql.Result
				result, err = tx.ExecContext(ctx,
					"DELETE FROM settings WHERE key = 'registration_code' AND value = ?", storedCode)
				if err == nil {
					var changed int64
					changed, err = result.RowsAffected()
					if err == nil && changed != 1 {
						err = fmt.Errorf("registration code was already consumed")
					}
				}
			}
			if err == nil {
				err = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
		}
		if err == nil {
			return id, role, instanceAdmin, nil
		}
		if !isBusy(err) || attempt >= 20 {
			return 0, "", 0, usernameError(fmt.Errorf("register user with code: %w", err))
		}
		select {
		case <-ctx.Done():
			return 0, "", 0, fmt.Errorf("register user with code: %w", ctx.Err())
		case <-time.After(time.Duration(5*(1<<min(attempt, 5))) * time.Millisecond):
		}
	}
}

// isBusy reports whether err is a SQLite write-lock contention error.
func isBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "database is locked")
}

// UpdateUserPassword updates a user's password hash and bumps token_version,
// which invalidates every outstanding access AND refresh token for the user
// (the auth layers compare the token's version claim against the row). This
// is the session-eviction half of a password change: without it, a stolen
// 24h access token or 7d refresh token would survive the password reset.
func UpdateUserPassword(ctx context.Context, database *sql.DB, userID int64, passwordHash string) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, password_changed = 1,
		 token_version = token_version + 1, updated_at = datetime('now')
		 WHERE id = ?`,
		passwordHash, userID); err != nil {
		return err
	}
	if err := forgetPending(ctx, tx, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// forgetPending deletes what a session of the account started but did not
// finish, and where it signed in from. It goes with a new password, role or
// enabled state: whoever held an ended session must not keep a way back in.
func forgetPending(ctx context.Context, tx *sql.Tx, userID int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM runner_enrollment_tokens WHERE user_id = ? AND used = 0", userID); err != nil {
		return fmt.Errorf("forget what is pending for an account: %w", err)
	}
	return forgetSignIns(ctx, tx, userID)
}

// forgetSignIns deletes the unfinished single sign-on connections of an account
// and where it signed in from.
func forgetSignIns(ctx context.Context, tx *sql.Tx, userID int64) error {
	for _, stmt := range []string{
		"DELETE FROM oauth_states WHERE link_user_id = ?",
		"DELETE FROM oauth_pending_links WHERE user_id = ?",
		"DELETE FROM known_addresses WHERE user_id = ?",
	} {
		if _, err := tx.ExecContext(ctx, stmt, userID); err != nil {
			return fmt.Errorf("forget what is pending for an account: %w", err)
		}
	}
	return nil
}

// ErrUsernameTaken is also the answer when two requests ask for a name at once.
var ErrUsernameTaken = errors.New("That username is taken")

func usernameError(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: users.username") {
		return ErrUsernameTaken
	}
	return err
}

// UpdateUsername updates a user's username.
func UpdateUsername(ctx context.Context, database *sql.DB, userID int64, newUsername string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE users SET username = ?, updated_at = datetime('now') WHERE id = ?",
		newUsername, userID)
	return usernameError(err)
}

// ErrLastInstanceAdmin refuses a change that would leave nobody able to
// manage the server.
var ErrLastInstanceAdmin = errors.New("This is the only instance admin. Make someone else an instance admin first.")

// RehashPassword replaces the stored hash of an unchanged password, so an
// older hash format is upgraded without ending any session.
func RehashPassword(ctx context.Context, database *sql.DB, userID int64, oldHash, newHash string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?", newHash, userID, oldHash)
	return err
}

// UserChanges are the account fields an edit may set. Nil leaves a field as it is.
type UserChanges struct {
	Username      *string
	Name          *string
	Email         *string
	PasswordHash  *string
	Role          *string
	InstanceAdmin *bool
	Disabled      *bool
}

// UpdateUser applies an edit in one transaction. A new password, a role change
// or disabling ends every session of the account. Removing the last enabled
// instance admin is refused.
func UpdateUser(ctx context.Context, database *sql.DB, userID int64, c UserChanges) error {
	sets := []string{}
	args := []any{}
	set := func(column string, value any) {
		sets = append(sets, column+" = ?")
		args = append(args, value)
	}
	orNull := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	flag := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	old, err := scanUserRow(tx.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", userID).Scan)
	if err != nil {
		return err
	}

	endSessions := false
	if c.Username != nil && *c.Username != old.Username {
		set("username", *c.Username)
	}
	if c.Name != nil {
		set("name", orNull(*c.Name))
	}
	if c.Email != nil {
		set("email", orNull(*c.Email))
	}
	if c.PasswordHash != nil {
		set("password_hash", *c.PasswordHash)
		set("password_changed", 1)
		endSessions = true
	}
	if c.Role != nil && *c.Role != old.Role {
		set("role", *c.Role)
		endSessions = true
	}
	if c.InstanceAdmin != nil && flag(*c.InstanceAdmin) != old.InstanceAdmin {
		set("instance_admin", flag(*c.InstanceAdmin))
		endSessions = true
	}
	if c.Disabled != nil && flag(*c.Disabled) != old.Disabled {
		set("disabled", flag(*c.Disabled))
		endSessions = true
	}
	if len(sets) == 0 {
		return nil
	}
	if endSessions {
		sets = append(sets, "token_version = token_version + 1")
	}
	sets = append(sets, "updated_at = CURRENT_TIMESTAMP")
	args = append(args, userID)
	if _, err := tx.ExecContext(ctx, "UPDATE users SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		return usernameError(fmt.Errorf("update user: %w", err))
	}
	if endSessions {
		if err := forgetPending(ctx, tx, userID); err != nil {
			return err
		}
	}
	if old.InstanceAdmin == 1 && old.Disabled == 0 {
		if err := requireInstanceAdmin(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// requireInstanceAdmin fails when a transaction left no enabled instance admin.
func requireInstanceAdmin(ctx context.Context, tx *sql.Tx) error {
	var n int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE instance_admin = 1 AND disabled = 0").Scan(&n); err != nil {
		return fmt.Errorf("count instance admins: %w", err)
	}
	if n == 0 {
		return ErrLastInstanceAdmin
	}
	return nil
}

// GetUserCount returns the total number of users.
func GetUserCount(ctx context.Context, database *sql.DB) (int, error) {
	var count int
	err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	return count, err
}

// InstanceAdminExists reports whether any user holds the instance-admin flag
// (Node's instanceAdminExists). A missing users table reads as false.
func InstanceAdminExists(ctx context.Context, database *sql.DB) (bool, error) {
	var one int
	err := database.QueryRowContext(ctx,
		"SELECT 1 FROM users WHERE instance_admin = 1 LIMIT 1").Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		if isNoSuchTable(err) {
			return false, nil
		}
		return false, fmt.Errorf("instance admin exists: %w", err)
	}
	return true, nil
}

// UpdateLastLogin stamps the login timestamp (Node's updateLastLogin).
// Missing users are silently ignored, matching Node's fire-and-forget call.
func UpdateLastLogin(ctx context.Context, database *sql.DB, username string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE users SET last_login = CURRENT_TIMESTAMP WHERE username = ?", username)
	if err != nil {
		return fmt.Errorf("update last login: %w", err)
	}
	return nil
}

// CreateUserFull inserts a user with the full column set Node's createUser
// writes: email plus password_changed = 1.
func CreateUserFull(ctx context.Context, database *sql.DB, username, passwordHash string,
	email *string, role string, instanceAdmin int) (int64, error) {
	result, err := database.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, email, role, password_changed, instance_admin)
		 VALUES (?, ?, ?, ?, 1, ?)`,
		username, passwordHash, email, role, instanceAdmin)
	if err != nil {
		return 0, usernameError(fmt.Errorf("create user full: %w", err))
	}
	return result.LastInsertId()
}

// UpdateVerificationToken stores a one-time instance-admin verification
// token for an existing user (mirrors Node's updateVerificationToken).
func UpdateVerificationToken(ctx context.Context, database *sql.DB, username, token string) error {
	_, err := database.ExecContext(ctx,
		"UPDATE users SET verification_token = ?, updated_at = CURRENT_TIMESTAMP WHERE username = ?",
		token, username)
	if err != nil {
		return fmt.Errorf("update verification token: %w", err)
	}
	return nil
}

// VerifyAndClearToken consumes a stored verification token in a single
// atomic statement; true means the token matched and was cleared.
func VerifyAndClearToken(ctx context.Context, database *sql.DB, username, token string) (bool, error) {
	result, err := database.ExecContext(ctx,
		"UPDATE users SET verification_token = NULL, updated_at = CURRENT_TIMESTAMP WHERE username = ? AND verification_token = ?",
		username, token)
	if err != nil {
		return false, fmt.Errorf("verify and clear token: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("verify and clear token rows: %w", err)
	}
	return changed == 1, nil
}

// UserStats carries per-user counts shown in the admin user detail modal.
type UserStats struct {
	TrackedApps int
	Containers  int
}

func CountUserStats(ctx context.Context, database *sql.DB, userID int64) (*UserStats, error) {
	var s UserStats
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM tracked_apps WHERE user_id = ?", userID).Scan(&s.TrackedApps); err != nil {
		return nil, fmt.Errorf("count tracked apps: %w", err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM containers WHERE user_id = ?", userID).Scan(&s.Containers); err != nil {
		return nil, fmt.Errorf("count containers: %w", err)
	}
	return &s, nil
}

// DeleteUser removes a user and every user-scoped row in a single
// transaction so a mid-cascade failure can't leave orphaned rows behind.
// The table list covers every user_id column in the migrated schema;
// revoked_tokens and idempotency_claims are deliberately left behind:
// revoked entries must outlive the user to block token replay until their
// natural expiry, and claims are harmless tombstones. Returns rows deleted
// from users (0 or 1).
func DeleteUser(ctx context.Context, database *sql.DB, userID int64) (int, error) {
	tables := []string{
		"source_instances", "tracked_apps", "discord_webhooks", "containers",
		"deployed_images", "settings", "batch_config",
		"batch_runs", "discord_notifications_sent", "docker_hub_credentials",
		"intents", "intent_executions", "registry_image_versions",
		"repository_access_tokens", "runner_enrollment_tokens", "runners",
		"tracked_app_upgrade_history", "upgrade_history", "known_addresses",
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin delete user: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	// Grandchild tables have no user_id column and FK enforcement can be off,
	// so clear them through their parents BEFORE the parents go.
	for _, stmt := range []struct{ label, sql string }{
		{"runner_events", "DELETE FROM runner_events WHERE runner_id IN (SELECT id FROM runners WHERE user_id = ?)"},
		{"intent_execution_containers", "DELETE FROM intent_execution_containers WHERE execution_id IN (SELECT id FROM intent_executions WHERE user_id = ?)"},
	} {
		if _, err := tx.ExecContext(ctx, stmt.sql, userID); err != nil {
			return 0, fmt.Errorf("delete %s for user: %w", stmt.label, err)
		}
	}
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE user_id = ?", userID); err != nil {
			return 0, fmt.Errorf("delete %s for user: %w", t, err)
		}
	}
	if err := forgetPending(ctx, tx, userID); err != nil {
		return 0, err
	}
	// Pending auth tokens (password-change / instance-admin) are keyed by
	// username, not user_id; clear them while the user row still exists.
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM pending_auth_tokens WHERE username = (SELECT username FROM users WHERE id = ?)", userID); err != nil {
		return 0, fmt.Errorf("delete pending auth tokens for user: %w", err)
	}
	var wasAdmin int
	err = tx.QueryRowContext(ctx,
		"SELECT instance_admin = 1 AND disabled = 0 FROM users WHERE id = ?", userID).Scan(&wasAdmin)
	if err != nil && err != sql.ErrNoRows {
		return 0, fmt.Errorf("delete user: %w", err)
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID)
	if err != nil {
		return 0, fmt.Errorf("delete user: %w", err)
	}
	changes, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if wasAdmin == 1 {
		if err := requireInstanceAdmin(ctx, tx); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit delete user: %w", err)
	}
	return int(changes), nil
}
