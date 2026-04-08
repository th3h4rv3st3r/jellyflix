package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/branding"
	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/librarydb"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
	"github.com/jellyflix/jellyflix-backend-go/internal/nativeauth"
	"github.com/jellyflix/jellyflix-backend-go/internal/playback"
	"github.com/jellyflix/jellyflix-backend-go/internal/sessionstate"
	"github.com/jellyflix/jellyflix-backend-go/internal/userstate"
)

type Server struct {
	cfg      config.Config
	logger   *slog.Logger
	branding *branding.Provider
	library  *librarydb.Store
	catalog  catalogReader
	auth     *authstore.Store
	native   *nativeauth.Service
	user     *userstate.Store
	sessions *sessionstate.Store
	playback *playback.Service
	sockets  *socketHub
	loginLim *authRateLimiter
	startedAt time.Time
}

type catalogReader interface {
	GetRootFolder(ctx context.Context, serverID string) (*models.BaseItem, error)
	GetUserViews(ctx context.Context, serverID string) (models.QueryResult[models.BaseItem], error)
	GetItem(ctx context.Context, serverID, itemID string) (*models.BaseItem, error)
	GetItems(ctx context.Context, serverID string, options catalog.QueryOptions) (models.QueryResult[models.BaseItem], error)
	GetLatest(ctx context.Context, serverID string, options catalog.LatestOptions) ([]models.BaseItem, error)
	GetImage(ctx context.Context, itemID, imageType string, imageIndex int) (*catalog.ImageFile, error)
	GetFilters(ctx context.Context, options catalog.FilterOptions) (models.QueryFilters, error)
	GetStudios(ctx context.Context, serverID string, options catalog.StudioOptions) (models.QueryResult[models.BaseItem], error)
	GetStudioImage(ctx context.Context, studioName, imageType string, imageIndex int) (*catalog.ImageFile, error)
	GetPersons(ctx context.Context, serverID string, options catalog.PersonOptions) (models.QueryResult[models.BaseItem], error)
}

