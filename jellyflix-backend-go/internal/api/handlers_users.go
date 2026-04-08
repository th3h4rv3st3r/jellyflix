package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
	"github.com/jellyflix/jellyflix-backend-go/internal/nativeauth"
	"github.com/jellyflix/jellyflix-backend-go/internal/sessionstate"
)

func (s *Server) handlePublicUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.auth.ListUsers(r.Context())
	if err != nil {
		s.logger.Error("load public users failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	result := make([]models.User, 0, len(users))
	for _, user := range users {
		result = append(result, s.mapUserRecordWithImage(r.Context(), user))
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAuthenticateByName(w http.ResponseWriter, r *http.Request) {
	if s.native == nil {
		http.Error(w, "native auth is not configured", http.StatusServiceUnavailable)
		return
	}

	var request models.AuthenticateByNameRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	now := time.Now().UTC()
	rateLimitKey := authRateLimitKey(r, request.Username)
	s.loginLim.Prune(now)
	if blocked, retryAfter := s.loginLim.IsBlocked(rateLimitKey, now); blocked {
		writeTooManyRequests(w, retryAfter)
		return
	}

	user, err := s.auth.AuthenticateUsernamePassword(r.Context(), request.Username, request.Pw)
	if err != nil {
		s.logger.Error("authenticate by name failed", "path", r.URL.Path, "username", request.Username, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		if blocked, retryAfter := s.loginLim.RegisterFailure(rateLimitKey, now); blocked {
			writeTooManyRequests(w, retryAfter)
			return
		}
		writeUnauthorized(w, s.cfg)
		return
	}
	s.loginLim.Reset(rateLimitKey)

	clientContext := nativeauth.ParseClientContext(r)

	// Generate a UUID device token for app compatibility (iOS, Android, Tizen).
	// Apps expect standard UUID tokens, not custom formats.
	deviceToken := uuid.NewString()
	if err := s.auth.RegisterDeviceToken(r.Context(), user.ID, deviceToken, clientContext.Device, clientContext.DeviceID, clientContext.Client, clientContext.Version); err != nil {
		s.logger.Error("register device token failed", "path", r.URL.Path, "username", user.Username, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	// Also issue a native session for internal tracking.
	_, principal, err := s.native.Issue(user.ID, user.Username, s.cfg.ServerID, clientContext)
	if err != nil {
		s.logger.Error("issue native auth token failed", "path", r.URL.Path, "username", user.Username, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	setAuthCookie(w, r, s.cfg, deviceToken)

	s.sessions.Upsert(sessionstate.Session{
		ID:                    principal.SessionID,
		UserID:                user.ID,
		UserName:              user.Username,
		Client:                clientContext.Client,
		DeviceName:            clientContext.Device,
		DeviceID:              clientContext.DeviceID,
		ApplicationVersion:    clientContext.Version,
		LastActivityDate:      now,
		LastPlaybackCheckIn:   now,
		IsActive:              true,
		SupportsMediaControl:  false,
		SupportsRemoteControl: false,
		ServerID:              s.cfg.ServerID,
	})

	mappedUser := s.mapUserRecordWithImage(r.Context(), *user)
	writeJSON(w, http.StatusOK, models.AuthenticationResult{
		User:        mappedUser,
		SessionInfo: mapSession(principal, s.cfg, s.sessions),
		AccessToken: deviceToken,
		ServerID:    s.cfg.ServerID,
	})
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	_, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	users, err := s.auth.ListUsers(r.Context())
	if err != nil {
		s.logger.Error("load users failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	result := make([]models.User, 0, len(users))
	for _, user := range users {
		result = append(result, s.mapUserRecordWithImage(r.Context(), user))
	}

	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}

	var request models.UserCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	createdUser, err := s.auth.CreateUser(r.Context(), request.Name, request.Password, request.IsAdministrator)
	if err != nil {
		if errors.Is(err, authstore.ErrDuplicateUsername) {
			http.Error(w, "username is already in use", http.StatusConflict)
			return
		}
		if errors.Is(err, authstore.ErrNewPasswordRequired) {
			http.Error(w, "password is required", http.StatusBadRequest)
			return
		}
		s.logger.Error("create user failed", "path", r.URL.Path, "name", request.Name, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if createdUser == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusCreated, s.mapUserRecordWithImage(r.Context(), *createdUser))
}

func (s *Server) handleCurrentUser(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	if strings.TrimSpace(principal.UserID) == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	user, err := s.auth.GetUserByID(r.Context(), principal.UserID)
	if err != nil {
		s.logger.Error("load current user failed", "path", r.URL.Path, "user_id", principal.UserID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleUserByID(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	user, err := s.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		s.logger.Error("load user failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.NotFound(w, r)
		return
	}

	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleUpdateUserProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeSelfOrAdministrator(w, r, principal, userID) {
		return
	}

	var request models.UserProfileUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	user, err := s.auth.UpdateUserProfile(r.Context(), userID, authstore.UserProfileUpdate{
		Username: request.Name,
	})
	if err != nil {
		if errors.Is(err, authstore.ErrDuplicateUsername) {
			http.Error(w, "username is already in use", http.StatusConflict)
			return
		}
		s.logger.Error("update user profile failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.NotFound(w, r)
		return
	}

	s.refreshSessionUserName(userID, user.Username)
	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleUpdateUserConfiguration(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeSelfOrAdministrator(w, r, principal, userID) {
		return
	}

	var request models.UserConfiguration
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	user, err := s.auth.UpdateUserConfiguration(r.Context(), userID, authstore.UserConfigurationUpdate{
		AudioLanguagePreference:    request.AudioLanguagePreference,
		DisplayCollectionsView:     request.DisplayCollectionsView,
		DisplayMissingEpisodes:     request.DisplayMissingEpisodes,
		EnableLocalPassword:        request.EnableLocalPassword,
		EnableNextEpisodeAutoPlay:  request.EnableNextEpisodeAutoPlay,
		HidePlayedInLatest:         request.HidePlayedInLatest,
		PlayDefaultAudioTrack:      request.PlayDefaultAudioTrack,
		RememberAudioSelections:    request.RememberAudioSelections,
		RememberSubtitleSelections: request.RememberSubtitleSelections,
		SubtitleLanguagePreference: request.SubtitleLanguagePreference,
		SubtitleMode:               subtitleModeValue(request.SubtitleMode),
	})
	if err != nil {
		s.logger.Error("update user configuration failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.NotFound(w, r)
		return
	}

	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleChangeUserPassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeSelfOrAdministrator(w, r, principal, userID) {
		return
	}

	var request models.UserPasswordChangeRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	requireCurrent := principal.Source != "api_key" && strings.EqualFold(principal.UserID, userID)
	if err := s.auth.ChangePassword(r.Context(), userID, request.CurrentPassword, request.NewPassword, requireCurrent); err != nil {
		if errors.Is(err, authstore.ErrCurrentPasswordInvalid) {
			http.Error(w, "current password is invalid", http.StatusBadRequest)
			return
		}
		if errors.Is(err, authstore.ErrNewPasswordRequired) {
			http.Error(w, "new password is required", http.StatusBadRequest)
			return
		}
		s.logger.Error("change user password failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUploadUserImage(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeSelfOrAdministrator(w, r, principal, userID) {
		return
	}

	if err := r.ParseMultipartForm(8 << 20); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	file, header, err := firstMultipartFile(r, "file", "image", "Image")
	if err != nil {
		http.Error(w, "profile image is required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 8<<20))
	if err != nil {
		s.logger.Error("read uploaded user image failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if _, err := s.auth.UpsertProfileImage(r.Context(), userID, header.Filename, header.Header.Get("Content-Type"), data); err != nil {
		if errors.Is(err, authstore.ErrUnsupportedProfileImage) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.logger.Error("update user image failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	user, err := s.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		s.logger.Error("reload user after image update failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.NotFound(w, r)
		return
	}

	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleDeleteUserImage(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeSelfOrAdministrator(w, r, principal, userID) {
		return
	}

	if err := s.auth.DeleteProfileImage(r.Context(), userID); err != nil {
		s.logger.Error("delete user image failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	user, err := s.auth.GetUserByID(r.Context(), userID)
	if err != nil {
		s.logger.Error("reload user after image delete failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if user == nil {
		http.NotFound(w, r)
		return
	}

	writeJSON(w, http.StatusOK, s.mapUserRecordWithImage(r.Context(), *user))
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	if userID == "" {
		http.NotFound(w, r)
		return
	}

	if err := s.auth.DeleteUser(r.Context(), userID); err != nil {
		if errors.Is(err, authstore.ErrDeleteLastAdministrator) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		s.logger.Error("delete user failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	s.removeSessionsForUser(userID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMarkPlayed(w http.ResponseWriter, r *http.Request) {
	s.handleSetPlayedState(w, r, strings.TrimSpace(r.PathValue("userId")), strings.TrimSpace(r.PathValue("itemId")), true)
}

func (s *Server) handleMarkUnplayed(w http.ResponseWriter, r *http.Request) {
	s.handleSetPlayedState(w, r, strings.TrimSpace(r.PathValue("userId")), strings.TrimSpace(r.PathValue("itemId")), false)
}

func (s *Server) handleMarkFavorite(w http.ResponseWriter, r *http.Request) {
	s.handleSetFavoriteState(w, r, strings.TrimSpace(r.PathValue("userId")), strings.TrimSpace(r.PathValue("itemId")), true)
}

func (s *Server) handleUnmarkFavorite(w http.ResponseWriter, r *http.Request) {
	s.handleSetFavoriteState(w, r, strings.TrimSpace(r.PathValue("userId")), strings.TrimSpace(r.PathValue("itemId")), false)
}

func (s *Server) handleCurrentUserMarkPlayed(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	s.handleSetPlayedState(w, r, principal.UserID, strings.TrimSpace(r.PathValue("itemId")), true)
}

func (s *Server) handleCurrentUserMarkUnplayed(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	s.handleSetPlayedState(w, r, principal.UserID, strings.TrimSpace(r.PathValue("itemId")), false)
}

func (s *Server) handleUserPlayedItemsFallbackRoute(w http.ResponseWriter, r *http.Request) {
	segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(segments) == 2 && strings.EqualFold(segments[0], "UserPlayedItems") {
		principal, ok := s.requireAuthorizedBrowseUser(w, r)
		if !ok {
			return
		}

		itemID := strings.TrimSpace(segments[1])
		switch r.Method {
		case http.MethodPost:
			s.handleSetPlayedState(w, r, principal.UserID, itemID, true)
			return
		case http.MethodDelete:
			s.handleSetPlayedState(w, r, principal.UserID, itemID, false)
			return
		}
	}

	http.NotFound(w, r)
}

func (s *Server) handleUsersFallbackRoute(w http.ResponseWriter, r *http.Request) {
	segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(segments) == 4 && strings.EqualFold(segments[0], "Users") && strings.EqualFold(segments[2], "PlayedItems") {
		switch r.Method {
		case http.MethodPost:
			s.handleSetPlayedState(w, r, strings.TrimSpace(segments[1]), strings.TrimSpace(segments[3]), true)
			return
		case http.MethodDelete:
			s.handleSetPlayedState(w, r, strings.TrimSpace(segments[1]), strings.TrimSpace(segments[3]), false)
			return
		}
	}

	http.NotFound(w, r)
}

func (s *Server) handleSetPlayedState(w http.ResponseWriter, r *http.Request, userID string, itemID string, played bool) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	if userID == "" || itemID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	targetItemIDs, err := s.resolvePlayedStateTargets(r.Context(), itemID)
	if err != nil {
		s.logger.Error("resolve played state targets failed", "path", r.URL.Path, "user_id", userID, "item_id", itemID, "played", played, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if len(targetItemIDs) == 0 {
		http.NotFound(w, r)
		return
	}

	changedAt, ok := parseTimestampQuery(r, "DatePlayed", "datePlayed")
	if !ok {
		changedAt = time.Now().UTC()
	}
	if err := s.user.SetPlayedStates(r.Context(), userID, targetItemIDs, played, changedAt); err != nil {
		s.logger.Error("update played state failed", "path", r.URL.Path, "user_id", userID, "item_id", itemID, "target_item_count", len(targetItemIDs), "played", played, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	responseUserData, changedUserData, err := s.loadChangedUserDataPayload(r.Context(), userID, itemID, targetItemIDs, played, changedAt)
	if err != nil {
		s.logger.Warn("load changed user data payload failed", "path", r.URL.Path, "user_id", userID, "item_id", itemID, "played", played, "error", err)
		responseUserData = fallbackUserItemData(itemID, played, changedAt)
		changedUserData = []models.UserItemData{responseUserData}
	}

	s.sockets.broadcastUserDataChanged(r.Context(), s.logger, userID, changedUserData)
	writeJSON(w, http.StatusOK, responseUserData)
}

func (s *Server) handleSetFavoriteState(w http.ResponseWriter, r *http.Request, userID string, itemID string, favorite bool) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	if userID == "" || itemID == "" {
		http.NotFound(w, r)
		return
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	if err := s.user.SetFavoriteState(r.Context(), userID, itemID, favorite); err != nil {
		s.logger.Error("update favorite state failed", "path", r.URL.Path, "user_id", userID, "item_id", itemID, "favorite", favorite, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	responseUserData, err := s.loadEffectiveItemUserData(r.Context(), userID, itemID)
	if err != nil {
		s.logger.Warn("load favorite user data failed", "path", r.URL.Path, "user_id", userID, "item_id", itemID, "favorite", favorite, "error", err)
		responseUserData = models.UserItemData{
			ItemID:     itemID,
			Key:        defaultUserDataKey(itemID),
			IsFavorite: favorite,
		}
	} else if strings.TrimSpace(responseUserData.ItemID) == "" {
		responseUserData = models.UserItemData{
			ItemID:     itemID,
			Key:        defaultUserDataKey(itemID),
			IsFavorite: favorite,
		}
	}

	responseUserData.IsFavorite = favorite
	s.sockets.broadcastUserDataChanged(r.Context(), s.logger, userID, []models.UserItemData{responseUserData})
	writeJSON(w, http.StatusOK, responseUserData)
}

func (s *Server) loadChangedUserDataPayload(ctx context.Context, userID, requestedItemID string, targetItemIDs []string, played bool, changedAt time.Time) (models.UserItemData, []models.UserItemData, error) {
	responseUserData, err := s.loadEffectiveItemUserData(ctx, userID, requestedItemID)
	if err != nil {
		return models.UserItemData{}, nil, err
	}
	if strings.TrimSpace(responseUserData.ItemID) == "" {
		responseUserData = fallbackUserItemData(requestedItemID, played, changedAt)
	}

	if len(targetItemIDs) <= 1 || s.user == nil {
		return responseUserData, []models.UserItemData{responseUserData}, nil
	}

	loaded, err := s.user.LoadUserData(ctx, userID, targetItemIDs)
	if err != nil {
		return responseUserData, []models.UserItemData{responseUserData}, nil
	}

	notifications := make([]models.UserItemData, 0, len(loaded)+1)
	seen := map[string]struct{}{}
	notifications = append(notifications, responseUserData)
	seen[strings.TrimSpace(responseUserData.ItemID)] = struct{}{}
	for _, itemID := range targetItemIDs {
		itemID = strings.TrimSpace(itemID)
		if itemID == "" {
			continue
		}
		data, ok := loaded[itemID]
		if !ok {
			continue
		}
		if _, exists := seen[itemID]; exists {
			continue
		}
		seen[itemID] = struct{}{}
		notifications = append(notifications, data)
	}

	return responseUserData, notifications, nil
}

func (s *Server) loadEffectiveItemUserData(ctx context.Context, userID, itemID string) (models.UserItemData, error) {
	if s.catalog == nil || s.user == nil {
		return models.UserItemData{}, nil
	}

	item, err := s.catalog.GetItem(ctx, s.cfg.ServerID, itemID)
	if err != nil {
		return models.UserItemData{}, err
	}
	if item == nil {
		return models.UserItemData{}, nil
	}

	items := []models.BaseItem{*item}
	if err := s.enrichItemsWithUserData(ctx, userID, items); err != nil {
		return models.UserItemData{}, err
	}
	if items[0].UserData != nil {
		return *items[0].UserData, nil
	}
	return models.UserItemData{}, nil
}

func fallbackUserItemData(itemID string, played bool, changedAt time.Time) models.UserItemData {
	data := models.UserItemData{
		ItemID:                strings.TrimSpace(itemID),
		Key:                   defaultUserDataKey(itemID),
		PlaybackPositionTicks: 0,
		PlayCount:             0,
		Played:                played,
	}
	if played {
		data.PlayCount = 1
	}
	if !changedAt.IsZero() {
		timestamp := changedAt.UTC()
		data.LastPlayedDate = &timestamp
	}
	return data
}

func defaultUserDataKey(itemID string) string {
	replacer := strings.NewReplacer("-", "", "{", "", "}", "")
	return strings.ToLower(replacer.Replace(strings.TrimSpace(itemID)))
}

func (s *Server) resolvePlayedStateTargets(ctx context.Context, itemID string) ([]string, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, nil
	}

	item, err := s.catalog.GetItem(ctx, s.cfg.ServerID, itemID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, nil
	}

	targets := []string{item.ID}
	if !item.IsFolder {
		return targets, nil
	}

	seen := map[string]struct{}{strings.TrimSpace(item.ID): {}}
	startIndex := 0
	for {
		result, err := s.catalog.GetItems(ctx, s.cfg.ServerID, catalog.QueryOptions{
			ParentID:   item.ID,
			Recursive:  true,
			StartIndex: startIndex,
			Limit:      500,
			MediaTypes: map[string]struct{}{"video": {}},
		})
		if err != nil {
			return nil, err
		}

		for _, child := range result.Items {
			if child.IsFolder {
				continue
			}
			childID := strings.TrimSpace(child.ID)
			if childID == "" {
				continue
			}
			if _, ok := seen[childID]; ok {
				continue
			}
			seen[childID] = struct{}{}
			targets = append(targets, childID)
		}

		startIndex += len(result.Items)
		if startIndex >= result.TotalRecordCount || len(result.Items) == 0 {
			break
		}
	}

	return targets, nil
}

func (s *Server) handleUserImage(w http.ResponseWriter, r *http.Request) {
	principal, err := s.authenticateRequest(r)
	if err != nil {
		s.logger.Error("authenticate request failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	userID := strings.TrimSpace(queryValueAny(r, "UserId", "userId"))
	s.logger.Info("user image request", "path", r.URL.Path, "query", r.URL.RawQuery, "user_id", userID, "authenticated", principal != nil)
	if userID == "" {
		if principal == nil {
			s.logger.Info("user image missing user id while unauthenticated", "path", r.URL.Path)
			http.Error(w, "UserId is required if unauthenticated", http.StatusBadRequest)
			return
		}
		userID = strings.TrimSpace(principal.UserID)
	}
	// Profile images are safe to expose to any authenticated user so admin/user lists
	// can render avatars without requiring self-or-admin checks per image request.
	if principal == nil && userID == "" {
		http.Error(w, "UserId is required if unauthenticated", http.StatusBadRequest)
		return
	}

	s.logger.Info("user image serving", "path", r.URL.Path, "user_id", userID)
	s.serveUserImage(w, r, userID)
}

func (s *Server) handleUserImageLegacy(w http.ResponseWriter, r *http.Request) {
	principal, err := s.authenticateRequest(r)
	if err != nil {
		s.logger.Error("authenticate request failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	imageType := strings.ToLower(strings.TrimSpace(r.PathValue("imageType")))
	if imageType != "" && imageType != "profile" && imageType != "primary" {
		http.NotFound(w, r)
		return
	}

	userID := strings.TrimSpace(r.PathValue("userId"))
	s.logger.Info("legacy user image request", "path", r.URL.Path, "user_id", userID, "authenticated", principal != nil)
	if userID == "" {
		http.NotFound(w, r)
		return
	}
	// Allow any authenticated user to fetch profile images so lists and selectors
	// can render avatars consistently.
	if principal == nil && userID == "" {
		http.NotFound(w, r)
		return
	}

	s.logger.Info("legacy user image serving", "path", r.URL.Path, "user_id", userID)
	s.serveUserImage(w, r, userID)
}

func (s *Server) serveUserImage(w http.ResponseWriter, r *http.Request, userID string) {
	if s.auth == nil {
		http.NotFound(w, r)
		return
	}

	image, err := s.auth.GetProfileImage(r.Context(), userID)
	if err != nil {
		s.logger.Error("load user image failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if image == nil {
		http.NotFound(w, r)
		return
	}

	file, safePath, err := openSafeFile(image.Path, s.userImageRoots())
	if err != nil {
		if errors.Is(err, errUnsafeFilePath) {
			s.logger.Warn("user image path rejected as unsafe", "path", image.Path, "user_id", userID)
			http.Error(w, "invalid image path", http.StatusBadRequest)
			return
		}
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		s.logger.Error("open user image failed", "path", image.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		s.logger.Error("stat user image failed", "path", image.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	contentType := "image/jpeg"
	switch strings.ToLower(filepath.Ext(safePath)) {
	case ".png":
		contentType = "image/png"
	case ".webp":
		contentType = "image/webp"
	case ".gif":
		contentType = "image/gif"
	}

	lastModified := info.ModTime().UTC()
	if image.LastModified != nil {
		lastModified = image.LastModified.UTC()
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", image.ETag)
	setImageCacheHeaders(w.Header())
	http.ServeContent(w, r, filepath.Base(safePath), lastModified, file)
}

func (s *Server) authorizeSelfOrAdministrator(w http.ResponseWriter, r *http.Request, principal *authstore.Principal, requestedUserID string) bool {
	if principal == nil {
		writeUnauthorized(w, s.cfg)
		return false
	}
	if requestedUserID == "" {
		http.NotFound(w, r)
		return false
	}
	if principal.Source == "api_key" || strings.EqualFold(principal.UserID, requestedUserID) {
		return true
	}

	_, _, ok := s.requireAdministrator(w, r)
	return ok
}

func (s *Server) refreshSessionUserName(userID, userName string) {
	if s.sessions == nil {
		return
	}

	for _, session := range s.sessions.List() {
		if !strings.EqualFold(strings.TrimSpace(session.UserID), strings.TrimSpace(userID)) {
			continue
		}
		session.UserName = userName
		s.sessions.Upsert(session)
	}
}

func (s *Server) removeSessionsForUser(userID string) {
	if s.sessions == nil {
		return
	}

	for _, session := range s.sessions.List() {
		if strings.EqualFold(strings.TrimSpace(session.UserID), strings.TrimSpace(userID)) {
			s.sessions.Remove(session.ID)
		}
	}
}

func (s *Server) mapUserRecordWithImage(ctx context.Context, user authstore.UserRecord) models.User {
	dto := mapUserRecord(user, s.cfg)
	if s.auth == nil {
		return dto
	}

	image, err := s.auth.GetProfileImage(ctx, user.ID)
	if err != nil || image == nil || strings.TrimSpace(image.ETag) == "" {
		return dto
	}

	tag := strings.Trim(strings.TrimSpace(image.ETag), `"`)
	if tag == "" {
		tag = strings.TrimSpace(image.ETag)
	}
	if tag == "" {
		return dto
	}

	dto.PrimaryImageTag = &tag
	aspect := 1.0
	dto.PrimaryImageAspectRatio = &aspect
	return dto
}

func firstMultipartFile(r *http.Request, fieldNames ...string) (multipart.File, *multipart.FileHeader, error) {
	for _, fieldName := range fieldNames {
		file, header, err := r.FormFile(fieldName)
		if err == nil {
			return file, header, nil
		}
		if errors.Is(err, http.ErrMissingFile) {
			continue
		}
		return nil, nil, err
	}
	return nil, nil, http.ErrMissingFile
}

func subtitleModeValue(value *string) int {
	if value == nil {
		return 0
	}

	switch strings.ToLower(strings.TrimSpace(*value)) {
	case "", "default":
		return 0
	case "always":
		return 1
	case "onlyforced":
		return 2
	case "none":
		return 3
	case "smart":
		return 4
	default:
		return 0
	}
}

func mapUserRecord(user authstore.UserRecord, cfg config.Config) models.User {
	hasPassword := user.HasPassword
	hasConfiguredPassword := user.HasPassword
	hasConfiguredEasyPassword := false
	enableAutoLogin := user.EnableAutoLogin

	return models.User{
		Name:                      user.Username,
		ServerID:                  cfg.ServerID,
		ServerName:                cfg.ServerName,
		ID:                        user.ID,
		HasPassword:               &hasPassword,
		HasConfiguredPassword:     &hasConfiguredPassword,
		HasConfiguredEasyPassword: &hasConfiguredEasyPassword,
		EnableAutoLogin:           &enableAutoLogin,
		LastLoginDate:             user.LastLoginDate,
		LastActivityDate:          user.LastActivityDate,
		Configuration:             mapUserConfiguration(user),
		Policy:                    mapUserPolicy(user),
	}
}

func mapUserConfiguration(user authstore.UserRecord) models.UserConfiguration {
	return models.UserConfiguration{
		AudioLanguagePreference:    user.AudioLanguagePreference,
		CastReceiverID:             user.CastReceiverID,
		DisplayCollectionsView:     user.DisplayCollectionsView,
		DisplayMissingEpisodes:     user.DisplayMissingEpisodes,
		EnableLocalPassword:        user.EnableLocalPassword,
		EnableNextEpisodeAutoPlay:  user.EnableNextEpisodeAutoPlay,
		GroupedFolders:             []string{},
		HidePlayedInLatest:         user.HidePlayedInLatest,
		LatestItemsExcludes:        []string{},
		MyMediaExcludes:            []string{},
		OrderedViews:               []string{},
		PlayDefaultAudioTrack:      user.PlayDefaultAudioTrack,
		RememberAudioSelections:    user.RememberAudioSelections,
		RememberSubtitleSelections: user.RememberSubtitleSelections,
		SubtitleLanguagePreference: user.SubtitleLanguagePreference,
		SubtitleMode:               subtitleModeName(user.SubtitleMode),
	}
}

func mapUserPolicy(user authstore.UserRecord) models.UserPolicy {
	return models.UserPolicy{
		AccessSchedules:                  []models.AccessSchedule{},
		AllowedTags:                      []string{},
		AuthenticationProviderID:         firstNonEmpty(user.AuthenticationProviderID, defaultAuthenticationProviderID),
		BlockUnratedItems:                []string{},
		BlockedChannels:                  []string{},
		BlockedMediaFolders:              []string{},
		BlockedTags:                      []string{},
		EnableAllChannels:                permissionValue(user, permissionEnableAllChannels, true),
		EnableAllDevices:                 permissionValue(user, permissionEnableAllDevices, true),
		EnableAllFolders:                 permissionValue(user, permissionEnableAllFolders, true),
		EnableAudioPlaybackTranscoding:   permissionValue(user, permissionEnableAudioPlaybackTranscoding, true),
		EnableCollectionManagement:       permissionValue(user, permissionEnableCollectionManagement, false),
		EnableContentDeletion:            permissionValue(user, permissionEnableContentDeletion, false),
		EnableContentDeletionFromFolders: []string{},
		EnableContentDownloading:         permissionValue(user, permissionEnableContentDownloading, true),
		EnableLiveTvAccess:               permissionValue(user, permissionEnableLiveTvAccess, true),
		EnableLiveTvManagement:           permissionValue(user, permissionEnableLiveTvManagement, true),
		EnableLyricManagement:            permissionValue(user, permissionEnableLyricManagement, false),
		EnableMediaConversion:            permissionValue(user, permissionEnableMediaConversion, true),
		EnableMediaPlayback:              permissionValue(user, permissionEnableMediaPlayback, true),
		EnablePlaybackRemuxing:           permissionValue(user, permissionEnablePlaybackRemuxing, true),
		EnablePublicSharing:              permissionValue(user, permissionEnablePublicSharing, true),
		EnableRemoteAccess:               permissionValue(user, permissionEnableRemoteAccess, true),
		EnableRemoteControlOfOtherUsers:  permissionValue(user, permissionEnableRemoteControlOfOtherUsers, false),
		EnableSharedDeviceControl:        permissionValue(user, permissionEnableSharedDeviceControl, true),
		EnableSubtitleManagement:         permissionValue(user, permissionEnableSubtitleManagement, false),
		EnableSyncTranscoding:            permissionValue(user, permissionEnableSyncTranscoding, true),
		EnableUserPreferenceAccess:       user.EnableUserPreferenceAccess,
		EnableVideoPlaybackTranscoding:   permissionValue(user, permissionEnableVideoPlaybackTranscoding, true),
		EnabledChannels:                  []string{},
		EnabledDevices:                   []string{},
		EnabledFolders:                   []string{},
		ForceRemoteSourceTranscoding:     permissionValue(user, permissionForceRemoteSourceTranscoding, false),
		InvalidLoginAttemptCount:         user.InvalidLoginAttemptCount,
		IsAdministrator:                  permissionValue(user, permissionIsAdministrator, false),
		IsDisabled:                       permissionValue(user, permissionIsDisabled, false),
		IsHidden:                         permissionValue(user, permissionIsHidden, true),
		LoginAttemptsBeforeLockout:       user.LoginAttemptsBeforeLockout,
		MaxActiveSessions:                user.MaxActiveSessions,
		MaxParentalRating:                user.MaxParentalRatingScore,
		MaxParentalSubRating:             user.MaxParentalRatingSubScore,
		PasswordResetProviderID:          firstNonEmpty(user.PasswordResetProviderID, defaultPasswordResetProviderID),
		RemoteClientBitrateLimit:         user.RemoteClientBitrateLimit,
		SyncPlayAccess:                   syncPlayAccessName(user.SyncPlayAccess),
	}
}

func permissionValue(user authstore.UserRecord, kind int, fallback bool) bool {
	if user.Permissions == nil {
		return fallback
	}
	if value, ok := user.Permissions[kind]; ok {
		return value
	}
	return fallback
}

func subtitleModeName(value int) *string {
	var result string
	switch value {
	case 0:
		result = "Default"
	case 1:
		result = "Always"
	case 2:
		result = "OnlyForced"
	case 3:
		result = "None"
	case 4:
		result = "Smart"
	default:
		return nil
	}
	return &result
}

func syncPlayAccessName(value int) *string {
	var result string
	switch value {
	case 0:
		result = "CreateAndJoinGroups"
	case 1:
		result = "JoinGroups"
	case 2:
		result = "None"
	default:
		return nil
	}
	return &result
}

const (
	defaultAuthenticationProviderID = "Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider"
	defaultPasswordResetProviderID  = "Jellyfin.Server.Implementations.Users.DefaultPasswordResetProvider"

	permissionIsAdministrator                 = 0
	permissionIsHidden                        = 1
	permissionIsDisabled                      = 2
	permissionEnableSharedDeviceControl       = 3
	permissionEnableRemoteAccess              = 4
	permissionEnableLiveTvManagement          = 5
	permissionEnableLiveTvAccess              = 6
	permissionEnableMediaPlayback             = 7
	permissionEnableAudioPlaybackTranscoding  = 8
	permissionEnableVideoPlaybackTranscoding  = 9
	permissionEnableContentDeletion           = 10
	permissionEnableContentDownloading        = 11
	permissionEnableSyncTranscoding           = 12
	permissionEnableMediaConversion           = 13
	permissionEnableAllDevices                = 14
	permissionEnableAllChannels               = 15
	permissionEnableAllFolders                = 16
	permissionEnablePublicSharing             = 17
	permissionEnableRemoteControlOfOtherUsers = 18
	permissionEnablePlaybackRemuxing          = 19
	permissionForceRemoteSourceTranscoding    = 20
	permissionEnableCollectionManagement      = 21
	permissionEnableSubtitleManagement        = 22
	permissionEnableLyricManagement           = 23
)
