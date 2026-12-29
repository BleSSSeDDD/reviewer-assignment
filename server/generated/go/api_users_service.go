package openapi

import (
	"context"
	"database/sql"
	"errors"

	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/storage"
)

// UsersAPIService is a service that implements the logic for the UsersAPIService
// This service should implement the business logic for every endpoint for the UsersAPI API.
// Include any external packages or services that will be required by this service.
type UsersAPIService struct {
	db *sql.DB
}

// NewUsersAPIService creates a default api service
func NewUsersAPIService(db *sql.DB) *UsersAPIService {
	return &UsersAPIService{db: db}
}

// UsersSetIsActivePost - Установить флаг активности пользователя
func (s *UsersAPIService) UsersSetIsActivePost(ctx context.Context, req UsersSetIsActivePostRequest) (ImplResponse, error) {
	updatedStorageUser, err := storage.SetUserActive(ctx, s.db, req.UserId, *req.IsActive)
	if errors.Is(err, sql.ErrNoRows) {
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "user not found",
			},
		}), nil
	}

	if err != nil {
		return Response(500, nil), err
	}

	updatedUser := User{
		UserId:   updatedStorageUser.UserId,
		Username: updatedStorageUser.Username,
		IsActive: updatedStorageUser.IsActive,
		TeamName: updatedStorageUser.TeamName,
	}

	return Response(200, UsersSetIsActivePost200Response{
		User: updatedUser,
	}), nil
}

// UsersGetReviewGet - Получить PR'ы, где пользователь назначен ревьювером
func (s *UsersAPIService) UsersGetReviewGet(ctx context.Context, userId string, limit, offset int64) (ImplResponse, error) {
	storagePullRequests, err := storage.GetUserReviewPRs(ctx, s.db, userId, limit, offset)
	if err != nil {
		return Response(500, nil), err
	}

	openapiPullRequests := make([]PullRequestShort, 0, len(storagePullRequests))
	for _, storagePullRequest := range storagePullRequests {
		openapiPullRequests = append(openapiPullRequests, PullRequestShort{
			PullRequestId:   storagePullRequest.PullRequestId,
			PullRequestName: storagePullRequest.PullRequestName,
			AuthorId:        storagePullRequest.AuthorId,
			Status:          storagePullRequest.Status,
		})
	}

	return Response(200, UsersGetReviewGet200Response{
		UserId:       userId,
		PullRequests: openapiPullRequests,
	}), nil
}
