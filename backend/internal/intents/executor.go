// Intent executor — port of Node's services/intents/intentExecutor.js.
// Matches containers, records the execution, then upgrades with stack-aware
// concurrency: sequential within a stack, parallel across stacks. Per-container
// results land in intent_execution_containers; upgrades are guarded by the
// shared SQLite upgrade lock with a 60s heartbeat.

package intents

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/db"
)

// UpgradeFunc performs the actual container upgrade (wired to the graph
// package's runner upgrade pipeline + upgrade-history recording).
type UpgradeFunc func(ctx context.Context, userID int64, c *db.ContainerRow, rr *db.RunnerRow, imageName string) error

type intentIDKey struct{}

// withIntentID tags ctx with the policy being executed. The upgrade callback
// records an upgrade_history row, and without the policy on the context that
// row can never say which intent caused the upgrade - the intentId column was
// NULL for every intent-triggered upgrade.
func withIntentID(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, intentIDKey{}, id)
}

// IntentIDFromContext returns the policy id tagged on ctx, if any.
func IntentIDFromContext(ctx context.Context) (int64, bool) {
	v, ok := ctx.Value(intentIDKey{}).(int64)
	return v, ok
}

// terminalCtx detaches final bookkeeping from the caller's lifetime. An
// execution that ends because the requesting client went away still has to
// write its totals and release its locks, or the row reads as still running.
func terminalCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

// ContainerResult is one per-container outcome (Node's containerResults entry).
type ContainerResult struct {
	ContainerID   string
	ContainerName string
	ImageName     string
	Status        string // upgraded | failed | skipped | dry_run
	OldImage      *string
	NewImage      *string
	ErrorMessage  *string
	DurationMs    *int64
	// BookkeepingErr records a failed intent_execution_containers write. The
	// upgrade itself may have succeeded; what is lost is the per-container
	// detail row, so the execution's detail list silently disagrees with its
	// own totals. Surfaced on the execution rather than dropped.
	BookkeepingErr *string
}

// Summary is the execution result returned to callers (Node's executeIntent result).
type Summary struct {
	ExecutionID        int64
	IntentName         string
	TriggerType        string
	Status             string
	ContainersMatched  int
	ContainersUpgraded int
	ContainersFailed   int
	ContainersSkipped  int
	DurationMs         int64
	Containers         []ContainerResult
}

// ExecOptions mirrors executeIntent's options. ExecutionID allows the manual
// trigger path to pre-create the 'pending' row (client needs the id
// synchronously) and have the executor adopt it.
type ExecOptions struct {
	TriggerType string
	TriggerTime *time.Time
	DryRun      *bool
	ExecutionID *int64
}

// Executor runs intents against the shared DB. Upgrade/Publish/Notify are
// injected so this package stays free of graph/hub dependencies.
type Executor struct {
	DB      *sql.DB
	Upgrade UpgradeFunc
	Publish func(ctx context.Context, userID, execID int64)
	Notify  func(ctx context.Context, userID int64, s Summary)
}

func (e *Executor) publish(ctx context.Context, userID, execID int64) {
	if e.Publish != nil {
		e.Publish(ctx, userID, execID)
	}
}

