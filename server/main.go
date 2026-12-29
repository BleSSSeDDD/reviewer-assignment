package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	openapi "github.com/BleSSSeDDD/reviewer-assignment/server/generated/go"
	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/github"
	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/storage"
	"github.com/gorilla/mux"
)

func handleError(w http.ResponseWriter, r *http.Request, err error, result *openapi.ImplResponse) {
	if result != nil && result.Code >= 500 {
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		_ = openapi.EncodeJSONResponse(openapi.ErrorResponse{
			Error: openapi.ErrorResponseError{
				Code:    "INTERNAL_ERROR",
				Message: "internal server error",
			},
		}, &result.Code, w)
		return
	}
	openapi.DefaultErrorHandler(w, r, err, result)
}

func setupRouter(db *sql.DB) *mux.Router {
	PullRequestsAPIService := openapi.NewPullRequestsAPIService(db)
	PullRequestsAPIController := openapi.NewPullRequestsAPIController(PullRequestsAPIService, openapi.WithPullRequestsAPIErrorHandler(handleError))

	TeamsAPIService := openapi.NewTeamsAPIService(db)
	TeamsAPIController := openapi.NewTeamsAPIController(TeamsAPIService, openapi.WithTeamsAPIErrorHandler(handleError))

	UsersAPIService := openapi.NewUsersAPIService(db)
	UsersAPIController := openapi.NewUsersAPIController(UsersAPIService, openapi.WithUsersAPIErrorHandler(handleError))

	return openapi.NewRouter(PullRequestsAPIController, TeamsAPIController, UsersAPIController)
}

func main() {
	var db *sql.DB
	var err error
	for i := 0; i < 5; i++ {
		db, err = storage.InitDB()
		if err != nil {
			log.Printf("Server could not connect to db, retrying...")
			time.Sleep(1 * time.Second)
		} else {
			break
		}
	}
	if err != nil {
		log.Fatalf("Server could not connect to db: %v", err)
	}
	defer db.Close()

	stop := make(chan os.Signal, 1)                    // канал для грейсфул шатдауна
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM) // сигтерм для докера

	serverError := make(chan error, 1) // канал для завершения в случае если сервер перестанет работать

	log.Printf("Server starting")

	router := setupRouter(db)
	if secret := os.Getenv("GITHUB_WEBHOOK_SECRET"); secret != "" {
		client, err := github.NewClient(os.Getenv("REVIEWER_GITHUB_TOKEN"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("REVIEWERS_JSON"))
		if err != nil {
			log.Fatal(err)
		}
		hook, err := github.NewWebhook(context.Background(), db, client, secret)
		if err != nil {
			log.Fatal(err)
		}
		router.Handle("/github/webhook", hook).Methods(http.MethodPost)
		router.HandleFunc("/github/stats", hook.Stats).Methods(http.MethodGet)
	}
	server := &http.Server{
		Addr:              ":8080",
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// запуск в горутине чтобы можно было дальше в мейне ждать сигналы для завершения программы
	go func() {
		log.Println("Server started on :8080")
		if err := server.ListenAndServe(); err != nil {
			serverError <- err
		}
	}()

	select {
	case <-stop:
		log.Println("Received shutdown signal")
	case err := <-serverError:
		log.Fatalf("Server error: %v", err)
	}

	log.Println("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Shutdown error: %v", err)
		server.Close()
	}

	log.Println("Server stopped")
}
