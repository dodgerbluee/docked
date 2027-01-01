package graph

import (
	"context"
	"database/sql"
	"sync"

	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/events"
	"github.com/dockedapp/backend/internal/imagesync"
	"github.com/dockedapp/backend/internal/intents"
	"github.com/dockedapp/backend/internal/oauth"
)

// Resolver holds shared dependencies injected into all resolvers.
type Resolver struct {
	DB   *sql.DB
	Cfg  *config.Config
	Hub  *events.Hub
	Sync *imagesync.Service

	// OAuth is the SSO provider registry; the auth resolvers consult it to
	// enforce oauth_allow_local_login server-side (the client hides the
	// form, but the mutation must refuse too).
	OAuth *oauth.Registry

	// Intents is the shared scheduled/immediate intent evaluator wired by
	// api.NewServer; resolvers borrow its executor for manual triggers.
	Intents *intents.Evaluator

	// BG tracks fire-and-forget upgrade goroutines so process shutdown can
	// wait for them instead of exiting between a container removal and its
	// recreate. Nil-safe: test resolvers are built without it.
	BG *sync.WaitGroup

	// Base is the parent for every fire-and-forget context this package
	// builds. api.NewServer installs a cancellable one and cancels it when
	// the shutdown settle window expires, so an upgrade that cannot finish
	// in time is cancelled and runs its (detached) rollback while the DB is
	// still open, instead of the process exiting mid-recreate. Nil-safe.
	Base context.Context
}

// backgroundCtx is the parent for fire-and-forget work. It is the process
// lifetime, never the requesting operation's context, so a client closing the
// tab cannot cancel an upgrade that has already removed a container.
func (r *Resolver) backgroundCtx() context.Context {
	if r.Base == nil {
		return context.Background()
	}
	return r.Base
}

// trackWork guards one fire-and-forget upgrade. The returned func must be
// deferred inside the goroutine; it is a no-op when BG is unset.
func (r *Resolver) trackWork() func() {
	if r.BG == nil {
		return func() {}
	}
	r.BG.Add(1)
	var once sync.Once
	return func() { once.Do(r.BG.Done) }
}

// passwordSignsIn reports whether a user who has a password can sign in with it.
// Like Login, it exempts instance admins from password sign-in being off.
func (r *Resolver) passwordSignsIn(ctx context.Context, user *db.UserRow) bool {
	return user.InstanceAdmin == 1 || r.localLoginAllowed(ctx)
}

// localLoginAllowed reports whether password login/registration may run.
// With SSO enabled and local login disabled, only the SSO path is open —
// the setting is admin-togglable at runtime, so the DB row overrides the
// env default (same precedence as the providers listing endpoint).
func (r *Resolver) localLoginAllowed(ctx context.Context) bool {
	if r.OAuth == nil {
		return true
	}
	r.OAuth.EnsureFresh(ctx)
	if !r.OAuth.Known() {
		// Unknown provider set: fail closed rather than treating a storage
		// failure as "no SSO configured", which would reopen password login.
		return false
	}
	if !r.OAuth.Enabled() {
		return true
	}
	return r.passwordSetting(ctx)
}

// passwordSetting is whether password sign-in is on. It only counts while there
// is a provider to use instead.
func (r *Resolver) passwordSetting(ctx context.Context) bool {
	if r.OAuth == nil {
		return true
	}
	allow := r.OAuth.AllowLocalLoginDefault()
	if v, err := db.GetSystemSetting(ctx, r.DB, "oauth_allow_local_login"); err == nil && v != nil {
		allow = *v != "false"
	}
	return allow
}
