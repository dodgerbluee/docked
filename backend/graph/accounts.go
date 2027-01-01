package graph

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/dockedapp/backend/graph/model"
	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/db"
)

// registrationSetting opens or closes sign-up for visitors. It is off unless an
// admin turns it on; the first account can always be created.
const registrationSetting = "allow_registration"

func (r *Resolver) registrationAllowed(ctx context.Context) (bool, error) {
	v, err := db.GetSystemSetting(ctx, r.DB, registrationSetting)
	if err != nil {
		return false, err
	}
	return v != nil && *v == "true", nil
}

func dbRole(role model.Role) string {
	if role == model.RoleAdministrator {
		return "Administrator"
	}
	return "Member"
}

// checkAccountFields trims and validates the fields two edits share. exceptID
// is the account being edited, 0 for a new one.
func (r *Resolver) checkAccountFields(ctx context.Context, exceptID int64, username, name, email *string) error {
	if username != nil {
		*username = strings.TrimSpace(*username)
		if jsLen(*username) < 3 {
			return errors.New("Username must be at least 3 characters long")
		}
		if err := r.checkNewUsername(ctx, exceptID, *username); err != nil {
			return err
		}
	}
	if name != nil {
		*name = strings.TrimSpace(*name)
		if jsLen(*name) > 100 {
			return errors.New("Name must be at most 100 characters long")
		}
	}
	if email != nil {
		*email = strings.TrimSpace(*email)
		if *email == "" {
			return nil
		}
		if !isValidEmailFormat(*email) {
			return errors.New("Enter a valid email address")
		}
		other, err := db.GetUserByEmail(ctx, r.DB, *email)
		if err != nil {
			return err
		}
		if other != nil && other.ID != exceptID {
			return errors.New("Another account uses that email address")
		}
	}
	return nil
}

var errUsernameTaken = db.ErrUsernameTaken

// checkNewUsername refuses a name that is too long, has control characters or,
// in any mix of upper and lower case, belongs to another account. An account keeps the name it has.
func (r *Resolver) checkNewUsername(ctx context.Context, exceptID int64, username string) error {
	if exceptID != 0 {
		if u, err := db.GetUserByID(ctx, r.DB, exceptID); err != nil {
			return err
		} else if u != nil && u.Username == username {
			return nil
		}
	}
	if auth.UsernameTooLong(username) {
		return fmt.Errorf("Username must be at most %d characters long", auth.MaxUsernameLength)
	}
	if auth.UsernameHasControl(username) {
		return errors.New(auth.UsernameBadCharacter)
	}
	taken, err := db.UsernameTaken(ctx, r.DB, username, exceptID)
	if err != nil {
		return err
	}
	if taken {
		return errUsernameTaken
	}
	return nil
}

func hashNewPassword(password string) (string, error) {
	if jsLen(password) < auth.MinPasswordLength {
		return "", errors.New(auth.PasswordTooShort)
	}
	return auth.HashPassword(password)
}

// confirmAdmin checks the acting admin's own password. Call it before anything is
// changed or hashed.
func (r *Resolver) confirmAdmin(ctx context.Context, adminID int64, password *string) error {
	admin, err := db.GetUserByID(ctx, r.DB, adminID)
	if err != nil {
		return err
	}
	if admin == nil {
		return errors.New("user not found")
	}
	if password == nil {
		return auth.ConfirmAdmin(ctx, admin, "")
	}
	return auth.ConfirmAdmin(ctx, admin, *password)
}

func (r *Resolver) createAccount(ctx context.Context, adminID int64, in model.CreateUserInput) (*model.User, error) {
	if err := r.checkAccountFields(ctx, 0, &in.Username, in.Name, in.Email); err != nil {
		return nil, err
	}
	role := "Member"
	if in.Role != nil {
		role = dbRole(*in.Role)
	}
	admin := 0
	if in.InstanceAdmin != nil && *in.InstanceAdmin {
		role, admin = "Administrator", 1
		if err := r.confirmAdmin(ctx, adminID, in.CurrentPassword); err != nil {
			return nil, err
		}
	}
	hash, err := hashNewPassword(in.Password)
	if err != nil {
		return nil, err
	}
	var email *string
	if in.Email != nil && *in.Email != "" {
		email = in.Email
	}
	id, err := db.CreateUserFull(ctx, r.DB, in.Username, hash, email, role, admin)
	if err != nil {
		return nil, err
	}
	if in.Name != nil && *in.Name != "" {
		if err := db.UpdateUser(ctx, r.DB, id, db.UserChanges{Name: in.Name}); err != nil {
			return nil, err
		}
	}
	return r.loadUser(ctx, id)
}

func (r *Resolver) loadUser(ctx context.Context, id int64) (*model.User, error) {
	u, err := db.GetUserByID(ctx, r.DB, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errors.New("user not found")
	}
	return userRowToModel(u), nil
}

