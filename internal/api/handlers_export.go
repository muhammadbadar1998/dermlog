package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"dermlog/internal/auth"
)

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	dateStamp := time.Now().UTC().Format("2006-01-02")

	switch format {
	case "", "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="dermlog-export-%s.csv"`, dateStamp))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if err := s.store.ExportCSV(r.Context(), u.ID, w); err != nil {
			slog.Error("export csv", "err", err)
		}
	case "json":
		payload, err := s.store.ExportJSON(r.Context(), u.ID, u.Email, u.Name)
		if err != nil {
			handleStoreErr(w, err, "export json")
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="dermlog-export-%s.json"`, dateStamp))
		writeJSON(w, http.StatusOK, payload)
	default:
		writeError(w, http.StatusBadRequest, "format must be csv or json")
	}
}
