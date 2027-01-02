package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/99designs/gqlgen/complexity"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
	coderws "github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/dockedapp/backend/graph"
	"github.com/dockedapp/backend/internal/api/handlers"
	apimiddleware "github.com/dockedapp/backend/internal/api/middleware"
	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/events"
	"github.com/dockedapp/backend/internal/imagesync"
	"github.com/dockedapp/backend/internal/intents"
	"github.com/dockedapp/backend/internal/oauth"
	runnerpkg "github.com/dockedapp/backend/internal/runner"
)

// wsConnectionCtxKey marks a context derived from a websocket
// connection-init (set by InitFunc) so the per-operation guard can tell WS
// traffic apart from plain HTTP requests.
type wsConnectionCtxKey struct{}

// Cost + depth budgets for the AroundOperations guard. The client's heaviest
// legitimate queries (paged containers with relation fields) stay far below
// these; the budgets exist to stop malicious alias/list fan-out.
const (
	maxQueryComplexity = 10000
	maxQueryDepth      = 15
	// maxPublicFields is how many operations a request may ask for before
	// signing in. The web app asks for one at a time.
	maxPublicFields = 30
)

// smallQueries keeps parsed queries for their next use, but no large ones: parsed,
// a query takes many times its size, and anyone may send different ones until the
// memory is full. The web app has about 100, none over 4 KB.
type smallQueries struct {
	graphql.Cache[*ast.QueryDocument]
}

const (
	maxCachedQueries    = 300
	maxCachedQueryBytes = 4 << 10
)

func (c smallQueries) Add(ctx context.Context, query string, doc *ast.QueryDocument) {
	if len(query) <= maxCachedQueryBytes {
		c.Cache.Add(ctx, query, doc)
	}
}

// passwordFields check or hash a password of the caller, and may wait.
var passwordFields = map[string]bool{
	"login": true, "register": true, "updatePassword": true, "updateUsername": true,
	"updateProfile": true, "deleteAccount": true, "disconnectSSO": true,
}

// adminFields do so only when they are given the caller's password.
var adminFields = map[string]bool{
	"createUser": true, "updateUser": true, "setUserPassword": true, "setUserRole": true,
	"createSSOProvider": true, "updateSSOProvider": true,
}

func takesPassword(field *ast.Field, vars map[string]any) bool {
	if passwordFields[field.Name] {
		return true
	}
	if !adminFields[field.Name] {
		return false
	}
	args := field.ArgumentMap(vars)
	input, _ := args["input"].(map[string]any)
	return args["currentPassword"] != nil || input["currentPassword"] != nil
}

// checkSelections counts what an operation asks for, with fragments spelled
// out, and returns why it is refused. It stops at the limit: fragments that use
// each other twice double with every step.
func checkSelections(op *ast.OperationDefinition, vars map[string]any, signedIn bool) string {
	visited, fields, passwords := 0, 0, 0
	var walk func(set ast.SelectionSet, root bool) bool
	walk = func(set ast.SelectionSet, root bool) bool {
		for _, sel := range set {
			if visited++; visited > maxQueryComplexity {
				return false
			}
			var inner ast.SelectionSet
			innerRoot := root
			switch node := sel.(type) {
			case *ast.Field:
				if root {
					fields++
					if op.Operation == ast.Mutation && takesPassword(node, vars) {
						passwords++
					}
				}
				inner, innerRoot = node.SelectionSet, false
			case *ast.InlineFragment:
				inner = node.SelectionSet
			case *ast.FragmentSpread:
				if node.Definition != nil {
					inner = node.Definition.SelectionSet
				}
			}
			if !walk(inner, innerRoot) {
				return false
			}
		}
		return true
	}
	switch {
	case !walk(op.SelectionSet, true):
		return "query too complex"
	case passwords > 1:
		return "only one operation that takes a password is allowed per request"
	case !signedIn && fields > maxPublicFields:
		return "too many fields for a request without signing in"
	}
	return ""
}

