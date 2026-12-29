package github

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"
)

type Webhook struct {
	client *Client
	db     *sql.DB
	secret []byte
}

func NewWebhook(ctx context.Context, db *sql.DB, client *Client, secret string) (*Webhook, error) {
	if secret == "" {
		return nil, errors.New("empty webhook secret")
	}
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS github_pull_requests (
			repository TEXT NOT NULL,
			number BIGINT NOT NULL,
			delivery TEXT NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL,
			first_review_seconds BIGINT,
			merge_seconds BIGINT,
			PRIMARY KEY (repository, number)
		)`)
	if err != nil {
		return nil, err
	}
	return &Webhook{client: client, db: db, secret: []byte(secret)}, nil
}

func (h *Webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		http.Error(w, "invalid webhook body", http.StatusBadRequest)
		return
	}
	mac := hmac.New(sha256.New, h.secret)
	mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(signature), []byte(r.Header.Get("X-Hub-Signature-256"))) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	if r.Header.Get("X-GitHub-Event") != "pull_request" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	delivery := r.Header.Get("X-GitHub-Delivery")
	event, err := h.client.ParseEvent(body)
	if err != nil || delivery == "" || len(delivery) > 128 {
		http.Error(w, "invalid pull request event", http.StatusBadRequest)
		return
	}
	if event != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		defer cancel()
		if err = h.handle(ctx, delivery, event); err != nil {
			log.Printf("PR #%d: %v", event.Number, err)
			http.Error(w, "webhook processing failed", http.StatusBadGateway)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Webhook) handle(ctx context.Context, delivery string, e *Event) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Одну строку PR блокируем до ответа GitHub. При сбое откат разрешает повторную доставку.
	res, err := tx.ExecContext(ctx, `
		INSERT INTO github_pull_requests AS pr(repository, number, delivery, updated_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (repository, number) DO UPDATE
		SET delivery = EXCLUDED.delivery, updated_at = EXCLUDED.updated_at
		WHERE pr.merge_seconds IS NULL AND pr.delivery <> EXCLUDED.delivery
			AND (pr.updated_at < EXCLUDED.updated_at OR $5)`,
		h.client.repo, e.Number, delivery, e.PR.UpdatedAt, e.Action == "closed")
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	result, err := h.client.Process(ctx, e, false)
	if err != nil {
		return err
	}
	if result.MergeSeconds != nil {
		_, err = tx.ExecContext(ctx, `
			UPDATE github_pull_requests SET first_review_seconds = $3, merge_seconds = $4
			WHERE repository = $1 AND number = $2`,
			h.client.repo, e.Number, result.FirstReviewSeconds, result.MergeSeconds)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (h *Webhook) Stats(w http.ResponseWriter, r *http.Request) {
	var stats struct {
		Merged         int64    `json:"merged"`
		Reviewed       int64    `json:"reviewed"`
		AvgFirstReview *float64 `json:"avg_first_review_seconds"`
		AvgMerge       *float64 `json:"avg_merge_seconds"`
	}
	err := h.db.QueryRowContext(r.Context(), `
		SELECT count(*), count(first_review_seconds), avg(first_review_seconds), avg(merge_seconds)
		FROM github_pull_requests WHERE repository = $1 AND merge_seconds IS NOT NULL`, h.client.repo).
		Scan(&stats.Merged, &stats.Reviewed, &stats.AvgFirstReview, &stats.AvgMerge)
	if err != nil {
		log.Printf("github stats: %v", err)
		http.Error(w, "failed to get statistics", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(stats)
}
