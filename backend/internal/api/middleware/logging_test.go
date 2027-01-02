package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The runner SSE handlers clear the server-wide WriteTimeout through
// http.NewResponseController. A ResponseWriter wrapper that does not implement
// Unwrap makes that call fail with "feature not supported", so the wrapper
// silently reintroduces the 30s ceiling on every log/event stream.
func TestLoggerAllowsResponseControllerDeadlines(t *testing.T) {
	var deadlineErr error
	handler := Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadlineErr = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
	}))

	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()

	if deadlineErr != nil {
		t.Errorf("SetWriteDeadline through the logger wrapper: %v", deadlineErr)
	}
}

func TestLoggerKeepsSecretsOut(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	var seen []string
	handler := Logger(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.String())
	}))
	targets := []string{
		"/api/runners/install/invented-token",
		"/api/auth/oauth/callback?state=invented-state&code=invented-code",
		"/api/runners/enrollment-status?token=invented-token",
	}
	for _, target := range targets {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	}
	if strings.Contains(log.String(), "invented") {
		t.Errorf("a secret is in the log:\n%s", log.String())
	}
	for _, want := range []string{`"path":"/api/runners/install/[hidden]"`, `"query":"code,state"`, `"path":"/api/runners/enrollment-status"`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, log.String())
		}
	}
	// The handler still gets the real address.
	if got := strings.Join(seen, " "); got != strings.Join(targets, " ") {
		t.Errorf("the handlers saw %s", got)
	}
}

func TestLoggerNamesTheOperation(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	handler := Logger(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		NameOperation(r.Context(), "AddWebhook")
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/graphql", nil))
	if !strings.Contains(log.String(), `"operation":"AddWebhook"`) {
		t.Errorf("the log lacks the operation: %s", log.String())
	}
}