// queryDepth measures the maximum selection-set nesting of a parsed query,
// following inline fragments and named fragment spreads.
func queryDepth(doc *ast.QueryDocument) int {
	deepest := 0
	var walk func(ast.SelectionSet, int)
	walk = func(sels ast.SelectionSet, depth int) {
		if depth > deepest {
			deepest = depth
		}
		for _, sel := range sels {
			switch node := sel.(type) {
			case *ast.Field:
				if len(node.SelectionSet) == 0 {
					continue
				}
				walk(node.SelectionSet, depth+1)
			case *ast.InlineFragment:
				walk(node.SelectionSet, depth)
			case *ast.FragmentSpread:
				for _, frag := range doc.Fragments {
					if frag.Name == node.Name {
						walk(frag.SelectionSet, depth)
						break
					}
				}
			}
		}
	}
	for _, op := range doc.Operations {
		walk(op.SelectionSet, 0)
	}
	return deepest
}

// Server bundles the HTTP handler with the background services the process
// owner (main.go) must start alongside it.
type Server struct {
	Handler http.Handler

	// Intents is the scheduled/immediate intent evaluator. The caller owns
	// its lifecycle: go Server.Intents.Start(ctx).
	Intents *intents.Evaluator

	// upgrades counts fire-and-forget upgrade goroutines started through the
	// GraphQL layer; the resolver holds a pointer to it.
	upgrades *sync.WaitGroup

	// baseCancel cancels the parent of every fire-and-forget context. The
	// process owner calls it when the shutdown settle window expires.
	baseCancel context.CancelFunc

	// closers releases auxiliary pools this server opened (the read-only
	// SQLite pool behind the debug surface). The process owner calls Close
	// during shutdown.
	closers []func()
}

// Close releases the auxiliary resources the server owns. Safe to call more
// than once.
func (s *Server) Close() {
	for _, closeFn := range s.closers {
		closeFn()
	}
	s.closers = nil
}

// CancelBackground tells in-flight fire-and-forget work (upgrade pipelines,
// batch runs, intent executions) to stop at its next checkpoint. Each one
// writes its terminal state detached, and a cancelled pipeline runs its
// rollback on a context that ignores cancellation, so this is what turns
// "the process exited mid-recreate" into "the container was restored and the
// attempt was recorded" when the settle window is not enough.
func (s *Server) CancelBackground() {
	if s.baseCancel != nil {
		s.baseCancel()
	}
}

// WaitUpgrade blocks until upgrade work started through the GraphQL layer has
// settled. Shutdown calls it: an upgrade is a remove-then-recreate, and
// exiting between the two is what leaves a container gone.
func (s *Server) WaitUpgrade() {
	if s.upgrades != nil {
		s.upgrades.Wait()
	}
}

