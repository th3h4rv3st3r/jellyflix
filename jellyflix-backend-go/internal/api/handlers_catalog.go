package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type libraryVirtualFolder struct {
	ID             string `json:"Id"`
	Name           string `json:"Name"`
	CollectionType string `json:"CollectionType"`
	Path           string `json:"Path"`
	ItemCount      int    `json:"ItemCount"`
}

func (s *Server) handleUserViews(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	result, err := s.catalog.GetUserViews(r.Context(), s.cfg.ServerID)
	if err != nil {
		s.logger.Error("load user views failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRootFolder(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	item, err := s.catalog.GetRootFolder(r.Context(), s.cfg.ServerID)
	if err != nil {
		s.logger.Error("load root folder failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleLibraryVirtualFolders(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	result, err := s.catalog.GetUserViews(r.Context(), s.cfg.ServerID)
	if err != nil {
		s.logger.Error("load library virtual folders failed", "path", r.URL.Path, "user_id", principal.UserID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	folders := make([]libraryVirtualFolder, 0, len(result.Items))
	for _, item := range result.Items {
		folders = append(folders, libraryVirtualFolder{
			ID:             strings.TrimSpace(item.ID),
			Name:           derefString(item.Name),
			CollectionType: strings.TrimSpace(strings.ToLower(derefString(item.CollectionType))),
			Path:           derefString(item.Path),
			ItemCount:      firstNonNilInt(item.RecursiveItemCount, item.ChildCount),
		})
	}

	writeJSON(w, http.StatusOK, folders)
}

func (s *Server) handleLatestItems(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	items, err := s.catalog.GetLatest(r.Context(), s.cfg.ServerID, catalog.LatestOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		Limit:            parseIntQuery(r, 24, "Limit", "limit"),
		IncludeItemTypes: querySet(r, "IncludeItemTypes", "includeItemTypes"),
	})
	if err != nil {
		s.logger.Error("load latest items failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.enrichItemsWithUserData(r.Context(), firstNonEmpty(requestedUserID(r), principal.UserID), items); err != nil {
		s.logger.Error("enrich latest items with user data failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleItems(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	options := catalog.QueryOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		SearchTerm:       queryValueAny(r, "SearchTerm", "searchTerm"),
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		Recursive:        parseBoolQuery(r, false, "Recursive", "recursive"),
		IncludeItemTypes: querySet(r, "IncludeItemTypes", "includeItemTypes"),
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
		IDs:              queryList(r, "Ids", "ids"),
		PersonIDs:        queryList(r, "PersonIds", "personIds"),
		GenreIDs:         queryList(r, "GenreIds", "genreIds"),
		StudioIDs:        queryList(r, "StudioIds", "studioIds"),
	}

	if special, handled, err := s.querySpecialItems(r, firstNonEmpty(requestedUserID(r), principal.UserID), options, querySet(r, "Filters", "filters")); handled {
		if err != nil {
			s.logger.Error("load filtered items failed", "path", r.URL.Path, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, special)
		return
	}

	result, err := s.catalog.GetItems(r.Context(), s.cfg.ServerID, options)
	if err != nil {
		s.logger.Error("load items failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.enrichItemsWithUserData(r.Context(), firstNonEmpty(requestedUserID(r), principal.UserID), result.Items); err != nil {
		s.logger.Error("enrich items with user data failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	itemID := strings.TrimSpace(r.PathValue("itemId"))
	if itemID == "" {
		http.NotFound(w, r)
		return
	}

	item, err := s.catalog.GetItem(r.Context(), s.cfg.ServerID, itemID)
	if err != nil {
		s.logger.Error("load item failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if item == nil {
		http.NotFound(w, r)
		return
	}

	if s.user != nil {
		userData, err := s.user.LoadUserData(r.Context(), firstNonEmpty(requestedUserID(r), principal.UserID), []string{item.ID})
		if err != nil {
			s.logger.Error("enrich item with user data failed", "path", r.URL.Path, "item_id", itemID, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		if data, ok := userData[strings.TrimSpace(item.ID)]; ok {
			copy := data
			item.UserData = &copy
		}
	}

	s.repairPlayableItemFromPlayback(r.Context(), principal.Token, item)

	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("itemId"))
	imageType := strings.TrimSpace(r.PathValue("imageType"))
	imageIndex := 0
	if rawImageIndex := strings.TrimSpace(r.PathValue("imageIndex")); rawImageIndex != "" {
		parsed, err := strconv.Atoi(rawImageIndex)
		if err != nil || parsed < 0 {
			http.NotFound(w, r)
			return
		}
		imageIndex = parsed
	}

	image, err := s.catalog.GetImage(r.Context(), itemID, imageType, imageIndex)
	if err != nil {
		s.logger.Error("load image failed", "path", r.URL.Path, "item_id", itemID, "image_type", imageType, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if image == nil {
		http.NotFound(w, r)
		return
	}

	file, _, err := openSafeFile(image.Path, s.catalogImageRoots())
	if err != nil {
		if errors.Is(err, errUnsafeFilePath) {
			s.logger.Warn("image path rejected as unsafe", "path", image.Path)
			http.Error(w, "invalid image path", http.StatusBadRequest)
			return
		}
		s.logger.Error("open image failed", "path", image.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", image.ETag))
	setImageCacheHeaders(w.Header())
	http.ServeContent(w, r, "", image.LastModified, file)
}

func (s *Server) repairPlayableItemFromPlayback(ctx context.Context, token string, item *models.BaseItem) {
	if s.playback == nil || item == nil || item.IsFolder || !strings.EqualFold(derefString(item.MediaType), "Video") {
		return
	}
	// Already fully populated — nothing to do.
	if item.RunTimeTicks != nil && len(item.MediaSources) > 0 && len(item.MediaStreams) > 0 && strings.TrimSpace(derefString(item.Container)) != "" {
		return
	}

	response, err := s.playback.GetPlaybackInfo(ctx, item.ID, token)
	if err != nil || response == nil || len(response.MediaSources) == 0 {
		return
	}

	source := response.MediaSources[0]
	if item.RunTimeTicks == nil && source.RunTimeTicks != nil {
		item.RunTimeTicks = source.RunTimeTicks
	}
	if strings.TrimSpace(derefString(item.Container)) == "" && strings.TrimSpace(source.Container) != "" {
		value := strings.TrimSpace(source.Container)
		item.Container = &value
	}
	if item.Etag == nil && strings.TrimSpace(source.ETag) != "" {
		value := strings.TrimSpace(source.ETag)
		item.Etag = &value
	}
	if item.MediaSourceCount == nil {
		count := len(response.MediaSources)
		if count > 0 {
			item.MediaSourceCount = &count
		}
	}
	if len(item.MediaSources) == 0 {
		item.MediaSources = append([]models.MediaSourceInfo(nil), response.MediaSources...)
	}
	// Always overwrite MediaStreams from the probed source so subtitles
	// and audio tracks are available to the client.
	if len(source.MediaStreams) > 0 {
		item.MediaStreams = filterPlayableMediaStreams(source.MediaStreams)
	}
}

func filterPlayableMediaStreams(streams []models.MediaStream) []models.MediaStream {
	filtered := make([]models.MediaStream, 0, len(streams))
	for _, stream := range streams {
		if strings.EqualFold(strings.TrimSpace(stream.Type), "Unknown") {
			continue
		}
		filtered = append(filtered, stream)
	}
	return filtered
}

func (s *Server) handleSpecialFeatures(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	writeJSON(w, http.StatusOK, []models.BaseItem{})
}

func (s *Server) handleLocalTrailers(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	writeJSON(w, http.StatusOK, []models.BaseItem{})
}

func (s *Server) handleStudios(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	result, err := s.catalog.GetStudios(r.Context(), s.cfg.ServerID, catalog.StudioOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		Recursive:        parseBoolQuery(r, true, "Recursive", "recursive"),
		SearchTerm:       queryValueAny(r, "SearchTerm", "searchTerm"),
		IncludeItemTypes: querySet(r, "IncludeItemTypes", "includeItemTypes"),
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
	})
	if err != nil {
		s.logger.Error("load studios failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleStudioImage(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	studioName := strings.TrimSpace(r.PathValue("name"))
	imageType := strings.TrimSpace(r.PathValue("imageType"))
	imageIndex := 0
	if rawImageIndex := strings.TrimSpace(r.PathValue("imageIndex")); rawImageIndex != "" {
		parsed, err := strconv.Atoi(rawImageIndex)
		if err != nil || parsed < 0 {
			http.NotFound(w, r)
			return
		}
		imageIndex = parsed
	}

	image, err := s.catalog.GetStudioImage(r.Context(), studioName, imageType, imageIndex)
	if err != nil {
		s.logger.Error("load studio image failed", "path", r.URL.Path, "studio", studioName, "image_type", imageType, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if image == nil {
		http.NotFound(w, r)
		return
	}

	file, _, err := openSafeFile(image.Path, s.catalogImageRoots())
	if err != nil {
		if errors.Is(err, errUnsafeFilePath) {
			s.logger.Warn("studio image path rejected as unsafe", "path", image.Path, "studio", studioName)
			http.Error(w, "invalid image path", http.StatusBadRequest)
			return
		}
		s.logger.Error("open studio image failed", "path", image.Path, "studio", studioName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", image.ETag))
	setImageCacheHeaders(w.Header())
	http.ServeContent(w, r, "", image.LastModified, file)
}

func (s *Server) handleFilters(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	result, err := s.catalog.GetFilters(r.Context(), catalog.FilterOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		Recursive:        parseBoolQuery(r, true, "Recursive", "recursive"),
		IncludeItemTypes: querySet(r, "IncludeItemTypes", "includeItemTypes"),
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
	})
	if err != nil {
		s.logger.Error("load filters failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleShowSeasons(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	seriesID := strings.TrimSpace(r.PathValue("seriesId"))
	if seriesID == "" {
		http.NotFound(w, r)
		return
	}
	includeItemTypes := querySet(r, "IncludeItemTypes", "includeItemTypes")
	if len(includeItemTypes) == 0 {
		includeItemTypes = map[string]struct{}{"season": {}}
	}

	result, err := s.catalog.GetItems(r.Context(), s.cfg.ServerID, catalog.QueryOptions{
		ParentID:         seriesID,
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		IncludeItemTypes: includeItemTypes,
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
	})
	if err != nil {
		s.logger.Error("load show seasons failed", "path", r.URL.Path, "series_id", seriesID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.enrichItemsWithUserData(r.Context(), firstNonEmpty(requestedUserID(r), principal.UserID), result.Items); err != nil {
		s.logger.Error("enrich show seasons with user data failed", "path", r.URL.Path, "series_id", seriesID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleShowEpisodes(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if !s.authorizeRequestedUser(w, principal, requestedUserID(r)) {
		return
	}

	seriesID := strings.TrimSpace(r.PathValue("seriesId"))
	if seriesID == "" {
		http.NotFound(w, r)
		return
	}
	includeItemTypes := querySet(r, "IncludeItemTypes", "includeItemTypes")
	if len(includeItemTypes) == 0 {
		includeItemTypes = map[string]struct{}{"episode": {}}
	}

	result, err := s.catalog.GetItems(r.Context(), s.cfg.ServerID, catalog.QueryOptions{
		ParentID:         seriesID,
		Recursive:        true,
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		IncludeItemTypes: includeItemTypes,
		MediaTypes:       querySet(r, "MediaTypes", "mediaTypes"),
	})
	if err != nil {
		s.logger.Error("load show episodes failed", "path", r.URL.Path, "series_id", seriesID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.enrichItemsWithUserData(r.Context(), firstNonEmpty(requestedUserID(r), principal.UserID), result.Items); err != nil {
		s.logger.Error("enrich show episodes with user data failed", "path", r.URL.Path, "series_id", seriesID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleShowsRoute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimSpace(r.URL.Path), "/")
	segments := strings.Split(trimmed, "/")
	if len(segments) != 3 || !strings.EqualFold(segments[0], "Shows") {
		http.NotFound(w, r)
		return
	}

	switch segments[2] {
	case "Seasons":
		clone := r.Clone(r.Context())
		clone.SetPathValue("seriesId", segments[1])
		s.handleShowSeasons(w, clone)
	case "Episodes":
		clone := r.Clone(r.Context())
		clone.SetPathValue("seriesId", segments[1])
		s.handleShowEpisodes(w, clone)
	default:
		http.NotFound(w, r)
	}
}
