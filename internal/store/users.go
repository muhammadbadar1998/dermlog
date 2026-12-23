package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// User represents an authenticated DermLog user.
type User struct {
	ID          string `json:"id"`
	GoogleSub   string `json:"-"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	AvatarURL   string `json:"avatar_url"`
	Role        string `json:"role"`
	Active      bool     `json:"active"`
	WeatherCity string   `json:"weather_city"`
	WeatherLat  *float64 `json:"weather_lat"`
	WeatherLon  *float64 `json:"weather_lon"`
	Theme       string   `json:"theme"`
	CreatedAt   string   `json:"created_at"`
	LastLoginAt string `json:"last_login_at"`
}

// OAuthIdentity holds verified identity claims from Google OAuth (or local dev login).
type OAuthIdentity struct {
	GoogleSub string
	Email     string
	Name      string
	AvatarURL string
}

// Invite represents an email allowlist entry or one-time invite link.
type Invite struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	HasToken  bool   `json:"has_token"`
	Role      string `json:"role"`
	Note      string `json:"note"`
	InvitedBy string `json:"invited_by"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
	UsedAt    string `json:"used_at"`
	UsedBy    string `json:"used_by"`
	RevokedAt string `json:"revoked_at"`
	Status    string `json:"status"` // pending | used | revoked | expired
}

