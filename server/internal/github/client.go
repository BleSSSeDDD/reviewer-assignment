package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	http  *http.Client
	token string
	repo  string
	team  map[string][]string
}

var repositoryName = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)

func NewClient(token, repo, reviewersJSON string) (*Client, error) {
	if token == "" || !repositoryName.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return nil, errors.New("expected a GitHub token and GITHUB_REPOSITORY (owner/repo)")
	}
	c := &Client{
		token: token, repo: strings.ToLower(repo),
		http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
	if reviewersJSON != "" {
		var team map[string][]string
		if err := json.Unmarshal([]byte(reviewersJSON), &team); err != nil || team == nil {
			return nil, errors.New("REVIEWERS_JSON must map GitHub logins to arrays of paths")
		}
		c.team = make(map[string][]string)
		for user, paths := range team {
			login := strings.ToLower(user)
			if _, duplicate := c.team[login]; duplicate || login == "" || paths == nil {
				return nil, errors.New("invalid or duplicate reviewer in REVIEWERS_JSON")
			}
			c.team[login] = paths
		}
	}
	return c, nil
}

type transientError struct{ error }

func (c *Client) request(ctx context.Context, endpoint string, body []byte, out any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com/repos/"+c.repo+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return transientError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("GitHub %s %s: %s", method, endpoint, resp.Status)
		if resp.StatusCode >= 500 {
			return transientError{err}
		}
		return err
	}
	if out == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func list[T any](ctx context.Context, c *Client, endpoint string) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		var items []T
		err := c.request(ctx, fmt.Sprintf("%s?per_page=100&page=%d", endpoint, page), nil, &items)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, nil
		}
	}
}
