package github

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	opened = `{"repository":{"full_name":"Team/Repo"},"action":"opened","number":7,
		"pull_request":{"user":{"login":"lead","type":"User"},"updated_at":"2026-04-04T08:00:00Z"}}`
	current       = `{"state":"open","user":{"login":"lead","type":"User"},"created_at":"2026-04-04T08:00:00Z"}`
	team          = `{"lead":[],"lee":[],"sam":[],"alex":["server/","go.mod"],"kai":[],"bot":[]}`
	collaborators = `[
		{"login":"lead","type":"User","permissions":{"push":true}},
		{"login":"bot","type":"Bot","permissions":{"push":true}},
		{"login":"extra","type":"User","permissions":{"push":true}},
		{"login":"kai","type":"User","permissions":{"push":false}},
		{"login":"lee","type":"User","permissions":{"push":true}},
		{"login":"sam","type":"User","permissions":{"push":true}},
		{"login":"Alex","type":"User","permissions":{"push":true}}
	]`
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func mockClient(t *testing.T, config string, handle func(http.ResponseWriter, *http.Request)) *Client {
	t.Helper()
	c, err := NewClient("test-token", "team/repo", config)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || !strings.HasPrefix(r.URL.Path, "/repos/"+c.repo+"/") ||
			r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("invalid API request %s", r.URL)
		}
		rec := httptest.NewRecorder()
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/repos/"+c.repo)
		handle(rec, r)
		return rec.Result(), nil
	})
	return c
}

func TestConfig(t *testing.T) {
	for _, invalid := range []string{"null", `{"user":null}`, `{"A":[],"a":[]}`, `[]`, `{"u":"server/"}`} {
		if _, err := NewClient("token", "org/repo", invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func TestFilterEvents(t *testing.T) {
	c := mockClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("empty team must disable assignments: %s", r.URL)
	})
	for _, change := range [][2]string{
		{"opened", "synchronize"}, {"opened", "closed"}, {"User", "Bot"},
		{"lead", "app[bot]"}, {`"user":`, `"draft":true,"user":`},
	} {
		e, err := c.ParseEvent([]byte(strings.Replace(opened, change[0], change[1], 1)))
		if e != nil || err != nil {
			t.Fatalf("unexpected event for %v: %v %v", change, e, err)
		}
	}
	if _, err := c.ParseEvent([]byte(strings.Replace(opened, "Team", "Other", 1))); err == nil {
		t.Fatal("foreign repository accepted")
	}
	for _, action := range []string{"opened", "ready_for_review", "reopened"} {
		e, err := c.ParseEvent([]byte(strings.Replace(opened, "opened", action, 1)))
		if err != nil || e == nil {
			t.Fatalf("missing event for %s: %v", action, err)
		}
		if _, err := c.Process(t.Context(), e, false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSelection(t *testing.T) {
	for _, tt := range []struct {
		file   string
		dryRun bool
		want   []string
	}{
		{"server/main.go", false, []string{"alex", "sam"}},
		{"go.mod", true, []string{"alex", "sam"}},
		{"go.mod.bak", false, []string{"sam", "lee"}},
	} {
		posts := 0
		c := mockClient(t, team, func(w http.ResponseWriter, r *http.Request) {
			switch r.Method + " " + r.URL.Path {
			case "GET /pulls/7":
				io.WriteString(w, current)
			case "GET /pulls/7/reviews":
				io.WriteString(w, "[]")
			case "GET /collaborators":
				io.WriteString(w, collaborators)
			case "GET /pulls/7/files":
				fmt.Fprintf(w, `[{"filename":%q}]`, tt.file)
			case "GET /pulls":
				if r.URL.Query().Get("page") == "1" {
					io.WriteString(w, "["+strings.Repeat("{},", 99)+`{"requested_reviewers":[{"login":"Alex"}]}]`)
				} else {
					io.WriteString(w, `[{"requested_reviewers":[{"login":"lee"},{"login":"alex"}]}]`)
				}
			case "POST /pulls/7/requested_reviewers":
				posts++
				body, _ := io.ReadAll(r.Body)
				if string(body) != fmt.Sprintf(`{"reviewers":[%q,%q]}`, tt.want[0], tt.want[1]) {
					t.Errorf("unexpected body %s", body)
				}
				w.WriteHeader(201)
			default:
				t.Errorf("unexpected API call %s", r.URL)
			}
		})
		e, _ := c.ParseEvent([]byte(opened))
		result, err := c.Process(t.Context(), e, tt.dryRun)
		if err != nil || !slices.Equal(result.Reviewers, tt.want) || (tt.dryRun && posts != 0) || (!tt.dryRun && posts != 1) {
			t.Fatalf("%s: got %+v, %d POSTs, %v", tt.file, result, posts, err)
		}
	}
}

func TestLostResponse(t *testing.T) {
	posts := 0
	c := mockClient(t, `{"lee":[],"sam":[]}`, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pulls/7":
			if posts == 0 {
				io.WriteString(w, current)
			} else {
				io.WriteString(w, `{"state":"open","user":{"login":"lead","type":"User"},"requested_reviewers":[{"login":"lee"}]}`)
			}
		case "/pulls/7/reviews":
			io.WriteString(w, `[{"user":{"login":"Sam","type":"User"},"submitted_at":"2026-04-04T08:30:00Z"}]`)
		case "/collaborators":
			io.WriteString(w, collaborators)
		case "/pulls/7/requested_reviewers":
			posts++
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"reviewers":["lee"]}` {
				t.Errorf("unexpected request %s", body)
			}
			w.WriteHeader(502)
		default:
			t.Errorf("unexpected API call %s", r.URL)
		}
	})
	e, _ := c.ParseEvent([]byte(opened))
	if _, err := c.Process(t.Context(), e, false); err != nil || posts != 1 {
		t.Fatalf("POSTs %d: %v", posts, err)
	}
}
