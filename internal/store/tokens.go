package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OAuthClient represents a dynamically registered MCP OAuth 2.1 public client.
type OAuthClient struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	GrantTypes   []string `json:"grant_types"`
	CreatedAt    string   `json:"created_at"`
}

// OAuthCode represents a single-use PKCE authorization code.
type OAuthCode struct {
	ClientID            string
	UserID              string
	RedirectURI         string
	Scope               string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
	ExpiresAt           string
}

// APIToken represents a revocable personal API token or OAuth access/refresh token pair.
// Raw tokens and hashes are never serialized.
type APIToken struct {
	ID         string `json:"id"`
	UserID     string `json:"-"`
	Name       string `json:"name"`
	ClientID   string `json:"client_id,omitempty"`
	Scope      string `json:"scope"`
	TokenType  string `json:"token_type"` // "personal" | "oauth"
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	RevokedAt  string `json:"revoked_at,omitempty"`
}

// CreateOAuthClient stores a newly registered OAuth 2.1 client.
func (s *Store) CreateOAuthClient(ctx context.Context, clientName string, redirectURIs, grantTypes []string) (*OAuthClient, error) {
	if len(redirectURIs) == 0 {
		return nil, fmt.Errorf("%w: at least one redirect_uri is required", ErrInvalidInput)
	}
	if len(grantTypes) == 0 {
		grantTypes = []string{"authorization_code", "refresh_token"}
	}
	clientName = strings.TrimSpace(clientName)
	if clientName == "" {
		clientName = "Connected AI Agent"
	}
	if len(clientName) > 100 {
		clientName = clientName[:100]
	}

	c := &OAuthClient{
		ClientID:     "dlm_client_" + newID(),
		ClientName:   clientName,
		RedirectURIs: cleanStringSlice(redirectURIs),
		GrantTypes:   cleanStringSlice(grantTypes),
		CreatedAt:    nowUTC(),
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO oauth_clients (client_id, client_name, redirect_uris_json, grant_types_json, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		c.ClientID, c.ClientName, encodeStringSlice(c.RedirectURIs), encodeStringSlice(c.GrantTypes), c.CreatedAt,
	); err != nil {
		return nil, err
	}
	return c, nil
}

// GetOAuthClient fetches a registered OAuth client by ID.
func (s *Store) GetOAuthClient(ctx context.Context, clientID string) (*OAuthClient, error) {
	var c OAuthClient
	var redirJ, grantJ string
	err := s.db.QueryRowContext(ctx, `
		SELECT client_id, client_name, redirect_uris_json, grant_types_json, created_at
		FROM oauth_clients WHERE client_id = ?`, strings.TrimSpace(clientID),
	).Scan(&c.ClientID, &c.ClientName, &redirJ, &grantJ, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.RedirectURIs = decodeStringSlice(redirJ)
	c.GrantTypes = decodeStringSlice(grantJ)
	return &c, nil
}

// CreateOAuthCode generates a single-use authorization code (5-minute TTL) storing only its SHA-256 hash.
func (s *Store) CreateOAuthCode(ctx context.Context, in OAuthCode) (string, error) {
	raw, err := randomToken(24)
	if err != nil {
		return "", err
	}
	exp := time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO oauth_codes (
			code_hash, client_id, user_id, redirect_uri, scope,
			code_challenge, code_challenge_method, resource, expires_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hashToken(raw), in.ClientID, in.UserID, in.RedirectURI, in.Scope,
		in.CodeChallenge, in.CodeChallengeMethod, in.Resource, exp,
	); err != nil {
		return "", err
	}
	return raw, nil
}

// ConsumeOAuthCode atomically validates and marks an authorization code as used.
func (s *Store) ConsumeOAuthCode(ctx context.Context, rawCode, clientID, redirectURI string) (*OAuthCode, error) {
	if strings.TrimSpace(rawCode) == "" {
		return nil, ErrNotFound
	}
	now := nowUTC()
	codeHash := hashToken(rawCode)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var out OAuthCode
	err = tx.QueryRowContext(ctx, `
		SELECT client_id, user_id, redirect_uri, scope, code_challenge, code_challenge_method, resource, expires_at
		FROM oauth_codes
		WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?`,
		codeHash, now,
	).Scan(
		&out.ClientID, &out.UserID, &out.RedirectURI, &out.Scope,
		&out.CodeChallenge, &out.CodeChallengeMethod, &out.Resource, &out.ExpiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if out.ClientID != clientID || out.RedirectURI != redirectURI {
		return nil, ErrInvalidInput
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE oauth_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL`,
		now, codeHash,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePersonalToken creates a static Bearer token (`dlm_<48hex>`) for CLI/agent configs.
func (s *Store) CreatePersonalToken(ctx context.Context, userID, name string, expiresIn time.Duration) (*APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", fmt.Errorf("%w: token name is required", ErrInvalidInput)
	}
	if len(name) > 80 {
		name = name[:80]
	}
	randPart, err := randomToken(24)
	if err != nil {
		return nil, "", err
	}
	rawToken := "dlm_" + randPart
	now := nowUTC()
	var expiresAt sql.NullString
	if expiresIn > 0 {
		expiresAt = sql.NullString{String: time.Now().UTC().Add(expiresIn).Format(time.RFC3339Nano), Valid: true}
	}

	tok := &APIToken{
		ID:        newID(),
		UserID:    userID,
		Name:      name,
		Scope:     "read write",
		TokenType: "personal",
		CreatedAt: now,
		ExpiresAt: fromNullString(expiresAt),
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_hash, refresh_hash, client_id, scope, token_type, created_at, expires_at)
		VALUES (?, ?, ?, ?, NULL, NULL, ?, 'personal', ?, ?)`,
		tok.ID, tok.UserID, tok.Name, hashToken(rawToken), tok.Scope, tok.CreatedAt, expiresAt,
	); err != nil {
		return nil, "", err
	}
	return tok, rawToken, nil
}

// CreateOAuthTokenPair creates a revocable OAuth access + refresh token pair.
func (s *Store) CreateOAuthTokenPair(ctx context.Context, userID, clientID, clientName, scope string, accessTTL time.Duration) (*APIToken, string, string, error) {
	accRand, err := randomToken(24)
	if err != nil {
		return nil, "", "", err
	}
	refRand, err := randomToken(24)
	if err != nil {
		return nil, "", "", err
	}
	accessToken := "dlm_at_" + accRand
	refreshToken := "dlm_rt_" + refRand

	name := strings.TrimSpace(clientName)
	if name == "" {
		name = "Connected AI Agent"
	}
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = "read write"
	}
	if accessTTL <= 0 {
		accessTTL = 24 * time.Hour
	}

	now := nowUTC()
	exp := time.Now().UTC().Add(accessTTL).Format(time.RFC3339Nano)
	tok := &APIToken{
		ID:        newID(),
		UserID:    userID,
		Name:      name,
		ClientID:  clientID,
		Scope:     scope,
		TokenType: "oauth",
		CreatedAt: now,
		ExpiresAt: exp,
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_hash, refresh_hash, client_id, scope, token_type, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'oauth', ?, ?)`,
		tok.ID, tok.UserID, tok.Name, hashToken(accessToken), hashToken(refreshToken),
		nullableString(clientID), tok.Scope, tok.CreatedAt, exp,
	); err != nil {
		return nil, "", "", err
	}
	return tok, accessToken, refreshToken, nil
}

// RefreshOAuthToken rotates both access and refresh tokens for a valid, unrevoked OAuth grant.
func (s *Store) RefreshOAuthToken(ctx context.Context, clientID, rawRefreshToken string, accessTTL time.Duration) (*APIToken, string, string, error) {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return nil, "", "", ErrNotFound
	}
	if accessTTL <= 0 {
		accessTTL = 24 * time.Hour
	}
	refHash := hashToken(rawRefreshToken)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", "", err
	}
	defer func() { _ = tx.Rollback() }()

	var tok APIToken
	var dbClientID sql.NullString
	var lastUsed, expiresAt, revokedAt sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT t.id, t.user_id, t.name, t.client_id, t.scope, t.token_type, t.created_at, t.last_used_at, t.expires_at, t.revoked_at
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.refresh_hash = ? AND t.revoked_at IS NULL AND u.active = 1`,
		refHash,
	).Scan(
		&tok.ID, &tok.UserID, &tok.Name, &dbClientID, &tok.Scope, &tok.TokenType,
		&tok.CreatedAt, &lastUsed, &expiresAt, &revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", ErrNotFound
	}
	if err != nil {
		return nil, "", "", err
	}
	tok.ClientID = fromNullString(dbClientID)
	if clientID != "" && tok.ClientID != "" && tok.ClientID != clientID {
		return nil, "", "", ErrInvalidInput
	}

	accRand, err := randomToken(24)
	if err != nil {
		return nil, "", "", err
	}
	newRefRand, err := randomToken(24)
	if err != nil {
		return nil, "", "", err
	}
	newAccess := "dlm_at_" + accRand
	newRefresh := "dlm_rt_" + newRefRand
	newExp := time.Now().UTC().Add(accessTTL).Format(time.RFC3339Nano)
	now := nowUTC()

	if _, err := tx.ExecContext(ctx, `
		UPDATE api_tokens
		SET token_hash = ?, refresh_hash = ?, expires_at = ?, last_used_at = ?
		WHERE id = ? AND revoked_at IS NULL`,
		hashToken(newAccess), hashToken(newRefresh), newExp, now, tok.ID,
	); err != nil {
		return nil, "", "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", "", err
	}
	tok.ExpiresAt = newExp
	tok.LastUsedAt = now
	return &tok, newAccess, newRefresh, nil
}

// GetUserByAPIToken resolves an active user from a Bearer API or OAuth access token.
func (s *Store) GetUserByAPIToken(ctx context.Context, rawToken string) (*User, *APIToken, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, nil, ErrNotFound
	}
	now := nowUTC()
	tokHash := hashToken(rawToken)

	var u User
	var googleSub sql.NullString
	var activeInt int
	var wLat, wLon sql.NullFloat64
	var tok APIToken
	var clientID, lastUsed, expiresAt sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.google_sub, u.email, u.name, u.avatar_url, u.role, u.active, u.weather_city, u.weather_lat, u.weather_lon, u.theme, u.created_at, u.last_login_at,
		       t.id, t.user_id, t.name, t.client_id, t.scope, t.token_type, t.created_at, t.last_used_at, t.expires_at
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ?
		  AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > ?)
		  AND u.active = 1`,
		tokHash, now,
	).Scan(
		&u.ID, &googleSub, &u.Email, &u.Name, &u.AvatarURL, &u.Role, &activeInt, &u.WeatherCity, &wLat, &wLon, &u.Theme, &u.CreatedAt, &u.LastLoginAt,
		&tok.ID, &tok.UserID, &tok.Name, &clientID, &tok.Scope, &tok.TokenType, &tok.CreatedAt, &lastUsed, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	u.GoogleSub = fromNullString(googleSub)
	u.Active = activeInt != 0
	u.WeatherLat = fromNullFloat(wLat)
	u.WeatherLon = fromNullFloat(wLon)
	tok.ClientID = fromNullString(clientID)
	tok.LastUsedAt = fromNullString(lastUsed)
	tok.ExpiresAt = fromNullString(expiresAt)

	_, _ = s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, now, tok.ID)
	return &u, &tok, nil
}

// ListUserTokens returns all non-revoked tokens/OAuth connections belonging to userID.
func (s *Store) ListUserTokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, name, client_id, scope, token_type, created_at, last_used_at, expires_at, revoked_at
		FROM api_tokens
		WHERE user_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]APIToken, 0)
	for rows.Next() {
		var tok APIToken
		var clientID, lastUsed, expiresAt, revokedAt sql.NullString
		if err := rows.Scan(
			&tok.ID, &tok.UserID, &tok.Name, &clientID, &tok.Scope, &tok.TokenType,
			&tok.CreatedAt, &lastUsed, &expiresAt, &revokedAt,
		); err != nil {
			return nil, err
		}
		tok.ClientID = fromNullString(clientID)
		tok.LastUsedAt = fromNullString(lastUsed)
		tok.ExpiresAt = fromNullString(expiresAt)
		tok.RevokedAt = fromNullString(revokedAt)
		out = append(out, tok)
	}
	return out, rows.Err()
}

// RevokeUserToken revokes a single token scoped to userID.
func (s *Store) RevokeUserToken(ctx context.Context, userID, tokenID string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE api_tokens SET revoked_at = ?
		WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		nowUTC(), tokenID, userID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM api_tokens WHERE id = ? AND user_id = ?`, tokenID, userID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
	}
	return nil
}
