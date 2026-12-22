package photos_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dermlog/internal/photos"
)

// Valid 1x1 transparent PNG.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func TestPhotoStorageEncryptionMetadataAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{0x42}, 32)
	ps, err := photos.NewStorage(dir, key)
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}

	// Reject non-image bytes (spoofed upload).
	if _, err := ps.Save("user1", bytes.NewReader([]byte("not actually an image"))); !errors.Is(err, photos.ErrUnsupportedType) {
		t.Fatalf("expected ErrUnsupportedType, got %v", err)
	}

	// Reject path traversal user ID.
	if _, err := ps.Save("../evil", bytes.NewReader(tinyPNG)); !errors.Is(err, photos.ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath, got %v", err)
	}

	// Save valid PNG; verify ciphertext on disk starts with DLMENC01 and hides PNG signature.
	saved, err := ps.Save("user1", bytes.NewReader(tinyPNG))
	if err != nil {
		t.Fatalf("Save tinyPNG: %v", err)
	}
	if saved.MimeType != "image/png" {
		t.Fatalf("expected image/png, got %q", saved.MimeType)
	}

	onDisk, err := os.ReadFile(filepath.Join(dir, saved.StoredPath))
	if err != nil {
		t.Fatalf("ReadFile encrypted: %v", err)
	}
	if !bytes.HasPrefix(onDisk, []byte("DLMENC01")) {
		t.Fatalf("expected DLMENC01 encryption header on disk")
	}
	if bytes.Contains(onDisk, []byte("\x89PNG")) {
		t.Fatalf("raw PNG header must not appear in encrypted file on disk")
	}

	// Correct owner decrypts cleanly to a valid PNG.
	plain, err := ps.ReadDecrypted("user1", saved.StoredPath)
	if err != nil {
		t.Fatalf("ReadDecrypted owner: %v", err)
	}
	if !bytes.HasPrefix(plain, []byte("\x89PNG")) {
		t.Fatalf("expected decrypted bytes to be valid PNG")
	}
	if int64(len(plain)) != saved.SizeBytes {
		t.Fatalf("expected SizeBytes=%d, got %d", len(plain), saved.SizeBytes)
	}

	// Different user ID fails AAD authentication.
	if _, err := ps.ReadDecrypted("user2", saved.StoredPath); !errors.Is(err, photos.ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed for wrong user AAD, got %v", err)
	}

	// Legacy unencrypted file remains readable.
	legacyRel := filepath.Join("user1", "legacy.png")
	if err := os.WriteFile(filepath.Join(dir, legacyRel), tinyPNG, 0o600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	legacyOut, err := ps.ReadDecrypted("user1", legacyRel)
	if err != nil || !bytes.Equal(legacyOut, tinyPNG) {
		t.Fatalf("legacy read mismatch: err=%v", err)
	}

	// Delete removes file cleanly and is idempotent.
	if err := ps.Delete(saved.StoredPath); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := ps.Delete(saved.StoredPath); err != nil {
		t.Fatalf("second Delete should ignore missing file: %v", err)
	}
}
