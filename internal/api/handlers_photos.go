package api

import (
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"dermlog/internal/auth"
	"dermlog/internal/photos"
	"dermlog/internal/store"
)

func (s *Server) handleListPhotos(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	bodyArea := r.URL.Query().Get("body_area")
	list, err := s.store.ListUserPhotos(r.Context(), u.ID, bodyArea)
	if err != nil {
		handleStoreErr(w, err, "list photos")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": list})
}

func (s *Server) handleUpdatePhoto(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	photoID := r.PathValue("id")
	var body struct {
		BodyArea string `json:"body_area"`
		Caption  string `json:"caption"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	meta, err := s.store.UpdatePhotoMeta(r.Context(), u.ID, photoID, body.BodyArea, body.Caption)
	if err != nil {
		handleStoreErr(w, err, "update photo metadata")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photo": meta})
}

func (s *Server) handleUploadPhoto(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")

	// Verify entry exists and belongs to this user before saving bytes to disk.
	if _, err := s.store.GetEntry(r.Context(), u.ID, entryID); err != nil {
		handleStoreErr(w, err, "verify entry for photo")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, photos.MaxPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid multipart upload or file too large (max 10 MB)")
		return
	}

	file, header, err := r.FormFile("photo")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Missing 'photo' file field")
		return
	}
	defer file.Close()

	saved, err := s.photos.Save(u.ID, file)
	if err != nil {
		switch {
		case errors.Is(err, photos.ErrTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		case errors.Is(err, photos.ErrUnsupportedType):
			writeError(w, http.StatusUnsupportedMediaType, err.Error())
		default:
			slog.Error("save photo file", "err", err)
			writeError(w, http.StatusInternalServerError, "Failed to save photo")
		}
		return
	}

	origName := filepath.Base(strings.TrimSpace(header.Filename))
	if origName == "" || origName == "." {
		origName = "photo"
	}
	meta, err := s.store.CreatePhoto(r.Context(), store.Photo{
		ID:         saved.ID,
		EntryID:    entryID,
		UserID:     u.ID,
		Filename:   origName,
		StoredPath: saved.StoredPath,
		MimeType:   saved.MimeType,
		SizeBytes:  saved.SizeBytes,
		Caption:    strings.TrimSpace(r.FormValue("caption")),
		BodyArea:   strings.TrimSpace(r.FormValue("body_area")),
	})
	if err != nil {
		_ = s.photos.Delete(saved.StoredPath)
		handleStoreErr(w, err, "record photo metadata")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"photo": meta})
}

func (s *Server) handleGetPhoto(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	photoID := r.PathValue("id")
	meta, err := s.store.GetPhoto(r.Context(), u.ID, photoID)
	if err != nil {
		handleStoreErr(w, err, "get photo metadata")
		return
	}

	data, err := s.photos.ReadDecrypted(u.ID, meta.StoredPath)
	if err != nil {
		slog.Error("read/decrypt photo file", "photo_id", photoID, "err", err)
		writeError(w, http.StatusNotFound, "Photo file not found")
		return
	}

	w.Header().Set("Content-Type", meta.MimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleDeletePhoto(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	photoID := r.PathValue("id")
	storedPath, err := s.store.DeletePhoto(r.Context(), u.ID, photoID)
	if err != nil {
		handleStoreErr(w, err, "delete photo metadata")
		return
	}
	if err := s.photos.Delete(storedPath); err != nil {
		slog.Warn("delete photo file", "path", storedPath, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
