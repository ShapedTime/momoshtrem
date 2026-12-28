package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AppSecret is a stored secret, sealed (internal/secret). Only its owner
// opens it.
type AppSecret struct {
	Sealed    []byte
	UpdatedAt time.Time
}

// AppSecretRepository stores the secrets saved in the app (app_secrets),
// one row per name. It takes and answers sealed bytes only: a plaintext
// never reaches it.
type AppSecretRepository struct {
	db *DB
}

// NewAppSecretRepository creates a repository for the app's secrets.
func NewAppSecretRepository(db *DB) *AppSecretRepository {
	return &AppSecretRepository{db: db}
}

// AppSecret returns the secret stored under name; nil when there's none.
func (r *AppSecretRepository) AppSecret(ctx context.Context, name string) (*AppSecret, error) {
	var s AppSecret
	err := r.db.QueryRowContext(ctx, `SELECT value_enc, updated_at FROM app_secrets WHERE name = $1`, name).
		Scan(&s.Sealed, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the secret %q: %w", name, err)
	}
	return &s, nil
}

// PutAppSecret stores the sealed secret under name, replacing any earlier
// one, and answers when.
func (r *AppSecretRepository) PutAppSecret(ctx context.Context, name string, sealed []byte) (time.Time, error) {
	var at time.Time
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO app_secrets (name, value_enc, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (name) DO UPDATE SET value_enc = EXCLUDED.value_enc, updated_at = NOW()
		RETURNING updated_at
	`, name, sealed).Scan(&at)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to store the secret %q: %w", name, err)
	}
	return at, nil
}

// DeleteAppSecret removes the secret under name; none is fine.
func (r *AppSecretRepository) DeleteAppSecret(ctx context.Context, name string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM app_secrets WHERE name = $1`, name); err != nil {
		return fmt.Errorf("failed to delete the secret %q: %w", name, err)
	}
	return nil
}
