package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

const (
	posterAspectRatio     = 2.0 / 3.0
	widescreenAspectRatio = 16.0 / 9.0
	localizedMoviesName   = "Filmes"
	localizedShowsName    = "Séries"
)

type QueryOptions struct {
	ParentID         string
	SearchTerm       string
	StartIndex       int
	Limit            int
	Recursive        bool
	IncludeItemTypes map[string]struct{}
	MediaTypes       map[string]struct{}
	IDs              []string
	PersonIDs        []string
	GenreIDs         []string
	StudioIDs        []string
}

type LatestOptions struct {
	ParentID         string
	Limit            int
	IncludeItemTypes map[string]struct{}
}

type FilterOptions struct {
	ParentID         string
	Recursive        bool
	IncludeItemTypes map[string]struct{}
	MediaTypes       map[string]struct{}
}

type StudioOptions struct {
	ParentID         string
	StartIndex       int
	Limit            int
	Recursive        bool
	SearchTerm       string
	IncludeItemTypes map[string]struct{}
	MediaTypes       map[string]struct{}
}

type PersonOptions struct {
	ParentID         string
	StartIndex       int
	Limit            int
	SearchTerm       string
	Recursive        bool
	IncludeItemTypes map[string]struct{}
	MediaTypes       map[string]struct{}
	PersonTypes      map[string]struct{}
}

type ImageFile struct {
	Path         string
	ContentType  string
	ETag         string
	LastModified time.Time
}

type Reader struct {
	libraryDBPath string
	connectionDSN string

	mu              sync.Mutex
	snapshot        *snapshot
	snapshotVersion time.Time
}

func New(libraryDBPath string) *Reader {
	return &Reader{
		libraryDBPath: libraryDBPath,
		connectionDSN: "file:" + libraryDBPath + "?mode=ro&_busy_timeout=5000",
	}
}

func (r *Reader) GetRootFolder(ctx context.Context, serverID string) (*models.BaseItem, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return current.materialize(current.rootID, serverID), nil
}

func (r *Reader) GetUserViews(ctx context.Context, serverID string) (models.QueryResult[models.BaseItem], error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return models.QueryResult[models.BaseItem]{}, err
	}
	return current.materializeChildren(current.rootID, serverID), nil
}

func (r *Reader) GetItem(ctx context.Context, serverID, itemID string) (*models.BaseItem, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return current.materialize(itemID, serverID), nil
}

func (r *Reader) GetItems(ctx context.Context, serverID string, options QueryOptions) (models.QueryResult[models.BaseItem], error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return models.QueryResult[models.BaseItem]{}, err
	}

	var candidates []*catalogEntry
	if len(options.IDs) > 0 {
		candidates = make([]*catalogEntry, 0, len(options.IDs))
		for _, id := range options.IDs {
			if entry := current.lookupEntry(id); entry != nil {
				candidates = append(candidates, entry)
			}
		}
	} else {
		scopeID := options.ParentID
		if strings.TrimSpace(scopeID) == "" {
			scopeID = current.rootID
		}
		if options.Recursive {
			candidates = current.getDescendants(scopeID)
		} else {
			candidates = current.getChildren(scopeID)
		}
	}

	filtered := make([]*catalogEntry, 0, len(candidates))
	for _, entry := range candidates {
		if !matchesSearch(entry, options.SearchTerm) {
			continue
		}
		if !matchesType(entry, options.IncludeItemTypes) {
			continue
		}
		if !matchesMediaType(entry, options.MediaTypes) {
			continue
		}
		if !matchesMetadataFilters(entry, options) {
			continue
		}
		filtered = append(filtered, entry)
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		if searchTerm := strings.TrimSpace(options.SearchTerm); searchTerm != "" {
			leftScore := searchScore(filtered[i], searchTerm)
			rightScore := searchScore(filtered[j], searchTerm)
			if leftScore != rightScore {
				return leftScore > rightScore
			}
		}
		return compareEntries(filtered[i], filtered[j]) < 0
	})

	startIndex := max(options.StartIndex, 0)
	limit := clamp(options.Limit, 1, 500)
	if startIndex > len(filtered) {
		startIndex = len(filtered)
	}
	endIndex := startIndex + limit
	if endIndex > len(filtered) {
		endIndex = len(filtered)
	}

	items := make([]models.BaseItem, 0, endIndex-startIndex)
	for _, entry := range filtered[startIndex:endIndex] {
		if materialized := current.materialize(entry.ID, serverID); materialized != nil {
			items = append(items, *materialized)
		}
	}

	return models.QueryResult[models.BaseItem]{
		Items:            items,
		TotalRecordCount: len(filtered),
	}, nil
}

func (r *Reader) GetLatest(ctx context.Context, serverID string, options LatestOptions) ([]models.BaseItem, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return nil, err
	}

	scopeID := options.ParentID
	if strings.TrimSpace(scopeID) == "" {
		scopeID = current.rootID
	}

	entries := current.getLatest(scopeID, clamp(options.Limit, 1, 200), options.IncludeItemTypes)
	items := make([]models.BaseItem, 0, len(entries))
	for _, entry := range entries {
		if !matchesType(entry, options.IncludeItemTypes) {
			continue
		}
		if materialized := current.materialize(entry.ID, serverID); materialized != nil {
			items = append(items, *materialized)
		}
	}

	return items, nil
}

func (r *Reader) GetImage(ctx context.Context, itemID, imageType string, imageIndex int) (*ImageFile, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return current.resolveImage(itemID, imageType, imageIndex, map[string]struct{}{}), nil
}

func (r *Reader) GetFilters(ctx context.Context, options FilterOptions) (models.QueryFilters, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return models.QueryFilters{}, err
	}

	return current.collectFilters(options), nil
}

func (r *Reader) GetStudios(ctx context.Context, serverID string, options StudioOptions) (models.QueryResult[models.BaseItem], error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return models.QueryResult[models.BaseItem]{}, err
	}

	return current.collectStudios(serverID, options), nil
}

func (r *Reader) GetStudioImage(ctx context.Context, studioName, imageType string, imageIndex int) (*ImageFile, error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return nil, err
	}

	return current.resolveStudioImage(studioName, imageType, imageIndex), nil
}

func (r *Reader) GetPersons(ctx context.Context, serverID string, options PersonOptions) (models.QueryResult[models.BaseItem], error) {
	current, err := r.ensureSnapshot(ctx)
	if err != nil {
		return models.QueryResult[models.BaseItem]{}, err
	}

	return current.collectPersons(serverID, options), nil
}

func (r *Reader) ensureSnapshot(ctx context.Context) (*snapshot, error) {
	currentVersion := r.snapshotVersionUTC()

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.snapshot != nil && currentVersion.Equal(r.snapshotVersion) {
		return r.snapshot, nil
	}

	next, err := r.loadSnapshot(ctx)
	if err != nil {
		return nil, err
	}

	r.snapshot = next
	r.snapshotVersion = currentVersion
	return next, nil
}

func (r *Reader) snapshotVersionUTC() time.Time {
	info, err := os.Stat(r.libraryDBPath)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime().UTC()
}

func (r *Reader) loadSnapshot(ctx context.Context) (*snapshot, error) {
	if _, err := os.Stat(r.libraryDBPath); err != nil {
		return nil, fmt.Errorf("library db not found: %s", r.libraryDBPath)
	}
	return r.loadNewSnapshot(ctx)
}

