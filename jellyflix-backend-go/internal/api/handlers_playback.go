package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
	"github.com/jellyflix/jellyflix-backend-go/internal/playback"
	"github.com/jellyflix/jellyflix-backend-go/internal/userstate"
)

func (s *Server) handleMediaSegments(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowAnonymousSegments {
		principal, err := s.authenticateRequest(r)
		if err != nil {
			s.logger.Error("authenticate request failed", "path", r.URL.Path, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		if principal == nil {
			writeUnauthorized(w, s.cfg)
			return
		}
	}

	itemID := r.PathValue("itemId")
	if itemID == "" {
		http.NotFound(w, r)
		return
	}

	segments, err := s.library.LoadSegments(r.Context(), itemID)
	if err != nil {
		s.logger.Error("load segments failed", "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	payload := models.QueryResult[models.SegmentInfo]{
		Items:            segments,
		TotalRecordCount: len(segments),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		s.logger.Error("encode segments payload failed", "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	hash := sha256.Sum256(body)
	etag := `W/"segments-` + hex.EncodeToString(hash[:8]) + `"`
	w.Header().Set("ETag", etag)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=30")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) handlePlaybackInfo(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	body, err := decodePlaybackInfoRequest(r)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	requestedUserID := requestedPlaybackUserID(r, body)
	if !s.authorizeRequestedUser(w, principal, requestedUserID) {
		return
	}

	itemID := strings.TrimSpace(r.PathValue("itemId"))
	if itemID == "" {
		http.NotFound(w, r)
		return
	}

	response, err := s.playback.GetPlaybackInfo(r.Context(), itemID, principal.Token)
	if err != nil {
		if errors.Is(err, playback.ErrItemNotFound) {
			http.NotFound(w, r)
			return
		}
		s.logger.Error("load playback info failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleVideoStream(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	itemID := strings.TrimSpace(r.PathValue("itemId"))
	if itemID == "" {
		http.NotFound(w, r)
		return
	}

	audioStreamIndex, err := parseOptionalIntQuery(r, "audioStreamIndex", "AudioStreamIndex")
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	subtitleStreamIndex, err := parseOptionalIntQuery(r, "subtitleStreamIndex", "SubtitleStreamIndex")
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	asset, err := s.playback.OpenSelectedStream(r.Context(), itemID, playback.StreamSelection{
		AudioStreamIndex:    audioStreamIndex,
		SubtitleStreamIndex: subtitleStreamIndex,
	})
	if err != nil {
		if errors.Is(err, playback.ErrItemNotFound) {
			http.NotFound(w, r)
			return
		}
		s.logger.Error("open playback asset failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer asset.File.Close()

	w.Header().Set("Content-Type", asset.ContentType)
	w.Header().Set("ETag", asset.ETag)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	http.ServeContent(w, r, asset.Name, asset.FileInfo.ModTime().UTC(), asset.File)
}

func (s *Server) handleBitrateTest(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	size := parseIntQuery(r, 102400, "size", "Size")
	if size < 1 || size > 100_000_000 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	chunkSize := min(size, 64<<10)
	buffer := make([]byte, chunkSize)
	if _, err := rand.Read(buffer); err != nil {
		s.logger.Error("generate bitrate test payload failed", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(size))
	for remaining := size; remaining > 0; remaining -= chunkSize {
		length := min(remaining, len(buffer))
		if _, err := io.Copy(w, bytes.NewReader(buffer[:length])); err != nil {
			return
		}
	}
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	deviceID := strings.TrimSpace(queryValueAny(r, "DeviceId", "deviceId"))
	activeWithinSeconds := parseIntQuery(r, 0, "ActiveWithinSeconds", "activeWithinSeconds")
	cutoff := time.Time{}
	if activeWithinSeconds > 0 {
		cutoff = time.Now().UTC().Add(-time.Duration(activeWithinSeconds) * time.Second)
	}

	result := make([]models.SessionInfo, 0, 8)
	for _, session := range s.sessions.List() {
		if principal.Source != "api_key" && principal.UserID != "" && session.UserID != principal.UserID {
			continue
		}
		if deviceID != "" && session.DeviceID != deviceID {
			continue
		}
		if !cutoff.IsZero() && session.LastActivityDate.Before(cutoff) {
			continue
		}

		result = append(result, models.SessionInfo{
			ID:                    session.ID,
			UserID:                session.UserID,
			UserName:              session.UserName,
			Client:                session.Client,
			LastActivityDate:      session.LastActivityDate,
			LastPlaybackCheckIn:   session.LastPlaybackCheckIn,
			DeviceName:            session.DeviceName,
			DeviceType:            "Unknown",
			DeviceID:              session.DeviceID,
			ApplicationVersion:    session.ApplicationVersion,
			IsActive:              session.IsActive,
			SupportsMediaControl:  session.SupportsMediaControl,
			SupportsRemoteControl: session.SupportsRemoteControl,
			ServerID:              session.ServerID,
			Capabilities:          session.Capabilities,
		})
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handlePostCapabilities(w http.ResponseWriter, r *http.Request) {
	s.handleCapabilities(w, r)
}

func (s *Server) handlePostCapabilitiesFull(w http.ResponseWriter, r *http.Request) {
	s.handleCapabilities(w, r)
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	var payload models.ClientCapabilitiesDTO
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}

	sessionID := strings.TrimSpace(queryValueAny(r, "id", "Id"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(principal.SessionID)
	}
	if sessionID != "" {
		s.sessions.UpdateCapabilities(sessionID, &payload, time.Now().UTC())
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePlaybackStart(w http.ResponseWriter, r *http.Request) {
	s.handlePlaybackEvent(w, r, true, false)
}

func (s *Server) handlePlaybackProgress(w http.ResponseWriter, r *http.Request) {
	s.handlePlaybackEvent(w, r, false, false)
}

func (s *Server) handlePlaybackStopped(w http.ResponseWriter, r *http.Request) {
	s.handlePlaybackEvent(w, r, false, true)
}

func (s *Server) handlePlaybackPing(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	sessionID := strings.TrimSpace(principal.SessionID)
	if sessionID != "" {
		s.sessions.Touch(sessionID, time.Now().UTC())
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePlaybackEvent(w http.ResponseWriter, r *http.Request, start bool, stopped bool) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "playback state is not configured", http.StatusServiceUnavailable)
		return
	}

	payload, err := decodePlaybackEventPayload(r)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	itemID := strings.TrimSpace(payload.ItemID)
	if itemID == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	sessionID := strings.TrimSpace(firstNonEmpty(payload.SessionID, principal.SessionID))
	positionTicks := valueOrZero(payload.PositionTicks)

	if sessionID != "" {
		if stopped {
			s.sessions.ClearPlayback(sessionID, time.Now().UTC())
		} else {
			s.sessions.UpdatePlayback(sessionID, payload.PlaySessionID, itemID, positionTicks, payload.IsPaused, time.Now().UTC())
		}
	}

	item, err := s.catalog.GetItem(r.Context(), s.cfg.ServerID, itemID)
	if err != nil {
		s.logger.Error("load playback state item failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if item == nil {
		http.NotFound(w, r)
		return
	}

	runtimeTicks := int64(0)
	if item.RunTimeTicks != nil {
		runtimeTicks = *item.RunTimeTicks
	}
	completed, incrementPlayCount := userstate.CompletionState(positionTicks, runtimeTicks)
	if start {
		completed = false
		incrementPlayCount = false
	}
	if stopped && payload.PositionTicks == nil {
		completed = false
		incrementPlayCount = false
	}

	if err := s.user.UpsertPlaybackProgress(r.Context(), models.PlaybackUserDataUpdate{
		ItemID:              itemID,
		UserID:              principal.UserID,
		LastPlayedDate:      userstate.LastPlayedTimestamp(time.Now().UTC()),
		PlaybackPosition:    positionTicks,
		RuntimeTicks:        runtimeTicks,
		AudioStreamIndex:    payload.AudioStreamIndex,
		SubtitleStreamIndex: payload.SubtitleStreamIndex,
		Completed:           completed,
		IncrementPlayCount:  incrementPlayCount,
	}); err != nil {
		s.logger.Error("persist playback state failed", "path", r.URL.Path, "item_id", itemID, "user_id", principal.UserID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func decodePlaybackEventPayload(r *http.Request) (models.PlaybackProgressInfo, error) {
	var payload models.PlaybackProgressInfo
	if r == nil || r.Body == nil {
		return payload, errors.New("empty body")
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		return payload, err
	}
	return payload, nil
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	if strings.TrimSpace(principal.SessionID) != "" {
		s.sessions.Remove(principal.SessionID)
	}
	clearAuthCookie(w, r)

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResumeItems(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "resume state is not configured", http.StatusServiceUnavailable)
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	excludeActive := map[string]struct{}{}
	if parseBoolQuery(r, false, "ExcludeActiveSessions", "excludeActiveSessions") {
		for _, itemID := range s.sessions.ActiveItemIDsForUser(userID) {
			excludeActive[itemID] = struct{}{}
		}
	}

	entries, err := s.user.ListResume(r.Context(), userID, userstate.ResumeOptions{
		ParentID:          queryValueAny(r, "ParentId", "parentId"),
		SearchTerm:        queryValueAny(r, "SearchTerm", "searchTerm"),
		StartIndex:        parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:             parseIntQuery(r, 100, "Limit", "limit"),
		IncludeItemTypes:  querySet(r, "IncludeItemTypes", "includeItemTypes"),
		ExcludeItemTypes:  querySet(r, "ExcludeItemTypes", "excludeItemTypes"),
		MediaTypes:        querySet(r, "MediaTypes", "mediaTypes"),
		ExcludeActiveItem: excludeActive,
	})
	if err != nil {
		s.logger.Error("load resume items failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	items, err := s.materializeEntries(r.Context(), userID, resumeItemIDs(entries))
	if err != nil {
		s.logger.Error("materialize resume items failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	userDataByID := make(map[string]models.UserItemData, len(entries))
	for _, entry := range entries {
		userDataByID[strings.TrimSpace(entry.ItemID)] = entry.UserData
	}
	applyUserData(items, userDataByID)

	writeJSON(w, http.StatusOK, models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(entries),
	})
}

func (s *Server) handleNextUp(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "next up state is not configured", http.StatusServiceUnavailable)
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	nextUpDateCutoff, _ := parseTimestampQuery(r, "NextUpDateCutoff", "nextUpDateCutoff")
	entries, err := s.user.ListNextUp(r.Context(), userID, userstate.NextUpOptions{
		ParentID:         queryValueAny(r, "ParentId", "parentId"),
		SeriesID:         queryValueAny(r, "SeriesId", "seriesId"),
		StartIndex:       parseIntQuery(r, 0, "StartIndex", "startIndex"),
		Limit:            parseIntQuery(r, 100, "Limit", "limit"),
		NextUpDateCutoff: nextUpDateCutoff,
		EnableResumable:  parseBoolQuery(r, false, "EnableResumable", "enableResumable"),
		EnableRewatching: parseBoolQuery(r, false, "EnableRewatching", "enableRewatching"),
	})
	if err != nil {
		s.logger.Error("load next up failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	items, err := s.materializeEntries(r.Context(), userID, nextUpItemIDs(entries))
	if err != nil {
		s.logger.Error("materialize next up failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	userDataByID := make(map[string]models.UserItemData, len(entries))
	for _, entry := range entries {
		userDataByID[strings.TrimSpace(entry.ItemID)] = entry.UserData
	}
	applyUserData(items, userDataByID)

	writeJSON(w, http.StatusOK, models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(entries),
	})
}

func (s *Server) handleDisplayPreferences(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "display preferences are not configured", http.StatusServiceUnavailable)
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	prefs, err := s.user.GetDisplayPreferences(r.Context(), userID, r.PathValue("displayPreferencesId"), queryValueAny(r, "Client", "client"))
	if err != nil {
		s.logger.Error("load display preferences failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if prefs == nil {
		http.NotFound(w, r)
		return
	}

	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handleUpdateDisplayPreferences(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "display preferences are not configured", http.StatusServiceUnavailable)
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	var payload models.DisplayPreferences
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if payload.CustomPrefs == nil {
		payload.CustomPrefs = map[string]string{}
	}

	if err := s.user.UpdateDisplayPreferences(r.Context(), userID, r.PathValue("displayPreferencesId"), queryValueAny(r, "Client", "client"), payload); err != nil {
		s.logger.Error("update display preferences failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func requestedPlaybackUserID(r *http.Request, payload *models.PlaybackInfoRequest) string {
	if payload != nil && payload.UserID != nil && strings.TrimSpace(*payload.UserID) != "" {
		return strings.TrimSpace(*payload.UserID)
	}
	return requestedUserID(r)
}

func decodePlaybackInfoRequest(r *http.Request) (*models.PlaybackInfoRequest, error) {
	if r == nil || r.Body == nil {
		return nil, nil
	}
	defer r.Body.Close()

	if r.ContentLength == 0 {
		return nil, nil
	}

	var payload models.PlaybackInfoRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

func resumeItemIDs(entries []userstate.ResumeEntry) []string {
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.ItemID)
	}
	return result
}

func nextUpItemIDs(entries []userstate.NextUpEntry) []string {
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.ItemID)
	}
	return result
}
