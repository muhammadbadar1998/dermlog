package api

import (
	"net/http"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func (s *Server) handleAnalyzeSituation(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var req store.AnalyzeRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, 256<<10, &req); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
	}
	res, err := s.store.AnalyzeSituation(r.Context(), u.ID, req)
	if err != nil {
		handleStoreErr(w, err, "analyze situation")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRankSwitches(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	q := r.URL.Query()
	lagDays := 0
	if v := parseOptionalInt(q.Get("lag_days")); v != nil {
		lagDays = *v
	}
	days := 0
	if v := parseOptionalInt(q.Get("days")); v != nil {
		days = *v
	}
	includeKeywords := q.Get("include_keywords") == "1" || q.Get("include_keywords") == "true"

	ranking, err := s.store.RankSwitches(r.Context(), u.ID, lagDays, days, includeKeywords)
	if err != nil {
		handleStoreErr(w, err, "rank switches")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"lag_days":         lagDays,
		"include_keywords": includeKeywords,
		"ranking":          ranking,
	})
}
