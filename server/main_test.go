package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openapi "github.com/BleSSSeDDD/reviewer-assignment/server/generated/go"
)

func TestMissingActivityFlag(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	router := setupRouter(db)
	for _, tt := range []struct{ path, body string }{
		{"/users/setIsActive", `{"user_id":"u1"}`},
		{"/users/setIsActive", `{"user_id":"u1","is_active":null}`},
		{"/team/add", `{"team_name":"qa","members":[{"user_id":"u1","username":"Alice"}]}`},
		{"/team/add", `{"team_name":"qa","members":[{"user_id":"u1","username":"Alice","is_active":null}]}`},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body)))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "is_active") {
			t.Errorf("%s: got %d %s", tt.body, rec.Code, rec.Body.String())
		}
	}
}

func TestDuplicateTeamMember(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	body := `{"team_name":"qa","members":[
		{"user_id":"u1","username":"Alice","is_active":true},
		{"user_id":"u1","username":"Bob","is_active":false}
	]}`
	rec := httptest.NewRecorder()
	setupRouter(db).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/team/add", strings.NewReader(body)))
	var response openapi.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || response.Error.Code != "DUPLICATE_MEMBER" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestDatabaseErrorResponse(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	req := httptest.NewRequest(http.MethodGet, "/team/get?team_name=example", nil)
	rec := httptest.NewRecorder()
	setupRouter(db).ServeHTTP(rec, req)

	var response openapi.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusInternalServerError || response.Error.Code != "INTERNAL_ERROR" ||
		response.Error.Message != "internal server error" {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
}

func TestInvalidReviewPagination(t *testing.T) {
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	router := setupRouter(db)
	for _, params := range []string{
		"limit=", "limit=0", "limit=101", "limit=abc", "limit=1&limit=2",
		"offset=0", "limit=1&offset=", "limit=1&offset=-1", "limit=1&offset=0&offset=2",
		"limit=1&offset=9223372036854775808",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/users/getReview?user_id=u1&"+params, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d %s", params, rec.Code, rec.Body.String())
		}
	}
}
