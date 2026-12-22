package photos

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const MaxPhotoBytes = 10 << 20 // 10 MiB

var (
	encMagic           = []byte("DLMENC01")
	ErrTooLarge        = errors.New("photo exceeds 10 MB limit")
	ErrUnsupportedType = errors.New("unsupported image format (allowed: JPEG, PNG, WebP)")
	ErrInvalidPath     = errors.New("invalid photo path")
	ErrDecryptFailed   = errors.New("failed to decrypt photo")
)

var allowedMIMEExt = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// SavedPhoto describes a validated image written to storage (encrypted at rest when encKey is set).
type SavedPhoto struct {
	ID         string
	StoredPath string
	MimeType   string
	SizeBytes  int64 // plaintext size served to the owner
}

// Storage safely stores and retrieves user-scoped photo files on disk or GCS FUSE,
// stripping camera/GPS metadata on JPEG/PNG and encrypting bytes at rest with AES-256-GCM.
type Storage struct {
	baseDir string
	aead    cipher.AEAD
}

// NewStorage creates a Storage rooted at baseDir. If encKey is 32 bytes, all newly
// saved photos are encrypted with AES-256-GCM bound to userID as AAD.
func NewStorage(baseDir string, encKey []byte) (*Storage, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	var aead cipher.AEAD
	if len(encKey) > 0 {
		if len(encKey) != 32 {
			return nil, errors.New("photo encryption key must be 32 bytes")
		}
		block, err := aes.NewCipher(encKey)
		if err != nil {
			return nil, err
		}
		aead, err = cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
	}
	return &Storage{baseDir: abs, aead: aead}, nil
}

// Save validates image magic bytes (JPEG/PNG/WebP), enforces MaxPhotoBytes,
// strips EXIF/GPS metadata on JPEG/PNG, encrypts with AES-256-GCM (userID AAD),
// and writes the file under <baseDir>/<userID>/<randomID>.<ext>.
func (s *Storage) Save(userID string, r io.Reader) (*SavedPhoto, error) {
	if !isSafeSegment(userID) {
		return nil, ErrInvalidPath
	}

	raw, err := io.ReadAll(io.LimitReader(r, MaxPhotoBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(raw) == 0 {
		return nil, ErrUnsupportedType
	}
	if len(raw) > MaxPhotoBytes {
		return nil, ErrTooLarge
	}

	mimeType := http.DetectContentType(raw)
	ext, ok := allowedMIMEExt[mimeType]
	if !ok {
		return nil, ErrUnsupportedType
	}

	clean := stripMetadata(mimeType, raw)
	toStore := clean

	if s.aead != nil {
		nonce := make([]byte, s.aead.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return nil, fmt.Errorf("generate nonce: %w", err)
		}
		sealed := s.aead.Seal(nil, nonce, clean, []byte(userID))
		buf := make([]byte, 0, len(encMagic)+len(nonce)+len(sealed))
		buf = append(buf, encMagic...)
		buf = append(buf, nonce...)
		buf = append(buf, sealed...)
		toStore = buf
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

	// Use O_TRUNC instead of O_EXCL so writes succeed on GCS FUSE mounts.
	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, writeErr := f.Write(toStore)
	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(fullPath)
		return nil, writeErr
	}
	if closeErr != nil {
		_ = os.Remove(fullPath)
		return nil, closeErr
	}

	return &SavedPhoto{
		ID:         id,
		StoredPath: relPath,
		MimeType:   mimeType,
		SizeBytes:  int64(len(clean)),
	}, nil
}

// ReadDecrypted reads a stored photo and decrypts it if it carries the DLMENC01 header.
// Legacy unencrypted photos are returned as-is for seamless backward compatibility.
func (s *Storage) ReadDecrypted(userID, storedPath string) ([]byte, error) {
	fullPath, err := s.resolve(storedPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, encMagic) {
		return data, nil
	}
	if s.aead == nil {
		return nil, ErrDecryptFailed
	}
	nonceSize := s.aead.NonceSize()
	if len(data) < len(encMagic)+nonceSize {
		return nil, ErrDecryptFailed
	}
	nonce := data[len(encMagic) : len(encMagic)+nonceSize]
	ciphertext := data[len(encMagic)+nonceSize:]
	plain, err := s.aead.Open(nil, nonce, ciphertext, []byte(userID))
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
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

// stripMetadata re-encodes JPEG and PNG images via the Go stdlib to drop EXIF/GPS/tEXt chunks.
func stripMetadata(mimeType string, raw []byte) []byte {
	switch mimeType {
	case "image/jpeg":
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return raw
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
			return raw
		}
		return out.Bytes()
	case "image/png":
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return raw
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return raw
		}
		return out.Bytes()
	default:
		return raw
	}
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
