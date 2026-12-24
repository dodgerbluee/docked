package graph

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dockedapp/backend/graph/model"
	"github.com/dockedapp/backend/internal/auth"
	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/imagesync"
)

// jsLen returns the length of s in UTF-16 code units, which is exactly what
// JavaScript's String.length counts. Validation rules ported from Node must
// measure the same thing, or astral-plane characters (emoji) diverge: four
// emoji are 8 UTF-16 units but only 4 runes.
func jsLen(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// readFromOffset returns the bytes of a file after the given offset and the
// file's current size. When the file is smaller than the offset (rotation),
// it returns empty content and the new size.
func readFromOffset(path string, offset int64) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if offset >= st.Size() {
		return "", st.Size(), nil
	}
	buf := make([]byte, st.Size()-offset)
	if _, err := f.ReadAt(buf, offset); err != nil && err != io.EOF {
		return "", 0, err
	}
	return string(buf), st.Size(), nil
}

// tailFileLines returns the last maxLines lines of a file (reading backwards
// in chunks so huge log files are not loaded whole) plus the file size.
func tailFileLines(path string, maxLines int) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	size := st.Size()
	const chunkSize = 64 * 1024
	var buf []byte
	pos := size
	for pos > 0 && strings.Count(string(buf), "\n") <= maxLines {
		n := int64(chunkSize)
		if n > pos {
			n = pos
		}
		pos -= n
		chunk := make([]byte, n)
		if _, err := f.ReadAt(chunk, pos); err != nil && err != io.EOF {
			return "", 0, err
		}
		buf = append(chunk, buf...)
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n"), size, nil
}

