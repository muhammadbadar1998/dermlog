package photos

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const MaxPhotoBytes = 10 << 20 // 10 MiB

var (
	ErrTooLarge        = errors.New("photo exceeds 10 MB limit")
	ErrUnsupportedType = errors.New("unsupported image format (allowed: JPEG, PNG, WebP)")
	ErrInvalidPath     = errors.New("invalid photo path")
)

var allowedMIMEExt = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// SavedPhoto describes a validated image written to local storage.
type SavedPhoto struct {
	ID         string
	StoredPath string
	MimeType   string
	SizeBytes  int64
}

// Storage safely stores and retrieves user-scoped photo files on disk.
type Storage struct {
	baseDir string
}

// NewStorage creates a Storage rooted at baseDir.
func NewStorage(baseDir string) (*Storage, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	return &Storage{baseDir: abs}, nil
}

// Save validates image magic bytes (JPEG/PNG/WebP), enforces MaxPhotoBytes,
// and writes the file under <baseDir>/<userID>/<randomID>.<ext>.
func (s *Storage) Save(userID string, r io.Reader) (*SavedPhoto, error) {
	if !isSafeSegment(userID) {
		return nil, ErrInvalidPath
	}

	// Sniff up to 512 bytes for actual content type, then replay them via MultiReader.
	header := make([]byte, 512)
	n, err := io.ReadFull(r, header)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("read image header: %w", err)
	}
	header = header[:n]
	if n == 0 {
		return nil, ErrUnsupportedType
	}

	mimeType := http.DetectContentType(header)
	ext, ok := allowedMIMEExt[mimeType]
	if !ok {
		return nil, ErrUnsupportedType
	}

	id, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	userDir := filepath.Join(s.baseDir, userID)
	if err := os.MkdirAll(userDir, 0o700); err != nil {
		return nil, err
	}

	relPath := filepath.Join(userID, id+ext)
	fullPath := filepath.Join(s.baseDir, relPath)
	if !s.isInsideBase(fullPath) {
		return nil, ErrInvalidPath
	}

	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}

	combined := io.MultiReader(bytes.NewReader(header), r)
	limited := io.LimitReader(combined, MaxPhotoBytes+1)
	written, copyErr := io.Copy(f, limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(fullPath)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(fullPath)
		return nil, closeErr
	}
	if written > MaxPhotoBytes {
		_ = os.Remove(fullPath)
		return nil, ErrTooLarge
	}

	return &SavedPhoto{
		ID:         id,
		StoredPath: relPath,
		MimeType:   mimeType,
		SizeBytes:  written,
	}, nil
}

// Open opens a previously saved photo after verifying it resolves strictly within baseDir.
func (s *Storage) Open(storedPath string) (*os.File, error) {
	fullPath, err := s.resolve(storedPath)
	if err != nil {
		return nil, err
	}
	return os.Open(fullPath)
}

// Delete removes a stored photo file, ignoring os.ErrNotExist.
func (s *Storage) Delete(storedPath string) error {
	fullPath, err := s.resolve(storedPath)
	if err != nil {
		return err
	}
	if err := os.Remove(fullPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Storage) resolve(relPath string) (string, error) {
	cleaned := filepath.Clean(relPath)
	if filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", ErrInvalidPath
	}
	full := filepath.Join(s.baseDir, cleaned)
	if !s.isInsideBase(full) {
		return "", ErrInvalidPath
	}
	return full, nil
}

func (s *Storage) isInsideBase(full string) bool {
	rel, err := filepath.Rel(s.baseDir, full)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isSafeSegment(s string) bool {
	return s != "" && !strings.ContainsAny(s, "/\\") && s != "." && s != ".."
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
