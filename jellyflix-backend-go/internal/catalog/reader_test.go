package catalog

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/legacyitems"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
	_ "modernc.org/sqlite"
)

func TestMaterializeEmbedsMinimalMediaSourceForPlayableVideo(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	mediaPath := filepath.Join(tempDir, "movie.mp4")
	if err := os.WriteFile(mediaPath, []byte("video"), 0o644); err != nil {
		t.Fatalf("write media asset: %v", err)
	}

	snapshot := &snapshot{
		rootID: "root",
		entries: map[string]*catalogEntry{
			"item-1": {
				ID:           "item-1",
				Name:         "Test Movie",
				Type:         "Movie",
				MediaType:    "Video",
				IsFolder:     false,
				Path:         mediaPath,
				SortName:     "Test Movie",
				RunTimeTicks: int64Ptr(72_000_000_000),
			},
		},
	}

	item := snapshot.materialize("item-1", "server-id")
	if item == nil {
		t.Fatal("expected item to materialize")
	}
	if item.MediaSourceCount == nil || *item.MediaSourceCount != 1 {
		t.Fatalf("expected media source count 1, got %+v", item.MediaSourceCount)
	}
	if len(item.MediaSources) != 1 {
		t.Fatalf("expected 1 media source, got %d", len(item.MediaSources))
	}
	if item.MediaSources[0].ID != "item-1" {
		t.Fatalf("expected media source id item-1, got %q", item.MediaSources[0].ID)
	}
	if item.Container == nil || *item.Container != "mp4" {
		t.Fatalf("expected mp4 container, got %+v", item.Container)
	}
	if item.Etag == nil || *item.Etag == "" {
		t.Fatalf("expected item etag to be populated, got %+v", item.Etag)
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}

func TestLoadLegacyRowsTranslatesMediaPaths(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "legacy.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.Exec(`
		CREATE TABLE BaseItems (
			Id TEXT PRIMARY KEY,
			Name TEXT,
			OriginalTitle TEXT,
			Type TEXT,
			Path TEXT,
			ParentId TEXT,
			SeriesId TEXT,
			SeriesName TEXT,
			SeasonId TEXT,
			SeasonName TEXT,
			SortName TEXT,
			Overview TEXT,
			Genres TEXT,
			Studios TEXT,
			Tags TEXT,
			OfficialRating TEXT,
			CommunityRating REAL,
			RunTimeTicks INTEGER,
			ProductionYear INTEGER,
			DateCreated TEXT,
			PremiereDate TEXT,
			DateLastMediaAdded TEXT,
			DateModified TEXT,
			IndexNumber INTEGER,
			ParentIndexNumber INTEGER
		);
	`); err != nil {
		t.Fatalf("create baseitems: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO BaseItems (
			Id, Name, OriginalTitle, Type, Path, ParentId, SeriesId, SeriesName,
			SeasonId, SeasonName, SortName, Overview, Genres, Studios, Tags,
			OfficialRating, CommunityRating, RunTimeTicks, ProductionYear,
			DateCreated, PremiereDate, DateLastMediaAdded, DateModified,
			IndexNumber, ParentIndexNumber
		) VALUES (
			'item-1', 'Movie', '', 'Movie',
			'/legacy/movies/Movie/Movie.mp4', '', '', '',
			'', '', '', '', '', '', '',
			'', NULL, NULL, NULL,
			NULL, NULL, NULL, NULL,
			NULL, NULL
		);
	`); err != nil {
		t.Fatalf("insert baseitem: %v", err)
	}

	legacyStore, err := legacyitems.Open(dbPath, legacyitems.NewPathMappings("/legacy/movies", "/runtime/movies", "", ""))
	if err != nil {
		t.Fatalf("open legacy store: %v", err)
	}
	t.Cleanup(func() { _ = legacyStore.Close() })

	reader := &Reader{legacy: legacyStore}
	rows, err := reader.loadLegacyRows(context.Background())
	if err != nil {
		t.Fatalf("load legacy rows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if got, want := rows[0].Path, "/runtime/movies/Movie/Movie.mp4"; got != want {
		t.Fatalf("unexpected translated path: got %q want %q", got, want)
	}
}

func TestGetLatestGroupsTVShowsBySeries(t *testing.T) {
	t.Parallel()

	snapshot := &snapshot{
		rootID: "root",
		entries: map[string]*catalogEntry{
			"shows":    {ID: "shows", Name: localizedShowsName, Type: "Folder", IsFolder: true},
			"series-1": {ID: "series-1", Name: "Series One", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "shows"},
			"series-2": {ID: "series-2", Name: "Series Two", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "shows"},
			"season-1": {ID: "season-1", Name: "Season 1", Type: "Season", MediaType: "Video", IsFolder: true, ParentID: "series-1"},
			"season-2": {ID: "season-2", Name: "Season 1", Type: "Season", MediaType: "Video", IsFolder: true, ParentID: "series-2"},
			"ep-1":     {ID: "ep-1", Name: "Episode 1", Type: "Episode", MediaType: "Video", ParentID: "season-1"},
			"ep-2":     {ID: "ep-2", Name: "Episode 2", Type: "Episode", MediaType: "Video", ParentID: "season-1"},
			"ep-3":     {ID: "ep-3", Name: "Episode 1", Type: "Episode", MediaType: "Video", ParentID: "season-2"},
		},
		children: map[string]map[string]struct{}{
			"shows":    {"series-1": {}, "series-2": {}},
			"series-1": {"season-1": {}},
			"series-2": {"season-2": {}},
			"season-1": {"ep-1": {}, "ep-2": {}},
			"season-2": {"ep-3": {}},
		},
		latestLeafID: []string{"ep-2", "ep-1", "ep-3"},
	}

	items := snapshot.getLatest("shows", 10, nil)
	if len(items) != 2 {
		t.Fatalf("expected 2 grouped series items, got %d", len(items))
	}
	if got := items[0].ID; got != "series-1" {
		t.Fatalf("expected first grouped series to be series-1, got %q", got)
	}
	if got := items[1].ID; got != "series-2" {
		t.Fatalf("expected second grouped series to be series-2, got %q", got)
	}
}

func TestGetLatestGroupsRootResultsWhenSeriesAreRequested(t *testing.T) {
	t.Parallel()

	snapshot := &snapshot{
		rootID: "root",
		entries: map[string]*catalogEntry{
			"root":     {ID: "root", Name: "Media", Type: "AggregateFolder", IsFolder: true},
			"movies":   {ID: "movies", Name: localizedMoviesName, Type: "Folder", CollectionType: "movies", IsFolder: true, ParentID: "root"},
			"shows":    {ID: "shows", Name: localizedShowsName, Type: "Folder", CollectionType: "tvshows", IsFolder: true, ParentID: "root"},
			"movie-1":  {ID: "movie-1", Name: "Movie One", Type: "Movie", MediaType: "Video", ParentID: "movies"},
			"series-1": {ID: "series-1", Name: "Series One", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "shows"},
			"series-2": {ID: "series-2", Name: "Series Two", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "shows"},
			"season-1": {ID: "season-1", Name: "Season 1", Type: "Season", MediaType: "Video", IsFolder: true, ParentID: "series-1"},
			"season-2": {ID: "season-2", Name: "Season 1", Type: "Season", MediaType: "Video", IsFolder: true, ParentID: "series-2"},
			"ep-1":     {ID: "ep-1", Name: "Episode 1", Type: "Episode", MediaType: "Video", ParentID: "season-1"},
			"ep-2":     {ID: "ep-2", Name: "Episode 1", Type: "Episode", MediaType: "Video", ParentID: "season-2"},
		},
		children: map[string]map[string]struct{}{
			"root":     {"movies": {}, "shows": {}},
			"movies":   {"movie-1": {}},
			"shows":    {"series-1": {}, "series-2": {}},
			"series-1": {"season-1": {}},
			"series-2": {"season-2": {}},
			"season-1": {"ep-1": {}},
			"season-2": {"ep-2": {}},
		},
		latestLeafID: []string{"movie-1", "ep-2", "ep-1"},
	}

	items := snapshot.getLatest("root", 10, map[string]struct{}{"series": {}})
	if len(items) != 2 {
		t.Fatalf("expected 2 grouped series items from root scope, got %d", len(items))
	}
	if got := items[0].ID; got != "series-2" {
		t.Fatalf("expected first grouped series to be series-2, got %q", got)
	}
	if got := items[1].ID; got != "series-1" {
		t.Fatalf("expected second grouped series to be series-1, got %q", got)
	}
}

func TestMaterializeNormalizesLocalizedCollectionViewNames(t *testing.T) {
	t.Parallel()

	snapshot := &snapshot{
		rootID: "root",
		entries: map[string]*catalogEntry{
			"movies-view": {
				ID:             "movies-view",
				Name:           "Movies",
				SortName:       "Movies",
				Type:           "Folder",
				CollectionType: "movies",
				IsFolder:       true,
			},
			"shows-view": {
				ID:             "shows-view",
				Name:           "TV Show",
				SortName:       "TV Show",
				Type:           "Folder",
				CollectionType: "tvshows",
				IsFolder:       true,
			},
		},
	}

	movies := snapshot.materialize("movies-view", "server-id")
	if movies == nil || movies.Name == nil || *movies.Name != localizedMoviesName {
		t.Fatalf("movies view name = %+v, want %q", movies, localizedMoviesName)
	}

	shows := snapshot.materialize("shows-view", "server-id")
	if shows == nil || shows.Name == nil || *shows.Name != localizedShowsName {
		t.Fatalf("shows view name = %+v, want %q", shows, localizedShowsName)
	}
}

func TestGetItemsRanksSearchResultsByRelevance(t *testing.T) {
	t.Parallel()

	reader := &Reader{}
	reader.snapshot = &snapshot{
		rootID: "root",
		entries: map[string]*catalogEntry{
			"root": {ID: "root", Name: "Root", Type: "Folder", IsFolder: true},
			"best": {ID: "best", Name: "Dark", SortName: "Dark", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "root"},
			"good": {ID: "good", Name: "Dark Matter", SortName: "Dark Matter", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "root"},
			"weak": {ID: "weak", Name: "Matter", SortName: "Matter", Type: "Series", MediaType: "Video", IsFolder: true, ParentID: "root", Overview: "A very dark journey"},
		},
		children: map[string]map[string]struct{}{
			"root": {"best": {}, "good": {}, "weak": {}},
		},
	}

	result, err := reader.GetItems(context.Background(), "server-id", QueryOptions{
		ParentID:   "root",
		SearchTerm: "dark",
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("GetItems returned error: %v", err)
	}
	if len(result.Items) != 3 {
		t.Fatalf("len(result.Items) = %d, want 3", len(result.Items))
	}
	if result.Items[0].ID != "best" {
		t.Fatalf("first result = %q, want best", result.Items[0].ID)
	}
	if result.Items[1].ID != "good" {
		t.Fatalf("second result = %q, want good", result.Items[1].ID)
	}
}

func TestParseNfoMetadataExtractsPeopleAndGenres(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	nfoPath := filepath.Join(tempDir, "movie.nfo")
	content := `<?xml version="1.0" encoding="utf-8"?>
<movie>
  <title>Example Movie</title>
  <genre>Action</genre>
  <genre>Adventure</genre>
  <actor>
    <name>Hero Actor</name>
    <role>Hero</role>
    <type>Actor</type>
    <tmdbid>100</tmdbid>
  </actor>
  <director>Director Name</director>
  <credits>Writer Name</credits>
</movie>`
	if err := os.WriteFile(nfoPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write nfo: %v", err)
	}

	metadata := parseNfoMetadata(nfoPath)
	if len(metadata.Genres) != 2 {
		t.Fatalf("expected 2 genres, got %d", len(metadata.Genres))
	}
	if len(metadata.People) != 3 {
		t.Fatalf("expected 3 people, got %d", len(metadata.People))
	}
	if metadata.People[0].Name != "Hero Actor" || metadata.People[0].Type != "Actor" {
		t.Fatalf("unexpected first person: %+v", metadata.People[0])
	}
}

func TestGetPersonsAndMetadataFiltersUseEditorialPeople(t *testing.T) {
	t.Parallel()

	actorID := stablePersonID("100", "Hero Actor")
	writerID := stablePersonID("", "Writer Name")
	genreID := stableID("catalog:genre:action")
	studioID := stableID("catalog:studio:warner")

	builder := newCatalogBuilder()
	builder.addOrUpdate(&catalogEntry{
		ID:             "movie-1",
		Name:           "Example Movie",
		Type:           "Movie",
		MediaType:      "Video",
		IsFolder:       false,
		ParentID:       builder.moviesViewID,
		Genres:         []string{"Action"},
		GenreItems:     []models.NameIDPair{{Name: "Action", ID: genreID}},
		Studios:        []models.NameIDPair{{Name: "Warner", ID: studioID}},
		People:         []models.BaseItemPerson{{Name: "Hero Actor", ID: actorID, Type: "Actor"}, {Name: "Writer Name", ID: writerID, Type: "Writer"}},
		CollectionType: "movies",
	})
	builder.link(builder.moviesViewID, "movie-1")
	builder.markLeaf("movie-1", timeNowForTest())
	snapshot := builder.build()

	persons := snapshot.collectPersons("server-id", PersonOptions{Recursive: true, SearchTerm: "hero", Limit: 10})
	if persons.TotalRecordCount != 1 {
		t.Fatalf("expected 1 person result, got %d", persons.TotalRecordCount)
	}
	if persons.Items[0].Type == nil || *persons.Items[0].Type != "Person" {
		t.Fatalf("expected person item, got %+v", persons.Items[0].Type)
	}

	reader := &Reader{}
	reader.snapshot = snapshot
	result, err := reader.GetItems(context.Background(), "server-id", QueryOptions{
		ParentID:  builder.moviesViewID,
		PersonIDs: []string{actorID},
		GenreIDs:  []string{genreID},
		StudioIDs: []string{studioID},
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("GetItems returned error: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "movie-1" {
		t.Fatalf("unexpected filtered items: %+v", result.Items)
	}
	if len(result.Items[0].People) != 2 {
		t.Fatalf("expected embedded people, got %d", len(result.Items[0].People))
	}
	if len(result.Items[0].GenreItems) != 1 || result.Items[0].GenreItems[0].ID != genreID {
		t.Fatalf("expected genre items, got %+v", result.Items[0].GenreItems)
	}
}

func timeNowForTest() time.Time {
	return time.Date(2026, time.April, 4, 12, 0, 0, 0, time.UTC)
}