// forwardSubscription copies hub events into the output channel. It
// terminates (and runs cleanup) when the subscription context is cancelled,
// so hub subscribers are released on disconnect. The optional revalidate
// hook runs on a timer: when it fails (token expired/revoked, user gone)
// the stream is terminated, so a dead session cannot keep streaming events
// on a long-lived websocket.
func forwardSubscription[T any](ctx context.Context, in <-chan T, cleanup func(), revalidate func() error) <-chan *T {
	out := make(chan *T, 1)
	go func() {
		defer close(out)
		defer cleanup()
		var ticker *time.Ticker
		if revalidate != nil {
			ticker = time.NewTicker(subscriptionRevalidateInterval)
			defer ticker.Stop()
		}
		var tick <-chan time.Time
		if ticker != nil {
			tick = ticker.C
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick:
				if err := revalidate(); err != nil {
					return
				}
			case v := <-in:
				val := v
				select {
				case out <- &val:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}

// PublishBatchRun re-reads a batch run and fans it out to batchJobProgress
// subscribers (best-effort). Exported so the sync service can report the runs
// it owns: the docker-hub-pull, tracked-apps-check and app-version-scan jobs
// are driven by imagesync and by the cron scheduler, not by a mutation, so
// without this the client's batchJobProgress handler for those job types
// never fires.
func PublishBatchRun(ctx context.Context, r *Resolver, uid, batchID int64) {
	if r == nil || r.Hub == nil {
		return
	}
	run, err := db.GetBatchRunByID(ctx, r.DB, batchID, uid)
	if err != nil || run == nil {
		return
	}
	m := batchRunToModel(run)
	r.Hub.PublishBatchJob(uid, *m)
	// operationProgress shares this call site because every batch job IS an
	// operation (the mutation returns one). Without this publish, the
	// subscription never delivered anything at all: a client that opened it
	// hung until its transport idle-timeout instead of learning the job ended.
	r.Hub.PublishOperation(uid, *operationFromBatchRun(m))
}

func (r *mutationResolver) publishBatchRun(ctx context.Context, uid, batchID int64) {
	PublishBatchRun(ctx, r.Resolver, uid, batchID)
}

// finishBatchRun writes a batch run's terminal state and publishes it. The
// write is detached from the caller: the usual reasons a fire-and-forget job
// reaches this point on a dead context are a client disconnect or a shutdown
// cancel, and losing the terminal write would leave the row showing "running"
// forever to every poller and subscriber. The completion error is logged and
// returned so the caller can stop reporting a clean finish.
func (r *mutationResolver) finishBatchRun(ctx context.Context, uid, batchID int64, status string, checked, updated int, msg *string) error {
	done, cancel := detachedCtx(ctx, 15*time.Second)
	defer cancel()
	err := db.CompleteBatchRun(done, r.DB, batchID, status, checked, updated, msg)
	if err != nil {
		slog.Error("failed to record batch run outcome", "batchId", batchID, "status", status, "error", err)
	}
	r.publishBatchRun(done, uid, batchID)
	return err
}

// operationFromBatchRun projects a batch run onto the Operation shape the
// operationProgress subscription carries.
func operationFromBatchRun(b *model.BatchRun) *model.Operation {
	op := &model.Operation{
		ID:          "batch-" + b.ID,
		Type:        operationTypeForJob(string(b.JobType)),
		QueuedAt:    b.QueuedAt,
		StartedAt:   b.StartedAt,
		CompletedAt: b.CompletedAt,
		Message:     b.ErrorMessage,
	}
	// BatchRunStatus and OperationStatus share the same five members, so the
	// projection is 1:1. Collapsing everything that is not "running" into
	// COMPLETED made a failed or cancelled job read as a success over the
	// subscription while the same run polled through the query API reported
	// FAILED, so the two views of one job disagreed.
	switch b.Status {
	case model.BatchRunStatusRunning:
		op.Status = model.OperationStatusRunning
	case model.BatchRunStatusPending:
		op.Status = model.OperationStatusPending
	case model.BatchRunStatusFailed:
		op.Status = model.OperationStatusFailed
	case model.BatchRunStatusCancelled:
		op.Status = model.OperationStatusCancelled
	default:
		op.Status = model.OperationStatusCompleted
	}
	return op
}

// publishIntentExecution re-reads an execution row and fans it out to
// intentExecutionProgress subscribers (best-effort).
func (r *mutationResolver) publishIntentExecution(ctx context.Context, uid, execID int64) {
	if r.Hub == nil {
		return
	}
	row, err := db.GetIntentExecutionByID(ctx, r.DB, execID, uid)
	if err != nil || row == nil {
		return
	}
	r.Hub.PublishIntentExecution(uid, *intentExecutionToModel(*row))
}

// publishUpgradePhase emits an UpgradeProgressEvent for Go-initiated
// upgrades (best-effort).
func (r *mutationResolver) publishUpgradePhase(uid int64, opID string, container *db.ContainerRow, phase model.UpgradePhase, message string) {
	if r.Hub == nil || container == nil {
		return
	}
	srcType, srcName := model.SourceTypeRunner, nullStrDefault(container.RunnerName)
	msg := message
	progress := 100
	r.Hub.PublishUpgradeProgress(uid, model.UpgradeProgressEvent{
		OperationID:       opID,
		DockerContainerID: container.ContainerID,
		ContainerName:     container.ContainerName,
		SourceType:        srcType,
		SourceName:        srcName,
		Phase:             phase,
		Message:           &msg,
		Progress:          &progress,
	})
}

func requireUser(ctx context.Context) (int64, error) {
	uid := auth.UserIDFromContext(ctx)
	if uid == 0 {
		return 0, fmt.Errorf("authentication required")
	}
	return uid, nil
}

func registrationCodesEqual(input, stored string) bool {
	normalize := func(s string) string {
		return strings.ToUpper(strings.ReplaceAll(s, "-", ""))
	}
	return normalize(input) == normalize(stored)
}

// parseIntCursor decodes a relay-style numeric cursor. Anything unparseable
// (garbage, negative, empty) collapses to 0: a negative offset would panic
// the slice expression rows[offset:end] in the paginated resolvers.
func parseIntCursor(after *string) int {
	if after == nil {
		return 0
	}
	n, err := strconv.Atoi(*after)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// containerTargetKey identifies a container for MATCHING a client-supplied
// target against a DB row. The client only knows Docker ids, so this stays
// id-based. Never use it for a lock: see upgradeLockKey.
func containerTargetKey(containerID string, runnerID *int64) string {
	if runnerID != nil {
		return "runner:" + strconv.FormatInt(*runnerID, 10) + ":" + containerID
	}
	return "unknown:" + containerID
}

// upgradeLockKey is the identity an upgrade lock is held against. See
// db.UpgradeLockKey: the name (not the Docker id) is what survives the
// recreate the upgrade pipeline performs.
func upgradeLockKey(runnerID *int64, name string) string {
	if runnerID != nil {
		return db.UpgradeLockKey(*runnerID, name)
	}
	return "unknown:name:" + strings.TrimPrefix(name, "/")
}

func claimIdempotency(ctx context.Context, database *sql.DB, userID int64, operationType string, key *string) error {
	claimed, err := db.ClaimIdempotencyKey(ctx, database, userID, operationType, key)
	if err != nil {
		return fmt.Errorf("claim idempotency key: %w", err)
	}
	if !claimed {
		return fmt.Errorf("duplicate idempotency key")
	}
	return nil
}

// detachedCtx keeps a bookkeeping write (lock release, history row, batch-run
// terminal state) alive when the operation that owns it is cancelled - either
// because the client disconnected, or because shutdown cancelled the background
// parent after the settle window expired. Dropping those writes leaves a lock
// held until its TTL or a run stuck in "running" forever. WithoutCancel also
// discards the parent's deadline, so the timeout replaces it.
func detachedCtx(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

// releaseIdempotency undoes a claim when the mutation fails before any work
// was recorded, so the client's retry with the same key is not stranded as a
// "duplicate" for 24 hours. Best-effort: a failed release only degrades back
// to the old stranding behavior.
//
// The release is detached from the caller's context. The most likely reason
// the initial work creation failed is that the client disconnected, which
// leaves ctx already done - so releasing on it would fail too and the claim
// would be stranded for a full day with no operation behind it.
func releaseIdempotency(ctx context.Context, database *sql.DB, userID int64, operationType string, key *string) {
	if key == nil || *key == "" {
		return
	}
	done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := db.ReleaseIdempotencyKey(done, database, userID, operationType, *key); err != nil {
		slog.Warn("failed to release idempotency claim", "userId", userID, "op", operationType, "error", err)
	}
}

// requireAdmin returns the caller's user id only if that user is an INSTANCE
// administrator (instance_admin=1). This deliberately matches the Node backend,
// which gates privileged endpoints on req.user.instanceAdmin (see
// server/controllers/authController.js) and assigns the "Administrator" ROLE to
// every user it creates. Role alone is therefore NOT a privilege signal here:
// only instance_admin=1 is.
func requireAdmin(ctx context.Context, database *sql.DB) (int64, error) {
	uid := auth.UserIDFromContext(ctx)
	if uid == 0 {
		return 0, fmt.Errorf("authentication required")
	}
	u, err := db.GetUserByID(ctx, database, uid)
	if err != nil {
		return 0, err
	}
	if u == nil {
		return 0, fmt.Errorf("authentication required")
	}
	if u.InstanceAdmin != 1 {
		return 0, fmt.Errorf("insufficient privileges: instance administrator required")
	}
	return uid, nil
}

// defaultBlockedPatterns is the fallback container blocklist shipped with the
// app (mirrors server/constants/blocklistDefaults.js).
var defaultBlockedPatterns = []string{"portainer", "docked", "nginx-proxy-manager"}

// enumConst normalizes a raw DB enum-ish string (e.g. "docker-hub-pull",
// "Administrator", "dry_run") into the GraphQL enum's UPPER_SNAKE form so the
// value is always a valid member of its enum.
func enumConst(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "_", " ", "_").Replace(s))
}

// dbEnumValue is the inverse of enumConst: it maps a GraphQL enum member
// (UPPER_SNAKE) back to the lowercase/hyphenated form the Node backend and the
// shared SQLite DB use ("DOCKER_HUB_PULL" -> "docker-hub-pull",
// "SCHEDULED" -> "scheduled", "APIKEY" -> "apikey"). Writing the raw enum
// member would persist values Node's consumers never match — e.g.
// intentEvaluator.js filters on schedule_type === "scheduled", so a stored
// "SCHEDULED" intent is silently skipped by the scheduler.
func dbEnumValue(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "_", "-"))
}

// batchRunToOperation projects a persisted batch_runs row onto the ephemeral
// Operation type so operation(id) can report progress for batch jobs, which
// are the only operations with a backing table.
func batchRunToOperation(run *db.BatchRunRow) *model.Operation {
	op := &model.Operation{
		ID:       "batch-" + strconv.FormatInt(run.ID, 10),
		Type:     operationTypeForJob(run.JobType),
		Status:   model.OperationStatus(enumConst(run.Status)),
		QueuedAt: parseTime(run.StartedAt),
	}
	if st := parseTime(run.StartedAt); !st.IsZero() {
		op.StartedAt = &st
	}
	if run.CompletedAt.Valid {
		if ct := parseTime(run.CompletedAt.String); !ct.IsZero() {
			op.CompletedAt = &ct
		}
	}
	if run.ErrorMessage.Valid {
		op.Message = strPtr(run.ErrorMessage.String)
	}
	return op
}

// operationTypeForJob maps a persisted batch_runs.job_type onto the
// OperationType enum. Every run used to project as BATCH_UPGRADE, so a client
// polling a registry pull was told, in so many words, that containers were
// being upgraded.
func operationTypeForJob(jobType string) model.OperationType {
	switch jobType {
	case "upgrade-containers":
		return model.OperationTypeBatchUpgrade
	case "docker-hub-pull":
		return model.OperationTypePullContainers
	default:
		// tracked-apps-check, app-version-scan and any job type added later.
		return model.OperationTypeBatchJob
	}
}
func userRowToModel(u *db.UserRow) *model.User {
	if u == nil {
		return nil
	}
	m := &model.User{
		ID:              strconv.FormatInt(u.ID, 10),
		Username:        u.Username,
		Role:            model.Role(enumConst(u.Role)),
		PasswordChanged: u.PasswordChanged == 1,
		InstanceAdmin:   u.InstanceAdmin == 1,
		Email:           nullStrPtr(u.Email),
		LastLogin:       nullTimePtr(u.LastLogin),
		CreatedAt:       parseTime(u.CreatedAt),
		UpdatedAt:       parseTime(u.UpdatedAt),
	}
	// Match Node's avatar semantics: the current avatar is the file
	// DATA_DIR/avatars/<uid>/avatar.jpg, served at /api/avatars.
	if avatarExists(u.ID) {
		m.AvatarURL = strPtr("/api/avatars")
	}
	return m
}

// avatarExists reports whether the user's current avatar file is present,
// using the same on-disk layout the Node server writes.
func avatarExists(userID int64) bool {
	path := fmt.Sprintf("%s/avatars/%d/avatar.jpg", getDataDir(), userID)
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// parseIDPtr converts an optional GraphQL ID string to an int64 pointer.
// Empty or invalid IDs yield nil (no constraint).
func parseIDPtr(s *string) *int64 {
	if s == nil || *s == "" {
		return nil
	}
	v, err := strconv.ParseInt(*s, 10, 64)
	if err != nil {
		return nil
	}
	return &v
}

// filterContainerRows applies ContainerFilterInput semantics in memory:
// search/imageName are case-insensitive substrings, state/stackName are
// case-insensitive exact matches, hasUpdate uses the same computed check as
// the imageInfo field, and the ID filters are exact.
func filterContainerRows(rows []db.ContainerRow, f *model.ContainerFilterInput) []db.ContainerRow {
	if f == nil {
		return rows
	}
	var out []db.ContainerRow
	for _, row := range rows {
		if f.Search != nil && *f.Search != "" {
			q := strings.ToLower(*f.Search)
			if !strings.Contains(strings.ToLower(row.ContainerName), q) &&
				!strings.Contains(strings.ToLower(nullStrDefault(row.ImageName)), q) {
				continue
			}
		}
		if f.State != nil && !strings.EqualFold(nullStrDefault(row.State), dbEnumValue(string(*f.State))) {
			continue
		}
		if f.StackName != nil && *f.StackName != "" && !strings.EqualFold(nullStrDefault(row.StackName), *f.StackName) {
			continue
		}
		if f.ImageName != nil && *f.ImageName != "" &&
			!strings.Contains(strings.ToLower(nullStrDefault(row.ImageName)), strings.ToLower(*f.ImageName)) {
			continue
		}
		if f.HasUpdate != nil && db.ContainerHasUpdate(row) != *f.HasUpdate {
			continue
		}
		if f.RunnerID != nil {
			want := parseIDPtr(f.RunnerID)
			if want == nil || row.RunnerID.Int64 != *want || !row.RunnerID.Valid {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}

// intentExecutionToModel converts an intent execution row to its GraphQL model.
func intentJSON(value sql.NullString) model.JSON {
	if !value.Valid {
		return nil
	}
	var out model.JSON
	if err := json.Unmarshal([]byte(value.String), &out); err != nil || out == nil {
		return model.JSON{"invalid": true}
	}
	return out
}

func intentExecutionToModel(row db.IntentExecutionRow) *model.IntentExecution {
	m := &model.IntentExecution{
		AppReport:          intentJSON(row.AppReport),
		ID:                 strconv.FormatInt(row.ID, 10),
		IntentID:           strconv.FormatInt(row.IntentID, 10),
		Status:             model.IntentExecutionStatus(enumConst(row.Status)),
		TriggerType:        model.IntentTriggerType(enumConst(row.TriggerType)),
		ContainersMatched:  row.ContainersMatched,
		ContainersUpgraded: row.ContainersUpgraded,
		ContainersFailed:   row.ContainersFailed,
		ContainersSkipped:  row.ContainersSkipped,
		ErrorMessage:       nullStrPtr(row.ErrorMessage),
		QueuedAt:           parseTime(row.StartedAt),
		StartedAt:          nullTimePtr(sql.NullString{String: row.StartedAt, Valid: row.StartedAt != ""}),
		CompletedAt:        nullTimePtr(row.CompletedAt),
		DurationMs:         nullInt64Ptr(row.DurationMs),
	}
	// The intent relation is loaded by its field resolver: the denormalized
	// name on the execution row cannot answer the rest of the Intent type, so
	// projecting a partial Intent here would answer its non-null fields with
	// zero values.
	return m
}

// recordIntentExecContainer writes a per-container result row for an intent
// execution, mirroring Node's addIntentExecutionContainer calls.
func recordIntentExecContainer(ctx context.Context, database *sql.DB, execID int64,
	c *db.ContainerRow, status string, errMsg *string, durationMs *int64) {
	var siID, rID *int64
	if c.SourceInstanceID.Valid {
		siID = &c.SourceInstanceID.Int64
	}
	if c.RunnerID.Valid {
		rID = &c.RunnerID.Int64
	}
	if err := db.InsertIntentExecutionContainer(ctx, database, db.IntentExecContainerInsert{
		ExecutionID:      execID,
		ContainerID:      c.ContainerID,
		ContainerName:    c.ContainerName,
		ImageName:        nullStrDefault(c.ImageName),
		SourceInstanceID: siID,
		RunnerID:         rID,
		Status:           status,
		OldImage:         nullStrPtr(c.ImageName),
		ErrorMessage:     errMsg,
		DurationMs:       durationMs,
	}); err != nil {
		// Bookkeeping only: the container action itself has already happened, so
		// failing the mutation here would be worse than losing the row. Logged
		// because a silently missing row makes the execution report understate
		// what ran.
		slog.Error("could not record intent execution container row",
			"executionId", execID, "containerId", c.ContainerID, "status", status, "error", err)
	}
}
func runnerToModel(r *db.RunnerRow) *model.Runner {
	if r == nil {
		return nil
	}
	return &model.Runner{
		ID:                strconv.FormatInt(r.ID, 10),
		Name:              r.Name,
		URL:               r.URL,
		Type:              model.SourceTypeRunner,
		Enabled:           r.Enabled,
		Version:           nullStrPtr(r.Version),
		LatestVersion:     nullStrPtr(r.LatestVersion),
		VersionCheckedAt:  nullTimePtr(r.VersionCheckedAt),
		DockerEnabled:     r.DockerEnabled.Valid && r.DockerEnabled.Int64 == 1,
		LastHeartbeat:     nullTimePtr(r.LastSeen),
		HealthStatus:      nullStrPtr(r.DockerStatus),
		DockerStatusSince: nullTimePtr(r.DockerStatusSince),
		CreatedAt:         parseTime(r.CreatedAt),
		UpdatedAt:         parseTime(r.UpdatedAt),
		HasAPIKey:         r.APIKey != "",
	}
}

// resolveRepositoryTokenID turns the repositoryTokenId scalar on a tracked-app
// input into a stored id. The token must belong to the caller: the column is
// later used to authenticate private GitLab release checks, so accepting an
// arbitrary id would let one user borrow another's credential.
// Returns (id, clearRequested, error) - a nil id with clearRequested set means
// "drop the stored link", a nil id with clearRequested unset means "leave it".
func resolveRepositoryTokenID(ctx context.Context, database *sql.DB, userID int64, raw *string) (*int64, bool, error) {
	if raw == nil {
		return nil, false, nil
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil, true, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, false, fmt.Errorf("invalid repository token id")
	}
	tok, err := db.GetRepositoryTokenByID(ctx, database, userID, id)
	if err != nil {
		return nil, false, err
	}
	if tok == nil {
		return nil, false, fmt.Errorf("repository token not found")
	}
	return &id, false, nil
}

func trackedAppToModel(t *db.TrackedAppRow) *model.TrackedApp {
	if t == nil {
		return nil
	}
	// Node reuses the github_repo column to store GitLab project paths
	// (trackedAppService.js: "Reusing github_repo field for GitLab repos"),
	// so gitlab-sourced apps surface that value as gitlabRepo.
	var gitlabRepo *string
	if t.SourceType == "gitlab" {
		gitlabRepo = nullStrPtr(t.GithubRepo)
	}
	return &model.TrackedApp{
		ID:                        strconv.FormatInt(t.ID, 10),
		Name:                      t.Name,
		ImageName:                 nullStrPtr(t.ImageName),
		GithubRepo:                nullStrPtr(t.GithubRepo),
		GitlabRepo:                gitlabRepo,
		SourceType:                model.TrackedAppSourceType(enumConst(t.SourceType)),
		CurrentVersion:            nullStrPtr(t.CurrentVersion),
		CurrentDigest:             nullStrPtr(t.CurrentDigest),
		LatestVersion:             nullStrPtr(t.LatestVersion),
		LatestDigest:              nullStrPtr(t.LatestDigest),
		HasUpdate:                 t.HasUpdate == 1,
		CurrentVersionPublishDate: nullTimePtr(t.CurrentVersionPublishDate),
		LatestVersionPublishDate:  nullTimePtr(t.LatestVersionPublishDate),
		LastChecked:               nullTimePtr(t.LastChecked),
		CreatedAt:                 parseTime(t.CreatedAt),
		UpdatedAt:                 parseTime(t.UpdatedAt),
		RepositoryTokenID:         nullInt64StrPtr(t.RepositoryTokenID),
	}
}

// normalizeScheduleTimezone validates an IANA zone name (e.g. "Europe/Berlin")
// and returns the value to store. nil means "no timezone": the field was
// absent, or it was present but blank, which clears the column.
func normalizeScheduleTimezone(tz *string) (*string, error) {
	if tz == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*tz)
	if v == "" {
		return nil, nil
	}
	if _, err := time.LoadLocation(v); err != nil {
		return nil, fmt.Errorf("invalid scheduleTimezone %q: unknown timezone", v)
	}
	return &v, nil
}

func intentToModel(i *db.IntentRow) *model.Intent {
	if i == nil {
		return nil
	}
	return &model.Intent{
		AppPolicy:          intentJSON(i.AppPolicy),
		ID:                 strconv.FormatInt(i.ID, 10),
		Name:               i.Name,
		Description:        nullStrPtr(i.Description),
		Enabled:            i.Enabled == 1,
		MatchContainers:    db.UnmarshalStringArr(i.MatchContainers),
		MatchImages:        db.UnmarshalStringArr(i.MatchImages),
		MatchSources:       db.UnmarshalStringArr(i.MatchSources),
		MatchStacks:        db.UnmarshalStringArr(i.MatchStacks),
		MatchRegistries:    db.UnmarshalStringArr(i.MatchRegistries),
		ExcludeContainers:  db.UnmarshalStringArr(i.ExcludeContainers),
		ExcludeImages:      db.UnmarshalStringArr(i.ExcludeImages),
		ExcludeStacks:      db.UnmarshalStringArr(i.ExcludeStacks),
		ExcludeRegistries:  db.UnmarshalStringArr(i.ExcludeRegistries),
		ScheduleType:       model.IntentScheduleType(enumConst(i.ScheduleType)),
		ScheduleCron:       nullStrPtr(i.ScheduleCron),
		ScheduleTimezone:   nullStrPtr(i.ScheduleTimezone),
		MaxConcurrent:      i.MaxConcurrent,
		DryRun:             i.DryRun == 1,
		SequentialDelaySec: i.SequentialDelaySec,
		LastEvaluatedAt:    nullTimePtr(i.LastEvaluatedAt),
		CreatedAt:          parseTime(i.CreatedAt),
		UpdatedAt:          parseTime(i.UpdatedAt),
	}
}
func batchConfigToModel(b *db.BatchConfigRow) *model.BatchConfig {
	if b == nil {
		return nil
	}
	return &model.BatchConfig{
		ID:              strconv.FormatInt(b.ID, 10),
		JobType:         model.BatchJobType(enumConst(b.JobType)),
		Enabled:         b.Enabled == 1,
		IntervalMinutes: b.IntervalMinutes,
		CreatedAt:       parseTime(b.CreatedAt),
		UpdatedAt:       parseTime(b.UpdatedAt),
	}
}
func batchRunToModel(b *db.BatchRunRow) *model.BatchRun {
	if b == nil {
		return nil
	}
	return &model.BatchRun{
		ID:                strconv.FormatInt(b.ID, 10),
		Status:            model.BatchRunStatus(enumConst(b.Status)),
		JobType:           model.BatchJobType(enumConst(b.JobType)),
		QueuedAt:          parseTime(b.StartedAt),
		StartedAt:         nullTimePtr(sql.NullString{String: b.StartedAt, Valid: b.StartedAt != ""}),
		CompletedAt:       nullTimePtr(b.CompletedAt),
		DurationMs:        nullInt64Ptr(b.DurationMs),
		ContainersChecked: b.ContainersChecked,
		ContainersUpdated: b.ContainersUpdated,
		ErrorMessage:      nullStrPtr(b.ErrorMessage),
		Logs:              nullStrPtr(b.Logs),
		IsManual:          b.IsManual == 1,
	}
}
func upgradeRecordToModel(u *db.UpgradeHistoryRow) *model.UpgradeRecord {
	if u == nil {
		return nil
	}
	rec := &model.UpgradeRecord{
		ID:                strconv.FormatInt(u.ID, 10),
		DockerContainerID: u.ContainerID,
		ContainerName:     u.ContainerName,
		EndpointID:        nullStrPtr(u.EndpointID),
		SourceURL:         nullStrPtr(u.SourceURL),
		OldImage:          u.OldImage,
		NewImage:          u.NewImage,
		OldDigest:         nullStrPtr(u.OldDigest),
		NewDigest:         nullStrPtr(u.NewDigest),
		OldVersion:        nullStrPtr(u.OldVersion),
		NewVersion:        nullStrPtr(u.NewVersion),
		ImageRepo:         nullStrPtr(u.ImageRepo),
		Registry:          nullStrPtr(u.Registry),
		Namespace:         nullStrPtr(u.Namespace),
		Repository:        nullStrPtr(u.Repository),
		Status:            model.UpgradeStatus(enumConst(u.Status)),
		ErrorMessage:      nullStrPtr(u.ErrorMessage),
		UpgradeDurationMs: nullInt64ToIntPtr(u.UpgradeDuration),
		IntentID:          nullInt64StrPtr(u.IntentID),
		CreatedAt:         parseTime(u.CreatedAt),
	}
	if u.RunnerID.Valid {
		// Identity carrier only: the source field resolver loads the whole
		// runner. Type is set here so a row whose runner has since been
		// deleted still answers the non-null enum instead of the empty string.
		rec.Source = &model.Runner{
			ID:   strconv.FormatInt(u.RunnerID.Int64, 10),
			Name: nullStrDefault(u.RunnerName),
			Type: model.SourceTypeRunner,
		}
	}
	return rec
}
func discordWebhookToModel(d *db.DiscordWebhookRow) *model.DiscordWebhook {
	if d == nil {
		return nil
	}
	return &model.DiscordWebhook{
		ID:          strconv.FormatInt(d.ID, 10),
		MaskedURL:   maskURL(d.WebhookURL),
		ServerName:  nullStrPtr(d.ServerName),
		ChannelName: nullStrPtr(d.ChannelName),
		Enabled:     d.Enabled == 1,
		AvatarURL:   nullStrPtr(d.AvatarURL),
		GuildID:     nullStrPtr(d.GuildID),
		ChannelID:   nullStrPtr(d.ChannelID),
		CreatedAt:   parseTime(d.CreatedAt),
		UpdatedAt:   parseTime(d.UpdatedAt),
	}
}

// stackBucket accumulates containers of one stack group (same source + name).
type stackBucket struct {
	name  string
	items []*model.Container
}

// stackGroupKey keys stack groups by their source so identically named
// stacks on different runners/endpoints are not merged into one group with a
// single (wrong) source.
func stackGroupKey(row *db.ContainerRow) string {
	name := row.StackName.String
	switch {
	case row.RunnerID.Valid:
		return "r" + strconv.FormatInt(row.RunnerID.Int64, 10) + "|" + name
	case row.EndpointID.Valid:
		return "e" + strconv.FormatInt(row.EndpointID.Int64, 10) + "|" + name
	default:
		return name
	}
}

// updatedAtOrDefault prefers the row's updated_at and falls back to
// created_at for rows that were never updated (or synthetic live rows).
func updatedAtOrDefault(c *db.ContainerRow) sql.NullString {
	if c.UpdatedAt.Valid && c.UpdatedAt.String != "" {
		return c.UpdatedAt
	}
	return c.CreatedAt
}

func containerRowToModel(c *db.ContainerRow) *model.Container {
	if c == nil {
		return nil
	}
	state := model.ContainerStateUnknown
	if c.State.Valid {
		switch c.State.String {
		case "running":
			state = model.ContainerStateRunning
		case "exited":
			state = model.ContainerStateExited
		case "restarting":
			state = model.ContainerStateRestarting
		case "created":
			state = model.ContainerStateCreated
		case "paused":
			state = model.ContainerStatePaused
		case "dead":
			state = model.ContainerStateDead
		}
	}

	// Synthetic live runner rows carry no DB primary key (ID == 0); deriving a
	// stable key from the docker id keeps React keys and selection state from
	// colliding across every live container.
	id := strconv.FormatInt(c.ID, 10)
	if c.ID == 0 && c.ContainerID != "" {
		id = "live-" + c.ContainerID
	}

	out := &model.Container{
		ID:                id,
		DockerContainerID: c.ContainerID,
		Name:              c.ContainerName,
		ImageName:         nullStrDefault(c.ImageName),
		ImageRepo:         nullStrDefault(c.ImageRepo),
		Status:            nullStrPtr(c.Status),
		State:             state,
		StackName:         nullStrPtr(c.StackName),
		EndpointID:        nullInt64StrPtr(c.EndpointID),
		CurrentDigest:     nullStrPtr(c.CurrentDigest),
		UsesNetworkMode:   c.UsesNetworkMode,
		ProvidesNetwork:   c.ProvidesNetwork,
		LastSeen:          parseTime(nullStrDefault(c.LastSeen)),
		CreatedAt:         parseTime(nullStrDefault(c.CreatedAt)),
		UpdatedAt:         parseTime(nullStrDefault(updatedAtOrDefault(c))),
		Source:            containerSourceFromRow(c),
		ImageInfo:         imageInfoFromRow(c),
	}
	if c.ImageCreatedDate.Valid {
		t := parseTime(c.ImageCreatedDate.String)
		if !t.IsZero() {
			out.ImageCreatedDate = &t
		}
	}
	return out
}

// registryFromName maps a persisted registry host (deployed_images.registry)
// onto the GraphQL Registry enum.
func registryFromName(name string) model.Registry {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ghcr.io":
		return model.RegistryGhcr
	case "quay.io":
		return model.RegistryQuay
	case "gcr.io":
		return model.RegistryGcr
	case "registry.gitlab.com":
		return model.RegistryGitlab
	case "", "docker.io", "index.docker.io":
		return model.RegistryDockerHub
	default:
		return model.RegistryOther
	}
}

func imageInfoFromRow(c *db.ContainerRow) *model.ImageVersionInfo {
	// Only return imageInfo if we have registry_image_versions data
	if !c.LatestTag.Valid && !c.Provider.Valid && !c.ImageTag.Valid {
		return nil
	}
	repo := nullStrDefault(c.ImageRepo)
	registry := model.RegistryDockerHub
	if c.Provider.Valid {
		switch strings.ToLower(c.Provider.String) {
		case "ghcr":
			registry = model.RegistryGhcr
		case "gitlab":
			registry = model.RegistryGitlab
		case "gcr":
			registry = model.RegistryGcr
		case "quay":
			registry = model.RegistryQuay
		case "lscr":
			registry = model.RegistryOther
		case "github-releases":
			// A version feed, not a registry: report where the image actually
			// lives so a GHCR image whose newest version came only from a
			// release tag is not shown as a Docker Hub image.
			registry = registryFromName(nullStrDefault(c.Registry))
		}
	}
	namespace, repository := parseRepoParts(repo)
	// Same Node-mirroring computation the containers(hasUpdate:) filter uses,
	// so the displayed badge and the filter can never disagree.
	info := &model.ImageVersionInfo{
		Registry:        registry,
		Namespace:       namespace,
		Repository:      repository,
		HasUpdate:       db.ContainerHasUpdate(*c),
		NoDigest:        c.NoDigest,
		RegistryPending: c.RegistryPending,
	}
	if c.Provider.Valid {
		info.Provider = &c.Provider.String
	}
	if c.ImageTag.Valid {
		info.CurrentTag = &c.ImageTag.String
	}
	if c.CurrentDigest.Valid {
		info.CurrentDigest = &c.CurrentDigest.String
	}
	if c.LatestTag.Valid {
		info.LatestTag = &c.LatestTag.String
	}
	if c.LatestVersion.Valid {
		info.LatestVersion = &c.LatestVersion.String
	}
	if c.LatestDigest.Valid {
		info.LatestDigest = &c.LatestDigest.String
	}
	if c.LatestPublishDate.Valid {
		t := parseTime(c.LatestPublishDate.String)
		info.LatestPublishDate = &t
	}
	if c.LastChecked.Valid {
		info.LastChecked = parseTime(c.LastChecked.String)
	}
	return info
}
func parseRepoParts(repo string) (*string, string) {
	// Strip registry prefix if present
	base := repo
	if idx := strings.Index(base, "/"); idx != -1 && (strings.Contains(base[:idx], ".") || strings.Contains(base[:idx], ":")) {
		base = base[idx+1:]
	}
	// Strip tag/digest
	if idx := strings.IndexAny(base, ":@"); idx != -1 {
		base = base[:idx]
	}
	parts := strings.SplitN(base, "/", 2)
	if len(parts) == 2 {
		ns := parts[0]
		return &ns, parts[1]
	}
	return nil, base
}
func containerSourceFromRow(c *db.ContainerRow) model.ContainerSource {
	if c.RunnerID.Valid {
		return &model.Runner{
			ID:   strconv.FormatInt(c.RunnerID.Int64, 10),
			Name: nullStrDefault(c.RunnerName),
			URL:  nullStrDefault(c.RunnerURL),
			Type: model.SourceTypeRunner,
		}
	}
	return nil
}
func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, _ := time.Parse("2006-01-02 15:04:05", s)
	if t.IsZero() {
		t, _ = time.Parse(time.RFC3339, s)
	}
	return t
}
func nullStrPtr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}
func nullStrDefault(s sql.NullString) string {
	if !s.Valid {
		return ""
	}
	return s.String
}
func nullInt64StrPtr(s sql.NullInt64) *string {
	if !s.Valid {
		return nil
	}
	str := strconv.FormatInt(s.Int64, 10)
	return &str
}
func nullInt64Default(s sql.NullInt64) string {
	if !s.Valid {
		return ""
	}
	return strconv.FormatInt(s.Int64, 10)
}
func nullInt64Ptr(s sql.NullInt64) *int {
	if !s.Valid {
		return nil
	}
	v := int(s.Int64)
	return &v
}
func nullInt64ToIntPtr(s sql.NullInt64) *int {
	if !s.Valid {
		return nil
	}
	v := int(s.Int64)
	return &v
}
func nullTimePtr(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t := parseTime(s.String)
	if t.IsZero() {
		return nil
	}
	return &t
}
func strPtr(s string) *string { return &s }

func nullFloatPtr(s sql.NullFloat64) *float64 {
	if !s.Valid {
		return nil
	}
	return &s.Float64
}

func derefInt(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// trackedAppUpgradeToModel projects a tracked_app_upgrade_history row onto the
// graph type, shared by the per-app field and the global list query.
func trackedAppUpgradeToModel(row db.TrackedAppUpgradeRow) *model.TrackedAppUpgradeRecord {
	return &model.TrackedAppUpgradeRecord{
		ID:                strconv.FormatInt(row.ID, 10),
		TrackedAppID:      nullInt64StrPtr(row.TrackedAppID),
		AppName:           nullStrPtr(row.AppName),
		Provider:          nullStrPtr(row.Provider),
		Repository:        nullStrPtr(row.Repository),
		OldVersion:        nullStrPtr(row.OldVersion),
		NewVersion:        nullStrPtr(row.NewVersion),
		OldTag:            nullStrPtr(row.OldTag),
		NewTag:            nullStrPtr(row.NewTag),
		OldCommitSha:      nullStrPtr(row.OldCommitSHA),
		NewCommitSha:      nullStrPtr(row.NewCommitSHA),
		ReleaseNotes:      nullStrPtr(row.ReleaseNotes),
		Status:            model.UpgradeStatus(enumConst(row.Status)),
		ErrorMessage:      nullStrPtr(row.ErrorMessage),
		UpgradeDurationMs: nullInt64Ptr(row.UpgradeDuration),
		CreatedAt:         parseTime(row.CreatedAt),
	}
}

// maxPageLimit bounds the first argument for every connection: the client
// never asks past 50, and an unbounded first lets a caller force huge
// in-memory loads (live container merges, relation joins) from the API.
const maxPageLimit = 500

// pageArgs parses the standard first/after pagination arguments into a
// limit/offset pair, using defaultLimit when first is not supplied and
// clamping first to maxPageLimit.
func pageArgs(first *int, after *string, defaultLimit int) (limit, offset int) {
	limit = defaultLimit
	if first != nil && *first > 0 {
		limit = *first
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	if after != nil && *after != "" {
		offset, _ = strconv.Atoi(*after)
		if offset < 0 {
			offset = 0
		}
	}
	return limit, offset
}

// paginateContainers applies first/after slicing to an in-memory container
// slice (used by relation resolvers that filter containers in Go).
func paginateContainers(items []*model.Container, first *int, after *string) *model.ContainerConnection {
	limit, offset := pageArgs(first, after, 100)
	total := len(items)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := items[offset:end]
	return &model.ContainerConnection{
		Items:      page,
		TotalCount: total,
		PageInfo:   buildPageInfo(len(page), total, limit, offset),
	}
}

// paginateContainersFull slices like paginateContainers but defaults first
// to the FULL list: grouped connections (stack groups, standalone) were
// always served unpaginated, so clients that pass no first/after must keep
// getting every item; only explicit arguments narrow the page.
func paginateContainersFull(items []*model.Container, first *int, after *string) *model.ContainerConnection {
	limit, offset := len(items), 0
	if first != nil && *first > 0 {
		limit = *first
		if limit > maxPageLimit {
			limit = maxPageLimit
		}
	}
	if after != nil && *after != "" {
		offset, _ = strconv.Atoi(*after)
		if offset < 0 {
			offset = 0
		}
	}
	total := len(items)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := items[offset:end]
	return &model.ContainerConnection{
		Items:      page,
		TotalCount: total,
		PageInfo:   buildPageInfo(len(page), total, limit, offset),
	}
}

func buildPageInfo(returned, total, limit, offset int) *model.PageInfo {
	return &model.PageInfo{
		HasNextPage:     offset+returned < total,
		HasPreviousPage: offset > 0,
		StartCursor:     strPtr(strconv.Itoa(offset)),
		EndCursor:       strPtr(strconv.Itoa(offset + returned)),
	}
}
func maskURL(url string) string {
	if len(url) <= 10 {
		return "***"
	}
	end := 20
	if end > len(url) {
		end = len(url)
	}
	return url[:end] + "..."
}
func joinStr(parts []string, sep string) string {
	result := ""
	for i, p := range parts {
		if i > 0 {
			result += sep
		}
		result += p
	}
	return result
}
func httpPostJSON(url string, payload any, bearerToken string) (int, []byte, error) {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxExternalBody))
	return resp.StatusCode, data, nil
}
func httpGet(url string) (int, []byte, error) {
	resp, err := httpClient.Get(url)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxExternalBody))
	return resp.StatusCode, data, nil
}

