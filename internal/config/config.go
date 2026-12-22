package config

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration for DermLog.
type Config struct {
	Port               int
	DataDir            string
	UploadsDir         string
	DBPath             string
	BaseURL            string
	TrustProxy         bool
	CookieSecure       bool
	SessionSecret      []byte
	PhotoEncryptionKey []byte
	GoogleClientID     string
	GoogleClientSecret string
	AdminEmails        map[string]bool
	FirstAdminEmail    string
	DevAuthEnabled     bool
	WebDir             string
}

// Load reads an optional .env file (without overriding existing env vars),
// loads configuration from environment variables, validates it, and prepares
// required directories and session secret state.
func Load() (*Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return nil, err
	}

	port := 8080
	if raw := strings.TrimSpace(os.Getenv("PORT")); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf("invalid PORT %q", raw)
		}
		port = p
	}

	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = "./data"
	}
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve DATA_DIR: %w", err)
	}
	uploadsDir := strings.TrimSpace(os.Getenv("UPLOADS_DIR"))
	if uploadsDir == "" {
		uploadsDir = filepath.Join(absDataDir, "uploads")
	}
	absUploadsDir, err := filepath.Abs(uploadsDir)
	if err != nil {
		return nil, fmt.Errorf("resolve UPLOADS_DIR: %w", err)
	}
	if err := os.MkdirAll(absUploadsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create uploads dir: %w", err)
	}

	dbPath := strings.TrimSpace(os.Getenv("DB_PATH"))
	if dbPath == "" {
		dbPath = filepath.Join(absDataDir, "dermlog.db")
	}
	absDBPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolve DB_PATH: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absDBPath), 0o700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("BASE_URL")), "/")
	if baseURL == "" {
		baseURL = fmt.Sprintf("http://localhost:%d", port)
	}
	parsedBase, err := url.Parse(baseURL)
	if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") || parsedBase.Host == "" {
		return nil, fmt.Errorf("invalid BASE_URL %q", baseURL)
	}

	trustProxy := parseBool(os.Getenv("TRUST_PROXY"), false)

	cookieSecureMode := strings.ToLower(strings.TrimSpace(os.Getenv("COOKIE_SECURE")))
	var cookieSecure bool
	switch cookieSecureMode {
	case "", "auto":
		cookieSecure = strings.EqualFold(parsedBase.Scheme, "https")
	case "true", "1", "yes":
		cookieSecure = true
	case "false", "0", "no":
		cookieSecure = false
	default:
		return nil, fmt.Errorf("invalid COOKIE_SECURE %q (expected auto, true, or false)", cookieSecureMode)
	}

	secret, err := loadOrCreateSessionSecret(os.Getenv("SESSION_SECRET"), absDataDir)
	if err != nil {
		return nil, err
	}

	photoKey, err := loadOrDerivePhotoKey(os.Getenv("PHOTO_ENCRYPTION_KEY"), secret)
	if err != nil {
		return nil, err
	}

	adminEmails, firstAdmin := parseAdminEmails(os.Getenv("ADMIN_EMAILS"))

	devRequested := parseBool(os.Getenv("DEV_AUTH_ENABLED"), false)
	cfg := &Config{
		Port:               port,
		DataDir:            absDataDir,
		UploadsDir:         absUploadsDir,
		DBPath:             absDBPath,
		BaseURL:            baseURL,
		TrustProxy:         trustProxy,
		CookieSecure:       cookieSecure,
		SessionSecret:      secret,
		PhotoEncryptionKey: photoKey,
		GoogleClientID:     strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		AdminEmails:        adminEmails,
		FirstAdminEmail:    firstAdmin,
		DevAuthEnabled:     false,
		WebDir:             strings.TrimSpace(os.Getenv("WEB_DIR")),
	}

	if devRequested {
		if !cfg.IsLocalhost() {
			return nil, errors.New("DEV_AUTH_ENABLED=true is forbidden when BASE_URL is not localhost or 127.0.0.1")
		}
		cfg.DevAuthEnabled = true
	}

	return cfg, nil
}

// IsLocalhost reports whether BaseURL uses http://localhost or http://127.0.0.1.
func (c *Config) IsLocalhost() bool {
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1"
}

// GoogleEnabled reports whether Google OAuth credentials are configured.
func (c *Config) GoogleEnabled() bool {
	return c.GoogleClientID != "" && c.GoogleClientSecret != ""
}

func parseAdminEmails(raw string) (map[string]bool, string) {
	out := make(map[string]bool)
	var first string
	for _, part := range strings.Split(raw, ",") {
		email := strings.ToLower(strings.TrimSpace(part))
		if email == "" {
			continue
		}
		if first == "" {
			first = email
		}
		out[email] = true
	}
	return out, first
}

func parseBool(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return fallback
	}
}

func loadOrCreateSessionSecret(envVal, dataDir string) ([]byte, error) {
	envVal = strings.TrimSpace(envVal)
	if envVal != "" {
		if b, err := hex.DecodeString(envVal); err == nil && len(b) >= 32 {
			return b, nil
		}
		if len(envVal) >= 32 {
			return []byte(envVal), nil
		}
		return nil, errors.New("SESSION_SECRET must be at least 32 bytes")
	}

	secretPath := filepath.Join(dataDir, ".session_secret")
	if data, err := os.ReadFile(secretPath); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if b, err := hex.DecodeString(trimmed); err == nil && len(b) >= 32 {
			return b, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read session secret: %w", err)
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate session secret: %w", err)
	}
	encoded := hex.EncodeToString(buf)
	if err := os.WriteFile(secretPath, []byte(encoded+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("persist session secret: %w", err)
	}
	return buf, nil
}

func loadOrDerivePhotoKey(envVal string, sessionSecret []byte) ([]byte, error) {
	envVal = strings.TrimSpace(envVal)
	if envVal != "" {
		b, err := hex.DecodeString(envVal)
		if err != nil || len(b) != 32 {
			return nil, errors.New("PHOTO_ENCRYPTION_KEY must be 64 hex characters (32 bytes)")
		}
		return b, nil
	}
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte("dermlog-photo-aes256gcm-v1"))
	return mac.Sum(nil), nil
}

// loadDotEnv reads KEY=VALUE lines from path if it exists without overriding
// variables that are already present in the environment.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s:%d: invalid entry (expected KEY=VALUE)", path, lineNum)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			continue
		}
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return fmt.Errorf("%s:%d: setenv %s: %w", path, lineNum, key, err)
			}
		}
	}
	return scanner.Err()
}
