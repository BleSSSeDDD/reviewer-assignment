package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/lib/pq"
)

// интерфейс нужен, потому что мы иногда используем функции вне транзакций, например с функцией
// TeamGetGet, мы там просто получаем данные и там не нужна транзакция,
// а иногда используем в контексте транзакции, например в PullRequestCreatePost
type someSqlQuery interface {
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

// структура юзера, поля такие же как в бд, чтобы не тащить его структуру со слоя выше
type StorageUser struct {
	UserId   string
	Username string
	IsActive bool
	TeamName string
}

// такая же структура для пул реквеста
type StoragePullRequest struct {
	PullRequestId   string
	PullRequestName string
	AuthorId        string
	Status          string
	CreatedAt       *time.Time
	MergedAt        *time.Time
}

// инициализируем бд, если всё ок, то возвращается указатель на бд и nil,
// иначе nil и ошибка и надо завершать программу
func InitDB() (db *sql.DB, err error) {
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}

	connect := fmt.Sprintf(
		"host=%s port=%s user=%s dbname=%s sslmode=disable binary_parameters=yes password=%s",
		os.Getenv("DB_HOST"), port, os.Getenv("DB_USER"),
		os.Getenv("DB_NAME"), os.Getenv("DB_PASSWORD"),
	)

	log.Printf("Connecting to DB: host=%s, dbname=%s, user=%s",
		os.Getenv("DB_HOST"), os.Getenv("DB_NAME"), os.Getenv("DB_USER"))

	db, err = sql.Open("postgres", connect)
	if err != nil {
		log.Printf("SQL Open error: %v", err)
		return nil, fmt.Errorf("cant open db: %v", err)
	}

	// Сохраняем соединения между короткими транзакциями.
	db.SetMaxOpenConns(24)
	db.SetMaxIdleConns(24)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.Ping(); err != nil {
		db.Close()
		log.Printf("DB Ping error: %v", err)
		return nil, fmt.Errorf("cant ping db: %v", err)
	}

	log.Printf("Successfully connected to DB")
	return db, nil
}