// discordHTTPClient re-validates redirect targets: a webhook request must
// land on a whitelisted Discord webhook endpoint even after a redirect
// (Node re-parsed the URL right before use; this closes the redirect hole).
var discordHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		_, err := imagesync.ValidateWebhookURL(req.URL.String())
		return err
	},
}

// discordWebhookGet issues a GET against a validated + reconstructed
// Discord webhook URL (same SSRF guard as notification delivery, ported
// from Node's getWebhookInfo).
func discordWebhookGet(webhookURL string) (int, []byte, error) {
	safeURL, err := imagesync.ValidateWebhookURL(webhookURL)
	if err != nil {
		return 0, nil, err
	}
	resp, err := discordHTTPClient.Get(safeURL)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, nil
}

// discordWebhookPost is the POST twin of discordWebhookGet (Node's
// sendNotificationWithRetry guard).
func discordWebhookPost(webhookURL string, payload any) (int, []byte, error) {
	safeURL, err := imagesync.ValidateWebhookURL(webhookURL)
	if err != nil {
		return 0, nil, err
	}
	body, _ := json.Marshal(payload)
	resp, err := discordHTTPClient.Post(safeURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data, nil
}
func httpGetWithHeader(url, header, value string) (int, []byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(header, value)
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxExternalBody))
	return resp.StatusCode, data, nil
}

