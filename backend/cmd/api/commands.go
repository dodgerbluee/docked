package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/buildinfo"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
)

const usage = `Usage:
  docked-graphql                            start the server
  docked-graphql reset-password USERNAME    set a new password, read from standard input
  docked-graphql version                    print the version
`

// runCommand runs a maintenance command and returns the exit code.
func runCommand(cfg *config.Config, args []string, in io.Reader, out, errOut io.Writer) int {
	switch {
	case args[0] == "version":
		fmt.Fprintln(out, buildinfo.Version())
		return 0
	case args[0] == "reset-password" && len(args) == 2:
		if err := resetPassword(cfg.DBPath, args[1], in, out); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}
	fmt.Fprint(errOut, usage)
	return 2
}

// resetPassword sets a password for someone who is locked out. It also turns a
// disabled account back on and ends its sessions.
func resetPassword(path, username string, in io.Reader, out io.Writer) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("there is no database at %s", path)
	}
	database, err := db.Open(path)
	if err != nil {
		return err
	}
	defer database.Close()
	ctx := context.Background()
	user, err := db.GetUserByUsername(ctx, database, username)
	if err != nil {
		return err
	}
	if user == nil {
		return fmt.Errorf("there is no account named %q", username)
	}
	fmt.Fprintf(out, "New password for %s: ", user.Username)
	password, err := bufio.NewReader(in).ReadString('\n')
	password = strings.TrimRight(password, "\r\n")
	if err != nil && password == "" {
		return fmt.Errorf("\nno password was given")
	}
	if len([]rune(password)) < auth.MinPasswordLength {
		return fmt.Errorf("\n%s", auth.PasswordTooShort)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	enabled := false
	if err := db.UpdateUser(ctx, database, user.ID, db.UserChanges{PasswordHash: &hash, Disabled: &enabled}); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nThe password of %s is changed. Sign in with the new one.\n", user.Username)
	return nil
}
