package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type user struct {
	Login       string
	Type        string
	Permissions struct{ Push bool }
}

func (u user) human() bool {
	return u.Type == "User" && u.Login != "" && !strings.HasSuffix(strings.ToLower(u.Login), "[bot]")
}

type pullRequest struct {
	User      user
	Draft     bool
	State     string
	Merged    bool
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	MergedAt  time.Time `json:"merged_at"`
	Requested []user    `json:"requested_reviewers"`
}

type Event struct {
	Action     string
	Number     int
	Repository struct {
		FullName string `json:"full_name"`
	}
	PR pullRequest `json:"pull_request"`
}

func (c *Client) ParseEvent(body []byte) (*Event, error) {
	var e Event
	if err := json.Unmarshal(body, &e); err != nil || e.Number <= 0 ||
		!strings.EqualFold(e.Repository.FullName, c.repo) || e.PR.UpdatedAt.IsZero() {
		return nil, errors.New("invalid PR event or unexpected repository")
	}
	if e.PR.Draft || !e.PR.User.human() {
		return nil, nil
	}
	switch e.Action {
	case "opened", "reopened", "ready_for_review":
		return &e, nil
	case "closed":
		if e.PR.Merged {
			return &e, nil
		}
	}
	return nil, nil
}

type review struct {
	User        user
	SubmittedAt time.Time `json:"submitted_at"`
}

type Result struct {
	Reviewers          []string `json:"reviewers,omitempty"`
	FirstReviewSeconds *int64   `json:"first_review_seconds,omitempty"`
	MergeSeconds       *int64   `json:"merge_seconds,omitempty"`
}

// После потери ответа на POST сначала сверяем текущее состояние PR с GitHub.
func (c *Client) Process(ctx context.Context, e *Event, dryRun bool) (Result, error) {
	result, err := c.process(ctx, e, dryRun)
	if errors.As(err, &transientError{}) && ctx.Err() == nil {
		return c.process(ctx, e, dryRun)
	}
	return result, err
}

func (c *Client) process(ctx context.Context, e *Event, dryRun bool) (Result, error) {
	var result Result
	path := fmt.Sprintf("/pulls/%d", e.Number)
	if e.Action != "closed" && len(c.team) == 0 {
		return result, nil
	}
	var pr pullRequest
	if err := c.request(ctx, path, nil, &pr); err != nil {
		return result, err
	}
	if e.Action == "closed" {
		if pr.CreatedAt.IsZero() || pr.MergedAt.Before(pr.CreatedAt) || !pr.Merged {
			return result, errors.New("GitHub has not confirmed the merge")
		}
		seconds := int64(pr.MergedAt.Sub(pr.CreatedAt).Seconds())
		result.MergeSeconds = &seconds
	} else if pr.State != "open" || pr.Draft || !pr.User.human() || len(pr.Requested) >= 2 {
		return result, nil
	}

	reviews, err := list[review](ctx, c, path+"/reviews")
	if err != nil {
		return result, err
	}
	// Учитываем и тех, кто уже ответил и исчез из requested_reviewers.
	assigned := make(map[string]bool)
	for _, u := range pr.Requested {
		assigned[strings.ToLower(u.Login)] = true
	}
	for _, r := range reviews {
		if r.SubmittedAt.IsZero() || r.SubmittedAt.Before(pr.CreatedAt) || !r.User.human() || strings.EqualFold(r.User.Login, pr.User.Login) {
			continue
		}
		assigned[strings.ToLower(r.User.Login)] = true
		if pr.Merged && !r.SubmittedAt.After(pr.MergedAt) {
			seconds := int64(r.SubmittedAt.Sub(pr.CreatedAt).Seconds())
			if result.FirstReviewSeconds == nil || seconds < *result.FirstReviewSeconds {
				result.FirstReviewSeconds = &seconds
			}
		}
	}
	if pr.Merged || len(assigned) >= 2 {
		return result, nil
	}

	result.Reviewers, err = c.pick(ctx, path, pr.User.Login, assigned)
	if err != nil || dryRun || len(result.Reviewers) == 0 {
		return result, err
	}
	payload, err := json.Marshal(map[string][]string{"reviewers": result.Reviewers})
	if err != nil {
		return result, err
	}
	return result, c.request(ctx, path+"/requested_reviewers", payload, nil)
}

func (c *Client) pick(ctx context.Context, path, author string, assigned map[string]bool) ([]string, error) {
	collaborators, err := list[user](ctx, c, "/collaborators")
	if err != nil {
		return nil, err
	}
	load := make(map[string]int)
	var candidates []string
	var needFiles bool
	for _, u := range collaborators {
		login := strings.ToLower(u.Login)
		paths, allowed := c.team[login]
		if !allowed || !u.human() || !u.Permissions.Push || strings.EqualFold(u.Login, author) || assigned[login] {
			continue
		}
		if _, seen := load[login]; !seen {
			load[login] = 0
			candidates = append(candidates, login)
			needFiles = needFiles || len(paths) > 0
		}
	}
	slots := 2 - len(assigned)
	if len(candidates) <= slots {
		return candidates, nil
	}
	open, err := list[pullRequest](ctx, c, "/pulls")
	if err != nil {
		return nil, err
	}
	for _, pr := range open {
		for _, u := range pr.Requested {
			load[strings.ToLower(u.Login)]++
		}
	}
	specialist := make(map[string]bool)
	if needFiles {
		files, err := list[struct{ Filename string }](ctx, c, path+"/files")
		if err != nil {
			return nil, err
		}
		for _, login := range candidates {
			for _, prefix := range c.team[login] {
				for _, file := range files {
					if file.Filename == prefix || strings.HasSuffix(prefix, "/") && strings.HasPrefix(file.Filename, prefix) {
						specialist[login] = true
					}
				}
			}
		}
	}
	slices.SortStableFunc(candidates, func(a, b string) int {
		if specialist[a] != specialist[b] {
			if specialist[a] {
				return -1
			}
			return 1
		}
		return load[a] - load[b]
	})
	return candidates[:slots], nil
}