func httpGetWithAuth(url, username, password string) (int, []byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(username+":"+password)))
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxExternalBody))
	return resp.StatusCode, data, nil
}

// httpClient bounds transport time for runner calls so a hung
// upstream cannot wedge a fire-and-forget goroutine forever.
var httpClient = &http.Client{Timeout: 30 * time.Second}

// maxExternalBody caps how much of an upstream response any helper reads,
// so a hostile or broken endpoint cannot pin resolver memory.
const maxExternalBody = 8 << 20

func runnerPost(baseURL, apiKey, path string, payload any) error {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("runner returned %d", resp.StatusCode)
	}
	return nil
}

// recordUpgradeHistory writes the upgrade_history row that Node's
// upgradeSingleContainer records for every upgrade attempt, so the
// upgradeHistory query shows Go-initiated upgrades too.
func (r *Resolver) recordUpgradeHistory(ctx context.Context, uid int64, c *db.ContainerRow, runner *db.RunnerRow, newImage, status, errMsg string, durMs int64, intentID *int64) {
	oldImage := nullStrDefault(c.ImageName)
	if newImage == "" {
		newImage = oldImage
	}
	in := &db.UpgradeHistoryInsert{
		UserID:            uid,
		ContainerID:       c.ContainerID,
		ContainerName:     c.ContainerName,
		OldImage:          oldImage,
		NewImage:          newImage,
		Status:            status,
		ErrorMessage:      errMsg,
		UpgradeDurationMs: &durMs,
		IntentID:          intentID,
	}
	if c.RunnerID.Valid {
		rid := c.RunnerID.Int64
		in.RunnerID = &rid
	}
	if c.SourceInstanceID.Valid {
		sid := c.SourceInstanceID.Int64
		in.SourceInstanceID = &sid
	}
	if c.EndpointID.Valid {
		eid := c.EndpointID.Int64
		in.EndpointID = &eid
	}
	if runner != nil {
		in.RunnerName = runner.Name
		in.SourceURL = runner.URL
	}
	if _, err := db.InsertUpgradeHistory(ctx, r.DB, in); err != nil {
		log.Printf("upgrade history insert failed (container %s): %v", c.ContainerID, err)
	}
}