// NewServer builds the chi router with all middleware and routes registered.
// The GraphQL endpoint is mounted at /graphql; the playground at /playground.
// hub is the event hub shared by subscription resolvers and the Node bridge;
// syncSvc drives the docker-hub-pull container sync (may be nil, in which
// case pullContainers reports it as unavailable). poller backs the runner
// version poller; heartbeat URL changes reset its per-runner backoff.
func NewServer(cfg *config.Config, database *sql.DB, hub *events.Hub, syncSvc *imagesync.Service, poller *runnerpkg.VersionPoller) *Server {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(apimiddleware.RealIPFrom(cfg.TrustedProxies, cfg.LikelyProxies...))
	r.Use(apimiddleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(auth.CookieSessions)

	// Edge surface (phase 8b): helmet + cors ports, applied globally like
	// Node's server.js. Gated behind EDGE_SERVE because during the
	// transition Node is still the edge: it applies its own helmet/cors and
	// pipes proxied Go responses through, which would duplicate (and
	// intersect) the security headers. Set EDGE_SERVE=true when Go becomes
	// the edge (phase 8c).
	if cfg.Edge.ServeEdge {
		r.Use(apimiddleware.SecurityHeaders(cfg.Edge))
		r.Use(apimiddleware.CORS(cfg.Edge.CORSOrigins))
	}

	// Configure auth secret
	auth.SetSecret(cfg.JWTSecret)

	// Build the gqlgen server. Same transports as handler.NewDefaultServer,
	// plus a websocket connection-init authenticator: graphql-ws clients send
	// the JWT in connectionParams, which is the only place a token can ride
	// on a WS handshake. The returned context flows into every subscription
	// operation on that connection.
	var upgrades sync.WaitGroup
	// base is the parent of every fire-and-forget context in the GraphQL and
	// intent layers. Shutdown cancels it when the settle window expires: an
	// upgrade that cannot finish in time is then cancelled and runs its
	// detached rollback while the DB is still open, instead of the process
	// exiting between a container removal and its recreate.
	base, cancelBase := context.WithCancel(context.Background())
	resolver := &graph.Resolver{DB: database, Cfg: cfg, Hub: hub, Sync: syncSvc,
		OAuth: oauth.NewRegistry(database, cfg.OAuth), BG: &upgrades, Base: base}
	// Intent engine: one shared executor (resolver-bound upgrade/publish/
	// notify) adopted by the evaluator AND the manual trigger resolvers, so
	// all execution paths use the same live matcher and lock semantics. The
	// sync service's post-scan hook fires immediate intents (Node's
	// BatchManager hook).
	intentExec := resolver.BuildIntentExecutor()
	intentEval := intents.NewEvaluator(database, intentExec)
	intentEval.Base = base
	resolver.Intents = intentEval
	if syncSvc != nil {
		syncSvc.OnScanComplete = intentEval.EvaluateImmediateIntents
		syncSvc.OnAppScanComplete = intentEval.EvaluateImmediateApps
		// Every batch run this service finalizes (manual sync, cron sync,
		// tracked-apps check, app-version scan) is published to the
		// batchJobProgress / operationProgress subscribers. The client's
		// handler for those job types can only fire from here, since no
		// mutation is watching these runs.
		syncSvc.OnBatchRun = func(ctx context.Context, userID, runID int64) {
			graph.PublishBatchRun(ctx, resolver, userID, runID)
		}
	}
	execSchema := graph.NewExecutableSchema(graph.Config{Resolvers: resolver})
	srv := handler.New(execSchema)
	srv.AddTransport(transport.Websocket{
		// Auth is the JWT in connectionParams (see InitFunc), not cookies, so
		// the default same-origin handshake check only breaks proxied setups
		// (Vite dev proxy, Node upgrade proxy) where Origin and Host differ.
		Implementation: transport.CoderWebsocketImplementation{
			AcceptOptions: coderws.AcceptOptions{InsecureSkipVerify: true},
		},
		KeepAlivePingInterval: 10 * time.Second,
		// KeepAlivePingInterval only covers the legacy graphql-ws subprotocol;
		// graphql-transport-ws (what the clients use) needs PongOnlyInterval or
		// the socket goes idle and proxies (nginx read timeout) reap it ~90s in.
		PongOnlyInterval: 10 * time.Second,
		InitFunc: func(ctx context.Context, initPayload transport.InitPayload) (context.Context, *transport.InitPayload, error) {
			// In graphql-transport-ws, failures are signaled by the close frame
			// (connection_error is a no-op), so set close code 4401 (the
			// graphql-ws "Unauthorized" convention) — clients stop retrying on it.
			reject := func(msg string) (context.Context, *transport.InitPayload, error) {
				ctx = transport.WithWebsocketCloseCode(ctx, 4401)
				ctx = transport.AppendCloseReason(ctx, "unauthorized")
				return ctx, nil, errors.New(msg)
			}
			token, _ := initPayload["token"].(string)
			token = auth.ResolveSocketToken(ctx, token)
			if token == "" {
				return reject("authentication required")
			}
			userID, tokenVersion, _, err := auth.ValidateTokenWithVersion(token, cfg.JWTSecret)
			if err != nil {
				return reject("invalid token")
			}
			user, err := db.GetUserByID(ctx, database, userID)
			if err != nil || user == nil {
				return reject("invalid token")
			}
			// Password-change session eviction: a connection may live for
			// hours, so both the handshake and every operation re-check the
			// token's version claim against the user row.
			if tokenVersion != user.TokenVersion {
				return reject("invalid token")
			}
			if revoked, err := db.IsTokenRevoked(ctx, database, token); err != nil || revoked {
				return reject("invalid token")
			}
			// Stash the raw token like the HTTP middleware does: the
			// per-operation revalidation middleware and the subscription
			// watchdog need exactly the token this connection presented.
			ctx = auth.ContextWithRawToken(ctx, token)
			// Mark the connection so the per-operation guard knows to
			// re-validate (HTTP requests carry their own bearer tokens and
			// already pass through the revocation-aware middleware).
			ctx = context.WithValue(ctx, wsConnectionCtxKey{}, true)
			// Give the subscription watchdog a way to tear down the whole
			// connection when the session dies mid-stream (see
			// graph.WSDisconnectKey).
			connCtx, connCancel := context.WithCancel(ctx)
			ctx = context.WithValue(connCtx, graph.WSDisconnectKey{}, connCancel)
			return auth.ContextWithUserID(ctx, userID), nil, nil
		},
	})
	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})
	srv.AddTransport(transport.MultipartForm{})
	srv.SetQueryCache(smallQueries{lru.New[*ast.QueryDocument](maxCachedQueries)})
	srv.SetErrorPresenter(graph.PresentError)
	srv.AroundFields(graph.LogAccountChanges)
	srv.Use(extension.Introspection{})
	srv.Use(extension.AutomaticPersistedQuery{
		Cache: lru.New[string](100),
	})

	// Per-operation hardening. Websocket auth rides the connectionParams
	// token and InitFunc only runs at handshake time, so a token that
	// expires or is revoked mid-connection must not keep executing
	// operations: re-validate the connection's token on every operation.
	// (HTTP requests already pass through the revocation-aware auth
	// middleware, so only WS connections pay for the extra checks.)
	srv.AroundOperations(func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		// OneShot is required: a handler that keeps returning a response is
		// re-invoked forever by the subscription transport (once per event /
		// keepalive), spamming error frames instead of ending the operation.
		reject := func(msg string) graphql.ResponseHandler {
			return graphql.OneShot(graphql.ErrorResponse(ctx, "%s", msg))
		}
		if ctx.Value(wsConnectionCtxKey{}) == nil {
			if op := graphql.GetOperationContext(ctx).Operation; op != nil {
				apimiddleware.NameOperation(ctx, op.Name[:min(len(op.Name), 80)])
			}
		} else {
			// A dead session must not keep the socket (and its other live
			// subscriptions) around: cancel the connection context so the
			// transport tears the whole websocket down.
			rejectSession := func(msg string) graphql.ResponseHandler {
				if disconnect := graph.WSDisconnectFromContext(ctx); disconnect != nil {
					disconnect()
				}
				return reject(msg)
			}
			raw := auth.RawTokenFromContext(ctx)
			uid, tokenVersion, err := auth.ValidateConnection(raw, cfg.JWTSecret)
			if err != nil {
				return rejectSession("session expired")
			}
			if revoked, err := db.IsTokenRevoked(ctx, database, raw); err != nil || revoked {
				return rejectSession("session revoked")
			}
			if u, err := db.GetUserByID(ctx, database, uid); err != nil || u == nil {
				return rejectSession("session invalid")
			} else if tokenVersion != u.TokenVersion {
				return rejectSession("session revoked")
			}
		}
		// Cost + depth budgets: cap aliasing/list fan-out amplification of
		// the DB and network work a single request can trigger.
		if opCtx := graphql.GetOperationContext(ctx); opCtx != nil && opCtx.Operation != nil {
			if refused := checkSelections(opCtx.Operation, opCtx.Variables, auth.UserIDFromContext(ctx) != 0); refused != "" {
				return reject(refused)
			}
			if cost := complexity.Calculate(ctx, execSchema, opCtx.Operation, opCtx.Variables); cost > maxQueryComplexity {
				return reject("query too complex")
			}
			if depth := queryDepth(opCtx.Doc); depth > maxQueryDepth {
				return reject("query nesting too deep")
			}
		}
		return next(ctx)
	})

	// Auth middleware for GraphQL: extracts JWT and puts userID in context
	//
	// Public abuse protection: unauthenticated /graphql traffic (bootstrap
	// mutations, register, login-page queries) gets a per-IP budget, replacing
	// the express-rate-limit guards Node applied to the pruned REST auth
	// routes. Sensitive public operations additionally enforce their own
	// per-operation budget inside the resolvers (see graph.publicOpLimiter),
	// which closes the aliasing and authenticated-exemption bypasses.
	publicLimiter := apimiddleware.NewRateLimiter(60, time.Minute)
	// The GraphQL transports decode the whole request body before parsing, so
	// an unauthenticated caller could otherwise pin arbitrarily large bodies in
	// memory per request. The REST handlers already cap at 1 MiB; queries,
	// variables and persisted-query hashes fit far below that.
	const maxGraphQLBodyBytes = 1 << 20
	// Nobody has a use for a large request before signing in.
	const maxPublicBodyBytes = 64 << 10
	graphqlAuth := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			// For WebSocket upgrades, check connection params
			if req.Header.Get("Upgrade") == "websocket" {
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}

			body := req.Body
			req.Body = http.MaxBytesReader(w, body, maxPublicBodyBytes)

			raw, ok := bearerToken(req)
			if !ok {
				// Allow unauthenticated access (health, login, register handle their own auth)
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}

			userID, tokenVersion, _, err := auth.ValidateTokenWithVersion(raw, cfg.JWTSecret)
			if err != nil {
				// Token invalid — proceed without user context
				slog.Debug("graphql auth: token validation failed", "error", err.Error())
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}
			// Match Node's authentication boundary: a cryptographically valid token
			// is not sufficient after its user has been deleted. Without this check,
			// deleted users retained access to every resolver guarded by requireUser.
			user, err := db.GetUserByID(req.Context(), database, userID)
			if err != nil || user == nil {
				slog.Debug("graphql auth: token user no longer exists", "userID", userID)
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}
			// Password-change session eviction: the token's version claim must
			// match the row (bumped by UpdateUserPassword), so every session
			// a password change was meant to end is actually ended.
			if tokenVersion != user.TokenVersion {
				slog.Debug("graphql auth: token version stale (password changed)", "userID", userID)
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}
			// Revocation: a cryptographically valid token is rejected once its
			// hash is in revoked_tokens (logout). Fail closed on DB error, the
			// same way the user lookup above does.
			revoked, err := db.IsTokenRevoked(req.Context(), database, raw)
			if err != nil {
				slog.Warn("graphql auth: revocation check failed", "error", err.Error())
			}
			if err != nil || revoked {
				slog.Debug("graphql auth: token revoked", "userID", userID)
				if !publicLimiter.AllowRequest(req) {
					apimiddleware.GraphQLTooManyRequests(w)
					return
				}
				next.ServeHTTP(w, req)
				return
			}
			slog.Debug("graphql auth: token validated", "userID", userID)
			auth.RenewCookieSession(w, req)
			req.Body = http.MaxBytesReader(w, body, maxGraphQLBodyBytes)

			ctx = auth.ContextWithUserID(ctx, userID)
			ctx = auth.ContextWithRawToken(ctx, raw)
			ctx = graph.WithCallbackURL(ctx, handlers.CallbackURL(req))
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}

	r.Handle("/graphql", graphqlAuth(srv))
	r.Handle("/playground", playground.Handler("Docked GraphQL", "/graphql"))

	// Cross-process event bridge (Node → Go hub). Shared-secret guarded.
	r.Post("/internal/events", handlers.InternalEvents(hub, cfg.JWTSecret))

	// Health check (no auth). /healthz also proves the database answers; it is
	// what the image's HEALTHCHECK calls. /health is the older address.
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	r.Get("/healthz", handlers.Healthz(database))

	// Runner agent protocol + enrollment endpoints (migrated from Node's
	// runnerController). Node proxies /api/runners/* here during the
	// transition; qbit-proxy points straight at Go once Node retires.
	// Limiter budgets mirror Node's express-rate-limit placement:
	// publicLimiter (20/15min) on the unauthenticated agent endpoints,
	// writeLimiter (30/15min) on enrollment creation and the operation-run
	// streams, destructiveLimiter (10/min) on container upgrades. The one
	// deliberate divergence is runner heartbeats, which get their own budget
	// (see heartbeatLimiter).
	agentLimiter := apimiddleware.NewRateLimiter(20, 15*time.Minute)
	// Heartbeats are the agent liveness signal, and every runner posts one on
	// its own cadence. They cannot share the enrollment bucket: keyed on the
	// peer address (the API key is in the body, so the limiter cannot see the
	// runner identity), a few runners behind one NAT address exhaust 20/15min
	// and get marked offline. The budget below covers roughly a dozen runners
	// per address; the global 300/min cap and the API-key check inside the
	// handler bound abuse.
	heartbeatLimiter := apimiddleware.NewRateLimiter(600, 15*time.Minute)
	writeLimiter := apimiddleware.NewRateLimiter(30, 15*time.Minute)
	destructiveLimiter := apimiddleware.NewRateLimiter(10, time.Minute)
	authLimiter := apimiddleware.NewRateLimiter(20, 15*time.Minute)
	avatarLimiter := apimiddleware.NewRateLimiter(100, 15*time.Minute)
	oauthLimiter := apimiddleware.NewRateLimiter(10, 15*time.Minute)
	oauthPublicLimiter := apimiddleware.NewRateLimiter(20, 15*time.Minute)

	// SSO provider registry (DB-configured providers with env fallback),
	// lazily refreshed so GraphQL SSO CRUD is picked up without restarts.
	// Shared with the GraphQL resolvers (resolver.OAuth) so the login-CSRF
	// and local-login enforcement see the same provider state.
	oauthRegistry := resolver.OAuth

	// Global safety net (Node's globalLimiter): 300 req/min per IP across
	// the whole /api surface; per-route limiters below stay stricter for
	// sensitive endpoints. Localhost is exempt outside production, matching
	// Node's skip function.
	globalLimiter := apimiddleware.NewRateLimiter(300, time.Minute)
	globalLimit := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			key := apimiddleware.ClientKeyFromRequest(req)
			if cfg.Edge.NodeEnv != "production" && isLocalKey(key) {
				next.ServeHTTP(w, req)
				return
			}
			if !globalLimiter.AllowAddress(req) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"success":false,"error":"Too many requests, please try again later."}`))
				return
			}
			next.ServeHTTP(w, req)
		})
	}
	versionLimiter := apimiddleware.NewRateLimiter(20, 15*time.Minute)

	// Pools opened by route mounts that the process owner must release.
	var closers []func()

	r.Route("/api", func(r chi.Router) {
		r.Use(globalLimit)

		// Health + version (Node's healthController/versionController). The
		// version endpoint keeps Node's publicLimiter budget (20/15min).
		r.Get("/health", handlers.Health())
		r.With(apimiddleware.RateLimit(versionLimiter, apimiddleware.RESTTooManyRequests)).
			Get("/version", handlers.Version(cfg))

		// Admin debug surface (Node's debugController). Auth twin of Node's
		// authenticate, then the debug_endpoints_enabled gate inside
		// DebugRoutes rejects everything when the setting is off.
		r.Group(func(r chi.Router) {
			r.Use(auth.StrictMiddleware(cfg.JWTSecret, database))
			r.Route("/debug", func(r chi.Router) {
				if closeFn := handlers.DebugRoutes(r, database, cfg, syncSvc); closeFn != nil {
					closers = append(closers, closeFn)
				}
			})
		})

		// Agent endpoints: unauthenticated (dockhand authenticates via
		// enrollment token / API key inside the handlers).
		r.Group(func(r chi.Router) {
			r.Use(apimiddleware.RateLimit(agentLimiter, apimiddleware.RESTTooManyRequests))
			r.Get("/runners/install/{token}", handlers.ServeInstallScript(cfg.DockedURL))
			r.Post("/runners/register", handlers.RegisterRunner(database))
			r.Post("/runners/re-enroll", handlers.ReEnrollRunner(database))
		})
		r.Group(func(r chi.Router) {
			r.Use(apimiddleware.RateLimit(heartbeatLimiter, apimiddleware.RESTTooManyRequests))
			r.Post("/runners/heartbeat", handlers.HeartbeatRunner(database, poller))
		})

		// Public auth endpoints (Node keeps the edge limiter and proxies).
		// /auth/verify is deliberately unthrottled, matching Node's route
		// table where no limiter is registered for it.
		// Sign-ins are counted in auth.SignIn, which knows whose they are.
		r.Post("/auth/login", handlers.Login(database, oauthRegistry))
		r.With(apimiddleware.RateLimit(authLimiter, apimiddleware.RESTTooManyRequests)).
			Post("/auth/create-user-with-config", handlers.CreateUserWithConfig(database, cfg.JWTSecret))
		r.Get("/auth/verify", handlers.VerifyToken(database, cfg.JWTSecret))

		// OAuth/SSO endpoints (phase 7d). Node keeps the edge oauthLimiter
		// and proxies; budgets mirror Node's express-rate-limit placement
		// (publicLimiter on the providers list, oauthLimiter on the flow).
		r.With(apimiddleware.RateLimit(oauthPublicLimiter, apimiddleware.RESTTooManyRequests)).
			Get("/auth/oauth/providers", handlers.GetOAuthProviders(oauthRegistry, database))
		r.With(apimiddleware.RateLimit(oauthLimiter, apimiddleware.RESTTooManyRequests)).
			Get("/auth/oauth/login", handlers.OAuthLogin(oauthRegistry, cfg.OAuth, database))
		r.With(apimiddleware.RateLimit(oauthLimiter, apimiddleware.RESTTooManyRequests)).
			Get("/auth/oauth/callback", handlers.OAuthCallback(oauthRegistry, cfg.OAuth, database))
		r.With(apimiddleware.RateLimit(oauthLimiter, apimiddleware.RESTTooManyRequests)).
			Post("/auth/oauth/link", handlers.OAuthLink(oauthRegistry, database))
		// Both only look up the browser's own random token.
		r.Get("/auth/oauth/link", handlers.OAuthPendingLink(oauthRegistry, database))
		r.Delete("/auth/oauth/link", handlers.OAuthCancelLink(database))

		// Browser-facing enrollment endpoints behind the strict auth twin of
		// Node's authenticate (signature + user exists + not revoked), plus
		// the commit-B runner proxy routes (operations/apps listings, app
		// history, and the upgrade/operation-run/app-run SSE streams).
		// Limiter placement mirrors Node's express-rate-limit registration.
		r.Group(func(r chi.Router) {
			r.Use(auth.StrictMiddleware(cfg.JWTSecret, database))
			r.With(apimiddleware.RateLimit(writeLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/runners/enrollment", handlers.CreateEnrollment(database, cfg.DockedURL))
			r.Get("/runners/enrollment-status", handlers.EnrollmentStatus(database))

			r.Get("/runners/{runnerId}/operations", handlers.RunnerOperations(database))
			r.With(apimiddleware.RateLimit(writeLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/runners/{runnerId}/operations/{name}/run", handlers.RunRunnerOperation(database))
			r.With(apimiddleware.RateLimit(writeLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/runners/apps/batch", handlers.RunAppBatch(database))
			r.Get("/runners/{runnerId}/apps", handlers.RunnerApps(database))
			r.Get("/runners/{runnerId}/apps/history", handlers.RunnerAppsHistory(database))
			r.With(apimiddleware.RateLimit(writeLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/runners/{runnerId}/apps/{appName}/operations/{opName}/run", handlers.RunRunnerAppOperation(database))
			r.With(apimiddleware.RateLimit(destructiveLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/runners/{runnerId}/containers/{containerId}/upgrade", handlers.RunnerUpgradeStream(database))

			// Config export + logout (Node mounts these after authenticate,
			// with no per-route limiter).
			r.Get("/auth/export-users", handlers.ExportUsers(database))
			r.Get("/user/export-config", handlers.ExportUserConfig(database))
			r.With(apimiddleware.RateLimit(writeLimiter, apimiddleware.RESTTooManyRequests)).
				Post("/user/import-config", handlers.ImportUserConfig(database))
			r.Post("/auth/logout", handlers.Logout(database, cfg.JWTSecret))

			// The web app's cookie session (see auth.CookieSessions).
			r.Post("/auth/session", handlers.StartSession())
			r.Delete("/auth/session", handlers.EndSession(database, cfg.JWTSecret))
			// Limited by its password check. The sign-in budget of the address is
			// shared with everyone behind it, so wrong passwords must not use it.
			r.Post("/auth/oauth/connect", handlers.OAuthConnect(oauthRegistry, database))

			// Avatar serving routes (limiter after auth, like Node).
			r.Group(func(r chi.Router) {
				r.Use(apimiddleware.RateLimit(avatarLimiter, apimiddleware.RESTTooManyRequests))
				r.Get("/avatars", handlers.GetAvatar(database))
				r.Get("/avatars/user/{userId}", handlers.GetAvatarByUserId(database))
				r.Get("/avatars/recent", handlers.GetRecentAvatars(database))
				r.Get("/avatars/recent/{filename}", handlers.GetRecentAvatar(database))
			})
		})
	})

	// Static SPA serving + history fallback (Node's express.static(publicPath)
	// plus the index.html fallback middleware). Enabled whenever the build
	// directory exists; the edge keeps pointing at Node until phase 8c, so
	// this is dormant until the cutover.
	r.NotFound(notFoundJSON)
	if st, err := os.Stat(cfg.Edge.StaticDir); err == nil && st.IsDir() {
		r.Handle("/*", spaHandler(cfg.Edge.StaticDir))
		slog.Info("static SPA serving enabled", "dir", cfg.Edge.StaticDir)
	}

	slog.Info("GraphQL server ready", "endpoint", "/graphql", "playground", "/playground")
	return &Server{Handler: r, Intents: intentEval, upgrades: &upgrades, baseCancel: cancelBase, closers: closers}
}

// isLocalKey matches Node's globalLimiter skip list (localhost in dev).
func isLocalKey(key string) bool {
	switch key {
	case "::1", "127.0.0.1", "::ffff:127.0.0.1":
		return true
	}
	return false
}

func notFoundJSON(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte(`{"success":false,"error":"Not found"}`))
}

// spaHandler ports Node's static pipeline: express.static (serve the file
// when it exists, default index.html inside directories) followed by the
// SPA fallback that hands index.html to every unmatched non-/api route.
func spaHandler(dir string) http.HandlerFunc {
	fileServer := http.FileServer(http.Dir(dir))
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api") {
			notFoundJSON(w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			candidate := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
			if st, err := os.Stat(candidate); err == nil {
				if !st.IsDir() {
					if strings.HasPrefix(r.URL.Path, "/assets/") {
						// The build puts a hash of the content in these names.
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
						w.Header().Del("Pragma")
					}
					fileServer.ServeHTTP(w, r)
					return
				}
				if ist, err := os.Stat(filepath.Join(candidate, "index.html")); err == nil && !ist.IsDir() {
					fileServer.ServeHTTP(w, r)
					return
				}
			}
		}
		// A missing build file is a real 404. Answering with index.html would
		// hand HTML to a stale page asking for a script from an older build.
		if strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/static/") {
			notFoundJSON(w, r)
			return
		}
		// SPA fallback (Node sends index.html for any unmatched route).
		index := filepath.Join(dir, "index.html")
		if _, err := os.Stat(index); err != nil {
			notFoundJSON(w, r)
			return
		}
		http.ServeFile(w, r, index)
	}
}

func bearerToken(r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	if len(header) > 7 && header[:7] == "Bearer " {
		return header[7:], true
	}
	return "", false
}