func New(cfg config.Config, logger *slog.Logger, brandingProvider *branding.Provider, library *librarydb.Store, catalogReader catalogReader, auth *authstore.Store, native *nativeauth.Service, userState *userstate.Store, sessions *sessionstate.Store, playbackService *playback.Service) *Server {
	return &Server{
		cfg:      cfg,
		logger:   logger,
		branding: brandingProvider,
		library:  library,
		catalog:  catalogReader,
		auth:     auth,
		native:   native,
		user:     userState,
		sessions: sessions,
		playback: playbackService,
		sockets:  newSocketHub(),
		loginLim: newAuthRateLimiter(8, 10*time.Minute, 15*time.Minute),
		startedAt: time.Now().UTC(),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /ready", s.handleReady)
	mux.HandleFunc("GET /Metrics", s.handleMetrics)
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /web", s.handleWebPlaceholder)
	mux.HandleFunc("GET /web/", s.handleWebPlaceholder)
	mux.HandleFunc("GET /web/index.html", s.handleWebPlaceholder)
	mux.HandleFunc("GET /System/Info/Public", s.handleSystemInfoPublic)
	mux.HandleFunc("GET /System/Info", s.handleSystemInfo)
	mux.HandleFunc("GET /QuickConnect/Enabled", s.handleQuickConnectEnabled)
	mux.HandleFunc("GET /Branding/Configuration", s.handleBrandingConfiguration)
	mux.HandleFunc("GET /Branding/Css", s.handleBrandingCSS)
	mux.HandleFunc("GET /Branding/Css.css", s.handleBrandingCSS)
	mux.HandleFunc("GET /Ingestion/Summary", s.handleIngestionSummary)
	mux.HandleFunc("GET /Ingestion/Failures", s.handleIngestionFailures)
	mux.HandleFunc("GET /Ingestion/Jobs", s.handleIngestionJobs)
	mux.HandleFunc("GET /Ingestion/Jobs/{jobId}", s.handleIngestionJob)
	mux.HandleFunc("GET /Users", s.handleUsers)
	mux.HandleFunc("POST /Users", s.handleCreateUser)
	mux.HandleFunc("POST /Users/", s.handleUsersFallbackRoute)
	mux.HandleFunc("DELETE /Users/", s.handleUsersFallbackRoute)
	mux.HandleFunc("GET /Users/Public", s.handlePublicUsers)
	mux.HandleFunc("POST /Users/AuthenticateByName", s.handleAuthenticateByName)
	mux.HandleFunc("GET /Users/Me", s.handleCurrentUser)
	mux.HandleFunc("POST /UserPlayedItems/", s.handleUserPlayedItemsFallbackRoute)
	mux.HandleFunc("DELETE /UserPlayedItems/", s.handleUserPlayedItemsFallbackRoute)
	mux.HandleFunc("POST /UserPlayedItems/{itemId}", s.handleCurrentUserMarkPlayed)
	mux.HandleFunc("DELETE /UserPlayedItems/{itemId}", s.handleCurrentUserMarkUnplayed)
	mux.HandleFunc("GET /Users/{userId}", s.handleUserByID)
	mux.HandleFunc("POST /Users/{userId}/FavoriteItems/{itemId}", s.handleMarkFavorite)
	mux.HandleFunc("DELETE /Users/{userId}/FavoriteItems/{itemId}", s.handleUnmarkFavorite)
	mux.HandleFunc("POST /Users/{userId}/PersonalItems/{itemId}", s.handleMarkFavorite)
	mux.HandleFunc("DELETE /Users/{userId}/PersonalItems/{itemId}", s.handleUnmarkFavorite)
	mux.HandleFunc("POST /Users/{userId}/PlayedItems/{itemId}", s.handleMarkPlayed)
	mux.HandleFunc("DELETE /Users/{userId}/PlayedItems/{itemId}", s.handleMarkUnplayed)
	mux.HandleFunc("POST /Users/{userId}/Profile", s.handleUpdateUserProfile)
	mux.HandleFunc("POST /Users/{userId}/Configuration", s.handleUpdateUserConfiguration)
	mux.HandleFunc("POST /Users/{userId}/Password", s.handleChangeUserPassword)
	mux.HandleFunc("POST /Users/{userId}/Images/Primary", s.handleUploadUserImage)
	mux.HandleFunc("DELETE /Users/{userId}/Images/Primary", s.handleDeleteUserImage)
	mux.HandleFunc("DELETE /Users/{userId}", s.handleDeleteUser)
	mux.HandleFunc("GET /UserViews", s.handleUserViews)
	mux.HandleFunc("GET /Users/{userId}/Views", s.handleUserViews)
	mux.HandleFunc("GET /Library/VirtualFolders", s.handleLibraryVirtualFolders)
	mux.HandleFunc("GET /Items/Root", s.handleRootFolder)
	mux.HandleFunc("GET /Users/{userId}/Items/Root", s.handleRootFolder)
	mux.HandleFunc("GET /Items/Latest", s.handleLatestItems)
	mux.HandleFunc("GET /Users/{userId}/Items/Latest", s.handleLatestItems)
	mux.HandleFunc("GET /Items", s.handleItems)
	mux.HandleFunc("GET /Users/{userId}/Items", s.handleItems)
	mux.HandleFunc("GET /Items/{itemId}", s.handleItem)
	mux.HandleFunc("GET /Users/{userId}/Items/{itemId}", s.handleItem)
	mux.HandleFunc("GET /Items/{itemId}/Images/{imageType}", s.handleImage)
	mux.HandleFunc("HEAD /Items/{itemId}/Images/{imageType}", s.handleImage)
	mux.HandleFunc("GET /Items/{itemId}/Images/{imageType}/{imageIndex}", s.handleImage)
	mux.HandleFunc("HEAD /Items/{itemId}/Images/{imageType}/{imageIndex}", s.handleImage)
	mux.HandleFunc("GET /Items/{itemId}/SpecialFeatures", s.handleSpecialFeatures)
	mux.HandleFunc("GET /Items/{itemId}/LocalTrailers", s.handleLocalTrailers)
	mux.HandleFunc("GET /Items/{itemId}/Similar", s.handleSimilarItems)
	mux.HandleFunc("GET /Items/Trending", s.handleTrendingItems)
	mux.HandleFunc("GET /Users/{userId}/Recommendations", s.handleUserRecommendations)
	mux.HandleFunc("GET /Movies/Recommendations", s.handleMovieRecommendations)
	mux.HandleFunc("GET /Home", s.handleHome)
	mux.HandleFunc("GET /Users/{userId}/Home", s.handleHome)
	mux.HandleFunc("GET /Shows/", s.handleShowsRoute)
	mux.HandleFunc("GET /Shows/{seriesId}/Seasons", s.handleShowSeasons)
	mux.HandleFunc("GET /Shows/{seriesId}/Episodes", s.handleShowEpisodes)
	mux.HandleFunc("GET /UserImage", s.handleUserImage)
	mux.HandleFunc("HEAD /UserImage", s.handleUserImage)
	mux.HandleFunc("GET /Users/{userId}/Images/{imageType}", s.handleUserImageLegacy)
	mux.HandleFunc("HEAD /Users/{userId}/Images/{imageType}", s.handleUserImageLegacy)
	mux.HandleFunc("GET /Users/{userId}/Images/{imageType}/{imageIndex}", s.handleUserImageLegacy)
	mux.HandleFunc("HEAD /Users/{userId}/Images/{imageType}/{imageIndex}", s.handleUserImageLegacy)
	mux.HandleFunc("GET /Studios", s.handleStudios)
	mux.HandleFunc("GET /Persons", s.handlePersons)
	mux.HandleFunc("GET /People", s.handlePersons)
	mux.HandleFunc("GET /Studios/{name}/Images/{imageType}", s.handleStudioImage)
	mux.HandleFunc("HEAD /Studios/{name}/Images/{imageType}", s.handleStudioImage)
	mux.HandleFunc("GET /Studios/{name}/Images/{imageType}/{imageIndex}", s.handleStudioImage)
	mux.HandleFunc("HEAD /Studios/{name}/Images/{imageType}/{imageIndex}", s.handleStudioImage)
	mux.HandleFunc("GET /Items/Filters", s.handleFilters)
	mux.HandleFunc("GET /Items/{itemId}/MediaSegments", s.handleMediaSegments)
	mux.HandleFunc("GET /Videos/{itemId}/Segments", s.handleMediaSegments)
	mux.HandleFunc("GET /Items/{itemId}/PlaybackInfo", s.handlePlaybackInfo)
	mux.HandleFunc("POST /Items/{itemId}/PlaybackInfo", s.handlePlaybackInfo)
	mux.HandleFunc("GET /Videos/{itemId}/stream", s.handleVideoStream)
	mux.HandleFunc("HEAD /Videos/{itemId}/stream", s.handleVideoStream)
	mux.HandleFunc("GET /DisplayPreferences/{displayPreferencesId}", s.handleDisplayPreferences)
	mux.HandleFunc("POST /DisplayPreferences/{displayPreferencesId}", s.handleUpdateDisplayPreferences)
	mux.HandleFunc("GET /UserItems/Resume", s.handleResumeItems)
	mux.HandleFunc("GET /Users/{userId}/Items/Resume", s.handleResumeItems)
	mux.HandleFunc("GET /Shows/NextUp", s.handleNextUp)
	mux.HandleFunc("GET /Playback/BitrateTest", s.handleBitrateTest)
	mux.HandleFunc("GET /System/Endpoint", s.handleSystemEndpoint)
	mux.HandleFunc("GET /Sessions", s.handleSessions)
	mux.HandleFunc("POST /Sessions/Capabilities", s.handlePostCapabilities)
	mux.HandleFunc("POST /Sessions/Capabilities/Full", s.handlePostCapabilitiesFull)
	mux.HandleFunc("POST /Sessions/Playing", s.handlePlaybackStart)
	mux.HandleFunc("POST /Sessions/Playing/Progress", s.handlePlaybackProgress)
	mux.HandleFunc("POST /Sessions/Playing/Ping", s.handlePlaybackPing)
	mux.HandleFunc("POST /Sessions/Playing/Stopped", s.handlePlaybackStopped)
	mux.HandleFunc("POST /Sessions/Logout", s.handleLogout)
	mux.HandleFunc("GET /socket", s.handleSocket)

	return s.logRequests(s.withAPIPrefix(mux))
}

func (s *Server) withAPIPrefix(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL == nil {
			next.ServeHTTP(w, r)
			return
		}

		path := strings.TrimSpace(r.URL.Path)
		if path != "/api" && !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		strippedPath := strings.TrimPrefix(path, "/api")
		if strippedPath == "" {
			strippedPath = "/"
		}

		clone := r.Clone(r.Context())
		clone.URL = cloneURL(r.URL)
		clone.URL.Path = strippedPath
		if clone.URL.RawPath != "" {
			rawPath := strings.TrimPrefix(clone.URL.RawPath, "/api")
			if rawPath == "" {
				rawPath = "/"
			}
			clone.URL.RawPath = rawPath
		}

		next.ServeHTTP(w, clone)
	})
}

