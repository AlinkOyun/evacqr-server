package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidCredentials = errors.New("неверный логин или пароль")
	ErrNoSession          = errors.New("сессия не найдена или истекла")
	ErrUserExists         = errors.New("пользователь с таким логином уже существует")
)

const MinPasswordLen = 10

type User struct {
	ID       int64    `json:"id"`
	Username string   `json:"username"`
	Roles    []string `json:"roles"`
}

func (u User) HasRole(name string) bool {
	for _, r := range u.Roles {
		if r == name {
			return true
		}
	}
	return false
}

type Session struct {
	User      User
	CSRFToken string
	ExpiresAt time.Time
}

type Store struct {
	pool *pgxpool.Pool
	ttl  time.Duration
}

func NewStore(pool *pgxpool.Pool, ttl time.Duration) *Store {
	return &Store{pool: pool, ttl: ttl}
}

func randToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// Хеш-пустышка выравнивает время ответа для несуществующих логинов.
func dummy() string {
	dummyOnce.Do(func() { dummyHash, _ = HashPassword("dummy-password-for-timing") })
	return dummyHash
}

func (s *Store) Authenticate(ctx context.Context, username, password string) (*User, error) {
	var (
		u      User
		hash   string
		active bool
	)
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, password_hash, is_active FROM users WHERE lower(username) = lower($1)`,
		username).Scan(&u.ID, &u.Username, &hash, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = VerifyPassword(password, dummy())
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	ok, err := VerifyPassword(password, hash)
	if err != nil || !ok || !active {
		return nil, ErrInvalidCredentials
	}
	u.Roles, err = s.roles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) roles(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT r.name FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE ur.user_id = $1 ORDER BY r.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		roles = append(roles, n)
	}
	return roles, rows.Err()
}

// CreateSession создаёт сессию; в cookie отдаётся token, в БД хранится только его хеш.
func (s *Store) CreateSession(ctx context.Context, userID int64, userAgent string) (token, csrf string, expires time.Time, err error) {
	if token, err = randToken(32); err != nil {
		return
	}
	if csrf, err = randToken(24); err != nil {
		return
	}
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	userAgent = strings.ToValidUTF8(userAgent, "")
	expires = time.Now().Add(s.ttl)
	_, err = s.pool.Exec(ctx,
		`INSERT INTO sessions (id, user_id, csrf_token, user_agent, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		hashToken(token), userID, csrf, userAgent, expires)
	return
}

func (s *Store) LookupSession(ctx context.Context, token string) (*Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT s.csrf_token, s.expires_at, u.id, u.username
		FROM sessions s
		JOIN users u ON u.id = s.user_id AND u.is_active
		WHERE s.id = $1 AND s.expires_at > now()`, hashToken(token)).
		Scan(&sess.CSRFToken, &sess.ExpiresAt, &sess.User.ID, &sess.User.Username)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	sess.User.Roles, err = s.roles(ctx, sess.User.ID)
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, hashToken(token))
	return err
}

func (s *Store) PurgeExpired(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return tag.RowsAffected(), err
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser создаёт пользователя с указанными ролями. Используется командой create-admin.
func (s *Store) CreateUser(ctx context.Context, username, password string, roles ...string) (int64, error) {
	username = strings.TrimSpace(username)
	if n := utf8.RuneCountInString(username); n < 3 || n > 64 {
		return 0, errors.New("логин должен содержать от 3 до 64 символов")
	}
	if utf8.RuneCountInString(password) < MinPasswordLen {
		return 0, fmt.Errorf("пароль должен содержать не менее %d символов", MinPasswordLen)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE lower(username) = lower($1))`, username).Scan(&exists); err != nil {
		return 0, err
	}
	if exists {
		return 0, ErrUserExists
	}
	var id int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO users (username, password_hash) VALUES ($1, $2) RETURNING id`, username, hash).Scan(&id); err != nil {
		return 0, err
	}
	for _, role := range roles {
		tag, err := tx.Exec(ctx,
			`INSERT INTO user_roles (user_id, role_id) SELECT $1, id FROM roles WHERE name = $2`, id, role)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, fmt.Errorf("неизвестная роль %q", role)
		}
	}
	return id, tx.Commit(ctx)
}
