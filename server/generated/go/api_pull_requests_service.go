package openapi

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/storage"
)

type PullRequestsAPIService struct {
	db *sql.DB
}

func NewPullRequestsAPIService(db *sql.DB) *PullRequestsAPIService {
	return &PullRequestsAPIService{db: db}
}

// PullRequestCreatePost - Создать PR и автоматически назначить до 2 ревьюверов из команды автора
func (s *PullRequestsAPIService) PullRequestCreatePost(ctx context.Context, pullRequestCreatePostRequest PullRequestCreatePostRequest) (ImplResponse, error) {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Response(500, nil), err
	}
	defer transaction.Rollback()

	authorUser, err := storage.GetUser(ctx, transaction, pullRequestCreatePostRequest.AuthorId)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return Response(500, nil), err
		}
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "author not found",
			},
		}), nil
	}

	createdPullRequest, err := storage.CreatePullRequest(ctx, transaction,
		pullRequestCreatePostRequest.PullRequestId,
		pullRequestCreatePostRequest.PullRequestName,
		pullRequestCreatePostRequest.AuthorId,
	)
	if err != nil {
		if storage.IsDuplicate(err) {
			return Response(409, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "PR_EXISTS",
					Message: "PullRequest id already exists",
				},
			}), nil
		}
		if storage.IsValueTooLong(err) {
			return Response(400, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "VALUE_TOO_LONG",
					Message: "PR id or title too long, check maximum length limits",
				},
			}), nil
		}
		return Response(500, nil), err
	}

	assignedReviewerIds, err := storage.PickReviewers(ctx, transaction, authorUser.TeamName, []string{authorUser.UserId}, 2)
	if err != nil {
		return Response(500, nil), err
	}
	if err := storage.AddReviewersToPR(ctx, transaction, createdPullRequest.PullRequestId, assignedReviewerIds); err != nil {
		return Response(500, nil), err
	}

	err = transaction.Commit()
	if err != nil {
		return Response(500, nil), err
	}

	openapiPullRequest := PullRequest{
		PullRequestId:     createdPullRequest.PullRequestId,
		PullRequestName:   createdPullRequest.PullRequestName,
		AuthorId:          createdPullRequest.AuthorId,
		Status:            createdPullRequest.Status,
		AssignedReviewers: assignedReviewerIds,
		CreatedAt:         createdPullRequest.CreatedAt,
		MergedAt:          createdPullRequest.MergedAt,
	}

	return Response(201, PullRequestCreatePost201Response{
		Pr: openapiPullRequest,
	}), nil
}

// PullRequestMergePost - Пометить PR как MERGED (идемпотентная операция)
func (s *PullRequestsAPIService) PullRequestMergePost(ctx context.Context, pullRequestMergePostRequest PullRequestMergePostRequest) (ImplResponse, error) {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Response(500, nil), err
	}
	defer transaction.Rollback()

	storagePullRequest, err := storage.GetPullRequest(ctx, transaction, pullRequestMergePostRequest.PullRequestId)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return Response(500, nil), err
		}
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "PullRequest not found",
			},
		}), nil
	}

	mergedPullRequest := storagePullRequest
	if storagePullRequest.Status != "MERGED" {
		mergedPullRequest, err = storage.MergePullRequest(ctx, transaction, storagePullRequest.PullRequestId)
		if err != nil {
			return Response(500, nil), err
		}
	}

	reviewers, err := storage.GetPRReviewers(ctx, transaction, mergedPullRequest.PullRequestId)
	if err != nil {
		return Response(500, nil), err
	}

	err = transaction.Commit()
	if err != nil {
		return Response(500, nil), err
	}

	openapiPullRequest := PullRequest{
		PullRequestId:     mergedPullRequest.PullRequestId,
		PullRequestName:   mergedPullRequest.PullRequestName,
		AuthorId:          mergedPullRequest.AuthorId,
		Status:            mergedPullRequest.Status,
		AssignedReviewers: reviewers,
		CreatedAt:         mergedPullRequest.CreatedAt,
		MergedAt:          mergedPullRequest.MergedAt,
	}

	return Response(200, PullRequestCreatePost201Response{
		Pr: openapiPullRequest,
	}), nil
}

// PullRequestReassignPost - Переназначить конкретного ревьювера на другого из его команды
func (s *PullRequestsAPIService) PullRequestReassignPost(ctx context.Context, pullRequestReassignPostRequest PullRequestReassignPostRequest) (ImplResponse, error) {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Response(500, nil), err
	}
	defer transaction.Rollback()

	storagePullRequest, err := storage.GetPullRequest(ctx, transaction, pullRequestReassignPostRequest.PullRequestId)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return Response(500, nil), err
		}
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "PullRequest not found",
			},
		}), nil
	}

	if storagePullRequest.Status == "MERGED" {
		return Response(409, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "PR_MERGED",
				Message: "cannot reassign on merged PullRequest",
			},
		}), nil
	}

	currentReviewers, err := storage.GetPRReviewers(ctx, transaction, storagePullRequest.PullRequestId)
	if err != nil {
		return Response(500, nil), err
	}

	oldIndex := slices.Index(currentReviewers, pullRequestReassignPostRequest.OldUserId)
	if oldIndex < 0 {
		return Response(409, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_ASSIGNED",
				Message: "reviewer is not assigned to this PullRequest",
			},
		}), nil
	}

	oldReviewerUser, err := storage.GetUser(ctx, transaction, pullRequestReassignPostRequest.OldUserId)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return Response(500, nil), err
		}
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "old reviewer not found",
			},
		}), nil
	}

	excluded := append(currentReviewers, storagePullRequest.AuthorId)
	availableCandidates, err := storage.PickReviewers(ctx, transaction, oldReviewerUser.TeamName, excluded, 1)
	if err != nil {
		return Response(500, nil), err
	}

	if len(availableCandidates) == 0 {
		return Response(409, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NO_CANDIDATE",
				Message: "no active replacement candidate in team",
			},
		}), nil
	}

	newReviewerId := availableCandidates[0]
	err = storage.ReplacePRReviewer(ctx, transaction,
		pullRequestReassignPostRequest.PullRequestId,
		pullRequestReassignPostRequest.OldUserId,
		newReviewerId,
	)
	if err != nil {
		return Response(500, nil), err
	}

	currentReviewers[oldIndex] = newReviewerId

	err = transaction.Commit()
	if err != nil {
		return Response(500, nil), err
	}

	openapiPullRequest := PullRequest{
		PullRequestId:     storagePullRequest.PullRequestId,
		PullRequestName:   storagePullRequest.PullRequestName,
		AuthorId:          storagePullRequest.AuthorId,
		Status:            storagePullRequest.Status,
		AssignedReviewers: currentReviewers,
		CreatedAt:         storagePullRequest.CreatedAt,
		MergedAt:          storagePullRequest.MergedAt,
	}

	return Response(200, PullRequestReassignPost200Response{
		Pr:         openapiPullRequest,
		ReplacedBy: newReviewerId,
	}), nil
}