func IsDuplicate(err error) bool {
	var pgErr *pq.Error
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func IsValueTooLong(err error) bool {
	var pgErr *pq.Error
	return errors.As(err, &pgErr) && pgErr.Code == "22001"
}

// создает команду если её нет, если есть возвращает ошибку
func CreateTeam(ctx context.Context, db someSqlQuery, teamName string) error {
	_, err := db.ExecContext(ctx, `
        INSERT INTO teams (team_name) 
        VALUES ($1)
    `, teamName)
	return err
}

// проверяет существует ли команда в таблице teams
func TeamExists(ctx context.Context, db someSqlQuery, teamName string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM teams WHERE team_name = $1", teamName).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// получает юзера по айди, если его нет то вернет ошибку
func GetUser(ctx context.Context, db someSqlQuery, userId string) (StorageUser, error) {
	var user StorageUser
	err := db.QueryRowContext(ctx, `
        SELECT user_id, user_name, is_active, team_name 
        FROM users 
        WHERE user_id = $1
    `, userId).Scan(&user.UserId, &user.Username, &user.IsActive, &user.TeamName)
	return user, err
}

func CreateOrUpdateUsers(ctx context.Context, db someSqlQuery, teamName string, users []StorageUser) error {
	if len(users) == 0 {
		return nil
	}
	ids := make([]string, len(users))
	names := make([]string, len(users))
	active := make([]bool, len(users))
	for i, user := range users {
		ids[i], names[i], active[i] = user.UserId, user.Username, user.IsActive
	}

	// При пересечении команд блокируем пользователей в одном порядке.
	_, err := db.ExecContext(ctx, `
        INSERT INTO users (user_id, user_name, team_name, is_active)
        SELECT id, name, $1, active
        FROM unnest($2::text[], $3::text[], $4::boolean[]) AS member(id, name, active)
        ORDER BY id
        ON CONFLICT (user_id) DO UPDATE SET
            user_name = EXCLUDED.user_name,
            team_name = EXCLUDED.team_name,
            is_active = EXCLUDED.is_active
    `, teamName, pq.Array(ids), pq.Array(names), pq.Array(active))
	return err
}

func SetUserActive(ctx context.Context, db someSqlQuery, userId string, active bool) (StorageUser, error) {
	var user StorageUser
	err := db.QueryRowContext(ctx, `
        UPDATE users SET is_active = $2
        WHERE user_id = $1
        RETURNING user_id, user_name, is_active, team_name
    `, userId, active).Scan(&user.UserId, &user.Username, &user.IsActive, &user.TeamName)
	return user, err
}

// Если limit не задан, возвращаем все назначения пользователя.
func GetUserReviewPRs(ctx context.Context, db someSqlQuery, userId string, limit, offset int64) ([]StoragePullRequest, error) {
	rows, err := db.QueryContext(ctx, `
        SELECT p.request_id, p.title, p.user_id, p.status
        FROM pull_requests_reviewers r
        JOIN pull_requests p ON p.request_id = r.request_id
        WHERE r.reviewer_id = $1
        ORDER BY r.request_id
        LIMIT NULLIF($2::bigint, 0) OFFSET $3
    `, userId, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []StoragePullRequest
	for rows.Next() {
		var pr StoragePullRequest
		if err := rows.Scan(&pr.PullRequestId, &pr.PullRequestName, &pr.AuthorId, &pr.Status); err != nil {
			return nil, err
		}
		requests = append(requests, pr)
	}
	return requests, rows.Err()
}

// получает всех юзеров команды, если пользователей нет, то пустой слайс
func GetTeamWithMembers(ctx context.Context, db someSqlQuery, teamName string) ([]StorageUser, error) {
	rows, err := db.QueryContext(ctx, `
        SELECT user_id, user_name, is_active, team_name
        FROM users 
        WHERE team_name = $1
    `, teamName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []StorageUser
	for rows.Next() {
		var user StorageUser
		if err := rows.Scan(&user.UserId, &user.Username, &user.IsActive, &user.TeamName); err != nil {
			return nil, err
		}
		members = append(members, user)
	}
	return members, rows.Err()
}

// создает пул реквест если его нет, если есть то ошибка
func CreatePullRequest(ctx context.Context, db someSqlQuery, pullRequestId, title, authorId string) (StoragePullRequest, error) {
	return scanPullRequest(db.QueryRowContext(ctx, `
        INSERT INTO pull_requests (request_id, title, user_id, status)
        VALUES ($1, $2, $3, 'OPEN')
        RETURNING request_id, title, user_id, status, created_at, merged_at
    `, pullRequestId, title, authorId))
}

func PickReviewers(ctx context.Context, db someSqlQuery, teamName string, excluded []string, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
        SELECT user_id FROM users
        WHERE team_name = $1 AND is_active AND user_id <> ALL($2::varchar[])
        ORDER BY random() LIMIT $3
    `, teamName, pq.Array(excluded), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reviewers := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		reviewers = append(reviewers, id)
	}
	return reviewers, rows.Err()
}

func AddReviewersToPR(ctx context.Context, db someSqlQuery, pullRequestId string, reviewerIds []string) error {
	if len(reviewerIds) == 0 {
		return nil
	}
	_, err := db.ExecContext(ctx, `
        INSERT INTO pull_requests_reviewers (request_id, reviewer_id)
        SELECT $1, unnest($2::varchar[])
    `, pullRequestId, pq.Array(reviewerIds))
	return err
}

// Блокируем PR до конца транзакции, чтобы merge и reassign не меняли его одновременно.
func GetPullRequest(ctx context.Context, db someSqlQuery, pullRequestId string) (StoragePullRequest, error) {
	return scanPullRequest(db.QueryRowContext(ctx, `
        SELECT request_id, title, user_id, status, created_at, merged_at
        FROM pull_requests
        WHERE request_id = $1
        FOR UPDATE
    `, pullRequestId))
}

func scanPullRequest(row *sql.Row) (StoragePullRequest, error) {
	var pr StoragePullRequest
	err := row.Scan(&pr.PullRequestId, &pr.PullRequestName, &pr.AuthorId, &pr.Status, &pr.CreatedAt, &pr.MergedAt)
	return pr, err
}

func MergePullRequest(ctx context.Context, db someSqlQuery, pullRequestId string) (StoragePullRequest, error) {
	return scanPullRequest(db.QueryRowContext(ctx, `
        UPDATE pull_requests
        SET status = 'MERGED', merged_at = NOW()
        WHERE request_id = $1
        RETURNING request_id, title, user_id, status, created_at, merged_at
    `, pullRequestId))
}

// получает всех ревьюеров пул реквеста, если пул реквеста нет то пустой слайс
func GetPRReviewers(ctx context.Context, db someSqlQuery, pullRequestId string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
        SELECT reviewer_id 
        FROM pull_requests_reviewers 
        WHERE request_id = $1
    `, pullRequestId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reviewers := make([]string, 0, 2)
	for rows.Next() {
		var reviewerId string
		if err := rows.Scan(&reviewerId); err != nil {
			return nil, err
		}
		reviewers = append(reviewers, reviewerId)
	}
	return reviewers, rows.Err()
}

// Меняем ревьюера в той же транзакции, которая блокирует PR.
func ReplacePRReviewer(ctx context.Context, db someSqlQuery, pullRequestId, oldReviewerId, newReviewerId string) error {
	_, err := db.ExecContext(ctx, `
        UPDATE pull_requests_reviewers SET reviewer_id = $3
        WHERE request_id = $1 AND reviewer_id = $2
    `, pullRequestId, oldReviewerId, newReviewerId)
	return err
}
