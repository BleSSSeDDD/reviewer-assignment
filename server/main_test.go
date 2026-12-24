package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	openapi "github.com/BleSSSeDDD/reviewer-assignment/server/generated/go"
)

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
