package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/discovery"
	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
	"github.com/jellyflix/jellyflix-backend-go/internal/userstate"
)

func (s *Server) handleSimilarItems(w http.ResponseWriter, r *http.Request) {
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

	baseline, err := s.resolveDiscoveryBaselineItem(r.Context(), itemID)
	if err != nil {
		s.logger.Error("resolve similar baseline failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if baseline == nil {
		http.NotFound(w, r)
		return
	}

	candidates, err := s.loadDiscoveryCandidates(r.Context(), principal.UserID, discoveryParentID(r, baseline), discoveryIncludeTypes(baseline))
	if err != nil {
		s.logger.Error("load similar candidates failed", "path", r.URL.Path, "item_id", itemID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	limit := parseIntQuery(r, 12, "Limit", "limit")
	items := discovery.Similar(*baseline, candidates, limit)
	writeJSON(w, http.StatusOK, models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(items),
	})
}

func (s *Server) handleMovieRecommendations(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	parentID := queryValueAny(r, "ParentId", "parentId")
	categoryLimit := parseIntQuery(r, 6, "CategoryLimit", "categoryLimit")
	itemLimit := parseIntQuery(r, 20, "ItemLimit", "itemLimit")

	seeds, err := s.loadRecommendationSeeds(r.Context(), userID, map[string]struct{}{"movie": {}})
	if err != nil {
		s.logger.Error("load movie recommendation seeds failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	candidates, err := s.loadDiscoveryCandidates(r.Context(), userID, parentID, map[string]struct{}{"movie": {}})
	if err != nil {
		s.logger.Error("load movie recommendation candidates failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	recommendations := discovery.Recommendations(seeds, candidates, categoryLimit, itemLimit)
	writeJSON(w, http.StatusOK, recommendations)
}

func (s *Server) handleUserRecommendations(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	categoryLimit := parseIntQuery(r, 4, "CategoryLimit", "categoryLimit")
	itemLimit := parseIntQuery(r, 12, "ItemLimit", "itemLimit")
	flatLimit := parseIntQuery(r, 24, "Limit", "limit")

	seeds, err := s.loadRecommendationSeeds(r.Context(), userID, nil)
	if err != nil {
		s.logger.Error("load user recommendation seeds failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	candidates, err := s.loadDiscoveryCandidates(r.Context(), userID, queryValueAny(r, "ParentId", "parentId"), nil)
	if err != nil {
		s.logger.Error("load user recommendation candidates failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	grouped := discovery.Recommendations(seeds, candidates, categoryLimit, itemLimit)
	items := flattenRecommendationItems(grouped, flatLimit)
	writeJSON(w, http.StatusOK, models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(items),
	})
}

func (s *Server) handleTrendingItems(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	limit := parseIntQuery(r, 20, "Limit", "limit")
	days := parseIntQuery(r, 14, "Days", "days")
	var since time.Time
	if days > 0 {
		since = time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	}

	trending, err := s.user.ListTrending(r.Context(), since, limit*3)
	if err != nil {
		s.logger.Error("load trending items failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	itemIDs := make([]string, 0, len(trending))
	for _, entry := range trending {
		itemIDs = append(itemIDs, entry.ItemID)
	}

	items, err := s.materializeEntries(r.Context(), principal.UserID, itemIDs)
	if err != nil {
		s.logger.Error("materialize trending items failed", "path", r.URL.Path, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if len(items) > limit {
		items = items[:limit]
	}
	writeJSON(w, http.StatusOK, models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(items),
	})
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}
	if s.user == nil {
		http.Error(w, "user state is not configured", http.StatusServiceUnavailable)
		return
	}

	userID := requestedUserID(r)
	if userID == "" {
		userID = principal.UserID
	}
	if !s.authorizeRequestedUser(w, principal, userID) {
		return
	}

	sectionLimit := parseIntQuery(r, 20, "SectionLimit", "sectionLimit")
	recommendationGroups := parseIntQuery(r, 4, "RecommendationGroups", "recommendationGroups")
	recommendationItems := parseIntQuery(r, 12, "RecommendationItems", "recommendationItems")
	parentID := queryValueAny(r, "ParentId", "parentId")

	response, err := s.buildHomeResponse(r.Context(), principal, userID, parentID, sectionLimit, recommendationGroups, recommendationItems)
	if err != nil {
		s.logger.Error("build home response failed", "path", r.URL.Path, "user_id", userID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) querySpecialItems(r *http.Request, userID string, options catalog.QueryOptions, filters map[string]struct{}) (models.QueryResult[models.BaseItem], bool, error) {
	if len(filters) == 0 || s.user == nil || strings.TrimSpace(userID) == "" {
		return models.QueryResult[models.BaseItem]{}, false, nil
	}

	var items []models.BaseItem
	var err error
	handled := false

	switch {
	case hasFilter(filters, "isresumable"):
		handled = true
		items, err = s.loadResumeFilteredItems(r, userID, options)
	case hasFavoriteFilter(filters):
		handled = true
		items, err = s.loadFavoriteFilteredItems(r, userID, options)
	}
	if err != nil || !handled {
		return models.QueryResult[models.BaseItem]{}, handled, err
	}

	items = applyItemPostFilters(items, filters)
	total := len(items)
	items = paginateItems(items, options.StartIndex, options.Limit)
	return models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: total,
	}, true, nil
}

func (s *Server) loadResumeFilteredItems(r *http.Request, userID string, options catalog.QueryOptions) ([]models.BaseItem, error) {
	entries, err := s.user.ListResume(r.Context(), userID, userResumeOptions(options))
	if err != nil {
		return nil, err
	}

	items, err := s.materializeEntries(r.Context(), userID, resumeItemIDs(entries))
	if err != nil {
		return nil, err
	}

	userDataByID := make(map[string]models.UserItemData, len(entries))
	for _, entry := range entries {
		userDataByID[strings.TrimSpace(entry.ItemID)] = entry.UserData
	}
	applyUserData(items, userDataByID)
	return items, nil
}

func (s *Server) loadFavoriteFilteredItems(r *http.Request, userID string, options catalog.QueryOptions) ([]models.BaseItem, error) {
	itemIDs, err := s.user.ListFavoriteItemIDs(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	items, err := s.materializeEntries(r.Context(), userID, itemIDs)
	if err != nil {
		return nil, err
	}
	return filterMaterializedItems(items, options), nil
}

func (s *Server) loadDiscoveryCandidates(ctx context.Context, userID, parentID string, includeItemTypes map[string]struct{}) ([]models.BaseItem, error) {
	result := make([]models.BaseItem, 0, 256)
	startIndex := 0

	for {
		page, err := s.catalog.GetItems(ctx, s.cfg.ServerID, catalog.QueryOptions{
			ParentID:         parentID,
			StartIndex:       startIndex,
			Limit:            500,
			Recursive:        true,
			IncludeItemTypes: includeItemTypes,
			MediaTypes:       map[string]struct{}{"video": {}},
		})
		if err != nil {
			return nil, err
		}
		result = append(result, page.Items...)
		startIndex += len(page.Items)
		if len(page.Items) == 0 || startIndex >= page.TotalRecordCount {
			break
		}
	}

	if err := s.enrichItemsWithUserData(ctx, userID, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Server) loadRecommendationSeeds(ctx context.Context, userID string, allowedTypes map[string]struct{}) ([]discovery.RecommendationSeed, error) {
	activity, err := s.user.ListRecentActivity(ctx, userID, 24)
	if err != nil {
		return nil, err
	}

	result := make([]discovery.RecommendationSeed, 0, len(activity))
	seen := map[string]struct{}{}
	for _, entry := range activity {
		seedItem, err := s.resolveActivitySeedItem(ctx, entry)
		if err != nil {
			return nil, err
		}
		if seedItem == nil {
			continue
		}
		if len(allowedTypes) > 0 {
			if _, ok := allowedTypes[strings.ToLower(strings.TrimSpace(derefString(seedItem.Type)))]; !ok {
				continue
			}
		}

		seedID := strings.TrimSpace(seedItem.ID)
		if _, ok := seen[seedID]; ok {
			continue
		}
		seen[seedID] = struct{}{}

		result = append(result, discovery.RecommendationSeed{
			Item:       *seedItem,
			Liked:      entry.IsFavorite,
			PlayedAt:   entry.LastPlayedDate,
			CategoryID: fmt.Sprintf("%s:%s", seedID, ternaryString(entry.IsFavorite, "liked", "played")),
		})
	}

	return result, nil
}

func (s *Server) resolveActivitySeedItem(ctx context.Context, entry userstate.ActivityEntry) (*models.BaseItem, error) {
	itemID := firstNonEmpty(entry.SeriesID, entry.ItemID)
	if itemID == "" {
		return nil, nil
	}
	return s.catalog.GetItem(ctx, s.cfg.ServerID, itemID)
}

func (s *Server) resolveDiscoveryBaselineItem(ctx context.Context, itemID string) (*models.BaseItem, error) {
	item, err := s.catalog.GetItem(ctx, s.cfg.ServerID, itemID)
	if err != nil || item == nil {
		return item, err
	}
	switch strings.ToLower(strings.TrimSpace(derefString(item.Type))) {
	case "episode", "season":
		if seriesID := strings.TrimSpace(derefString(item.SeriesID)); seriesID != "" {
			return s.catalog.GetItem(ctx, s.cfg.ServerID, seriesID)
		}
	}
	return item, nil
}

func discoveryParentID(r *http.Request, item *models.BaseItem) string {
	if requested := strings.TrimSpace(queryValueAny(r, "ParentId", "parentId")); requested != "" {
		return requested
	}
	switch strings.ToLower(strings.TrimSpace(derefString(item.Type))) {
	case "movie":
		return ""
	case "series":
		return ""
	default:
		return ""
	}
}

func discoveryIncludeTypes(item *models.BaseItem) map[string]struct{} {
	switch strings.ToLower(strings.TrimSpace(derefString(item.Type))) {
	case "movie":
		return map[string]struct{}{"movie": {}}
	case "series", "season", "episode":
		return map[string]struct{}{"series": {}}
	default:
		return map[string]struct{}{"movie": {}, "series": {}}
	}
}

func filterMaterializedItems(items []models.BaseItem, options catalog.QueryOptions) []models.BaseItem {
	filtered := make([]models.BaseItem, 0, len(items))
	searchTerm := strings.ToLower(strings.TrimSpace(options.SearchTerm))
	for _, item := range items {
		if !matchesMaterializedSearch(item, searchTerm) {
			continue
		}
		if !matchesMaterializedType(item, options.IncludeItemTypes) {
			continue
		}
		if !matchesMaterializedMediaType(item, options.MediaTypes) {
			continue
		}
		if !matchesMaterializedMetadataFilters(item, options) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func applyItemPostFilters(items []models.BaseItem, filters map[string]struct{}) []models.BaseItem {
	if len(filters) == 0 {
		return items
	}
	filtered := make([]models.BaseItem, 0, len(items))
	for _, item := range items {
		if hasFilter(filters, "isunplayed") && (item.UserData == nil || item.UserData.Played) {
			continue
		}
		if hasFilter(filters, "isplayed") && (item.UserData == nil || !item.UserData.Played) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func flattenRecommendationItems(recommendations []models.Recommendation, limit int) []models.BaseItem {
	if limit <= 0 {
		limit = 24
	}
	items := make([]models.BaseItem, 0, limit)
	seen := map[string]struct{}{}
	for _, recommendation := range recommendations {
		for _, item := range recommendation.Items {
			id := strings.TrimSpace(item.ID)
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			items = append(items, item)
			if len(items) >= limit {
				return items
			}
		}
	}
	return items
}

func (s *Server) buildHomeResponse(ctx context.Context, principal *authstore.Principal, userID, parentID string, sectionLimit, recommendationGroups, recommendationItems int) (*models.HomeResponse, error) {
	sections := make([]models.HomeSection, 0, 8)

	if resumeSection, err := s.buildResumeSection(ctx, userID, sectionLimit); err != nil {
		return nil, err
	} else if resumeSection != nil {
		sections = append(sections, *resumeSection)
	}

	if nextUpSection, err := s.buildNextUpSection(ctx, userID, parentID, sectionLimit); err != nil {
		return nil, err
	} else if nextUpSection != nil {
		sections = append(sections, *nextUpSection)
	}

	if watchlistSection, err := s.buildWatchlistSection(ctx, userID, sectionLimit); err != nil {
		return nil, err
	} else if watchlistSection != nil {
		sections = append(sections, *watchlistSection)
	}

	if trendingSection, err := s.buildTrendingSection(ctx, principal.UserID, sectionLimit); err != nil {
		return nil, err
	} else if trendingSection != nil {
		sections = append(sections, *trendingSection)
	}

	if latestMovieSection, err := s.buildLatestSection(ctx, principal.UserID, parentID, sectionLimit, map[string]struct{}{"movie": {}}, "latest_movies", "Últimos filmes"); err != nil {
		return nil, err
	} else if latestMovieSection != nil {
		sections = append(sections, *latestMovieSection)
	}

	if latestSeriesSection, err := s.buildLatestSection(ctx, principal.UserID, parentID, sectionLimit, map[string]struct{}{"series": {}}, "latest_series", "Últimas séries"); err != nil {
		return nil, err
	} else if latestSeriesSection != nil {
		sections = append(sections, *latestSeriesSection)
	}

	recommendationSections, err := s.buildRecommendationSections(ctx, userID, parentID, recommendationGroups, recommendationItems)
	if err != nil {
		return nil, err
	}
	sections = append(sections, recommendationSections...)

	return &models.HomeResponse{
		UserID:      userID,
		GeneratedAt: time.Now().UTC(),
		Sections:    sections,
	}, nil
}

func (s *Server) buildResumeSection(ctx context.Context, userID string, limit int) (*models.HomeSection, error) {
	entries, err := s.user.ListResume(ctx, userID, userstate.ResumeOptions{
		StartIndex:        0,
		Limit:             limit,
		ExcludeActiveItem: map[string]struct{}{},
	})
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}

	items, err := s.materializeEntries(ctx, userID, resumeItemIDs(entries))
	if err != nil {
		return nil, err
	}
	userDataByID := make(map[string]models.UserItemData, len(entries))
	for _, entry := range entries {
		userDataByID[strings.TrimSpace(entry.ItemID)] = entry.UserData
	}
	applyUserData(items, userDataByID)

	return &models.HomeSection{
		ID:               "resume",
		Kind:             "resume",
		Title:            "Continuar assistindo",
		Items:            items,
		TotalRecordCount: len(entries),
	}, nil
}

func (s *Server) buildNextUpSection(ctx context.Context, userID, parentID string, limit int) (*models.HomeSection, error) {
	entries, err := s.user.ListNextUp(ctx, userID, userstate.NextUpOptions{
		ParentID:         parentID,
		StartIndex:       0,
		Limit:            limit,
		EnableResumable:  true,
		EnableRewatching: false,
	})
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}

	items, err := s.materializeEntries(ctx, userID, nextUpItemIDs(entries))
	if err != nil {
		return nil, err
	}
	userDataByID := make(map[string]models.UserItemData, len(entries))
	for _, entry := range entries {
		userDataByID[strings.TrimSpace(entry.ItemID)] = entry.UserData
	}
	applyUserData(items, userDataByID)

	return &models.HomeSection{
		ID:               "next_up",
		Kind:             "next_up",
		Title:            "Próximo episódio",
		Items:            items,
		TotalRecordCount: len(entries),
	}, nil
}

func (s *Server) buildWatchlistSection(ctx context.Context, userID string, limit int) (*models.HomeSection, error) {
	itemIDs, err := s.user.ListFavoriteItemIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(itemIDs) == 0 {
		return nil, nil
	}

	items, err := s.materializeEntries(ctx, userID, itemIDs)
	if err != nil {
		return nil, err
	}
	if len(items) > limit {
		items = items[:limit]
	}

	return &models.HomeSection{
		ID:               "watchlist",
		Kind:             "watchlist",
		Title:            "Minha lista",
		Items:            items,
		TotalRecordCount: len(itemIDs),
	}, nil
}

func (s *Server) buildTrendingSection(ctx context.Context, userID string, limit int) (*models.HomeSection, error) {
	since := time.Now().UTC().Add(-14 * 24 * time.Hour)
	trending, err := s.user.ListTrending(ctx, since, limit*3)
	if err != nil {
		return nil, err
	}
	if len(trending) == 0 {
		return nil, nil
	}

	itemIDs := make([]string, 0, len(trending))
	for _, entry := range trending {
		itemIDs = append(itemIDs, entry.ItemID)
	}
	items, err := s.materializeEntries(ctx, userID, itemIDs)
	if err != nil {
		return nil, err
	}
	if len(items) > limit {
		items = items[:limit]
	}

	return &models.HomeSection{
		ID:               "trending",
		Kind:             "trending",
		Title:            "Em alta",
		Items:            items,
		TotalRecordCount: len(items),
	}, nil
}

func (s *Server) buildLatestSection(ctx context.Context, userID, parentID string, limit int, includeItemTypes map[string]struct{}, sectionID, title string) (*models.HomeSection, error) {
	items, err := s.catalog.GetLatest(ctx, s.cfg.ServerID, catalog.LatestOptions{
		ParentID:         parentID,
		Limit:            limit,
		IncludeItemTypes: includeItemTypes,
	})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	if err := s.enrichItemsWithUserData(ctx, userID, items); err != nil {
		return nil, err
	}

	return &models.HomeSection{
		ID:               sectionID,
		Kind:             sectionID,
		Title:            title,
		Items:            items,
		TotalRecordCount: len(items),
	}, nil
}

func (s *Server) buildRecommendationSections(ctx context.Context, userID, parentID string, categoryLimit, itemLimit int) ([]models.HomeSection, error) {
	seeds, err := s.loadRecommendationSeeds(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	if len(seeds) == 0 {
		return nil, nil
	}

	candidates, err := s.loadDiscoveryCandidates(ctx, userID, parentID, nil)
	if err != nil {
		return nil, err
	}

	recommendations := discovery.Recommendations(seeds, candidates, categoryLimit, itemLimit)
	sections := make([]models.HomeSection, 0, len(recommendations))
	for _, recommendation := range recommendations {
		if len(recommendation.Items) == 0 {
			continue
		}
		sections = append(sections, models.HomeSection{
			ID:                 "recommendation:" + strings.TrimSpace(recommendation.CategoryID),
			Kind:               "recommendation",
			Title:              recommendationSectionTitle(recommendation),
			Items:              recommendation.Items,
			TotalRecordCount:   len(recommendation.Items),
			RecommendationType: recommendation.RecommendationType,
			BaselineItemName:   recommendation.BaselineItemName,
		})
	}

	return sections, nil
}

func recommendationSectionTitle(recommendation models.Recommendation) string {
	baseline := strings.TrimSpace(recommendation.BaselineItemName)
	if baseline == "" {
		return "Recomendados para você"
	}

	switch strings.TrimSpace(recommendation.RecommendationType) {
	case "SimilarToLikedItem":
		return "Baseado em " + baseline
	default:
		return "Porque você assistiu " + baseline
	}
}

func paginateItems(items []models.BaseItem, startIndex, limit int) []models.BaseItem {
	if startIndex < 0 {
		startIndex = 0
	}
	if startIndex > len(items) {
		startIndex = len(items)
	}
	if limit <= 0 {
		limit = len(items)
	}
	endIndex := startIndex + limit
	if endIndex > len(items) {
		endIndex = len(items)
	}
	return items[startIndex:endIndex]
}

func matchesMaterializedSearch(item models.BaseItem, searchTerm string) bool {
	if searchTerm == "" {
		return true
	}
	candidates := []string{
		derefString(item.Name),
		derefString(item.OriginalTitle),
		derefString(item.SeriesName),
		derefString(item.SeasonName),
		derefString(item.Overview),
		derefString(item.OfficialRating),
	}
	for _, value := range item.Genres {
		candidates = append(candidates, value)
	}
	for _, studio := range item.Studios {
		candidates = append(candidates, studio.Name)
	}
	for _, person := range item.People {
		candidates = append(candidates, person.Name)
		candidates = append(candidates, person.Role)
	}
	for _, tag := range item.Tags {
		candidates = append(candidates, tag)
	}
	for _, candidate := range candidates {
		if strings.Contains(strings.ToLower(strings.TrimSpace(candidate)), searchTerm) {
			return true
		}
	}
	return false
}

func matchesMaterializedType(item models.BaseItem, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[strings.ToLower(strings.TrimSpace(derefString(item.Type)))]
	return ok
}

func matchesMaterializedMetadataFilters(item models.BaseItem, options catalog.QueryOptions) bool {
	if !matchesMaterializedNameIDs(item.GenreItems, options.GenreIDs) {
		return false
	}
	if !matchesMaterializedNameIDs(item.Studios, options.StudioIDs) {
		return false
	}
	if !matchesMaterializedPeople(item.People, options.PersonIDs) {
		return false
	}
	return true
}

func matchesMaterializedNameIDs(values []models.NameIDPair, expected []string) bool {
	if len(expected) == 0 {
		return true
	}
	if len(values) == 0 {
		return false
	}
	lookup := make(map[string]struct{}, len(values))
	for _, value := range values {
		if trimmed := strings.ToLower(strings.TrimSpace(value.ID)); trimmed != "" {
			lookup[trimmed] = struct{}{}
		}
	}
	for _, candidate := range expected {
		if _, ok := lookup[strings.ToLower(strings.TrimSpace(candidate))]; ok {
			return true
		}
	}
	return false
}

func matchesMaterializedPeople(values []models.BaseItemPerson, expected []string) bool {
	if len(expected) == 0 {
		return true
	}
	if len(values) == 0 {
		return false
	}
	lookup := make(map[string]struct{}, len(values))
	for _, value := range values {
		if trimmed := strings.ToLower(strings.TrimSpace(value.ID)); trimmed != "" {
			lookup[trimmed] = struct{}{}
		}
	}
	for _, candidate := range expected {
		if _, ok := lookup[strings.ToLower(strings.TrimSpace(candidate))]; ok {
			return true
		}
	}
	return false
}

func matchesMaterializedMediaType(item models.BaseItem, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[strings.ToLower(strings.TrimSpace(derefString(item.MediaType)))]
	return ok
}

func hasFavoriteFilter(filters map[string]struct{}) bool {
	return hasFilter(filters, "isfavorite") || hasFilter(filters, "isfavoriteorliked") || hasFilter(filters, "isinwatchlist")
}

func hasFilter(filters map[string]struct{}, key string) bool {
	if len(filters) == 0 {
		return false
	}
	_, ok := filters[strings.ToLower(strings.TrimSpace(key))]
	return ok
}

func userResumeOptions(options catalog.QueryOptions) userstate.ResumeOptions {
	return userstate.ResumeOptions{
		ParentID:          options.ParentID,
		SearchTerm:        options.SearchTerm,
		StartIndex:        0,
		Limit:             0,
		IncludeItemTypes:  options.IncludeItemTypes,
		MediaTypes:        options.MediaTypes,
		ExcludeActiveItem: map[string]struct{}{},
	}
}

func ternaryString(condition bool, whenTrue, whenFalse string) string {
	if condition {
		return whenTrue
	}
	return whenFalse
}