func pruneRecentAvatars(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	// Timestamp-based names sort chronologically; keep the newest 3.
	for i := 0; i+3 < len(names); i++ {
		_ = os.Remove(dir + "/" + names[i])
	}
}

// runTrackedAppsCheck and checkRegistryForImage were removed in phase 5a:
// tracked-app checks now run through the full imagesync.Service pipeline.

func getDataDir() string {
	return config.DataDir()
}
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
func repoTokenToModel(t *db.RepositoryTokenRow) *model.RepositoryAccessToken {
	if t == nil {
		return nil
	}
	masked := t.AccessToken
	if len(masked) > 8 {
		masked = masked[:4] + "..." + masked[len(masked)-4:]
	} else {
		masked = "***"
	}
	return &model.RepositoryAccessToken{
		ID:          strconv.FormatInt(t.ID, 10),
		Provider:    t.Provider,
		MaskedToken: masked,
		CreatedAt:   parseTime(t.CreatedAt),
		UpdatedAt:   parseTime(t.UpdatedAt),
	}
}

// appVersionInfo mirrors the Node version controller: read version from the
// root/server package.json (same candidates, same isDevBuild rules), with an
// APP_VERSION env override for builds that inject it via ldflags.
func appVersionInfo() *model.AppVersion {
	version := os.Getenv("APP_VERSION")
	if version == "" {
		for _, p := range []string{"package.json", "../package.json", "/app/package.json"} {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var pkg struct {
				Version string `json:"version"`
			}
			if json.Unmarshal(data, &pkg) == nil && pkg.Version != "" {
				version = pkg.Version
				break
			}
		}
	}
	if version == "" {
		version = "0.0.0-dev"
	}
	environment := os.Getenv("NODE_ENV")
	if environment == "" {
		environment = "development"
	}
	isProd := environment == "production"
	isDevBuild := version == "1.0.0" || (!strings.Contains(version, "-dev") && !isProd)
	return &model.AppVersion{Version: version, Environment: environment, IsDevBuild: isDevBuild}
}
