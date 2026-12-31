package imagesync

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func TestAFailedWebhookDoesNotRevealItsAddress(t *testing.T) {
	const address = "https://discord.com/api/webhooks/123/SECRET-TOKEN"
	t.Cleanup(func() { webhookTransport = nil })
	send := func(rt roundTrip) string {
		t.Helper()
		webhookTransport = rt
		err := sendWithRetry(context.Background(), address, map[string]any{"content": "hi"})
		if err == nil {
			t.Fatal("the request succeeded")
		}
		if strings.Contains(err.Error(), "SECRET-TOKEN") || strings.Contains(err.Error(), "/webhooks/") {
			t.Fatalf("the error holds the address: %v", err)
		}
		return err.Error()
	}

	if got := send(func(*http.Request) (*http.Response, error) {
		return answer(404, `{"message": "Unknown Webhook", "code": 10015}`, nil), nil
	}); got != "Discord answered 404 Not Found: Unknown Webhook" {
		t.Errorf("refusal = %q", got)
	}
	send(func(*http.Request) (*http.Response, error) {
		return answer(403, "<h1>Blocked</h1> "+address, nil), nil
	})
	for _, target := range []string{"https://evil.example.com/api/webhooks/123/SECRET-TOKEN", "http://discord.com/api/webhooks/123/SECRET-TOKEN"} {
		reached := 0
		visit := roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != address {
				reached++
			}
			return answer(http.StatusTemporaryRedirect, "", http.Header{"Location": {target}}), nil
		})
		client := &http.Client{Transport: visit, CheckRedirect: CheckWebhookRedirect}
		resp, err := client.Post(address, "application/json", strings.NewReader("{}"))
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil || reached != 0 {
			t.Errorf("redirect to %s: err=%v, reached %d times", target, err, reached)
		}
		if strings.Contains(WebhookCause(err).Error(), "SECRET-TOKEN") {
			t.Errorf("the error holds the address: %v", WebhookCause(err))
		}
	}
}

func TestWebhookCause(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
	_, err := client.Post("https://discord.com/api/webhooks/123/SECRET-TOKEN", "", nil)
	if !strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatal("the test does not see the address")
	}
	if got := WebhookCause(err).Error(); got != "connection refused" {
		t.Fatalf("cause = %q", got)
	}
}