func cloneURL(source *url.URL) *url.URL {
	if source == nil {
		return &url.URL{}
	}
	copy := *source
	return &copy
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("healthy"))
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.library != nil {
		if _, err := s.library.GetIngestionMetrics(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ready"))
}

func (s *Server) requireAuthorizedBrowseUser(w http.ResponseWriter, r *http.Request) (*authstore.Principal, bool) {
	principal, err := s.authenticateRequest(r)
	if err != nil {
		s.logger.Error("authenticate request failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return nil, false
	}
	if principal == nil {
		writeUnauthorized(w, s.cfg)
		return nil, false
	}
	if principal.Source != "api_key" {
		refreshAuthCookie(w, r, s.cfg, principal.Token)
	}
	if sessionID := s.ensureSession(principal); sessionID != "" {
		principal.SessionID = sessionID
		s.sessions.Touch(principal.SessionID, time.Now().UTC())
	}
	return principal, true
}

func (s *Server) requireAdministrator(w http.ResponseWriter, r *http.Request) (*authstore.Principal, *authstore.UserRecord, bool) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return nil, nil, false
	}

	if principal.Source == "api_key" {
		return principal, nil, true
	}
	if s.auth == nil {
		http.Error(w, "auth is not configured", http.StatusServiceUnavailable)
		return nil, nil, false
	}

	user, err := s.auth.GetUserByID(r.Context(), principal.UserID)
	if err != nil {
		s.logger.Error("load admin user failed", "path", r.URL.Path, "user_id", principal.UserID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return nil, nil, false
	}
	if user == nil {
		writeUnauthorized(w, s.cfg)
		return nil, nil, false
	}
	if !permissionValue(*user, permissionIsAdministrator, false) {
		writeForbidden(w)
		return nil, nil, false
	}

	return principal, user, true
}

func (s *Server) authorizeRequestedUser(w http.ResponseWriter, principal *authstore.Principal, requestedUserID string) bool {
	if principal == nil {
		writeUnauthorized(w, s.cfg)
		return false
	}
	if requestedUserID == "" || principal.Source == "api_key" {
		return true
	}
	if principal.UserID == requestedUserID {
		return true
	}
	writeForbidden(w)
	return false
}

func (s *Server) materializeEntries(ctx context.Context, userID string, itemIDs []string) ([]models.BaseItem, error) {
	result := make([]models.BaseItem, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		item, err := s.catalog.GetItem(ctx, s.cfg.ServerID, itemID)
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		result = append(result, *item)
	}

	if err := s.enrichItemsWithUserData(ctx, userID, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Server) enrichItemsWithUserData(ctx context.Context, userID string, items []models.BaseItem) error {
	if s.user == nil || len(items) == 0 || strings.TrimSpace(userID) == "" {
		return nil
	}

	itemIDs := make([]string, 0, len(items))
	for _, item := range items {
		itemIDs = append(itemIDs, item.ID)
	}

	userData, err := s.user.LoadUserData(ctx, userID, itemIDs)
	if err != nil {
		return err
	}

	applyUserData(items, userData)
	if err := s.applyAggregatedFolderUserData(ctx, userID, items); err != nil {
		return err
	}
	return nil
}

func (s *Server) applyAggregatedFolderUserData(ctx context.Context, userID string, items []models.BaseItem) error {
	if s.user == nil || len(items) == 0 {
		return nil
	}

	folderIDs := make([]string, 0, len(items))
	for _, item := range items {
		if supportsAggregatedPlayedState(item) {
			folderIDs = append(folderIDs, item.ID)
		}
	}
	if len(folderIDs) == 0 {
		return nil
	}

	aggregates, err := s.user.LoadFolderAggregates(ctx, userID, folderIDs)
	if err != nil {
		return err
	}

	for index := range items {
		aggregate, ok := lookupFolderAggregateByItemID(aggregates, items[index].ID)
		if !ok {
			continue
		}

		current := items[index].UserData
		if current == nil {
			current = &models.UserItemData{
				Key:        strings.ToLower(strings.ReplaceAll(items[index].ID, "-", "")),
				ItemID:     items[index].ID,
				Played:     false,
				PlayCount:  0,
				IsFavorite: false,
			}
		} else {
			copy := *current
			current = &copy
		}

		unplayed := aggregate.UnplayedItemCount
		current.UnplayedItemCount = &unplayed
		current.Played = aggregate.Played
		if aggregate.PlayedPercentage != nil {
			value := *aggregate.PlayedPercentage
			current.PlayedPercentage = &value
		} else {
			current.PlayedPercentage = nil
		}

		if aggregate.TotalItemCount > 0 {
			total := aggregate.TotalItemCount
			items[index].RecursiveItemCount = &total
		}
		items[index].UserData = current
	}

	return nil
}

func applyUserData(items []models.BaseItem, userDataByID map[string]models.UserItemData) {
	for index := range items {
		data, ok := lookupUserDataByItemID(userDataByID, items[index].ID)
		if !ok {
			continue
		}
		copy := data
		items[index].UserData = &copy
	}
}

func lookupUserDataByItemID(userDataByID map[string]models.UserItemData, itemID string) (models.UserItemData, bool) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return models.UserItemData{}, false
	}
	if data, ok := userDataByID[itemID]; ok {
		return data, true
	}
	upperID := strings.ToUpper(itemID)
	if data, ok := userDataByID[upperID]; ok {
		return data, true
	}
	lowerID := strings.ToLower(itemID)
	if data, ok := userDataByID[lowerID]; ok {
		return data, true
	}
	return models.UserItemData{}, false
}

