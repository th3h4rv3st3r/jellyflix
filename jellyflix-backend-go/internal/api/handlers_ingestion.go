package api

import (
	"net/http"
	"strings"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func (s *Server) handleIngestionSummary(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	if s.library == nil {
		http.Error(w, "ingestion history is not configured", http.StatusServiceUnavailable)
		return
	}

	summary, err := s.library.GetIngestionSummary(r.Context())
	if err != nil {
		s.logger.Error("load ingestion summary failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleIngestionFailures(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	if s.library == nil {
		http.Error(w, "ingestion history is not configured", http.StatusServiceUnavailable)
		return
	}

	groups, err := s.library.ListIngestionFailureGroups(
		r.Context(),
		parseIntQuery(r, 20, "Limit", "limit"),
	)
	if err != nil {
		s.logger.Error("load ingestion failure groups failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleIngestionJobs(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	if s.library == nil {
		http.Error(w, "ingestion history is not configured", http.StatusServiceUnavailable)
		return
	}

	result, err := s.library.ListIngestionJobs(
		r.Context(),
		queryValueAny(r, "Status", "status"),
		queryValueAny(r, "MediaType", "mediaType"),
		queryValueAny(r, "Search", "search"),
		parseIntQuery(r, 0, "StartIndex", "startIndex"),
		parseIntQuery(r, 100, "Limit", "limit"),
	)
	if err != nil {
		s.logger.Error("load ingestion jobs failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleIngestionJob(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	if s.library == nil {
		http.Error(w, "ingestion history is not configured", http.StatusServiceUnavailable)
		return
	}

	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" {
		http.NotFound(w, r)
		return
	}

	job, err := s.library.GetIngestionJob(r.Context(), jobID)
	if err != nil {
		s.logger.Error("load ingestion job failed", "path", r.URL.Path, "job_id", jobID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if job == nil {
		http.NotFound(w, r)
		return
	}

	events, err := s.library.ListIngestionJobEvents(r.Context(), jobID, parseIntQuery(r, 200, "EventsLimit", "eventsLimit"))
	if err != nil {
		s.logger.Error("load ingestion job events failed", "path", r.URL.Path, "job_id", jobID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, models.IngestionJobDetail{
		Job:    *job,
		Events: events,
	})
}
