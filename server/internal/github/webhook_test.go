package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

func deliver(h *Webhook, body, secret, event, delivery string) int {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	req := httptest.NewRequest(http.MethodPost, "/github/webhook", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-GitHub-Delivery", delivery)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestWebhookSignature(t *testing.T) {
	c, err := NewClient("token", "team/repo", "")
	if err != nil {
		t.Fatal(err)
	}
	h := &Webhook{client: c, secret: []byte("secret")}
	for _, tt := range []struct {
		body, secret, event, delivery string
		status                        int
	}{
		{opened, "wrong", "pull_request", "1", 401},
		{opened, "secret", "pull_request", "", 400},
		{opened, "secret", "ping", "1", 204},
		{"{}", "secret", "pull_request", "1", 400},
		{strings.Replace(opened, "Team/Repo", "other/repo", 1), "secret", "pull_request", "1", 400},
		{strings.Replace(opened, "opened", "synchronize", 1), "secret", "pull_request", "1", 204},
	} {
		if got := deliver(h, tt.body, tt.secret, tt.event, tt.delivery); got != tt.status {
			t.Errorf("%s: want %d, got %d", tt.event, tt.status, got)
		}
	}
}

func TestWebhookDelivery(t *testing.T) {
	dsn := os.Getenv("REVIEWER_TEST_DSN")
	if dsn == "" {
		t.Skip("set REVIEWER_TEST_DSN to run PostgreSQL tests")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var posts, reads atomic.Int32
	var merged atomic.Bool
	c := mockClient(t, `{"sam":[]}`, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pulls/7", "/pulls/8":
			reads.Add(1)
			if merged.Load() {
				io.WriteString(w, `{"user":{"login":"lead","type":"User"},"merged":true,"created_at":"2026-04-04T08:00:00Z","merged_at":"2026-04-04T10:00:00Z"}`)
			} else {
				io.WriteString(w, current)
			}
		case "/pulls/7/reviews":
			if merged.Load() {
				io.WriteString(w, `[
					{"user":{"login":"lead","type":"User"},"submitted_at":"2026-04-04T08:01:00Z"},
					{"user":{"login":"audit","type":"Bot"},"submitted_at":"2026-04-04T08:02:00Z"},
					{"user":{"login":"lee","type":"User"},"submitted_at":"2026-04-04T08:25:00Z"},
					{"user":{"login":"sam","type":"User"},"submitted_at":"2026-04-04T08:15:00Z"}
				]`)
			} else {
				io.WriteString(w, "[]")
			}
		case "/pulls/8/reviews":
			io.WriteString(w, `[{"user":{"login":"lee","type":"User"},"submitted_at":"2026-04-04T11:00:00Z"}]`)
		case "/collaborators":
			io.WriteString(w, collaborators)
		case "/pulls/7/requested_reviewers":
			if posts.Add(1) <= 2 {
				w.WriteHeader(503)
			} else {
				w.WriteHeader(201)
			}
		default:
			t.Errorf("unexpected API call %s", r.URL)
		}
	})
	c.repo = fmt.Sprintf("team/test-%d", time.Now().UnixNano())
	h, err := NewWebhook(t.Context(), db, c, "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM github_pull_requests WHERE repository=$1", c.repo)
	body := strings.Replace(opened, "Team/Repo", c.repo, 1)
	if status := deliver(h, body, "secret", "pull_request", "one"); status != 502 {
		t.Fatalf("want 502 after failed retries, got %d", status)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if status := deliver(h, body, "secret", "pull_request", "one"); status != 204 {
				t.Errorf("redelivery failed: %d", status)
			}
		})
	}
	wg.Wait()
	if posts.Load() != 3 || reads.Load() != 3 {
		t.Fatalf("duplicate calls: posts %d reads %d", posts.Load(), reads.Load())
	}

	merged.Store(true)
	closeEvent := strings.NewReplacer("opened", "closed", `"user":`, `"merged":true,"user":`).Replace(body)
	for id, payload := range []string{
		closeEvent, closeEvent, body, strings.Replace(closeEvent, `"number":7`, `"number":8`, 1),
	} {
		if status := deliver(h, payload, "secret", "pull_request", fmt.Sprint(id)); status != 204 {
			t.Fatalf("event %d failed with %d", id, status)
		}
	}
	if reads.Load() != 5 {
		t.Fatalf("unexpected reads after merge: %d", reads.Load())
	}
	rec := httptest.NewRecorder()
	h.Stats(rec, httptest.NewRequest(http.MethodGet, "/github/stats", nil))
	if got := strings.TrimSpace(rec.Body.String()); got != `{"merged":2,"reviewed":1,"avg_first_review_seconds":900,"avg_merge_seconds":7200}` {
		t.Fatalf("unexpected stats: %s", got)
	}
}