func lookupFolderAggregateByItemID(aggregates map[string]userstate.FolderAggregate, itemID string) (userstate.FolderAggregate, bool) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return userstate.FolderAggregate{}, false
	}
	if aggregate, ok := aggregates[itemID]; ok {
		return aggregate, true
	}
	upperID := strings.ToUpper(itemID)
	if aggregate, ok := aggregates[upperID]; ok {
		return aggregate, true
	}
	lowerID := strings.ToLower(itemID)
	if aggregate, ok := aggregates[lowerID]; ok {
		return aggregate, true
	}
	return userstate.FolderAggregate{}, false
}

func supportsAggregatedPlayedState(item models.BaseItem) bool {
	if !item.IsFolder {
		return false
	}

	switch strings.TrimSpace(derefString(item.Type)) {
	case "Series", "Season", "Folder", "CollectionFolder", "AggregateFolder":
		return true
	}

	collectionType := strings.TrimSpace(derefString(item.CollectionType))
	return strings.EqualFold(collectionType, "movies") || strings.EqualFold(collectionType, "tvshows")
}

func (s *Server) Shutdown(ctx context.Context) error {
	_ = ctx
	_ = s.auth.Close()
	if s.user != nil {
		_ = s.user.Close()
	}
	return s.library.Close()
}