// ExecuteIntent matches containers and upgrades them, recording every step.
func (e *Executor) ExecuteIntent(ctx context.Context, intent *db.IntentRow, userID int64, opts ExecOptions) (*Summary, error) {
	triggerType := opts.TriggerType
	if triggerType == "" {
		triggerType = "manual"
	}
	isDryRun := intent.DryRun == 1
	if opts.DryRun != nil {
		isDryRun = *opts.DryRun
	}
	start := time.Now()

	var execID int64
	if opts.ExecutionID != nil {
		execID = *opts.ExecutionID
	}

	failExec := func(err error) (*Summary, error) {
		if execID != 0 {
			done, cancelDone := terminalCtx(ctx)
			defer cancelDone()
			if uerr := db.MarkIntentExecutionFailed(done, e.DB, execID, err.Error()); uerr != nil {
				slog.Error("failed to update execution on error", "executionId", execID, "error", uerr)
			}
			e.publish(done, userID, execID)
		}
		slog.Error("intent execution failed", "intentId", intent.ID, "executionId", execID, "error", err)
		return nil, err
	}

	// Step 1: match containers (live runner + DB).
	var out *MatchOutcome
	var err error
	if !intent.AppPolicy.Valid {
		out, err = FindMatchingContainers(ctx, e.DB, intent, userID, true, false)
	}
	if err != nil {
		return failExec(err)
	}

	// Step 2: execution record ('running' unless the caller pre-created one).
	if execID == 0 {
		execID, err = db.CreateIntentExecutionStatus(ctx, e.DB, intent.ID, userID, triggerType, "running")
		if err != nil {
			return failExec(err)
		}
		e.publish(ctx, userID, execID)
	} else {
		// Adopted execution: the caller created it as 'pending'. Move it to
		// 'running' now, otherwise it reads as queued for the whole run and a
		// client polling for status cannot tell waiting from working.
		if err := db.MarkIntentExecutionRunning(ctx, e.DB, execID); err != nil {
			slog.Warn("could not mark adopted intent execution running",
				"executionId", execID, "intentId", intent.ID, "error", err.Error())
		} else {
			e.publish(ctx, userID, execID)
		}
	}

	if intent.AppPolicy.Valid {
		summary, err := e.executeApps(ctx, intent, userID, execID, triggerType, isDryRun, opts, start)
		if err != nil {
			return failExec(err)
		}
		return summary, nil
	}
	// No matches — complete immediately.
	if len(out.Matched) == 0 {
		if err := db.UpdateIntentExecution(ctx, e.DB, execID, "completed", 0, 0, 0, 0, nil); err != nil {
			return failExec(err)
		}
		e.publish(ctx, userID, execID)
		e.updateLastEvaluated(ctx, intent, userID, execID, opts.TriggerTime)
		return &Summary{ExecutionID: execID, IntentName: intent.Name, TriggerType: triggerType,
			Status: "completed", DurationMs: time.Since(start).Milliseconds()}, nil
	}

	// Dry run — record matches, upgrade nothing.
	if isDryRun {
		results := make([]ContainerResult, 0, len(out.Matched))
		var bookkeepingErr error
		for i := range out.Matched {
			c := out.Matched[i]
			oldImg := c.ImageName.String
			if err := db.InsertIntentExecutionContainer(ctx, e.DB, db.IntentExecContainerInsert{
				ExecutionID:      execID,
				ContainerID:      c.ContainerID,
				ContainerName:    c.ContainerName,
				ImageName:        c.ImageName.String,
				SourceInstanceID: nullInt64Ptr(c.SourceInstanceID),
				RunnerID:         nullInt64Ptr(c.RunnerID),
				Status:           "dry_run",
				OldImage:         &oldImg,
			}); err != nil {
				// The per-container rows ARE the dry-run report: nothing else
				// carries which containers matched. Dropping the error made a
				// failed write look like "no containers matched". Record the
				// first failure and surface it on the execution row.
				slog.Error("failed to record dry-run match",
					"executionId", execID, "containerId", c.ContainerID, "error", err)
				if bookkeepingErr == nil {
					bookkeepingErr = err
				}
			}
			results = append(results, ContainerResult{
				ContainerID: c.ContainerID, ContainerName: c.ContainerName,
				ImageName: c.ImageName.String, Status: "dry_run", OldImage: &oldImg,
			})
		}
		matched := len(out.Matched)
		var bookkeepingMsg *string
		if bookkeepingErr != nil {
			msg := "completed, but some container results could not be recorded: " + bookkeepingErr.Error()
			bookkeepingMsg = &msg
		}
		if err := db.UpdateIntentExecution(ctx, e.DB, execID, "completed", matched, 0, 0, matched, bookkeepingMsg); err != nil {
			return failExec(err)
		}
		e.publish(ctx, userID, execID)
		e.updateLastEvaluated(ctx, intent, userID, execID, opts.TriggerTime)
		return &Summary{
			ExecutionID: execID, IntentName: intent.Name, TriggerType: triggerType,
			Status:            "completed",
			ContainersMatched: matched, ContainersSkipped: matched,
			DurationMs: time.Since(start).Milliseconds(), Containers: results,
		}, nil
	}

	// Step 4: stack-aware concurrency — sequential within a stack, parallel
	// across stacks (standalone containers each get their own group), with
	// the intent's max_concurrent capping how many groups run at once and
	// sequential_delay_sec pacing upgrades within a group. (Node stored both
	// columns but never enforced them; the contract says they should apply.)
	type group struct {
		containers []db.ContainerRow
		results    []ContainerResult
		err        error
	}
	groups := make([]*group, 0)
	index := make(map[string]*group)
	standalone := 0
	for i := range out.Matched {
		c := out.Matched[i]
		// Stack names are only unique WITHIN a source: identically named
		// stacks on different runners are different stacks and must not be
		// serialized against each other (or share a sequential delay).
		key := c.StackName.String
		if key == "" {
			key = fmt.Sprintf("__standalone_%d", standalone)
			standalone++
		} else if c.RunnerID.Valid {
			key = fmt.Sprintf("runner:%d|%s", c.RunnerID.Int64, key)
		} else if c.SourceInstanceID.Valid {
			key = fmt.Sprintf("instance:%d|%s", c.SourceInstanceID.Int64, key)
		}
		g, ok := index[key]
		if !ok {
			g = &group{}
			index[key] = g
			groups = append(groups, g)
		}
		g.containers = append(g.containers, c)
	}

	slog.Info("intent executor: grouped containers by stack",
		"intentId", intent.ID, "totalContainers", len(out.Matched), "stackGroups", len(groups))

	maxConcurrent := intent.MaxConcurrent
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	seqDelay := time.Duration(intent.SequentialDelaySec) * time.Second
	if seqDelay < 0 {
		seqDelay = 0
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, maxConcurrent)
	for _, g := range groups {
		// Take the slot BEFORE spawning: starting one goroutine per group and
		// then blocking on the semaphore creates every group's worker up front,
		// which defeats the point of max_concurrent on a large fleet.
		sem <- struct{}{}
		wg.Add(1)
		go func(g *group) {
			defer wg.Done()
			defer func() { <-sem }()
			for i := range g.containers {
				res, err := e.upgradeContainer(ctx, &g.containers[i], userID, execID, intent.ID)
				if err != nil {
					g.err = err
					return
				}
				g.results = append(g.results, res)
				if seqDelay > 0 && i < len(g.containers)-1 {
					select {
					case <-time.After(seqDelay):
					case <-ctx.Done():
						g.err = ctx.Err()
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()

	// A group that errored must not erase what the other groups achieved. The
	// old early return discarded every ContainerResult and left the totals at
	// zero, so a partially applied policy read as "nothing happened" - and the
	// execution row was rewritten as a bare failure.
	var groupErr error
	for _, g := range groups {
		if g.err != nil && groupErr == nil {
			groupErr = g.err
		}
	}

	var results []ContainerResult
	upgraded, failed, skipped := 0, 0, 0
	var bookkeepingErrs []string
	for _, g := range groups {
		for _, res := range g.results {
			results = append(results, res)
			if res.BookkeepingErr != nil {
				bookkeepingErrs = append(bookkeepingErrs, res.ContainerName+": "+*res.BookkeepingErr)
			}
			switch res.Status {
			case "upgraded":
				upgraded++
			case "skipped":
				skipped++
			default:
				failed++
			}
		}
	}

	// Step 5: final totals.
	finalStatus := "completed"
	if failed != 0 || groupErr != nil {
		if upgraded == 0 {
			finalStatus = "failed"
		} else {
			finalStatus = "partial"
		}
	}
	matched := len(out.Matched)
	var execErrMsg *string
	{
		var notes []string
		if groupErr != nil {
			notes = append(notes, groupErr.Error())
		}
		// The totals above count containers whose detail rows were never
		// written, so the execution's container list is shorter than its own
		// numbers. Say so instead of leaving the two to disagree quietly.
		if len(bookkeepingErrs) > 0 {
			notes = append(notes, fmt.Sprintf("%d container result(s) could not be recorded: %s",
				len(bookkeepingErrs), strings.Join(bookkeepingErrs, "; ")))
		}
		if len(notes) > 0 {
			msg := strings.Join(notes, " | ")
			execErrMsg = &msg
		}
	}
	// Terminal bookkeeping runs detached from the caller: a client that
	// disconnects mid-run must not leave the execution stuck in 'running'
	// with no totals, which is what an aborted context used to cause.
	done, cancelDone := terminalCtx(ctx)
	defer cancelDone()
	if err := db.UpdateIntentExecution(done, e.DB, execID, finalStatus, matched, upgraded, failed, skipped, execErrMsg); err != nil {
		return failExec(err)
	}
	e.publish(done, userID, execID)
	e.updateLastEvaluated(done, intent, userID, execID, opts.TriggerTime)

	slog.Info("intent execution complete",
		"intentId", intent.ID, "intentName", intent.Name, "executionId", execID,
		"status", finalStatus, "matched", matched, "upgraded", upgraded,
		"failed", failed, "skipped", skipped)

	summary := &Summary{
		ExecutionID: execID, IntentName: intent.Name, TriggerType: triggerType,
		Status:            finalStatus,
		ContainersMatched: matched, ContainersUpgraded: upgraded,
		ContainersFailed: failed, ContainersSkipped: skipped,
		DurationMs: time.Since(start).Milliseconds(), Containers: results,
	}

	// Discord notification for real executions only (best-effort).
	if !isDryRun && e.Notify != nil {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					slog.Error("panic in intent notification", "recover", rec)
				}
			}()
			e.Notify(ctx, userID, *summary)
		}()
	}
	return summary, nil
}

// upgradeContainer locks, upgrades, and records one container. Only lock
// acquisition errors abort the execution (Node parity); upgrade and record
// errors are captured per-container.
func (e *Executor) upgradeContainer(ctx context.Context, c *db.ContainerRow, userID, execID, intentID int64) (ContainerResult, error) {
	startTime := time.Now()
	lockKey := containerLockKey(c)
	displayOwner := fmt.Sprintf("intent:%d", intentID)
	token := displayOwner + ":" + randHexToken()

	acquired, err := db.AcquireUpgradeLock(ctx, e.DB, lockKey, token)
	if err != nil {
		return ContainerResult{}, err
	}
	if !acquired {
		owner := "unknown"
		if o, found, oerr := db.GetActiveUpgradeLockOwner(ctx, e.DB, lockKey); oerr == nil && found {
			owner = displayLockOwner(o)
		}
		slog.Info("container upgrade skipped — already locked",
			"containerId", c.ContainerID, "containerName", c.ContainerName,
			"lockedBy", owner, "intentId", intentID)

		msg := fmt.Sprintf("Upgrade already in progress (locked by %s)", owner)
		recErr := e.recordContainer(ctx, execID, c, db.IntentExecContainerInsert{
			Status:       "skipped",
			OldImage:     strPtr(c.ImageName.String),
			ErrorMessage: &msg,
		})
		return ContainerResult{
			ContainerID: c.ContainerID, ContainerName: c.ContainerName,
			ImageName: c.ImageName.String, Status: "skipped", ErrorMessage: &msg,
			BookkeepingErr: recordErrNote(recErr),
		}, nil
	}

	// Heartbeat: extend the lease every 60s while the upgrade runs (Node's
	// upgradeLockManager heartbeat).
	stopHeartbeat := make(chan struct{})
	defer close(stopHeartbeat)
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-ticker.C:
				if err := db.RefreshUpgradeLock(ctx, e.DB, lockKey, token); err != nil {
					slog.Debug("upgrade lock heartbeat failed", "lockKey", lockKey, "error", err)
				}
			}
		}
	}()
	defer func() {
		// Detached: a cancelled run still has to give the lock back, or the
		// container stays locked out of every later upgrade until the TTL.
		done, cancelRelease := terminalCtx(ctx)
		defer cancelRelease()
		if err := db.ReleaseUpgradeLock(done, e.DB, lockKey, token); err != nil {
			slog.Warn("upgrade lock release failed", "lockKey", lockKey, "error", err)
		}
	}()

	var rr *db.RunnerRow
	if c.RunnerID.Valid {
		rr, err = db.GetRunnerByID(ctx, e.DB, c.RunnerID.Int64, userID)
		if err != nil {
			rr = nil
		}
	}
	if rr == nil || strings.TrimSpace(rr.URL) == "" {
		msg := "Runner not found for container"
		duration := time.Since(startTime).Milliseconds()
		recErr := e.recordContainer(ctx, execID, c, db.IntentExecContainerInsert{
			Status:       "failed",
			OldImage:     strPtr(c.ImageName.String),
			ErrorMessage: &msg,
			DurationMs:   &duration,
		})
		return ContainerResult{
			ContainerID: c.ContainerID, ContainerName: c.ContainerName,
			ImageName: c.ImageName.String, Status: "failed", ErrorMessage: &msg, DurationMs: &duration,
			BookkeepingErr: recordErrNote(recErr),
		}, nil
	}

	upgradeCtx, cancel := context.WithTimeout(withIntentID(ctx, intentID), 15*time.Minute)
	defer cancel()
	if err := e.Upgrade(upgradeCtx, userID, c, rr, c.ImageName.String); err != nil {
		duration := time.Since(startTime).Milliseconds()
		slog.Error("container upgrade failed during intent execution",
			"containerId", c.ContainerID, "containerName", c.ContainerName, "error", err)
		errMsg := err.Error()
		recErr := e.recordContainer(ctx, execID, c, db.IntentExecContainerInsert{
			Status:       "failed",
			OldImage:     strPtr(c.ImageName.String),
			ErrorMessage: &errMsg,
			DurationMs:   &duration,
		})
		return ContainerResult{
			ContainerID: c.ContainerID, ContainerName: c.ContainerName,
			ImageName: c.ImageName.String, Status: "failed", ErrorMessage: strPtr(err.Error()), DurationMs: &duration,
			BookkeepingErr: recordErrNote(recErr),
		}, nil
	}

	duration := time.Since(startTime).Milliseconds()
	oldImg := c.ImageName.String
	newImg := c.ImageName.String
	oldDigest := c.CurrentDigest.String
	// Node records newDigest as null: the upgrade response doesn't carry it.
	recErr := e.recordContainer(ctx, execID, c, db.IntentExecContainerInsert{
		Status:     "upgraded",
		OldImage:   &oldImg,
		NewImage:   &newImg,
		OldDigest:  strPtr(oldDigest),
		DurationMs: &duration,
	})
	return ContainerResult{
		ContainerID: c.ContainerID, ContainerName: c.ContainerName,
		ImageName: c.ImageName.String, Status: "upgraded", OldImage: &oldImg, NewImage: &newImg, DurationMs: &duration,
		BookkeepingErr: recordErrNote(recErr),
	}, nil
}