func (r *Reader) loadNewSnapshot(ctx context.Context) (*snapshot, error) {
	builder := newCatalogBuilder()

	if _, err := os.Stat(r.libraryDBPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return builder.build(), nil
		}
		return nil, fmt.Errorf("stat library db: %w", err)
	}

	db, err := sql.Open("sqlite", r.connectionDSN)
	if err != nil {
		return nil, fmt.Errorf("open library db: %w", err)
	}
	defer db.Close()

	rows, err := db.QueryContext(
		ctx,
		`SELECT
			item_id,
			media_type,
			title,
			media_path,
			nfo_path,
			segments_path,
			duration_seconds,
			created_at,
			updated_at
		FROM library_items
		WHERE publish_status = '' OR publish_status = 'published'
		ORDER BY updated_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("query library items: %w", err)
	}
	defer rows.Close()

	metadataCache := map[string]nfoMetadata{}
	for rows.Next() {
		var row libraryRow
		if err := rows.Scan(
			&row.ItemID,
			&row.MediaType,
			&row.Title,
			&row.MediaPath,
			&row.NfoPath,
			&row.SegmentsPath,
			&row.DurationSeconds,
			&row.CreatedAtRaw,
			&row.UpdatedAtRaw,
		); err != nil {
			return nil, fmt.Errorf("scan library item: %w", err)
		}

		row.CreatedAt = parseNullableDate(row.CreatedAtRaw)
		row.UpdatedAt = parseNullableDate(row.UpdatedAtRaw)

		if strings.TrimSpace(row.MediaPath) == "" {
			continue
		}

		if strings.EqualFold(row.MediaType, "movie") {
			if err := r.addMovie(builder, row, metadataCache); err != nil {
				return nil, err
			}
			continue
		}

		if err := r.addEpisode(builder, row, metadataCache); err != nil {
			return nil, err
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate library items: %w", err)
	}

	return builder.build(), nil
}

func (r *Reader) addMovie(builder *catalogBuilder, row libraryRow, cache map[string]nfoMetadata) error {
	metadata := readNfoMetadata(row.NfoPath, cache)
	itemID := parseOrCreateID(row.ItemID, row.MediaPath)
	directoryPath := filepath.Dir(row.MediaPath)
	primaryImagePath := resolveExistingFile(filepath.Join(directoryPath, "poster.jpg"))
	backdropPath := resolveExistingFile(filepath.Join(directoryPath, "backdrop.jpg"))
	sortDate := coalesceTime(row.UpdatedAt, row.CreatedAt, metadata.PremiereDate, nowTimePtr())
	runTimeTicks := metadata.RunTimeTicks
	if runTimeTicks == nil && row.DurationSeconds > 0 {
		ticks := int64(row.DurationSeconds * 10_000_000)
		runTimeTicks = &ticks
	}

	builder.addOrUpdate(&catalogEntry{
		ID:                 itemID,
		Name:               firstNonEmpty(metadata.Title, row.Title, strings.TrimSuffix(filepath.Base(row.MediaPath), filepath.Ext(row.MediaPath))),
		OriginalTitle:      metadata.OriginalTitle,
		Type:               "Movie",
		MediaType:          "Video",
		IsFolder:           false,
		ParentID:           builder.moviesViewID,
		Path:               row.MediaPath,
		SortName:           firstNonEmpty(metadata.Title, row.Title),
		Overview:           metadata.Overview,
		Genres:             metadata.Genres,
		GenreItems:         genreNameIDPairs(metadata.Genres),
		People:             metadata.People,
		CommunityRating:    metadata.CommunityRating,
		RunTimeTicks:       runTimeTicks,
		ProductionYear:     metadata.ProductionYear,
		DateCreated:        coalesceTimePtr(row.CreatedAt, row.UpdatedAt),
		PremiereDate:       metadata.PremiereDate,
		PrimaryImagePath:   primaryImagePath,
		PrimaryImageAspect: nilIfEmptyFloat(primaryImagePath, posterAspectRatio),
		BackdropPaths:      stringList(backdropPath),
		SourceSortDate:     sortDate,
		ProviderIds:        metadata.ProviderIds,
		Taglines:           metadata.Taglines,
		ExternalUrls:       buildExternalUrls(metadata.ProviderIds),
	})

	builder.link(builder.moviesViewID, itemID)
	builder.markLeaf(itemID, sortDate)
	return nil
}

func (r *Reader) addEpisode(builder *catalogBuilder, row libraryRow, cache map[string]nfoMetadata) error {
	episodeMetadata := readNfoMetadata(row.NfoPath, cache)
	episodeDirectory := filepath.Dir(row.MediaPath)
	seriesDirectory := resolveSeriesDirectory(episodeDirectory)
	seasonDirectory := resolveSeasonDirectory(episodeDirectory, seriesDirectory)
	seriesMetadata := readNfoMetadata(filepath.Join(seriesDirectory, "tvshow.nfo"), cache)

	seriesID := parseOrCreateID(stableID("catalog:series:"+normalizeSeed(seriesDirectory)), seriesDirectory)
	seriesName := firstNonEmpty(seriesMetadata.Title, row.Title, filepath.Base(seriesDirectory))
	seriesPosterPath := resolveExistingFile(filepath.Join(seriesDirectory, "poster.jpg"))
	seriesBackdropPath := resolveExistingFile(filepath.Join(seriesDirectory, "backdrop.jpg"))
	seriesSortDate := coalesceTime(row.UpdatedAt, row.CreatedAt, seriesMetadata.PremiereDate, nowTimePtr())

	builder.addOrUpdate(&catalogEntry{
		ID:                 seriesID,
		Name:               seriesName,
		OriginalTitle:      seriesMetadata.OriginalTitle,
		Type:               "Series",
		MediaType:          "Video",
		IsFolder:           true,
		ParentID:           builder.showsViewID,
		Path:               seriesDirectory,
		SortName:           seriesName,
		Overview:           seriesMetadata.Overview,
		Genres:             seriesMetadata.Genres,
		GenreItems:         genreNameIDPairs(seriesMetadata.Genres),
		People:             seriesMetadata.People,
		CommunityRating:    seriesMetadata.CommunityRating,
		ProductionYear:     seriesMetadata.ProductionYear,
		DateCreated:        coalesceTimePtr(row.CreatedAt, row.UpdatedAt),
		PremiereDate:       seriesMetadata.PremiereDate,
		PrimaryImagePath:   seriesPosterPath,
		PrimaryImageAspect: nilIfEmptyFloat(seriesPosterPath, posterAspectRatio),
		BackdropPaths:      stringList(seriesBackdropPath),
		SourceSortDate:     seriesSortDate,
	})
	builder.link(builder.showsViewID, seriesID)

	var seasonID string
	var seasonName string
	if strings.TrimSpace(seasonDirectory) != "" {
		seasonNumber := episodeMetadata.SeasonNumber
		if seasonNumber == nil {
			seasonNumber = parseSeasonNumber(seasonDirectory)
		}
		seasonID = parseOrCreateID(stableID("catalog:season:"+normalizeSeed(seasonDirectory)), seasonDirectory)
		if seasonNumber != nil && *seasonNumber > 0 {
			seasonName = fmt.Sprintf("Season %02d", *seasonNumber)
		} else {
			seasonName = filepath.Base(seasonDirectory)
		}

		seasonPosterPath := resolveSeasonPosterPath(seasonDirectory, seasonNumber)
		builder.addOrUpdate(&catalogEntry{
			ID:                     seasonID,
			Name:                   seasonName,
			Type:                   "Season",
			MediaType:              "Video",
			IsFolder:               true,
			ParentID:               seriesID,
			Path:                   seasonDirectory,
			SortName:               seasonName,
			IndexNumber:            seasonNumber,
			DateCreated:            coalesceTimePtr(row.CreatedAt, row.UpdatedAt),
			SeriesID:               stringPtr(seriesID),
			SeriesName:             stringPtr(seriesName),
			PrimaryImagePath:       seasonPosterPath,
			PrimaryImageAspect:     nilIfEmptyFloat(seasonPosterPath, posterAspectRatio),
			FallbackPrimaryImageID: stringPtr(seriesID),
			FallbackBackdropID:     stringPtr(seriesID),
			FallbackThumbID:        stringPtr(seriesID),
			SourceSortDate:         seriesSortDate,
		})
		builder.link(seriesID, seasonID)
	}

	episodeID := parseOrCreateID(row.ItemID, row.MediaPath)
	thumbPath := resolveEpisodeThumbPath(row.MediaPath)
	episodeSortDate := coalesceTime(row.UpdatedAt, row.CreatedAt, episodeMetadata.PremiereDate, nowTimePtr())
	runTimeTicks := episodeMetadata.RunTimeTicks
	if runTimeTicks == nil && row.DurationSeconds > 0 {
		ticks := int64(row.DurationSeconds * 10_000_000)
		runTimeTicks = &ticks
	}

	parentID := seriesID
	if seasonID != "" {
		parentID = seasonID
	}

	var fallbackPrimary *string
	if thumbPath == "" {
		if seasonID != "" {
			fallbackPrimary = stringPtr(seasonID)
		} else {
			fallbackPrimary = stringPtr(seriesID)
		}
	}

	fallbackThumb := stringPtr(seriesID)
	if seasonID != "" {
		fallbackThumb = stringPtr(seasonID)
	}

	builder.addOrUpdate(&catalogEntry{
		ID:                     episodeID,
		Name:                   firstNonEmpty(episodeMetadata.Title, row.Title, strings.TrimSuffix(filepath.Base(row.MediaPath), filepath.Ext(row.MediaPath))),
		Type:                   "Episode",
		MediaType:              "Video",
		IsFolder:               false,
		ParentID:               parentID,
		Path:                   row.MediaPath,
		SortName:               firstNonEmpty(episodeMetadata.Title, row.Title),
		Overview:               episodeMetadata.Overview,
		Genres:                 cloneStrings(seriesMetadata.Genres),
		GenreItems:             genreNameIDPairs(seriesMetadata.Genres),
		People:                 coalescePeople(episodeMetadata.People, seriesMetadata.People),
		CommunityRating:        episodeMetadata.CommunityRating,
		RunTimeTicks:           runTimeTicks,
		DateCreated:            coalesceTimePtr(row.CreatedAt, row.UpdatedAt),
		PremiereDate:           episodeMetadata.PremiereDate,
		IndexNumber:            episodeMetadata.EpisodeNumber,
		ParentIndexNumber:      episodeMetadata.SeasonNumber,
		SeriesID:               stringPtr(seriesID),
		SeasonID:               emptyStringPtr(seasonID),
		SeriesName:             stringPtr(seriesName),
		SeasonName:             emptyStringPtr(seasonName),
		PrimaryImagePath:       thumbPath,
		ThumbImagePath:         thumbPath,
		PrimaryImageAspect:     nilIfEmptyFloat(thumbPath, widescreenAspectRatio),
		FallbackPrimaryImageID: fallbackPrimary,
		FallbackBackdropID:     stringPtr(seriesID),
		FallbackThumbID:        fallbackThumb,
		SourceSortDate:         episodeSortDate,
	})

	builder.link(parentID, episodeID)
	builder.markLeaf(episodeID, episodeSortDate)
	return nil
}

type snapshot struct {
	rootID       string
	entries      map[string]*catalogEntry
	children     map[string]map[string]struct{}
	latestLeafID []string
}

func (s *snapshot) materializeChildren(parentID, serverID string) models.QueryResult[models.BaseItem] {
	children := s.getChildren(parentID)
	items := make([]models.BaseItem, 0, len(children))
	for _, entry := range children {
		if materialized := s.materialize(entry.ID, serverID); materialized != nil {
			items = append(items, *materialized)
		}
	}
	return models.QueryResult[models.BaseItem]{Items: items, TotalRecordCount: len(items)}
}

func (s *snapshot) materialize(id, serverID string) *models.BaseItem {
	entry := s.lookupEntry(id)
	if entry == nil {
		return nil
	}

	displayName := normalizedEntryName(entry)
	displaySortName := normalizedEntrySortName(entry, displayName)

	imageTags := buildSelfImageTags(entry)
	primaryImageTag := s.resolvePrimaryImageTag(entry)
	backdropImageTags := getSelfBackdropTags(entry)
	parentBackdropImageTags := []string(nil)
	if len(entry.BackdropPaths) == 0 && entry.FallbackBackdropID != nil {
		parentBackdropImageTags = s.getSelfBackdropTags(*entry.FallbackBackdropID)
	}

	displayPreferencesID := strings.ReplaceAll(entry.ID, "-", "")
	inlineMediaSource, inlineETag, inlineContainer := buildInlineMediaSource(entry)
	mediaSourceCount := 0
	if inlineMediaSource != nil {
		mediaSourceCount = 1
	}

	return &models.BaseItem{
		ID:                      entry.ID,
		Name:                    emptyStringPtr(displayName),
		OriginalTitle:           emptyStringPtr(entry.OriginalTitle),
		ServerID:                emptyStringPtr(serverID),
		Type:                    emptyStringPtr(entry.Type),
		MediaType:               emptyStringPtr(entry.MediaType),
		Etag:                    inlineETag,
		Container:               inlineContainer,
		CollectionType:          emptyStringPtr(entry.CollectionType),
		IsFolder:                entry.IsFolder,
		Path:                    emptyStringPtr(entry.Path),
		SortName:                emptyStringPtr(displaySortName),
		ParentID:                emptyStringPtr(entry.ParentID),
		ChildCount:              intPtr(entry.ChildCount),
		RecursiveItemCount:      intPtr(entry.RecursiveItemCount),
		PrimaryImageItemID:      s.resolvePrimaryImageOwnerID(entry),
		BackdropItemID:          backdropOwnerID(entry),
		ParentBackdropItemID:    nilIfBackdropOwnedByParent(entry),
		ParentThumbItemID:       entry.FallbackThumbID,
		ParentLogoItemID:        entry.FallbackLogoID,
		PrimaryImageTag:         primaryImageTag,
		BackdropImageTags:       cloneStrings(backdropImageTags),
		ParentBackdropImageTags: cloneStrings(parentBackdropImageTags),
		ImageTags:               cloneMap(imageTags),
		PrimaryImageAspectRatio: entry.PrimaryImageAspect,
		DisplayPreferencesID:    &displayPreferencesID,
		Overview:                emptyStringPtr(entry.Overview),
		Genres:                  cloneStrings(entry.Genres),
		GenreItems:              cloneNameIDPairs(entry.GenreItems),
		Studios:                 cloneNameIDPairs(entry.Studios),
		Tags:                    cloneStrings(entry.Tags),
		People:                  materializePeople(entry.People, serverID),
		OfficialRating:          emptyStringPtr(entry.OfficialRating),
		CommunityRating:         entry.CommunityRating,
		RunTimeTicks:            entry.RunTimeTicks,
		MediaSourceCount:        nullableIntFromValue(mediaSourceCount),
		MediaSources:            cloneMediaSources(inlineMediaSource),
		ProductionYear:          entry.ProductionYear,
		DateCreated:             cloneTimePtr(entry.DateCreated),
		PremiereDate:            cloneTimePtr(entry.PremiereDate),
		IndexNumber:             entry.IndexNumber,
		ParentIndexNumber:       entry.ParentIndexNumber,
		SeriesID:                entry.SeriesID,
		SeasonID:                entry.SeasonID,
		SeriesName:              entry.SeriesName,
		SeasonName:              entry.SeasonName,
		UserData:                buildUserData(entry),
		ProviderIds:             cloneMap(entry.ProviderIds),
		PresentationUniqueKey:   emptyStringPtr(entry.ID),
		LocationType:            emptyStringPtr("FileSystem"),
		CanDelete:               true,
		CanDownload:             true,
		Status:                  emptyStringPtr(entry.Status),
		Taglines:                cloneStrings(entry.Taglines),
		ExternalUrls:            cloneExternalURLs(entry.ExternalUrls),
		Width:                   entry.Width,
		Height:                  entry.Height,
		VideoType:               emptyStringPtr(entry.VideoType),
		AirDays:                 cloneStrings(entry.AirDays),
		AirTime:                 emptyStringPtr(entry.AirTime),
	}
}

func (s *snapshot) lookupEntry(id string) *catalogEntry {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if entry, ok := s.entries[id]; ok {
		return entry
	}
	lowerID := strings.ToLower(id)
	if lowerID != id {
		if entry, ok := s.entries[lowerID]; ok {
			return entry
		}
	}
	upperID := strings.ToUpper(id)
	if upperID != id {
		if entry, ok := s.entries[upperID]; ok {
			return entry
		}
	}
	return nil
}

func normalizedEntryName(entry *catalogEntry) string {
	if entry == nil {
		return ""
	}
	switch {
	case isMoviesCollectionEntry(entry):
		return localizedMoviesName
	case isShowsCollectionEntry(entry):
		return localizedShowsName
	default:
		return entry.Name
	}
}

func normalizedEntrySortName(entry *catalogEntry, displayName string) string {
	if entry == nil {
		return displayName
	}
	switch {
	case isMoviesCollectionEntry(entry):
		return localizedMoviesName
	case isShowsCollectionEntry(entry):
		return localizedShowsName
	case strings.TrimSpace(entry.SortName) != "":
		return entry.SortName
	default:
		return displayName
	}
}

func isMoviesCollectionEntry(entry *catalogEntry) bool {
	if entry == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(entry.CollectionType), "movies") {
		return true
	}
	name := strings.TrimSpace(entry.Name)
	return strings.EqualFold(name, "Movies") || strings.EqualFold(name, "Movie") || strings.EqualFold(name, localizedMoviesName)
}

func isShowsCollectionEntry(entry *catalogEntry) bool {
	if entry == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(entry.CollectionType), "tvshows") {
		return true
	}
	name := strings.TrimSpace(entry.Name)
	return strings.EqualFold(name, "TV Shows") || strings.EqualFold(name, "TV Show") || strings.EqualFold(name, localizedShowsName)
}

func (s *snapshot) collectFilters(options FilterOptions) models.QueryFilters {
	entries := s.filterEntries(s.queryScope(options.ParentID, options.Recursive), "", options.IncludeItemTypes, options.MediaTypes)
	genres := collectStringValues(entries, func(entry *catalogEntry) []string { return entry.Genres })
	pairs := make([]models.NameIDPair, 0, len(genres))
	for _, genre := range genres {
		pairs = append(pairs, models.NameIDPair{
			Name: genre,
			ID:   stableID("catalog:genre:" + strings.ToLower(genre)),
		})
	}
	return models.QueryFilters{
		Genres: pairs,
		Tags:   collectStringValues(entries, func(entry *catalogEntry) []string { return entry.Tags }),
	}
}

func (s *snapshot) collectStudios(serverID string, options StudioOptions) models.QueryResult[models.BaseItem] {
	entries := s.filterEntries(s.queryScope(options.ParentID, options.Recursive), options.SearchTerm, options.IncludeItemTypes, options.MediaTypes)
	type studioAggregate struct {
		name          string
		source        *catalogEntry
		itemCount     int
		latestSortUTC time.Time
	}

	aggregates := make(map[string]*studioAggregate, 64)
	for _, entry := range entries {
		for _, studio := range entry.Studios {
			key := strings.ToLower(strings.TrimSpace(studio.Name))
			if key == "" {
				continue
			}

			aggregate, ok := aggregates[key]
			if !ok {
				aggregate = &studioAggregate{name: studio.Name}
				aggregates[key] = aggregate
			}

			aggregate.itemCount++
			if aggregate.source == nil || preferStudioRepresentative(entry, aggregate.source) {
				aggregate.source = entry
			}
			if entry.SourceSortDate.After(aggregate.latestSortUTC) {
				aggregate.latestSortUTC = entry.SourceSortDate
			}
		}
	}

	items := make([]models.BaseItem, 0, len(aggregates))
	for _, aggregate := range aggregates {
		studioID := stableID("catalog:studio:" + strings.ToLower(aggregate.name))
		item := models.BaseItem{
			ID:                 studioID,
			Name:               emptyStringPtr(aggregate.name),
			ServerID:           emptyStringPtr(serverID),
			Type:               emptyStringPtr("Studio"),
			CollectionType:     emptyStringPtr("movies"),
			IsFolder:           true,
			ChildCount:         intPtr(aggregate.itemCount),
			RecursiveItemCount: intPtr(aggregate.itemCount),
		}

		if aggregate.source != nil {
			item.PrimaryImageItemID = s.resolvePrimaryImageOwnerID(aggregate.source)
			item.PrimaryImageTag = s.resolvePrimaryImageTag(aggregate.source)
			item.PrimaryImageAspectRatio = aggregate.source.PrimaryImageAspect
			item.ImageTags = cloneMap(buildSelfImageTags(aggregate.source))
			item.BackdropItemID = backdropOwnerID(aggregate.source)
			item.BackdropImageTags = cloneStrings(getSelfBackdropTags(aggregate.source))
		}

		items = append(items, item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		left := strings.ToLower(strings.TrimSpace(firstNonEmpty(derefString(items[i].Name), items[i].ID)))
		right := strings.ToLower(strings.TrimSpace(firstNonEmpty(derefString(items[j].Name), items[j].ID)))
		return left < right
	})

	startIndex := max(options.StartIndex, 0)
	limit := clamp(options.Limit, 1, 500)
	if startIndex > len(items) {
		startIndex = len(items)
	}
	endIndex := startIndex + limit
	if endIndex > len(items) {
		endIndex = len(items)
	}

	return models.QueryResult[models.BaseItem]{
		Items:            items[startIndex:endIndex],
		TotalRecordCount: len(items),
	}
}

func (s *snapshot) collectPersons(serverID string, options PersonOptions) models.QueryResult[models.BaseItem] {
	entries := s.filterEntries(s.queryScope(options.ParentID, options.Recursive), "", options.IncludeItemTypes, options.MediaTypes)

	type personAggregate struct {
		itemID    string
		name      string
		imagePath string
		aspect    *float64
		movieSeen bool
		tvSeen    bool
		related   map[string]struct{}
	}

	aggregates := make(map[string]*personAggregate, 128)
	for _, entry := range entries {
		if entry == nil || entry.Type == "Person" || len(entry.People) == 0 {
			continue
		}
		for _, person := range entry.People {
			if !matchesPersonType(person, options.PersonTypes) {
				continue
			}
			if !matchesSearchTerm(person.Name, options.SearchTerm) {
				continue
			}
			personID := strings.TrimSpace(person.ID)
			if personID == "" {
				continue
			}

			aggregate, ok := aggregates[personID]
			if !ok {
				aggregate = &personAggregate{
					itemID:    personID,
					name:      strings.TrimSpace(person.Name),
					imagePath: strings.TrimSpace(person.PrimaryImagePath),
					aspect:    person.PrimaryImageAspectRatio,
					related:   map[string]struct{}{},
				}
				aggregates[personID] = aggregate
			}
			if aggregate.name == "" {
				aggregate.name = strings.TrimSpace(person.Name)
			}
			if aggregate.imagePath == "" {
				aggregate.imagePath = strings.TrimSpace(person.PrimaryImagePath)
			}
			if aggregate.aspect == nil {
				aggregate.aspect = person.PrimaryImageAspectRatio
			}
			switch inferCollectionType(entry) {
			case "movies":
				aggregate.movieSeen = true
			case "tvshows":
				aggregate.tvSeen = true
			}
			aggregate.related[entry.ID] = struct{}{}
		}
	}

	items := make([]models.BaseItem, 0, len(aggregates))
	for _, aggregate := range aggregates {
		item := s.materialize(aggregate.itemID, serverID)
		if item == nil {
			item = &models.BaseItem{
				ID:                 aggregate.itemID,
				Name:               emptyStringPtr(aggregate.name),
				ServerID:           emptyStringPtr(serverID),
				Type:               emptyStringPtr("Person"),
				IsFolder:           true,
				CollectionType:     emptyStringPtr(inferAggregateCollectionType(aggregate.movieSeen, aggregate.tvSeen)),
				ChildCount:         intPtr(len(aggregate.related)),
				RecursiveItemCount: intPtr(len(aggregate.related)),
			}
			if strings.TrimSpace(aggregate.imagePath) != "" {
				tag := imageTagForPath(aggregate.imagePath)
				item.ImageTags = map[string]string{"Primary": tag}
				item.PrimaryImageTag = &tag
				item.PrimaryImageAspectRatio = aggregate.aspect
			}
		} else {
			item.ServerID = emptyStringPtr(serverID)
			item.ChildCount = intPtr(len(aggregate.related))
			item.RecursiveItemCount = intPtr(len(aggregate.related))
			if strings.TrimSpace(derefString(item.CollectionType)) == "" {
				item.CollectionType = emptyStringPtr(inferAggregateCollectionType(aggregate.movieSeen, aggregate.tvSeen))
			}
		}
		items = append(items, *item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		left := strings.ToLower(strings.TrimSpace(firstNonEmpty(derefString(items[i].Name), items[i].ID)))
		right := strings.ToLower(strings.TrimSpace(firstNonEmpty(derefString(items[j].Name), items[j].ID)))
		return left < right
	})

	startIndex := max(options.StartIndex, 0)
	limit := clamp(options.Limit, 1, 500)
	if startIndex > len(items) {
		startIndex = len(items)
	}
	endIndex := startIndex + limit
	if endIndex > len(items) {
		endIndex = len(items)
	}

	return models.QueryResult[models.BaseItem]{
		Items:            items[startIndex:endIndex],
		TotalRecordCount: len(items),
	}
}

func (s *snapshot) queryScope(parentID string, recursive bool) []*catalogEntry {
	scopeID := strings.TrimSpace(parentID)
	if scopeID == "" {
		scopeID = s.rootID
	}
	if recursive {
		return s.getDescendants(scopeID)
	}
	return s.getChildren(scopeID)
}

func (s *snapshot) filterEntries(entries []*catalogEntry, searchTerm string, includeItemTypes, mediaTypes map[string]struct{}) []*catalogEntry {
	filtered := make([]*catalogEntry, 0, len(entries))
	for _, entry := range entries {
		if !matchesSearch(entry, searchTerm) {
			continue
		}
		if !matchesType(entry, includeItemTypes) {
			continue
		}
		if !matchesMediaType(entry, mediaTypes) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func (s *snapshot) getChildren(parentID string) []*catalogEntry {
	childSet, ok := s.children[parentID]
	if !ok {
		return nil
	}

	result := make([]*catalogEntry, 0, len(childSet))
	for childID := range childSet {
		result = append(result, s.entries[childID])
	}

	sort.SliceStable(result, func(i, j int) bool {
		return compareEntries(result[i], result[j]) < 0
	})

	return result
}

func (s *snapshot) getDescendants(parentID string) []*catalogEntry {
	var results []*catalogEntry
	var walk func(string)
	walk = func(currentID string) {
		for _, child := range s.getChildren(currentID) {
			results = append(results, child)
			walk(child.ID)
		}
	}
	walk(parentID)
	return results
}

func (s *snapshot) getLatest(scopeID string, limit int, includeItemTypes map[string]struct{}) []*catalogEntry {
	if s.shouldGroupLatestBySeries(scopeID, includeItemTypes) {
		return s.getLatestSeries(scopeID, limit)
	}

	scope := map[string]struct{}{scopeID: {}}
	for _, entry := range s.getDescendants(scopeID) {
		scope[entry.ID] = struct{}{}
	}

	result := make([]*catalogEntry, 0, limit)
	for _, id := range s.latestLeafID {
		if _, ok := scope[id]; !ok {
			continue
		}
		result = append(result, s.entries[id])
		if len(result) >= limit {
			break
		}
	}
	return result
}

func (s *snapshot) shouldGroupLatestBySeries(scopeID string, includeItemTypes map[string]struct{}) bool {
	if len(includeItemTypes) > 0 {
		if _, ok := includeItemTypes["episode"]; ok {
			return false
		}
		if _, ok := includeItemTypes["season"]; ok {
			return false
		}
		if _, ok := includeItemTypes["series"]; ok && scopeID == s.rootID {
			return true
		}
	}

	scopeEntry, ok := s.entries[scopeID]
	if !ok || scopeEntry == nil {
		return false
	}

	name := strings.ToLower(strings.TrimSpace(scopeEntry.Name))
	if name == "tv shows" || name == strings.ToLower(localizedShowsName) {
		return true
	}

	return strings.EqualFold(scopeEntry.CollectionType, "tvshows")
}

func (s *snapshot) getLatestSeries(scopeID string, limit int) []*catalogEntry {
	scope := map[string]struct{}{scopeID: {}}
	for _, entry := range s.getDescendants(scopeID) {
		scope[entry.ID] = struct{}{}
	}

	result := make([]*catalogEntry, 0, limit)
	seenSeries := make(map[string]struct{}, limit)
	for _, id := range s.latestLeafID {
		if _, ok := scope[id]; !ok {
			continue
		}

		series := s.resolveSeriesAncestor(id)
		if series == nil {
			continue
		}
		if _, seen := seenSeries[series.ID]; seen {
			continue
		}

		seenSeries[series.ID] = struct{}{}
		result = append(result, series)
		if len(result) >= limit {
			break
		}
	}

	return result
}

func (s *snapshot) resolveSeriesAncestor(id string) *catalogEntry {
	current, ok := s.entries[id]
	if !ok {
		return nil
	}
	for current != nil {
		if current.Type == "Series" {
			return current
		}
		parentID := strings.TrimSpace(current.ParentID)
		if parentID == "" {
			return nil
		}
		current = s.entries[parentID]
	}
	return nil
}

func (s *snapshot) resolveImage(itemID, imageType string, imageIndex int, visited map[string]struct{}) *ImageFile {
	if _, ok := visited[itemID]; ok {
		return nil
	}
	visited[itemID] = struct{}{}

	entry, ok := s.entries[itemID]
	if !ok {
		return nil
	}

	var path string
	var fallbackID *string

	switch strings.ToLower(strings.TrimSpace(imageType)) {
	case "primary":
		path = entry.PrimaryImagePath
		fallbackID = entry.FallbackPrimaryImageID
	case "thumb":
		path = entry.ThumbImagePath
		fallbackID = entry.FallbackThumbID
	case "backdrop":
		if imageIndex >= 0 && imageIndex < len(entry.BackdropPaths) {
			path = entry.BackdropPaths[imageIndex]
		}
		fallbackID = entry.FallbackBackdropID
	default:
		return nil
	}

	if path != "" {
		info, err := os.Stat(path)
		if err == nil {
			return &ImageFile{
				Path:         path,
				ContentType:  imageContentType(path),
				ETag:         buildImageTag(info),
				LastModified: info.ModTime().UTC(),
			}
		}
	}

	if fallbackID == nil || *fallbackID == "" {
		return nil
	}

	nextType := imageType
	if strings.EqualFold(imageType, "thumb") {
		nextType = "primary"
	}

	return s.resolveImage(*fallbackID, nextType, 0, visited)
}

func (s *snapshot) resolvePrimaryImageOwnerID(entry *catalogEntry) *string {
	if entry.PrimaryImagePath != "" {
		return stringPtr(entry.ID)
	}
	return entry.FallbackPrimaryImageID
}

func (s *snapshot) resolvePrimaryImageTag(entry *catalogEntry) *string {
	if entry.PrimaryImagePath != "" {
		info, err := os.Stat(entry.PrimaryImagePath)
		if err == nil {
			tag := buildImageTag(info)
			return &tag
		}
	}

	if entry.FallbackPrimaryImageID != nil {
		if fallback, ok := s.entries[*entry.FallbackPrimaryImageID]; ok && fallback.PrimaryImagePath != "" {
			info, err := os.Stat(fallback.PrimaryImagePath)
			if err == nil {
				tag := buildImageTag(info)
				return &tag
			}
		}
	}

	return nil
}

func (s *snapshot) resolveStudioImage(studioName, imageType string, imageIndex int) *ImageFile {
	entry := s.findStudioSourceEntry(studioName)
	if entry == nil {
		return nil
	}
	return s.resolveImage(entry.ID, imageType, imageIndex, map[string]struct{}{})
}

func (s *snapshot) findStudioSourceEntry(studioName string) *catalogEntry {
	studioName = strings.TrimSpace(studioName)
	if studioName == "" {
		return nil
	}

	var result *catalogEntry
	for _, entry := range s.entries {
		for _, studio := range entry.Studios {
			if !strings.EqualFold(strings.TrimSpace(studio.Name), studioName) {
				continue
			}
			if result == nil || preferStudioRepresentative(entry, result) {
				result = entry
			}
			break
		}
	}
	return result
}

func (s *snapshot) getSelfBackdropTags(itemID string) []string {
	entry, ok := s.entries[itemID]
	if !ok {
		return nil
	}
	return getSelfBackdropTags(entry)
}

type catalogBuilder struct {
	rootID       string
	moviesViewID string
	showsViewID  string

	entries       map[string]*catalogEntry
	children      map[string]map[string]struct{}
	leafSortDates map[string]time.Time
}

func newCatalogBuilder() *catalogBuilder {
	return newCatalogBuilderWithIDs("", "", "")
}

func newCatalogBuilderWithIDs(rootID, moviesViewID, showsViewID string) *catalogBuilder {
	if strings.TrimSpace(rootID) == "" {
		rootID = stableID("catalog:root")
	}
	if strings.TrimSpace(moviesViewID) == "" {
		moviesViewID = stableID("catalog:view:movies")
	}
	if strings.TrimSpace(showsViewID) == "" {
		showsViewID = stableID("catalog:view:tvshows")
	}

	builder := &catalogBuilder{
		rootID:        rootID,
		moviesViewID:  moviesViewID,
		showsViewID:   showsViewID,
		entries:       map[string]*catalogEntry{},
		children:      map[string]map[string]struct{}{},
		leafSortDates: map[string]time.Time{},
	}

	builder.addOrUpdate(&catalogEntry{ID: rootID, Name: "Media", Type: "AggregateFolder", IsFolder: true, SortName: "Media"})
	builder.addOrUpdate(&catalogEntry{
		ID:             moviesViewID,
		Name:           localizedMoviesName,
		Type:           "Folder",
		CollectionType: "movies",
		MediaType:      "Video",
		IsFolder:       true,
		ParentID:       rootID,
		SortName:       localizedMoviesName,
	})
	builder.addOrUpdate(&catalogEntry{
		ID:             showsViewID,
		Name:           localizedShowsName,
		Type:           "Folder",
		CollectionType: "tvshows",
		MediaType:      "Video",
		IsFolder:       true,
		ParentID:       rootID,
		SortName:       localizedShowsName,
	})
	builder.link(rootID, moviesViewID)
	builder.link(rootID, showsViewID)

	return builder
}

func (b *catalogBuilder) addOrUpdate(incoming *catalogEntry) {
	if existing, ok := b.entries[incoming.ID]; ok {
		existing.merge(incoming)
		return
	}
	b.entries[incoming.ID] = incoming
}

func (b *catalogBuilder) link(parentID, childID string) {
	if parentID == "" || childID == "" {
		return
	}
	if _, ok := b.children[parentID]; !ok {
		b.children[parentID] = map[string]struct{}{}
	}
	b.children[parentID][childID] = struct{}{}
}

func (b *catalogBuilder) markLeaf(itemID string, sortDate time.Time) {
	if itemID == "" {
		return
	}
	b.leafSortDates[itemID] = sortDate
}

func (b *catalogBuilder) build() *snapshot {
	b.buildSyntheticPeopleEntries()

	for id, entry := range b.entries {
		entry.ChildCount = len(b.children[id])
	}

	var computeRecursive func(string) int
	computeRecursive = func(itemID string) int {
		entry, ok := b.entries[itemID]
		if !ok {
			return 0
		}
		if !entry.IsFolder {
			entry.RecursiveItemCount = 0
			return 1
		}

		leafCount := 0
		for childID := range b.children[itemID] {
			leafCount += computeRecursive(childID)
		}
		entry.RecursiveItemCount = leafCount
		return leafCount
	}

	computeRecursive(b.rootID)

	latest := make([]string, 0, len(b.leafSortDates))
	for id := range b.leafSortDates {
		latest = append(latest, id)
	}
	sort.SliceStable(latest, func(i, j int) bool {
		leftDate := b.leafSortDates[latest[i]]
		rightDate := b.leafSortDates[latest[j]]
		if !leftDate.Equal(rightDate) {
			return leftDate.After(rightDate)
		}
		return strings.ToLower(b.entries[latest[i]].Name) < strings.ToLower(b.entries[latest[j]].Name)
	})

	return &snapshot{
		rootID:       b.rootID,
		entries:      b.entries,
		children:     b.children,
		latestLeafID: latest,
	}
}

func (b *catalogBuilder) buildSyntheticPeopleEntries() {
	type personAggregate struct {
		item      *catalogEntry
		related   map[string]struct{}
		movieSeen bool
		tvSeen    bool
	}

	aggregates := make(map[string]*personAggregate, 128)
	for _, entry := range b.entries {
		if entry == nil || entry.Type == "Person" || len(entry.People) == 0 {
			continue
		}
		for _, person := range entry.People {
			personID := strings.TrimSpace(person.ID)
			if personID == "" {
				continue
			}

			aggregate, ok := aggregates[personID]
			if !ok {
				personEntry := &catalogEntry{
					ID:                 personID,
					Name:               strings.TrimSpace(person.Name),
					Type:               "Person",
					IsFolder:           true,
					PrimaryImagePath:   strings.TrimSpace(person.PrimaryImagePath),
					PrimaryImageAspect: person.PrimaryImageAspectRatio,
				}
				aggregate = &personAggregate{
					item:    personEntry,
					related: map[string]struct{}{},
				}
				aggregates[personID] = aggregate
			}

			if strings.TrimSpace(aggregate.item.Name) == "" {
				aggregate.item.Name = strings.TrimSpace(person.Name)
			}
			if aggregate.item.PrimaryImagePath == "" {
				aggregate.item.PrimaryImagePath = strings.TrimSpace(person.PrimaryImagePath)
			}
			if aggregate.item.PrimaryImageAspect == nil {
				aggregate.item.PrimaryImageAspect = person.PrimaryImageAspectRatio
			}

			aggregate.related[entry.ID] = struct{}{}
			switch inferCollectionType(entry) {
			case "movies":
				aggregate.movieSeen = true
			case "tvshows":
				aggregate.tvSeen = true
			}
		}
	}

	for personID, aggregate := range aggregates {
		aggregate.item.CollectionType = inferAggregateCollectionType(aggregate.movieSeen, aggregate.tvSeen)
		aggregate.item.ChildCount = len(aggregate.related)
		aggregate.item.RecursiveItemCount = len(aggregate.related)
		b.addOrUpdate(aggregate.item)
		b.children[personID] = map[string]struct{}{}
	}
}

type catalogEntry struct {
	ID                     string
	Name                   string
	OriginalTitle          string
	Type                   string
	MediaType              string
	CollectionType         string
	IsFolder               bool
	ParentID               string
	Path                   string
	SortName               string
	Overview               string
	Genres                 []string
	GenreItems             []models.NameIDPair
	Studios                []models.NameIDPair
	Tags                   []string
	People                 []models.BaseItemPerson
	OfficialRating         string
	CommunityRating        *float32
	RunTimeTicks           *int64
	ProductionYear         *int
	DateCreated            *time.Time
	PremiereDate           *time.Time
	IndexNumber            *int
	ParentIndexNumber      *int
	SeriesID               *string
	SeasonID               *string
	SeriesName             *string
	SeasonName             *string
	PrimaryImagePath       string
	ThumbImagePath         string
	BackdropPaths          []string
	FallbackPrimaryImageID *string
	FallbackBackdropID     *string
	FallbackThumbID        *string
	FallbackLogoID         *string
	PrimaryImageAspect     *float64
	ChildCount             int
	RecursiveItemCount     int
	SourceSortDate         time.Time

	// iOS/Jellyfin client compatibility fields.
	ProviderIds  map[string]string
	Status       string
	Taglines     []string
	ExternalUrls []models.ExternalURL
	Width        *int
	Height       *int
	VideoType    string
	AirDays      []string
	AirTime      string
}

func (e *catalogEntry) merge(other *catalogEntry) {
	if e.Name == "" {
		e.Name = other.Name
	}
	if e.OriginalTitle == "" {
		e.OriginalTitle = other.OriginalTitle
	}
	if e.SortName == "" {
		e.SortName = other.SortName
	}
	if e.Overview == "" {
		e.Overview = other.Overview
	}
	if len(e.Genres) == 0 {
		e.Genres = cloneStrings(other.Genres)
	}
	if len(e.GenreItems) == 0 {
		e.GenreItems = cloneNameIDPairs(other.GenreItems)
	}
	if len(e.Studios) == 0 {
		e.Studios = cloneNameIDPairs(other.Studios)
	}
	if len(e.Tags) == 0 {
		e.Tags = cloneStrings(other.Tags)
	}
	if len(e.People) == 0 {
		e.People = cloneBaseItemPeople(other.People)
	}
	if e.OfficialRating == "" {
		e.OfficialRating = other.OfficialRating
	}
	if e.CommunityRating == nil {
		e.CommunityRating = other.CommunityRating
	}
	if e.RunTimeTicks == nil {
		e.RunTimeTicks = other.RunTimeTicks
	}
	if e.ProductionYear == nil {
		e.ProductionYear = other.ProductionYear
	}
	if e.DateCreated == nil {
		e.DateCreated = cloneTimePtr(other.DateCreated)
	}
	if e.PremiereDate == nil {
		e.PremiereDate = cloneTimePtr(other.PremiereDate)
	}
	if e.IndexNumber == nil {
		e.IndexNumber = other.IndexNumber
	}
	if e.ParentIndexNumber == nil {
		e.ParentIndexNumber = other.ParentIndexNumber
	}
	if e.PrimaryImagePath == "" {
		e.PrimaryImagePath = other.PrimaryImagePath
	}
	if e.ThumbImagePath == "" {
		e.ThumbImagePath = other.ThumbImagePath
	}
	if e.PrimaryImageAspect == nil {
		e.PrimaryImageAspect = other.PrimaryImageAspect
	}
	if len(e.BackdropPaths) == 0 && len(other.BackdropPaths) > 0 {
		e.BackdropPaths = cloneStrings(other.BackdropPaths)
	}
	if other.SourceSortDate.After(e.SourceSortDate) {
		e.SourceSortDate = other.SourceSortDate
	}
}

type libraryRow struct {
	ItemID          string
	MediaType       string
	Title           string
	MediaPath       string
	NfoPath         string
	SegmentsPath    string
	DurationSeconds float64
	CreatedAtRaw    sql.NullString
	UpdatedAtRaw    sql.NullString
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
}

type nfoXML struct {
	XMLName           xml.Name      `xml:""`
	Title             string        `xml:"title"`
	OriginalTitle     string        `xml:"originaltitle"`
	Plot              string        `xml:"plot"`
	Year              string        `xml:"year"`
	Rating            string        `xml:"rating"`
	DurationInSeconds string        `xml:"durationinseconds"`
	Runtime           string        `xml:"runtime"`
	Aired             string        `xml:"aired"`
	Premiered         string        `xml:"premiered"`
	Season            string        `xml:"season"`
	Episode           string        `xml:"episode"`
	Genres            []string      `xml:"genre"`
	Actors            []nfoActorXML `xml:"actor"`
	Directors         []string      `xml:"director"`
	Credits           []string      `xml:"credits"`
}

type nfoMetadata struct {
	Title           string
	OriginalTitle   string
	Overview        string
	ProductionYear  *int
	CommunityRating *float32
	RunTimeTicks    *int64
	PremiereDate    *time.Time
	SeasonNumber    *int
	EpisodeNumber   *int
	Genres          []string
	People          []models.BaseItemPerson
	ProviderIds     map[string]string
	Status          string
	Taglines        []string
}

type nfoActorXML struct {
	Name   string `xml:"name"`
	Role   string `xml:"role"`
	Type   string `xml:"type"`
	TmdbID string `xml:"tmdbid"`
	Thumb  string `xml:"thumb"`
}

func readNfoMetadata(path string, cache map[string]nfoMetadata) nfoMetadata {
	path = strings.TrimSpace(path)
	if path == "" {
		return nfoMetadata{}
	}
	if cached, ok := cache[path]; ok {
		return cached
	}

	parsed := parseNfoMetadata(path)
	cache[path] = parsed
	return parsed
}

func parseNfoMetadata(path string) nfoMetadata {
	data, err := os.ReadFile(path)
	if err != nil {
		return nfoMetadata{}
	}

	var payload nfoXML
	if err := xml.Unmarshal(data, &payload); err != nil {
		return nfoMetadata{}
	}

	return nfoMetadata{
		Title:           trimString(payload.Title),
		OriginalTitle:   trimString(payload.OriginalTitle),
		Overview:        trimString(payload.Plot),
		ProductionYear:  parseInt(payload.Year),
		CommunityRating: parseFloat32(payload.Rating),
		RunTimeTicks:    parseRuntimeTicks(payload.DurationInSeconds, payload.Runtime),
		PremiereDate:    parseNullableDateString(firstNonEmpty(payload.Aired, payload.Premiered)),
		SeasonNumber:    parseInt(payload.Season),
		EpisodeNumber:   parseInt(payload.Episode),
		Genres:          normalizeGenres(payload.Genres),
		People:          parseNfoPeople(payload),
	}
}

func parseRuntimeTicks(durationInSeconds, runtimeMinutes string) *int64 {
	if seconds := parseInt(durationInSeconds); seconds != nil && *seconds > 0 {
		ticks := int64(*seconds) * 10_000_000
		return &ticks
	}
	if minutes := parseInt(runtimeMinutes); minutes != nil && *minutes > 0 {
		ticks := int64(*minutes) * 60 * 10_000_000
		return &ticks
	}
	return nil
}

func normalizeGenres(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func parseNfoPeople(payload nfoXML) []models.BaseItemPerson {
	people := make([]models.BaseItemPerson, 0, len(payload.Actors)+len(payload.Directors)+len(payload.Credits))
	seen := make(map[string]struct{}, len(payload.Actors)+len(payload.Directors)+len(payload.Credits))

	for _, actor := range payload.Actors {
		name := trimString(actor.Name)
		if name == "" {
			continue
		}
		personType := trimString(actor.Type)
		if personType == "" {
			personType = "Actor"
		}
		personID := stablePersonID(trimString(actor.TmdbID), name)
		person := models.BaseItemPerson{
			Name:             name,
			ID:               personID,
			Role:             trimString(actor.Role),
			Type:             personType,
			PrimaryImagePath: resolveExistingFile(trimString(actor.Thumb)),
		}
		if person.PrimaryImagePath != "" {
			tag := imageTagForPath(person.PrimaryImagePath)
			person.PrimaryImageTag = &tag
			person.ImageTags = map[string]string{"Primary": tag}
			person.PrimaryImageAspectRatio = floatPtr(posterAspectRatio)
		}
		key := strings.ToLower(person.ID + ":" + person.Type + ":" + person.Role)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		people = append(people, person)
	}

	for _, director := range payload.Directors {
		name := trimString(director)
		if name == "" {
			continue
		}
		key := strings.ToLower(name + ":director")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		people = append(people, models.BaseItemPerson{
			Name: name,
			ID:   stablePersonID("", name),
			Type: "Director",
		})
	}

	for _, writer := range payload.Credits {
		name := trimString(writer)
		if name == "" {
			continue
		}
		key := strings.ToLower(name + ":writer")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		people = append(people, models.BaseItemPerson{
			Name: name,
			ID:   stablePersonID("", name),
			Type: "Writer",
		})
	}

	if len(people) == 0 {
		return nil
	}
	return people
}

func resolveSeriesDirectory(episodeDirectory string) string {
	if episodeDirectory == "" {
		return ""
	}
	if fileExists(filepath.Join(episodeDirectory, "tvshow.nfo")) {
		return episodeDirectory
	}
	parent := filepath.Dir(episodeDirectory)
	if parent != "." && parent != "" && fileExists(filepath.Join(parent, "tvshow.nfo")) {
		return parent
	}
	if parent != "." && parent != "" {
		return parent
	}
	return episodeDirectory
}

func resolveSeasonDirectory(episodeDirectory, seriesDirectory string) string {
	if episodeDirectory == "" || strings.EqualFold(episodeDirectory, seriesDirectory) {
		return ""
	}
	name := filepath.Base(episodeDirectory)
	if strings.HasPrefix(strings.ToLower(name), "season ") {
		return episodeDirectory
	}
	return ""
}

func parseSeasonNumber(seasonDirectory string) *int {
	name := filepath.Base(seasonDirectory)
	if !strings.HasPrefix(strings.ToLower(name), "season ") {
		return nil
	}
	value := strings.TrimSpace(name[len("Season "):])
	return parseInt(value)
}

func resolveSeasonPosterPath(seasonDirectory string, seasonNumber *int) string {
	if seasonDirectory == "" {
		return ""
	}
	if seasonNumber != nil && *seasonNumber > 0 {
		if candidate := resolveExistingFile(filepath.Join(seasonDirectory, fmt.Sprintf("season%02d-poster.jpg", *seasonNumber))); candidate != "" {
			return candidate
		}
	}
	return resolveExistingFile(filepath.Join(seasonDirectory, "poster.jpg"))
}

func resolveEpisodeThumbPath(mediaPath string) string {
	directory := filepath.Dir(mediaPath)
	baseName := strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
	return resolveExistingFile(filepath.Join(directory, baseName+"-thumb.jpg"))
}

func resolveExistingFile(path string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return ""
}

func matchesSearch(entry *catalogEntry, searchTerm string) bool {
	return searchScore(entry, searchTerm) > 0
}

func searchScore(entry *catalogEntry, searchTerm string) int {
	entry = entry
	searchTerm = strings.ToLower(strings.TrimSpace(searchTerm))
	if entry == nil || searchTerm == "" {
		return 1
	}

	tokens := strings.Fields(searchTerm)
	if len(tokens) == 0 {
		tokens = []string{searchTerm}
	}

	total := 0
	for _, token := range tokens {
		tokenScore := bestTokenScore(entry, token)
		if tokenScore == 0 {
			return 0
		}
		total += tokenScore
	}

	return total
}

func bestTokenScore(entry *catalogEntry, token string) int {
	score := 0
	score = max(score, searchFieldScore(entry.Name, token, 140, 100, 80))
	score = max(score, searchFieldScore(entry.OriginalTitle, token, 120, 90, 70))
	score = max(score, searchFieldScore(derefString(entry.SeriesName), token, 110, 85, 65))
	score = max(score, searchFieldScore(derefString(entry.SeasonName), token, 90, 70, 50))
	score = max(score, searchFieldScore(entry.Overview, token, 25, 20, 10))
	score = max(score, stringSliceSearchScore(entry.Genres, token, 75, 60, 35))
	score = max(score, stringSliceSearchScore(entry.Tags, token, 45, 32, 18))
	score = max(score, nameIDPairSearchScore(entry.Studios, token, 65, 50, 28))
	score = max(score, personSearchScore(entry.People, token, 95, 72, 40))
	return score
}

func searchFieldScore(field, token string, exactScore, prefixScore, containsScore int) int {
	field = strings.ToLower(strings.TrimSpace(field))
	if field == "" || token == "" {
		return 0
	}

	score := 0
	switch {
	case field == token:
		score = max(score, exactScore)
	case strings.HasPrefix(field, token):
		score = max(score, prefixScore)
	case strings.Contains(field, token):
		score = max(score, containsScore)
	}

	compactField := compactSearchText(field)
	compactToken := compactSearchText(token)
	if compactField != "" && compactToken != "" {
		switch {
		case compactField == compactToken:
			score = max(score, exactScore)
		case strings.HasPrefix(compactField, compactToken):
			score = max(score, prefixScore)
		case strings.Contains(compactField, compactToken):
			score = max(score, containsScore)
		}
	}

	return score
}

func compactSearchText(value string) string {
	if value == "" {
		return ""
	}

	replacer := strings.NewReplacer(
		"á", "a",
		"à", "a",
		"ã", "a",
		"â", "a",
		"ä", "a",
		"é", "e",
		"ê", "e",
		"ë", "e",
		"í", "i",
		"ï", "i",
		"ó", "o",
		"ô", "o",
		"õ", "o",
		"ö", "o",
		"ú", "u",
		"ü", "u",
		"ç", "c",
	)

	normalized := replacer.Replace(strings.ToLower(strings.TrimSpace(value)))
	var builder strings.Builder
	builder.Grow(len(normalized))
	for _, runeValue := range normalized {
		if unicode.IsLetter(runeValue) || unicode.IsDigit(runeValue) {
			builder.WriteRune(unicode.ToLower(runeValue))
		}
	}
	return builder.String()
}

func stringSliceSearchScore(values []string, token string, exactScore, prefixScore, containsScore int) int {
	best := 0
	for _, value := range values {
		best = max(best, searchFieldScore(value, token, exactScore, prefixScore, containsScore))
	}
	return best
}

func nameIDPairSearchScore(values []models.NameIDPair, token string, exactScore, prefixScore, containsScore int) int {
	best := 0
	for _, value := range values {
		best = max(best, searchFieldScore(value.Name, token, exactScore, prefixScore, containsScore))
	}
	return best
}

func personSearchScore(values []models.BaseItemPerson, token string, exactScore, prefixScore, containsScore int) int {
	best := 0
	for _, value := range values {
		best = max(best, searchFieldScore(value.Name, token, exactScore, prefixScore, containsScore))
		best = max(best, searchFieldScore(value.Role, token, containsScore, containsScore, containsScore/2))
	}
	return best
}

func matchesMetadataFilters(entry *catalogEntry, options QueryOptions) bool {
	if !matchesNameIDs(entry.GenreItems, options.GenreIDs) {
		return false
	}
	if !matchesNameIDs(entry.Studios, options.StudioIDs) {
		return false
	}
	if !matchesPeople(entry.People, options.PersonIDs) {
		return false
	}
	return true
}

func matchesNameIDs(values []models.NameIDPair, expected []string) bool {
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

func matchesPeople(values []models.BaseItemPerson, expected []string) bool {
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

func matchesPersonType(person models.BaseItemPerson, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[strings.ToLower(strings.TrimSpace(person.Type))]
	return ok
}

func matchesSearchTerm(value, searchTerm string) bool {
	if strings.TrimSpace(searchTerm) == "" {
		return true
	}
	return searchFieldScore(value, strings.ToLower(strings.TrimSpace(searchTerm)), 1, 1, 1) > 0
}

func matchesType(entry *catalogEntry, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[strings.ToLower(entry.Type)]
	return ok
}

func matchesMediaType(entry *catalogEntry, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[strings.ToLower(entry.MediaType)]
	return ok
}

func compareEntries(left, right *catalogEntry) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return -1
	}
	if right == nil {
		return 1
	}
	if left.IsFolder != right.IsFolder {
		if left.IsFolder {
			return -1
		}
		return 1
	}
	if left.Type == "Season" && right.Type == "Season" && !equalNullableInt(left.IndexNumber, right.IndexNumber) {
		return compareNullableInt(left.IndexNumber, right.IndexNumber)
	}
	if left.Type == "Episode" && right.Type == "Episode" {
		if cmp := compareNullableInt(left.ParentIndexNumber, right.ParentIndexNumber); cmp != 0 {
			return cmp
		}
		if cmp := compareNullableInt(left.IndexNumber, right.IndexNumber); cmp != 0 {
			return cmp
		}
	}
	return strings.Compare(strings.ToLower(firstNonEmpty(left.SortName, left.Name)), strings.ToLower(firstNonEmpty(right.SortName, right.Name)))
}

func collectStringValues(entries []*catalogEntry, selector func(*catalogEntry) []string) []string {
	result := make([]string, 0, 32)
	seen := map[string]struct{}{}
	for _, entry := range entries {
		for _, value := range selector(entry) {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			key := strings.ToLower(value)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, value)
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		return strings.ToLower(result[i]) < strings.ToLower(result[j])
	})
	return result
}

func collectSingularValues(entries []*catalogEntry, selector func(*catalogEntry) string) []string {
	return collectStringValues(entries, func(entry *catalogEntry) []string {
		value := strings.TrimSpace(selector(entry))
		if value == "" {
			return nil
		}
		return []string{value}
	})
}

func collectYearValues(entries []*catalogEntry) []int {
	years := make([]int, 0, 32)
	seen := map[int]struct{}{}
	for _, entry := range entries {
		if entry.ProductionYear == nil || *entry.ProductionYear <= 0 {
			continue
		}
		if _, ok := seen[*entry.ProductionYear]; ok {
			continue
		}
		seen[*entry.ProductionYear] = struct{}{}
		years = append(years, *entry.ProductionYear)
	}
	sort.Ints(years)
	return years
}

func preferStudioRepresentative(candidate, current *catalogEntry) bool {
	if current == nil {
		return true
	}
	if candidate == nil {
		return false
	}
	if candidate.PrimaryImagePath != "" && current.PrimaryImagePath == "" {
		return true
	}
	if candidate.SourceSortDate.After(current.SourceSortDate) {
		return true
	}
	if candidate.SourceSortDate.Equal(current.SourceSortDate) {
		return compareEntries(candidate, current) < 0
	}
	return false
}

func buildSelfImageTags(entry *catalogEntry) map[string]string {
	result := map[string]string{}

	if entry.PrimaryImagePath != "" {
		if info, err := os.Stat(entry.PrimaryImagePath); err == nil {
			result["Primary"] = buildImageTag(info)
		}
	}
	if entry.ThumbImagePath != "" {
		if info, err := os.Stat(entry.ThumbImagePath); err == nil {
			result["Thumb"] = buildImageTag(info)
		}
	}
	if len(entry.BackdropPaths) > 0 {
		if info, err := os.Stat(entry.BackdropPaths[0]); err == nil {
			result["Backdrop"] = buildImageTag(info)
		}
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

func getSelfBackdropTags(entry *catalogEntry) []string {
	if len(entry.BackdropPaths) == 0 {
		return nil
	}
	result := make([]string, 0, len(entry.BackdropPaths))
	for _, path := range entry.BackdropPaths {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		result = append(result, buildImageTag(info))
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func buildUserData(entry *catalogEntry) *models.UserItemData {
	data := &models.UserItemData{
		Key:        strings.ReplaceAll(entry.ID, "-", ""),
		ItemID:     entry.ID,
		Played:     false,
		PlayCount:  0,
		IsFavorite: false,
	}
	if entry.Type == "Series" || entry.Type == "Season" {
		data.UnplayedItemCount = intPtr(entry.RecursiveItemCount)
	}
	return data
}

func buildInlineMediaSource(entry *catalogEntry) (*models.MediaSourceInfo, *string, *string) {
	if entry == nil || entry.IsFolder || !strings.EqualFold(entry.MediaType, "Video") {
		return nil, nil, nil
	}

	mediaPath := strings.TrimSpace(entry.Path)
	if mediaPath == "" {
		return nil, nil, nil
	}

	info, err := os.Stat(mediaPath)
	if err != nil || info.IsDir() {
		return nil, nil, nil
	}

	container := strings.TrimPrefix(strings.ToLower(filepath.Ext(mediaPath)), ".")
	if container == "" {
		return nil, nil, nil
	}

	etag := buildImageTag(info)
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
	}

	source := models.MediaSourceInfo{
		Protocol:             "File",
		ID:                   entry.ID,
		Path:                 mediaPath,
		Type:                 "Default",
		Container:            container,
		Name:                 name,
		IsRemote:             false,
		ETag:                 etag,
		SupportsTranscoding:  true,
		SupportsDirectStream: true,
		SupportsDirectPlay:   true,
		SupportsProbing:      true,
		MediaStreams:         []models.MediaStream{},
		Formats:              []string{container},
	}
	if size := info.Size(); size > 0 {
		source.Size = &size
	}
	if entry.RunTimeTicks != nil && *entry.RunTimeTicks > 0 {
		source.RunTimeTicks = entry.RunTimeTicks
	}

	return &source, &etag, &container
}

func nullableIntFromValue(value int) *int {
	if value <= 0 {
		return nil
	}
	return &value
}

func cloneMediaSources(source *models.MediaSourceInfo) []models.MediaSourceInfo {
	if source == nil {
		return nil
	}
	return []models.MediaSourceInfo{*source}
}

func imageContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

func buildImageTag(info os.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.Size(), info.ModTime().UTC().UnixNano())
}

func backdropOwnerID(entry *catalogEntry) *string {
	if len(entry.BackdropPaths) == 0 {
		return nil
	}
	return stringPtr(entry.ID)
}

func nilIfBackdropOwnedByParent(entry *catalogEntry) *string {
	if len(entry.BackdropPaths) > 0 {
		return nil
	}
	return entry.FallbackBackdropID
}

func normalizeSeed(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "\\", "/")))
}

func parseOrCreateID(raw, fallback string) string {
	if parsed, err := uuid.Parse(strings.TrimSpace(raw)); err == nil {
		return parsed.String()
	}
	return stableID("catalog:item:" + normalizeSeed(fallback))
}

func stableID(seed string) string {
	hash := sha256.Sum256([]byte(seed))
	var uuidBytes [16]byte
	copy(uuidBytes[:], hash[:16])
	uuidBytes[6] = (uuidBytes[6] & 0x0f) | 0x40
	uuidBytes[8] = (uuidBytes[8] & 0x3f) | 0x80
	id, _ := uuid.FromBytes(uuidBytes[:])
	return id.String()
}

func parseInt(value string) *int {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return &parsed
}

func parseFloat32(value string) *float32 {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 32)
	if err != nil {
		return nil
	}
	result := float32(parsed)
	return &result
}

func parseNullInt(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	parsed := int(value.Int64)
	return &parsed
}

func parseNullInt64(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	parsed := value.Int64
	return &parsed
}

func parseNullFloat32(value sql.NullFloat64) *float32 {
	if !value.Valid {
		return nil
	}
	parsed := float32(value.Float64)
	return &parsed
}

func parseNullableDate(raw sql.NullString) *time.Time {
	if !raw.Valid {
		return nil
	}
	return parseNullableDateString(raw.String)
}

func parseNullableDateString(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.9999999",
		"2006-01-02 15:04:05.999999",
		time.DateTime,
		"2006-01-02",
	}
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			utc := parsed.UTC()
			return &utc
		}
	}
	return nil
}

func trimString(value string) string {
	return strings.TrimSpace(value)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return slices.Clone(values)
}

func cloneNameIDPairs(values []models.NameIDPair) []models.NameIDPair {
	if len(values) == 0 {
		return nil
	}
	return slices.Clone(values)
}

func buildNameIDPairs(names []string, kind string) []models.NameIDPair {
	if len(names) == 0 {
		return nil
	}
	result := make([]models.NameIDPair, 0, len(names))
	seen := map[string]struct{}{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, models.NameIDPair{
			Name: name,
			ID:   stableID("catalog:" + kind + ":" + key),
		})
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func genreNameIDPairs(names []string) []models.NameIDPair {
	return buildNameIDPairs(names, "genre")
}

func cloneBaseItemPeople(values []models.BaseItemPerson) []models.BaseItemPerson {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]models.BaseItemPerson, 0, len(values))
	for _, value := range values {
		item := value
		item.ServerID = cloneStringPtr(value.ServerID)
		item.PrimaryImageTag = cloneStringPtr(value.PrimaryImageTag)
		item.PrimaryImageAspectRatio = cloneFloat64Ptr(value.PrimaryImageAspectRatio)
		item.ImageTags = cloneMap(value.ImageTags)
		cloned = append(cloned, item)
	}
	return cloned
}

func materializePeople(values []models.BaseItemPerson, serverID string) []models.BaseItemPerson {
	cloned := cloneBaseItemPeople(values)
	if len(cloned) == 0 {
		return nil
	}
	for index := range cloned {
		cloned[index].ServerID = emptyStringPtr(serverID)
	}
	return cloned
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func cloneFloat64Ptr(value *float64) *float64 {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func floatPtr(value float64) *float64 {
	return &value
}

func imageTagForPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return stableID("catalog:image:" + path)
	}
	return stableID(fmt.Sprintf("catalog:image:%s:%d:%d", path, info.Size(), info.ModTime().UTC().UnixNano()))
}

func stablePersonID(tmdbID, name string) string {
	tmdbID = strings.TrimSpace(tmdbID)
	if tmdbID != "" {
		return stableID("catalog:person:tmdb:" + tmdbID)
	}
	return stableID("catalog:person:name:" + strings.ToLower(strings.TrimSpace(name)))
}

func firstNonEmptyStrings(values ...[]string) []string {
	for _, value := range values {
		if len(value) > 0 {
			return cloneStrings(value)
		}
	}
	return nil
}

func coalescePeople(values ...[]models.BaseItemPerson) []models.BaseItemPerson {
	for _, value := range values {
		if len(value) > 0 {
			return cloneBaseItemPeople(value)
		}
	}
	return nil
}

func coalesceIntPtr(values ...*int) *int {
	for _, value := range values {
		if value != nil {
			clone := *value
			return &clone
		}
	}
	return nil
}

func coalesceInt64Ptr(values ...*int64) *int64 {
	for _, value := range values {
		if value != nil {
			clone := *value
			return &clone
		}
	}
	return nil
}

func coalesceFloat32Ptr(values ...*float32) *float32 {
	for _, value := range values {
		if value != nil {
			clone := *value
			return &clone
		}
	}
	return nil
}

func inferCollectionType(entry *catalogEntry) string {
	if entry == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(entry.CollectionType)) {
	case "movies":
		return "movies"
	case "tvshows":
		return "tvshows"
	}
	switch entry.Type {
	case "Movie":
		return "movies"
	case "Series", "Season", "Episode":
		return "tvshows"
	default:
		return ""
	}
}

func inferAggregateCollectionType(movieSeen, tvSeen bool) string {
	switch {
	case movieSeen && !tvSeen:
		return "movies"
	case tvSeen && !movieSeen:
		return "tvshows"
	default:
		return ""
	}
}

func cloneMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneExternalURLs(values []models.ExternalURL) []models.ExternalURL {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]models.ExternalURL, len(values))
	copy(cloned, values)
	return cloned
}

func buildExternalUrls(providerIds map[string]string) []models.ExternalURL {
	if len(providerIds) == 0 {
		return nil
	}
	var urls []models.ExternalURL
	for provider, id := range providerIds {
		if id == "" {
			continue
		}
		switch strings.ToLower(provider) {
		case "tmdb":
			urls = append(urls, models.ExternalURL{Name: "TMDB", URL: "https://www.themoviedb.org/movie/" + id})
		case "imdb":
			urls = append(urls, models.ExternalURL{Name: "IMDB", URL: "https://www.imdb.com/title/" + id})
		case "tvdb":
			urls = append(urls, models.ExternalURL{Name: "TheTVDB", URL: "https://www.thetvdb.com/series/" + id})
		}
	}
	if len(urls) == 0 {
		return nil
	}
	return urls
}

func coalesceTime(values ...*time.Time) time.Time {
	for _, value := range values {
		if value != nil {
			return value.UTC()
		}
	}
	return time.Time{}
}

func nowTimePtr() *time.Time {
	now := time.Now().UTC()
	return &now
}

func coalesceTimePtr(values ...*time.Time) *time.Time {
	for _, value := range values {
		if value != nil {
			clone := value.UTC()
			return &clone
		}
	}
	return nil
}

func stringList(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

func nilIfEmptyFloat(path string, value float64) *float64 {
	if path == "" {
		return nil
	}
	return &value
}

func stringPtr(value string) *string {
	return &value
}

func emptyStringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func intPtr(value int) *int {
	return &value
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	clone := value.UTC()
	return &clone
}

func equalNullableInt(left, right *int) bool {
	if left == nil && right == nil {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return *left == *right
}

func compareNullableInt(left, right *int) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return -1
	}
	if right == nil {
		return 1
	}
	if *left < *right {
		return -1
	}
	if *left > *right {
		return 1
	}
	return 0
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func clamp(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

func max(left, right int) int {
	if left > right {
		return left
	}
	return right
}