// AuthorizeAndUpsertOAuthUser checks invite-only authorization rules and creates
// or updates the user atomically inside a SQLite transaction.
func (s *Store) AuthorizeAndUpsertOAuthUser(
	ctx context.Context,
	id OAuthIdentity,
	inviteToken string,
	adminEmails map[string]bool,
) (*User, error) {
	email := strings.ToLower(strings.TrimSpace(id.Email))
	if email == "" {
		return nil, ErrInvalidInput
	}
	googleSub := strings.TrimSpace(id.GoogleSub)
	name := strings.TrimSpace(id.Name)
	avatarURL := strings.TrimSpace(id.AvatarURL)
	inviteToken = strings.TrimSpace(inviteToken)
	now := nowUTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Check existing user by google_sub first, then by email.
	var existing *User
	if googleSub != "" {
		existing, err = scanUserRow(tx.QueryRowContext(ctx, `
			SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
			FROM users WHERE google_sub = ?`, googleSub))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if existing == nil {
		existing, err = scanUserRow(tx.QueryRowContext(ctx, `
			SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
			FROM users WHERE LOWER(email) = ?`, email))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if existing != nil {
		if !existing.Active {
			return nil, ErrAccountDisabled
		}
		role := existing.Role
		if adminEmails[email] {
			role = "admin"
		}
		subToStore := existing.GoogleSub
		if googleSub != "" {
			subToStore = googleSub
		}
		nameToStore := existing.Name
		if name != "" {
			nameToStore = name
		}
		avatarToStore := existing.AvatarURL
		if avatarURL != "" {
			avatarToStore = avatarURL
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET google_sub = ?, email = ?, name = ?, avatar_url = ?, role = ?, last_login_at = ?
			WHERE id = ?`,
			nullableString(subToStore), email, nameToStore, avatarToStore, role, now, existing.ID,
		); err != nil {
			return nil, err
		}

		existing.GoogleSub = subToStore
		existing.Email = email
		existing.Name = nameToStore
		existing.AvatarURL = avatarToStore
		existing.Role = role
		existing.LastLoginAt = now

		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return existing, nil
	}

	// 2. New user: check bootstrap ADMIN_EMAILS.
	if adminEmails[email] {
		u := &User{
			ID:          newID(),
			GoogleSub:   googleSub,
			Email:       email,
			Name:        name,
			AvatarURL:   avatarURL,
			Role:        "admin",
			Active:      true,
			CreatedAt:   now,
			LastLoginAt: now,
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO users (id, google_sub, email, name, avatar_url, role, active, created_at, last_login_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`,
			u.ID, nullableString(u.GoogleSub), u.Email, u.Name, u.AvatarURL, u.Role, u.CreatedAt, u.LastLoginAt,
		); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return u, nil
	}

	// 3. New user with explicit invite link token.
	if inviteToken != "" {
		tokHash := hashToken(inviteToken)
		var invID, invRole string
		var invEmail sql.NullString
		err := tx.QueryRowContext(ctx, `
			SELECT id, email, role FROM invites
			WHERE token_hash = ?
			  AND used_at IS NULL
			  AND revoked_at IS NULL
			  AND (expires_at IS NULL OR expires_at > ?)`,
			tokHash, now,
		).Scan(&invID, &invEmail, &invRole)
		if err == nil {
			if invEmail.Valid && strings.TrimSpace(invEmail.String) != "" &&
				!strings.EqualFold(strings.TrimSpace(invEmail.String), email) {
				return nil, ErrNotInvited
			}
			u, err := insertInvitedUser(ctx, tx, invID, invRole, googleSub, email, name, avatarURL, now)
			if err != nil {
				return nil, err
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			return u, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// Fall through to email allowlist check in case the token was already used/expired
		// while a valid email invite also exists.
	}

	// 4. New user via email allowlist invite.
	var invID, invRole string
	err = tx.QueryRowContext(ctx, `
		SELECT id, role FROM invites
		WHERE LOWER(email) = ?
		  AND used_at IS NULL
		  AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > ?)
		ORDER BY created_at DESC
		LIMIT 1`,
		email, now,
	).Scan(&invID, &invRole)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotInvited
	}
	if err != nil {
		return nil, err
	}

	u, err := insertInvitedUser(ctx, tx, invID, invRole, googleSub, email, name, avatarURL, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return u, nil
}

func insertInvitedUser(
	ctx context.Context,
	tx *sql.Tx,
	inviteID, role, googleSub, email, name, avatarURL, now string,
) (*User, error) {
	if role != "admin" {
		role = "user"
	}
	u := &User{
		ID:          newID(),
		GoogleSub:   googleSub,
		Email:       email,
		Name:        name,
		AvatarURL:   avatarURL,
		Role:        role,
		Active:      true,
		Theme:       "light",
		CreatedAt:   now,
		LastLoginAt: now,
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, google_sub, email, name, avatar_url, role, active, created_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		u.ID, nullableString(u.GoogleSub), u.Email, u.Name, u.AvatarURL, u.Role, u.CreatedAt, u.LastLoginAt,
	); err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE invites SET used_at = ?, used_by = ?
		WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL`,
		now, u.ID, inviteID,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotInvited
	}
	return u, nil
}

func scanUserRow(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var googleSub sql.NullString
	var activeInt int
	var wLat, wLon sql.NullFloat64
	if err := row.Scan(
		&u.ID, &googleSub, &u.Email, &u.Name, &u.AvatarURL,
		&u.Role, &activeInt, &u.WeatherCity, &wLat, &wLon, &u.Theme, &u.CreatedAt, &u.LastLoginAt,
	); err != nil {
		return nil, err
	}
	if u.Theme != "dark" && u.Theme != "auto" {
		u.Theme = "light"
	}
	u.GoogleSub = fromNullString(googleSub)
	u.Active = activeInt != 0
	u.WeatherLat = fromNullFloat(wLat)
	u.WeatherLon = fromNullFloat(wLon)
	return &u, nil
}

// UpdateUserWeatherLocation saves (or clears when city is empty / coords nil) the user's weather city.
func (s *Store) UpdateUserWeatherLocation(ctx context.Context, userID, city string, lat, lon *float64) (*User, error) {
	city = strings.TrimSpace(city)
	if len(city) > 120 {
		city = city[:120]
	}
	if lat == nil || lon == nil || city == "" {
		city = ""
		lat = nil
		lon = nil
	} else {
		if *lat < -90 || *lat > 90 || *lon < -180 || *lon > 180 {
			return nil, fmt.Errorf("%w: invalid coordinates", ErrInvalidInput)
		}
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET weather_city = ?, weather_lat = ?, weather_lon = ? WHERE id = ?`,
		city, nullableFloat(lat), nullableFloat(lon), userID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return scanUserRow(s.db.QueryRowContext(ctx, `
		SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
		FROM users WHERE id = ?`, userID))
}

// UpdateUserTheme saves the user's UI theme preference ('light', 'dark', or 'auto').
func (s *Store) UpdateUserTheme(ctx context.Context, userID, theme string) (*User, error) {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme != "light" && theme != "dark" && theme != "auto" {
		return nil, fmt.Errorf("%w: theme must be 'light', 'dark', or 'auto'", ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET theme = ? WHERE id = ?`, theme, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return scanUserRow(s.db.QueryRowContext(ctx, `
		SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
		FROM users WHERE id = ?`, userID))
}

// ListUsers returns all users ordered by creation time descending.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
		FROM users ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]User, 0)
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// SetUserActive activates or deactivates a user account. When deactivated,
// all active sessions for that user are revoked immediately.
func (s *Store) SetUserActive(ctx context.Context, userID string, active bool) (*User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	activeInt := 0
	if active {
		activeInt = 1
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET active = ? WHERE id = ?`, activeInt, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if !active {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, nowUTC(), userID); err != nil {
			return nil, err
		}
	}
	u, err := scanUserRow(tx.QueryRowContext(ctx, `
		SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
		FROM users WHERE id = ?`, userID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return u, nil
}

// SetUserRole updates a user's role ('user' or 'admin').
func (s *Store) SetUserRole(ctx context.Context, userID, role string) (*User, error) {
	if role != "user" && role != "admin" {
		return nil, fmt.Errorf("%w: invalid role", ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return scanUserRow(s.db.QueryRowContext(ctx, `
		SELECT id, google_sub, email, name, avatar_url, role, active, weather_city, weather_lat, weather_lon, theme, created_at, last_login_at
		FROM users WHERE id = ?`, userID))
}

// CreateEmailInvite adds an email allowlist invite.
func (s *Store) CreateEmailInvite(ctx context.Context, email, role, note, invitedBy string, expiresIn time.Duration) (*Invite, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, fmt.Errorf("%w: valid email is required", ErrInvalidInput)
	}
	if role != "admin" {
		role = "user"
	}
	now := nowUTC()
	var expiresAt sql.NullString
	if expiresIn > 0 {
		expiresAt = sql.NullString{String: time.Now().UTC().Add(expiresIn).Format(time.RFC3339Nano), Valid: true}
	}

	inv := &Invite{
		ID:        newID(),
		Email:     email,
		HasToken:  false,
		Role:      role,
		Note:      strings.TrimSpace(note),
		InvitedBy: invitedBy,
		CreatedAt: now,
		ExpiresAt: fromNullString(expiresAt),
		Status:    "pending",
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO invites (id, email, token_hash, role, note, invited_by, created_at, expires_at)
		VALUES (?, ?, NULL, ?, ?, ?, ?, ?)`,
		inv.ID, inv.Email, inv.Role, inv.Note, nullableString(inv.InvitedBy), inv.CreatedAt, expiresAt,
	); err != nil {
		return nil, err
	}
	return inv, nil
}

// CreateLinkInvite generates a one-time invite link token (returned once in plaintext)
// and stores only its SHA-256 hash. Optionally restricts the link to a specific email.
func (s *Store) CreateLinkInvite(ctx context.Context, optionalEmail, role, note, invitedBy string, expiresIn time.Duration) (*Invite, string, error) {
	email := strings.ToLower(strings.TrimSpace(optionalEmail))
	if role != "admin" {
		role = "user"
	}
	rawToken, err := randomToken(24)
	if err != nil {
		return nil, "", err
	}
	tokHash := hashToken(rawToken)
	now := nowUTC()
	var expiresAt sql.NullString
	if expiresIn > 0 {
		expiresAt = sql.NullString{String: time.Now().UTC().Add(expiresIn).Format(time.RFC3339Nano), Valid: true}
	}

	inv := &Invite{
		ID:        newID(),
		Email:     email,
		HasToken:  true,
		Role:      role,
		Note:      strings.TrimSpace(note),
		InvitedBy: invitedBy,
		CreatedAt: now,
		ExpiresAt: fromNullString(expiresAt),
		Status:    "pending",
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO invites (id, email, token_hash, role, note, invited_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, nullableString(inv.Email), tokHash, inv.Role, inv.Note, nullableString(inv.InvitedBy), inv.CreatedAt, expiresAt,
	); err != nil {
		return nil, "", err
	}
	return inv, rawToken, nil
}

// ListInvites returns all invites ordered newest first with computed status.
func (s *Store) ListInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, email, token_hash, role, note, invited_by, created_at, expires_at, used_at, used_by, revoked_at
		FROM invites ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now().UTC()
	out := make([]Invite, 0)
	for rows.Next() {
		var inv Invite
		var email, tokHash, invitedBy, expiresAt, usedAt, usedBy, revokedAt sql.NullString
		if err := rows.Scan(
			&inv.ID, &email, &tokHash, &inv.Role, &inv.Note, &invitedBy,
			&inv.CreatedAt, &expiresAt, &usedAt, &usedBy, &revokedAt,
		); err != nil {
			return nil, err
		}
		inv.Email = fromNullString(email)
		inv.HasToken = tokHash.Valid && tokHash.String != ""
		inv.InvitedBy = fromNullString(invitedBy)
		inv.ExpiresAt = fromNullString(expiresAt)
		inv.UsedAt = fromNullString(usedAt)
		inv.UsedBy = fromNullString(usedBy)
		inv.RevokedAt = fromNullString(revokedAt)
		inv.Status = computeInviteStatus(inv.UsedAt, inv.RevokedAt, inv.ExpiresAt, now)
		out = append(out, inv)
	}
	return out, rows.Err()
}

func computeInviteStatus(usedAt, revokedAt, expiresAt string, now time.Time) string {
	if usedAt != "" {
		return "used"
	}
	if revokedAt != "" {
		return "revoked"
	}
	if expiresAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, expiresAt); err == nil && !t.After(now) {
			return "expired"
		}
	}
	return "pending"
}

// RevokeInvite revokes an unused invite.
func (s *Store) RevokeInvite(ctx context.Context, inviteID string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE invites SET revoked_at = ? WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL`,
		nowUTC(), inviteID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM invites WHERE id = ?`, inviteID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
	}
	return nil
}

// CreateSession inserts a new session storing only the SHA-256 hash of the token.
func (s *Store) CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	exp := now.Add(ttl)
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, expires_at, user_agent)
		VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), userID, now.Format(time.RFC3339Nano), exp.Format(time.RFC3339Nano), userAgent,
	); err != nil {
		return "", err
	}
	return token, nil
}

// GetUserBySessionToken looks up an active user for a non-expired session token.
func (s *Store) GetUserBySessionToken(ctx context.Context, token string) (*User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, ErrNotFound
	}
	u, err := scanUserRow(s.db.QueryRowContext(ctx, `
		SELECT u.id, u.google_sub, u.email, u.name, u.avatar_url, u.role, u.active, u.weather_city, u.weather_lat, u.weather_lon, u.theme, u.created_at, u.last_login_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ? AND u.active = 1`,
		hashToken(token), nowUTC(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// DeleteSession deletes a single session token.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// DeleteUserSessions deletes all sessions for a user.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// PruneExpiredSessions removes expired session rows.
func (s *Store) PruneExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, nowUTC())
	return err
}