func (r *Resolver) editAccount(ctx context.Context, adminID, id int64, in model.UpdateUserInput) (*model.User, error) {
	old, err := db.GetUserByID(ctx, r.DB, id)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, errors.New("user not found")
	}
	if err := r.checkAccountFields(ctx, id, in.Username, in.Name, in.Email); err != nil {
		return nil, err
	}
	c := db.UserChanges{Username: in.Username, Name: in.Name, Email: in.Email,
		InstanceAdmin: in.InstanceAdmin, Disabled: in.Disabled}
	if in.Role != nil {
		role := dbRole(*in.Role)
		c.Role = &role
		if role == "Member" {
			// requireAdmin looks at the flag alone, so it goes with the role.
			if in.InstanceAdmin != nil && *in.InstanceAdmin {
				return nil, errors.New("Member role cannot have instance admin privileges")
			}
			off := false
			c.InstanceAdmin = &off
		}
	} else if in.InstanceAdmin != nil && *in.InstanceAdmin {
		role := "Administrator"
		c.Role = &role
	}
	if c.InstanceAdmin != nil && *c.InstanceAdmin == (old.InstanceAdmin == 1) {
		c.InstanceAdmin = nil // unchanged, so nothing to confirm or to write
	}
	newPassword := in.Password != nil && *in.Password != ""
	if newPassword || (c.InstanceAdmin != nil && *c.InstanceAdmin) {
		if err := r.confirmAdmin(ctx, adminID, in.CurrentPassword); err != nil {
			return nil, err
		}
	}
	if newPassword {
		hash, err := hashNewPassword(*in.Password)
		if err != nil {
			return nil, err
		}
		c.PasswordHash = &hash
	}
	if err := db.UpdateUser(ctx, r.DB, id, c); err != nil {
		return nil, err
	}
	return r.loadUser(ctx, id)
}

// disconnectSelf removes one of the caller's single sign-on connections. It takes their password, so
// a stolen session cannot do it.
func (r *Resolver) disconnectSelf(ctx context.Context, uid int64, password string, provider *string) error {
	user, err := db.GetUserByID(ctx, r.DB, uid)
	if err != nil {
		return err
	}
	if user == nil {
		return errors.New("user not found")
	}
	connection, err := r.pickConnection(ctx, uid, provider)
	if err != nil {
		return err
	}
	if user.PasswordHash.String == "" {
		return errors.New("This account has no password, so single sign-on is the only way into this account. Ask an admin to set a password first, then disconnect it.")
	}
	if !r.passwordSignsIn(ctx, user) {
		return errors.New("Signing in with a password is turned off, so single sign-on is the only way into this account")
	}
	if password == "" {
		return errors.New("Enter your current password")
	}
	if err := auth.ConfirmPassword(ctx, user, password); err != nil {
		return err
	}
	done, err := db.UnlinkOAuth(ctx, r.DB, connection.Provider, uid)
	if err != nil {
		return err
	}
	if !done {
		return errors.New("The account changed meanwhile. Try again.")
	}
	return nil
}

// disconnectUser removes a single sign-on connection of someone else.
func (r *Resolver) disconnectUser(ctx context.Context, adminID, id int64, provider *string) error {
	if id == adminID {
		return errors.New("Disconnect your own single sign-on in Settings > Account")
	}
	user, err := db.GetUserByID(ctx, r.DB, id)
	if err != nil {
		return err
	}
	if user == nil {
		return errors.New("user not found")
	}
	connection, err := r.pickConnection(ctx, id, provider)
	if err != nil {
		return err
	}
	if user.PasswordHash.String == "" {
		return errors.New("Set a password first, or they can't get in")
	}
	if !r.passwordSignsIn(ctx, user) {
		return errors.New("Signing in with a password is turned off, so they couldn't get in. Turn it on in Admin > Sign-in first.")
	}
	done, err := db.UnlinkOAuthByAdmin(ctx, r.DB, connection.Provider, id)
	if err != nil {
		return err
	}
	if !done {
		return errors.New("The account changed meanwhile. Try again.")
	}
	slog.Info("single sign-on disconnected by an admin", "adminID", adminID, "userID", id, "provider", connection.Provider.Name)
	return nil
}

// changeProfile edits the caller's own account and returns fresh tokens, since
// the username is part of them.
func (r *Resolver) changeProfile(ctx context.Context, uid int64, in model.UpdateProfileInput) (*model.UpdateUsernameResult, error) {
	user, err := db.GetUserByID(ctx, r.DB, uid)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errors.New("user not found")
	}
	if err := r.checkAccountFields(ctx, uid, in.Username, in.Name, in.Email); err != nil {
		return nil, err
	}
	renamed := in.Username != nil && *in.Username != user.Username
	if renamed || (in.Email != nil && *in.Email != user.Email.String) {
		if user.PasswordHash.String == "" {
			return nil, errors.New("This account has no password, so ask an admin to change its username or email")
		}
		if in.CurrentPassword == nil || *in.CurrentPassword == "" {
			return nil, errors.New("Enter your current password to change your username or email")
		}
		if err := auth.ConfirmPassword(ctx, user, *in.CurrentPassword); err != nil {
			return nil, err
		}
	}
	if err := db.UpdateUser(ctx, r.DB, uid, db.UserChanges{Username: in.Username, Name: in.Name, Email: in.Email}); err != nil {
		return nil, err
	}
	res := &model.UpdateUsernameResult{Success: true, Username: &user.Username}
	if renamed {
		token, refresh, err := auth.GenerateTokens(uid, *in.Username, user.Role, user.TokenVersion)
		if err != nil {
			return nil, err
		}
		res.Username, res.Token, res.RefreshToken = in.Username, &token, &refresh
	}
	return res, nil
}

// removeAccount deletes a user, everything they own and their pictures.
func (r *Resolver) removeAccount(ctx context.Context, id int64) error {
	n, err := db.DeleteUser(ctx, r.DB, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("user not found")
	}
	if err := os.RemoveAll(fmt.Sprintf("%s/avatars/%d", getDataDir(), id)); err != nil {
		slog.Error("could not remove the pictures of a deleted account", "userID", id, "error", err.Error())
		return errors.New("The account is deleted, but its pictures are not. The server log says why.")
	}
	return nil
}
