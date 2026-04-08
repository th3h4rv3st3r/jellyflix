package api

import (
	"net/http"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func (s *Server) handleSystemInfoPublic(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.SystemInfo())
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, s.cfg.SystemInfo())
}

func (s *Server) handleQuickConnectEnabled(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, false)
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}

	payload := models.MetricsResponse{
		UptimeSeconds: int64(time.Since(s.startedAt).Seconds()),
	}
	if s.library != nil {
		metrics, err := s.library.GetIngestionMetrics(r.Context())
		if err != nil {
			s.logger.Error("load ingestion metrics failed", "path", r.URL.Path, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		payload.Ingestion = metrics
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleBrandingConfiguration(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.branding.Configuration())
}

func (s *Server) handleBrandingCSS(w http.ResponseWriter, _ *http.Request) {
	css := s.branding.CustomCSS()
	if css == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write([]byte(css))
}

func (s *Server) handleSystemEndpoint(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, models.EndPointInfo{
		IsLocal:     false,
		IsInNetwork: false,
	})
}
