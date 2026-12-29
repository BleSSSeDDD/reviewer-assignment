package openapi

import (
	"context"
	"database/sql"

	"github.com/BleSSSeDDD/reviewer-assignment/server/internal/storage"
)

// TeamsAPIService is a service that implements the logic for the TeamsAPIService
// This service should implement the business logic for every endpoint for the TeamsAPI API.
// Include any external packages or services that will be required by this service.
type TeamsAPIService struct {
	db *sql.DB
}

// NewTeamsAPIService creates a default api service
func NewTeamsAPIService(db *sql.DB) *TeamsAPIService {
	return &TeamsAPIService{db: db}
}

// TeamAddPost - Создать команду с участниками (создаёт/обновляет пользователей)
func (s *TeamsAPIService) TeamAddPost(ctx context.Context, team Team) (ImplResponse, error) {
	seen := make(map[string]bool, len(team.Members))
	users := make([]storage.StorageUser, 0, len(team.Members))
	for _, member := range team.Members {
		if seen[member.UserId] {
			return Response(400, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "DUPLICATE_MEMBER",
					Message: "user_id must be unique within the team",
				},
			}), nil
		}
		seen[member.UserId] = true
		users = append(users, storage.StorageUser{
			UserId:   member.UserId,
			Username: member.Username,
			IsActive: *member.IsActive,
		})
	}

	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Response(500, nil), err
	}
	defer transaction.Rollback()

	err = storage.CreateTeam(ctx, transaction, team.TeamName)
	if err != nil {
		if storage.IsDuplicate(err) {
			return Response(409, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "TEAM_EXISTS",
					Message: "team already exists",
				},
			}), nil
		}
		if storage.IsValueTooLong(err) {
			return Response(400, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "VALUE_TOO_LONG",
					Message: "team name too long, maximum 100 characters",
				},
			}), nil
		}
		return Response(500, nil), err
	}

	err = storage.CreateOrUpdateUsers(ctx, transaction, team.TeamName, users)
	if err != nil {
		if storage.IsValueTooLong(err) {
			return Response(400, ErrorResponse{
				Error: ErrorResponseError{
					Code:    "VALUE_TOO_LONG",
					Message: "user_id or username too long, maximum 100 characters",
				},
			}), nil
		}
		return Response(500, nil), err
	}

	err = transaction.Commit()
	if err != nil {
		return Response(500, nil), err
	}

	return Response(201, TeamAddPost201Response{
		Team: team,
	}), nil
}

// TeamGetGet - Получить команду с участниками
func (s *TeamsAPIService) TeamGetGet(ctx context.Context, teamName string) (ImplResponse, error) {
	exists, err := storage.TeamExists(ctx, s.db, teamName)
	if err != nil {
		return Response(500, nil), err
	}
	if !exists {
		return Response(404, ErrorResponse{
			Error: ErrorResponseError{
				Code:    "NOT_FOUND",
				Message: "team not found",
			},
		}), nil
	}

	storageMembers, err := storage.GetTeamWithMembers(ctx, s.db, teamName)
	if err != nil {
		return Response(500, nil), err
	}

	openapiMembers := make([]TeamMember, 0, len(storageMembers))
	for _, storageMember := range storageMembers {
		openapiMembers = append(openapiMembers, TeamMember{
			UserId:   storageMember.UserId,
			Username: storageMember.Username,
			IsActive: &storageMember.IsActive,
		})
	}

	return Response(200, Team{
		TeamName: teamName,
		Members:  openapiMembers,
	}), nil
}
