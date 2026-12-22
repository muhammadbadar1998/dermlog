package store

import (
	"context"
	"database/sql"
	"errors"
)

// HealthConnection stores per-user encrypted Google Health / Fitbit OAuth tokens.
type HealthConnection struct {
	UserID          string `json:"-"`
	Provider        string `json:"provider"`
	EncryptedTokens string `json:"-"`
	Scopes          string `json:"scopes"`
	ConnectedAt     string `json:"connected_at"`
	LastSyncedAt    string `json:"last_synced_at,omitempty"`
	UpdatedAt       string `json:"updated_at"`
}

// UpsertHealthConnection creates or updates a user's encrypted health connection.
func (s *Store) UpsertHealthConnection(ctx context.Context, userID, provider, encryptedTokens, scopes string) error {
	if provider == "" {
		provider = "google_health"
	}
	now := nowUTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO health_connections (user_id, provider, encrypted_tokens, scopes, connected_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			provider = excluded.provider,
			encrypted_tokens = excluded.encrypted_tokens,
			scopes = excluded.scopes,
			updated_at = excluded.updated_at`,
		userID, provider, encryptedTokens, scopes, now, now,
	)
	return err
}

// GetHealthConnection fetches a user's health connection, returning ErrNotFound if unconnected.
func (s *Store) GetHealthConnection(ctx context.Context, userID string) (*HealthConnection, error) {
	var hc HealthConnection
	var lastSynced sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, provider, encrypted_tokens, scopes, connected_at, last_synced_at, updated_at
		FROM health_connections WHERE user_id = ?`, userID,
	).Scan(&hc.UserID, &hc.Provider, &hc.EncryptedTokens, &hc.Scopes, &hc.ConnectedAt, &lastSynced, &hc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastSynced.Valid {
		hc.LastSyncedAt = lastSynced.String
	}
	return &hc, nil
}

// TouchHealthSynced records the latest successful sync timestamp for userID.
func (s *Store) TouchHealthSynced(ctx context.Context, userID string) error {
	now := nowUTC()
	_, err := s.db.ExecContext(ctx, `
		UPDATE health_connections SET last_synced_at = ?, updated_at = ? WHERE user_id = ?`,
		now, now, userID,
	)
	return err
}

// DeleteHealthConnection removes a user's health connection.
func (s *Store) DeleteHealthConnection(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM health_connections WHERE user_id = ?`, userID)
	return err
}
