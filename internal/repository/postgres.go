// Package repository persists loyalty system data in PostgreSQL.
package repository

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"time"

	"github.com/pressly/goose/v3"
)

// ErrLoginTaken reports that another account already uses the login.
var ErrLoginTaken = errors.New("login already taken")

//go:embed migrations/*.sql
var migrations embed.FS

// Postgres implements the persistent storage for the loyalty system.
type Postgres struct {
	db *sql.DB
}

// NewPostgres applies schema migrations and creates the repository.
func NewPostgres(ctx context.Context, db *sql.DB) (*Postgres, error) {
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return nil, err
	}
	if err := goose.UpContext(ctx, db, "migrations"); err != nil {
		return nil, err
	}
	return &Postgres{db: db}, nil
}

// Register creates an account and its first session in a single transaction.
func (p *Postgres) Register(ctx context.Context, login string, passwordHash, tokenHash []byte, expiresAt time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO users (login, password_hash) VALUES ($1, $2)
		ON CONFLICT (login) DO NOTHING RETURNING id
	`, login, passwordHash).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLoginTaken
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)
	`, tokenHash, userID, expiresAt); err != nil {
		return err
	}
	return tx.Commit()
}

// Credentials returns the account ID and password hash for the given login.
func (p *Postgres) Credentials(ctx context.Context, login string) (int64, []byte, error) {
	var id int64
	var hash []byte
	err := p.db.QueryRowContext(ctx, "SELECT id, password_hash FROM users WHERE login = $1", login).Scan(&id, &hash)
	return id, hash, err
}

// CreateSession stores a new authenticated session.
func (p *Postgres) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	_, err := p.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)", tokenHash, userID, expiresAt)
	return err
}

// SessionUser returns the ID of the owner of a valid session.
func (p *Postgres) SessionUser(ctx context.Context, tokenHash []byte) (int64, error) {
	var id int64
	err := p.db.QueryRowContext(ctx, "SELECT user_id FROM sessions WHERE token_hash = $1 AND expires_at > NOW()", tokenHash).Scan(&id)
	return id, err
}
