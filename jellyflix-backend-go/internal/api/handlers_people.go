package api

import (
	"net/http"

	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
)

func (s *Server) handlePersons(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	result, err := s.catalog.GetPersons(r.Context(), s.cfg.ServerID, catalog.PersonOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		SearchTerm:       queryValueAny(r, "SearchTerm", "searchTerm"),
		Recursive:        parseBoolQuery(r, true, "Recursive", "recursive"),
		IncludeItemTypes: querySet(r, "IncludeItemTypes", "includeItemTypes"),
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
		PersonTypes:      querySet(r, "PersonTypes", "personTypes"),
	})
	if err != nil {
		s.logger.Error("load persons failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}