func mapSession(principal *authstore.Principal, cfg config.Config, store *sessionstate.Store) models.SessionInfo {
	now := time.Now().UTC()
	session := models.SessionInfo{
		ID:                    principal.SessionID,
		UserID:                principal.UserID,
		UserName:              principal.Username,
		Client:                principal.Client,
		LastActivityDate:      now,
		LastPlaybackCheckIn:   now,
		DeviceName:            principal.Device,
		DeviceType:            "Unknown",
		DeviceID:              principal.DeviceID,
		ApplicationVersion:    principal.Version,
		IsActive:              true,
		SupportsMediaControl:  false,
		SupportsRemoteControl: false,
		ServerID:              cfg.ServerID,
	}

	if store == nil || strings.TrimSpace(principal.SessionID) == "" {
		return session
	}

	if stored, ok := store.Get(principal.SessionID); ok {
		session.LastActivityDate = stored.LastActivityDate
		session.LastPlaybackCheckIn = stored.LastPlaybackCheckIn
		session.Client = stored.Client
		session.DeviceName = stored.DeviceName
		session.DeviceID = stored.DeviceID
		session.ApplicationVersion = stored.ApplicationVersion
		session.IsActive = stored.IsActive
		session.SupportsMediaControl = stored.SupportsMediaControl
		session.SupportsRemoteControl = stored.SupportsRemoteControl
		session.ServerID = stored.ServerID
		session.Capabilities = stored.Capabilities
	}

	return session
}