// recordContainer fills the identity fields and writes the result row. The
// write is detached from the caller's context: a cancelled or timed-out
// execution still has to leave its per-container audit rows behind, or the
// execution's detail list silently disagrees with its own totals.
func (e *Executor) recordContainer(ctx context.Context, execID int64, c *db.ContainerRow, in db.IntentExecContainerInsert) error {
	in.ExecutionID = execID
	in.ContainerID = c.ContainerID
	in.ContainerName = c.ContainerName
	in.ImageName = c.ImageName.String
	in.SourceInstanceID = nullInt64Ptr(c.SourceInstanceID)
	in.RunnerID = nullInt64Ptr(c.RunnerID)
	done, cancel := terminalCtx(ctx)
	defer cancel()
	return db.InsertIntentExecutionContainer(done, e.DB, in)
}

// recordErrNote turns a failed bookkeeping write into a message that can ride
// along on the container result, so it reaches the execution row instead of
// being dropped.
func recordErrNote(err error) *string {
	if err == nil {
		return nil
	}
	slog.Error("failed to record intent execution container", "error", err)
	msg := "detail row not saved: " + err.Error()
	return &msg
}

// updateLastEvaluated anchors last_evaluated_at to the cron trigger point
// (never wall-clock for scheduled runs) and records the execution id.
func (e *Executor) updateLastEvaluated(ctx context.Context, intent *db.IntentRow, userID, execID int64, triggerTime *time.Time) {
	evaluatedAt := time.Now().UTC().Format(isoMillis)
	if triggerTime != nil {
		evaluatedAt = triggerTime.UTC().Format(isoMillis)
	}
	if err := db.SetIntentLastEvaluatedAt(ctx, e.DB, intent.ID, userID, evaluatedAt, execID); err != nil {
		slog.Error("failed to update intent lastEvaluatedAt", "intentId", intent.ID, "error", err)
	}
}

// containerLockKey mirrors upgradeLockManager._key's typed prefixes.
// containerLockKey is the cross-process upgrade guard for a container. It must
// match what the GraphQL upgrade pipeline uses, so it is name-scoped: the
// upgrade recreates the container under the same name with a new Docker id.
func containerLockKey(c *db.ContainerRow) string {
	return db.UpgradeLockKeyForContainer(c)
}

// randHexToken builds the unique half of a lock token (Node uses a UUID).
func randHexToken() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// displayLockOwner strips the random token suffix so skip reasons show the
// human-readable owner ("intent:42") like Node's local lock map does.
func displayLockOwner(token string) string {
	if i := strings.LastIndex(token, ":"); i > 0 && len(token)-i-1 == 16 {
		if _, err := hex.DecodeString(token[i+1:]); err == nil {
			return token[:i]
		}
	}
	return token
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
