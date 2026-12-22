package photos_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"testing"

	"dermlog/internal/photos"
)

// Valid 1x1 transparent PNG.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func TestPhotoStorageValidationAndRoundTrip(t *testing.T) {
	ps, err := photos.NewStorage(t.TempDir())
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

	// Save valid PNG and verify exact bytes are preserved (no truncated 512-byte header!).
	saved, err := ps.Save("user1", bytes.NewReader(tinyPNG))
	if err != nil {
		t.Fatalf("Save tinyPNG: %v", err)
	}
	if saved.MimeType != "image/png" {
		t.Fatalf("expected image/png, got %q", saved.MimeType)
	}
	if saved.SizeBytes != int64(len(tinyPNG)) {
		t.Fatalf("expected %d bytes, got %d", len(tinyPNG), saved.SizeBytes)
	}

	f, err := ps.Open(saved.StoredPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, tinyPNG) {
		t.Fatalf("saved bytes mismatch")
	}

	// Delete removes file cleanly and is idempotent.
	if err := ps.Delete(saved.StoredPath); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := ps.Delete(saved.StoredPath); err != nil {
		t.Fatalf("second Delete should ignore missing file: %v", err)
	}
}
