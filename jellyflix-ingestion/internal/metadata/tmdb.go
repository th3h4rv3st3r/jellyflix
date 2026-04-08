package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-ingestion/internal/resilience"
)

const tmdbBaseURL = "https://api.themoviedb.org/3"

// TmdbMatch holds the result of a TMDB search and lookup.
type TmdbMatch struct {
	MediaType      string         `json:"media_type"`
	TmdbID         int            `json:"tmdb_id"`
	Title          string         `json:"title"`
	OriginalTitle  string         `json:"original_title"`
	Year           int            `json:"year"`
	Overview       string         `json:"overview"`
	PosterPath     string         `json:"poster_path"`
	BackdropPath   string         `json:"backdrop_path"`
	VoteAverage    float64        `json:"vote_average"`
	Popularity     float64        `json:"popularity"`
	Genres         []string       `json:"genres"`
	ImdbID         string         `json:"imdb_id"`
	RuntimeMinutes int            `json:"runtime_minutes"`
	Score          float64        `json:"score"`
	People         []PersonCredit `json:"people"`
}

// EpisodeMatch holds episode-specific metadata from TMDB.
type EpisodeMatch struct {
	Series           *TmdbMatch
	SeasonNumber     int
	EpisodeNumber    int
	EpisodeTitle     string
	Overview         string
	StillPath        string
	SeasonPosterPath string
	RuntimeMinutes   int
	AirDate          string
	VoteAverage      float64
	People           []PersonCredit
}

type PersonCredit struct {
	TmdbID      int    `json:"tmdb_id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Role        string `json:"role"`
	Job         string `json:"job"`
	Order       int    `json:"order"`
	ProfilePath string `json:"profile_path"`
}

// Client queries the TMDB API with caching, retry, and scoring.
type Client struct {
	apiToken     string
	apiKey       string
	httpClient   *http.Client
	cache        *Cache
	logger       *slog.Logger
	imageBaseURL string
	breaker      *resilience.Breaker
}

// NewClient creates a TMDB client. Bearer token takes priority over API key.
// cache may be nil for no-cache operation.
func NewClient(apiToken, apiKey string, cache *Cache, logger *slog.Logger) *Client {
	return &Client{
		apiToken:   apiToken,
		apiKey:     apiKey,
		httpClient: sharedTMDBHTTPClient,
		cache:      cache,
		logger:     logger,
		breaker:    resilience.NewBreaker("tmdb", 5, 2*time.Minute),
	}
}

// ImageBaseURL returns the TMDB image base URL, fetching it lazily from /configuration.
func (c *Client) ImageBaseURL(ctx context.Context) string {
	if c.imageBaseURL != "" {
		return c.imageBaseURL
	}

	var config struct {
		Images struct {
			SecureBaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	if err := c.get(ctx, "/configuration", url.Values{"language": {"en-US"}}, &config); err != nil {
		c.logger.Warn("failed to fetch TMDB config, using default image URL", "error", err)
		c.imageBaseURL = "https://image.tmdb.org/t/p/original"
		return c.imageBaseURL
	}
	c.imageBaseURL = config.Images.SecureBaseURL + "original"
	return c.imageBaseURL
}

// SearchBestMovie searches TMDB for a movie, evaluates top candidates, and returns the best match.
func (c *Client) SearchBestMovie(ctx context.Context, title string, year int, durationSeconds float64) (*TmdbMatch, error) {
	variants := buildTMDBSearchVariants(title)
	if aliased, err := c.resolveAliasVariants(ctx, "movie", variants); err == nil && aliased != nil {
		return aliased, nil
	}
	best, err := c.searchBestMovieWithVariants(ctx, variants, year, durationSeconds)
	if err == nil && best != nil {
		c.storeAliasVariants("movie", variants, best)
		return best, nil
	}
	if year > 0 {
		bestNoYear, errNoYear := c.searchBestMovieWithVariants(ctx, variants, 0, durationSeconds)
		if errNoYear == nil && bestNoYear != nil {
			c.storeAliasVariants("movie", variants, bestNoYear)
			return bestNoYear, nil
		}
	}
	return nil, fmt.Errorf("tmdb: no movie results for %q", title)
}

// SearchBestTV searches TMDB for a TV series, evaluates top candidates, and returns the best match.
func (c *Client) SearchBestTV(ctx context.Context, title string, year int) (*TmdbMatch, error) {
	variants := buildTMDBSearchVariants(title)
	if aliased, err := c.resolveAliasVariants(ctx, "tv", variants); err == nil && aliased != nil {
		return aliased, nil
	}
	best, err := c.searchBestTVWithVariants(ctx, variants, year)
	if err == nil && best != nil {
		c.storeAliasVariants("tv", variants, best)
		return best, nil
	}
	if year > 0 {
		bestNoYear, errNoYear := c.searchBestTVWithVariants(ctx, variants, 0)
		if errNoYear == nil && bestNoYear != nil {
			c.storeAliasVariants("tv", variants, bestNoYear)
			return bestNoYear, nil
		}
	}
	return nil, fmt.Errorf("tmdb: no tv results for %q", title)
}

// GetByID fetches full details for a known TMDB ID.
func (c *Client) GetByID(ctx context.Context, mediaType string, tmdbID int) (*TmdbMatch, error) {
	if mediaType == "tv" || mediaType == "anime" {
		detail, err := c.getTVDetail(ctx, tmdbID)
		if err != nil {
			return nil, err
		}
		return buildMatch("tv", detail, 1.0), nil
	}

	detail, err := c.getMovieDetail(ctx, tmdbID)
	if err != nil {
		return nil, err
	}
	return buildMatch("movie", detail, 1.0), nil
}

// GetEpisode fetches episode-specific metadata from TMDB.
func (c *Client) GetEpisode(ctx context.Context, seriesID, season, episode int) (*EpisodeMatch, error) {
	// Fetch series details for context.
	seriesDetail, err := c.getTVDetail(ctx, seriesID)
	if err != nil {
		return nil, fmt.Errorf("tmdb series %d: %w", seriesID, err)
	}
	seriesMatch := buildMatch("tv", seriesDetail, 1.0)

	// Fetch season for poster.
	seasonPoster := c.GetSeasonPoster(ctx, seriesID, season)

	// Fetch episode detail.
	path := fmt.Sprintf("/tv/%d/season/%d/episode/%d", seriesID, season, episode)
	params := url.Values{
		"language":               {"pt-BR"},
		"append_to_response":     {"images,external_ids,translations,credits"},
		"include_image_language": {ImageLanguageFilter},
	}

	var payload map[string]interface{}
	if err := c.get(ctx, path, params, &payload); err != nil {
		return nil, fmt.Errorf("tmdb episode s%de%d: %w", season, episode, err)
	}

	epTitle := resolveLocalizedName(payload, "name")
	overview, _ := payload["overview"].(string)
	airDate, _ := payload["air_date"].(string)
	voteAvg, _ := payload["vote_average"].(float64)
	runtime, _ := payload["runtime"].(float64)

	// Resolve still image.
	stillPath := resolveImageFromPayload(payload, "stills", "still_path", BackdropLanguagePriority)

	return &EpisodeMatch{
		Series:           seriesMatch,
		SeasonNumber:     season,
		EpisodeNumber:    episode,
		EpisodeTitle:     epTitle,
		Overview:         overview,
		StillPath:        stillPath,
		SeasonPosterPath: seasonPoster,
		RuntimeMinutes:   int(runtime),
		AirDate:          airDate,
		VoteAverage:      voteAvg,
		People:           extractCredits(payload),
	}, nil
}

func (c *Client) resolveAliasVariants(ctx context.Context, mediaType string, variants []string) (*TmdbMatch, error) {
	if c.cache == nil {
		return nil, nil
	}
	for _, variant := range variants {
		entry, err := c.cache.GetAlias(mediaType, variant)
		if err != nil || entry == nil || entry.TmdbID <= 0 {
			continue
		}
		match, err := c.GetByID(ctx, mediaType, entry.TmdbID)
		if err != nil || match == nil {
			continue
		}
		if strings.TrimSpace(entry.CanonicalTitle) != "" {
			match.Title = entry.CanonicalTitle
		}
		match.Score = 0.995
		return match, nil
	}
	return nil, nil
}

func (c *Client) storeAliasVariants(mediaType string, variants []string, match *TmdbMatch) {
	if c.cache == nil || match == nil || match.TmdbID <= 0 {
		return
	}
	for _, variant := range variants {
		c.cache.SetAlias(mediaType, variant, match.TmdbID, match.Title)
	}
}

func (c *Client) searchBestMovieWithVariants(ctx context.Context, variants []string, year int, durationSeconds float64) (*TmdbMatch, error) {
	var best *TmdbMatch
	for _, variant := range variants {
		params := url.Values{"query": {variant}, "language": {"en-US"}}
		if year > 0 {
			params.Set("year", strconv.Itoa(year))
		}
		var result tmdbSearchResponse
		if err := c.get(ctx, "/search/movie", params, &result); err != nil {
			continue
		}
		limit := len(result.Results)
		if limit > 8 {
			limit = 8
		}
		for _, candidate := range result.Results[:limit] {
			detail, err := c.getMovieDetail(ctx, candidate.ID)
			if err != nil {
				continue
			}
			score := scoreMatch(variant, year, durationSeconds, detail, "movie")
			match := buildMatch("movie", detail, score)
			ApplyPreferredDisplayTitle(match, variant)
			if best == nil || match.Score > best.Score {
				best = match
			}
			if best != nil && best.Score >= 0.8 {
				return best, nil
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no movie details available")
	}
	return best, nil
}

func (c *Client) searchBestTVWithVariants(ctx context.Context, variants []string, year int) (*TmdbMatch, error) {
	var best *TmdbMatch
	for _, variant := range variants {
		params := url.Values{"query": {variant}, "language": {"en-US"}}
		if year > 0 {
			params.Set("first_air_date_year", strconv.Itoa(year))
		}
		var result tmdbSearchResponse
		if err := c.get(ctx, "/search/tv", params, &result); err != nil {
			continue
		}
		limit := len(result.Results)
		if limit > 8 {
			limit = 8
		}
		for _, candidate := range result.Results[:limit] {
			detail, err := c.getTVDetail(ctx, candidate.ID)
			if err != nil {
				continue
			}
			score := scoreMatch(variant, year, 0, detail, "tv")
			match := buildMatch("tv", detail, score)
			ApplyPreferredDisplayTitle(match, variant)
			if best == nil || match.Score > best.Score {
				best = match
			}
			if best != nil && best.Score >= 0.8 {
				return best, nil
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no tv details available")
	}
	return best, nil
}

func buildTMDBSearchVariants(title string) []string {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	seen := map[string]struct{}{}
	variants := make([]string, 0, 10)
	add := func(value string) {
		value = strings.TrimSpace(strings.Join(strings.Fields(value), " "))
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		variants = append(variants, value)
	}

	add(title)

	cleaned := regexp.MustCompile(`(?i)\b(filme|movie|parte|part)\s+[0-9ivxlcdm]+\b\s*[-:]*\s*`).ReplaceAllString(title, "")
	cleaned = regexp.MustCompile(`(?i)\bo filme\b\s*[-:]*\s*`).ReplaceAllString(cleaned, "")
	add(cleaned)
	add(strings.ReplaceAll(cleaned, " - ", ": "))
	add(strings.ReplaceAll(cleaned, " - ", " "))

	separator := " - "
	if strings.Contains(cleaned, ": ") {
		separator = ": "
	}
	if parts := strings.SplitN(cleaned, separator, 2); len(parts) == 2 {
		left := strings.TrimSpace(parts[0])
		right := strings.TrimSpace(parts[1])
		add(left + ": " + right)
		add(left + " " + right)
		add(right)
	}

	base := regexp.MustCompile(`(?i)\b(os|as|o|a)\b`).ReplaceAllString(cleaned, " ")
	add(base)
	return variants
}

// GetSeasonPoster fetches the best poster path for a season.
func (c *Client) GetSeasonPoster(ctx context.Context, seriesID, season int) string {
	path := fmt.Sprintf("/tv/%d/season/%d", seriesID, season)
	params := url.Values{
		"language":               {"pt-BR"},
		"append_to_response":     {"images"},
		"include_image_language": {ImageLanguageFilter},
	}

	var payload map[string]interface{}
	if err := c.get(ctx, path, params, &payload); err != nil {
		return ""
	}

	return resolveImageFromPayload(payload, "posters", "poster_path", PosterLanguagePriority)
}

// PhantomEpisode creates a stub EpisodeMatch for when TMDB doesn't have the episode.
func PhantomEpisode(series *TmdbMatch, season, episode int, fallbackTitle string) *EpisodeMatch {
	title := fallbackTitle
	if title == "" {
		title = fmt.Sprintf("Episode %02d", episode)
	}
	return &EpisodeMatch{
		Series:           series,
		SeasonNumber:     season,
		EpisodeNumber:    episode,
		EpisodeTitle:     title,
		SeasonPosterPath: series.PosterPath,
	}
}

// --- Internal detail fetchers ---

func (c *Client) getMovieDetail(ctx context.Context, tmdbID int) (map[string]interface{}, error) {
	path := fmt.Sprintf("/movie/%d", tmdbID)
	params := url.Values{
		"language":               {"pt-BR"},
		"append_to_response":     {"external_ids,images,release_dates,translations,credits"},
		"include_image_language": {ImageLanguageFilter},
	}

	var detail map[string]interface{}
	if err := c.get(ctx, path, params, &detail); err != nil {
		return nil, err
	}
	return detail, nil
}

func (c *Client) getTVDetail(ctx context.Context, tmdbID int) (map[string]interface{}, error) {
	path := fmt.Sprintf("/tv/%d", tmdbID)
	params := url.Values{
		"language":               {"pt-BR"},
		"append_to_response":     {"external_ids,images,content_ratings,translations,credits"},
		"include_image_language": {ImageLanguageFilter},
	}

	var detail map[string]interface{}
	if err := c.get(ctx, path, params, &detail); err != nil {
		return nil, err
	}
	return detail, nil
}

// --- HTTP layer with cache + retry ---

func (c *Client) get(ctx context.Context, path string, params url.Values, dest interface{}) error {
	if err := c.breaker.Allow(); err != nil {
		return err
	}
	if c.apiKey != "" && c.apiToken == "" {
		params.Set("api_key", c.apiKey)
	}

	// Build cache key.
	sortedParams := make(url.Values)
	for k, v := range params {
		sv := make([]string, len(v))
		copy(sv, v)
		sort.Strings(sv)
		sortedParams[k] = sv
	}
	cacheKey := path + "?" + sortedParams.Encode()

	// Check cache.
	if c.cache != nil {
		if cached := c.cache.Get(cacheKey); cached != nil {
			return json.Unmarshal(cached, dest)
		}
	}

	u := tmdbBaseURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}

	body, err := c.fetchWithRetry(ctx, u, 3)
	if err != nil {
		c.breaker.Failure()
		return err
	}
	c.breaker.Success()

	// Store in cache before deserializing.
	if c.cache != nil {
		c.cache.Set(cacheKey, json.RawMessage(body))
	}

	return json.Unmarshal(body, dest)
}

func (c *Client) fetchWithRetry(ctx context.Context, rawURL string, maxAttempts int) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			wait := time.Duration(math.Pow(2, float64(attempt-1))*500) * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, fmt.Errorf("tmdb request: %w", err)
		}
		if c.apiToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.apiToken)
		}
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("tmdb http: %w", err)
			c.logger.Warn("tmdb request failed, retrying", "attempt", attempt+1, "error", err)
			continue
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("tmdb read: %w", err)
			continue
		}

		if resp.StatusCode == http.StatusOK {
			return body, nil
		}

		lastErr = fmt.Errorf("tmdb http %d: %s", resp.StatusCode, string(body))

		// Don't retry client errors except 429.
		if resp.StatusCode < 500 && resp.StatusCode != 429 {
			return nil, lastErr
		}

		c.logger.Warn("tmdb request failed, retrying",
			"attempt", attempt+1, "status", resp.StatusCode, "url", rawURL)
	}
	return nil, fmt.Errorf("tmdb: all %d attempts failed: %w", maxAttempts, lastErr)
}

// --- Match scoring (ported from Python _score_match) ---

var tokenizeRe = regexp.MustCompile(`[^a-z0-9]`)

func tokenize(s string) string {
	return tokenizeRe.ReplaceAllString(strings.ToLower(s), "")
}

func titleSimilarity(a, b string) float64 {
	ta, tb := tokenize(a), tokenize(b)
	if ta == "" || tb == "" {
		return 0
	}
	if ta == tb {
		return 1.0
	}
	// Levenshtein-based similarity.
	d := levenshtein(ta, tb)
	maxLen := len(ta)
	if len(tb) > maxLen {
		maxLen = len(tb)
	}
	return 1.0 - float64(d)/float64(maxLen)
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}

	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func min3(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

func scoreMatch(parsedTitle string, parsedYear int, durationSec float64, payload map[string]interface{}, mediaType string) float64 {
	// Gather all candidate titles from the payload.
	candidates := candidateTitles(payload)
	bestSim := 0.0
	for _, ct := range candidates {
		sim := titleSimilarity(parsedTitle, ct)
		if sim > bestSim {
			bestSim = sim
		}
	}

	baseWeight := 0.85
	if parsedYear > 0 {
		baseWeight = 0.65
	}
	score := bestSim * baseWeight

	// Year bonus.
	if parsedYear > 0 {
		dateField := "release_date"
		if mediaType == "tv" {
			dateField = "first_air_date"
		}
		candidateYear := extractYear(payload, dateField)
		if candidateYear == parsedYear {
			score += 0.2
		} else if candidateYear > 0 && abs(candidateYear-parsedYear) == 1 {
			score += 0.1
		}
	}

	// Popularity bonus.
	if pop, ok := payload["popularity"].(float64); ok && pop > 0 {
		bonus := pop / 1000.0
		if bonus > 0.05 {
			bonus = 0.05
		}
		score += bonus
	}

	// Runtime bonus for movies.
	if mediaType == "movie" && durationSec > 0 {
		if rt, ok := payload["runtime"].(float64); ok && rt > 0 {
			delta := math.Abs(rt*60 - durationSec)
			bonus := 0.1 - math.Min(delta/7200.0, 0.1)
			if bonus > 0 {
				score += bonus
			}
		}
	}

	// Asset bonuses.
	if poster, ok := payload["poster_path"].(string); ok && poster != "" {
		score += 0.03
	}
	if backdrop, ok := payload["backdrop_path"].(string); ok && backdrop != "" {
		score += 0.02
	}

	if score > 0.99 {
		score = 0.99
	}
	return score
}

func candidateTitles(payload map[string]interface{}) []string {
	var values []string
	seen := make(map[string]bool)

	for _, key := range []string{"title", "name", "original_title", "original_name"} {
		if v, ok := payload[key].(string); ok && strings.TrimSpace(v) != "" {
			norm := strings.ToLower(strings.TrimSpace(v))
			if !seen[norm] {
				seen[norm] = true
				values = append(values, strings.TrimSpace(v))
			}
		}
	}

	// Extract from translations.
	if transObj, ok := payload["translations"].(map[string]interface{}); ok {
		if transList, ok := transObj["translations"].([]interface{}); ok {
			for _, item := range transList {
				if m, ok := item.(map[string]interface{}); ok {
					name := extractTranslationName(m)
					if name != "" {
						norm := strings.ToLower(name)
						if !seen[norm] {
							seen[norm] = true
							values = append(values, name)
						}
					}
				}
			}
		}
	}

	return values
}

// --- Localized name resolution (ported from Python) ---

func resolveLocalizedName(payload map[string]interface{}, defaultField string) string {
	preferred := []string{"pt-BR", "pt", "en-US", "en"}

	if transObj, ok := payload["translations"].(map[string]interface{}); ok {
		if transList, ok := transObj["translations"].([]interface{}); ok {
			for _, code := range preferred {
				match := pickTranslation(transList, code)
				name := extractTranslationName(match)
				if name != "" {
					return name
				}
			}
		}
	}

	if v, ok := payload[defaultField].(string); ok && v != "" {
		return v
	}

	for _, field := range []string{"original_title", "original_name", "name", "title"} {
		if v, ok := payload[field].(string); ok && v != "" {
			return v
		}
	}
	return "Unknown"
}

func pickTranslation(translations []interface{}, code string) map[string]interface{} {
	normalized := strings.ToLower(code)
	for _, item := range translations {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		iso639, _ := m["iso_639_1"].(string)
		iso3166, _ := m["iso_3166_1"].(string)

		if strings.ToLower(iso639) == normalized {
			return m
		}
		langCode := ""
		if iso639 != "" && iso3166 != "" {
			langCode = iso639 + "-" + iso3166
		}
		if strings.ToLower(langCode) == normalized {
			return m
		}
	}
	return nil
}

func extractTranslationName(item map[string]interface{}) string {
	if item == nil {
		return ""
	}
	data, ok := item["data"].(map[string]interface{})
	if !ok {
		return ""
	}
	for _, key := range []string{"title", "name"} {
		if v, ok := data[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// --- Image resolution from raw payload ---

func resolveImageFromPayload(payload map[string]interface{}, imageGroup, fallbackField string, preferredLangs []string) string {
	fallback, _ := payload[fallbackField].(string)

	imagesObj, ok := payload["images"].(map[string]interface{})
	if !ok {
		return fallback
	}

	imageList, ok := imagesObj[imageGroup].([]interface{})
	if !ok || len(imageList) == 0 {
		return fallback
	}

	var images []tmdbImage
	for _, raw := range imageList {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		img := tmdbImage{}
		img.FilePath, _ = m["file_path"].(string)
		img.ISO639_1, _ = m["iso_639_1"].(string)
		if w, ok := m["width"].(float64); ok {
			img.Width = int(w)
		}
		if h, ok := m["height"].(float64); ok {
			img.Height = int(h)
		}
		if va, ok := m["vote_average"].(float64); ok {
			img.VoteAverage = va
		}
		if vc, ok := m["vote_count"].(float64); ok {
			img.VoteCount = int(vc)
		}
		images = append(images, img)
	}

	return resolveImagePath(images, fallback, preferredLangs)
}

// --- Build TmdbMatch from raw payload ---

func ApplyPreferredDisplayTitle(match *TmdbMatch, queryTitle string) {
	if match == nil {
		return
	}

	queryTitle = strings.TrimSpace(queryTitle)
	localizedTitle := strings.TrimSpace(match.Title)
	originalTitle := strings.TrimSpace(match.OriginalTitle)
	if queryTitle == "" || localizedTitle == "" || originalTitle == "" || strings.EqualFold(localizedTitle, originalTitle) {
		return
	}

	localizedSimilarity := titleSimilarity(queryTitle, localizedTitle)
	originalSimilarity := titleSimilarity(queryTitle, originalTitle)

	if originalSimilarity >= 0.88 && originalSimilarity >= localizedSimilarity+0.12 {
		match.Title = originalTitle
		return
	}
	if localizedSimilarity < 0.45 && originalSimilarity > localizedSimilarity {
		match.Title = originalTitle
	}
}

func buildMatch(mediaType string, payload map[string]interface{}, score float64) *TmdbMatch {
	defaultField := "title"
	if mediaType == "tv" {
		defaultField = "name"
	}
	title := resolveLocalizedName(payload, defaultField)

	year := 0
	if mediaType == "movie" {
		year = extractYear(payload, "release_date")
	} else {
		year = extractYear(payload, "first_air_date")
	}

	var genres []string
	if genreList, ok := payload["genres"].([]interface{}); ok {
		for _, g := range genreList {
			if gm, ok := g.(map[string]interface{}); ok {
				if name, ok := gm["name"].(string); ok && name != "" {
					genres = append(genres, name)
				}
			}
		}
	}

	var imdbID string
	if extIDs, ok := payload["external_ids"].(map[string]interface{}); ok {
		imdbID, _ = extIDs["imdb_id"].(string)
	}

	tmdbID := 0
	if id, ok := payload["id"].(float64); ok {
		tmdbID = int(id)
	}

	originalTitle := ""
	if mediaType == "movie" {
		originalTitle, _ = payload["original_title"].(string)
	} else {
		originalTitle, _ = payload["original_name"].(string)
	}

	overview, _ := payload["overview"].(string)
	voteAvg, _ := payload["vote_average"].(float64)
	popularity, _ := payload["popularity"].(float64)

	runtime := 0
	if rt, ok := payload["runtime"].(float64); ok {
		runtime = int(rt)
	} else {
		// TV: episode_run_time fallback.
		runtime = firstEpisodeRuntime(payload)
	}

	posterPath := resolveImageFromPayload(payload, "posters", "poster_path", PosterLanguagePriority)
	backdropPath := resolveImageFromPayload(payload, "backdrops", "backdrop_path", BackdropLanguagePriority)

	return &TmdbMatch{
		MediaType:      mediaType,
		TmdbID:         tmdbID,
		Title:          title,
		OriginalTitle:  originalTitle,
		Year:           year,
		Overview:       overview,
		PosterPath:     posterPath,
		BackdropPath:   backdropPath,
		VoteAverage:    voteAvg,
		Popularity:     popularity,
		Genres:         genres,
		ImdbID:         imdbID,
		RuntimeMinutes: runtime,
		Score:          score,
		People:         extractCredits(payload),
	}
}

func extractCredits(payload map[string]interface{}) []PersonCredit {
	people := make([]PersonCredit, 0, 24)
	seen := make(map[string]struct{}, 32)

	if guestList, ok := payload["guest_stars"].([]interface{}); ok {
		for _, raw := range guestList {
			credit, ok := parseCastCredit(raw)
			if !ok {
				continue
			}
			credit.Type = "GuestStar"
			key := creditKey(credit)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			people = append(people, credit)
		}
	}

	credits, ok := payload["credits"].(map[string]interface{})
	if !ok {
		if len(people) == 0 {
			return nil
		}
		sort.SliceStable(people, func(i, j int) bool {
			leftPriority := creditTypePriority(people[i].Type)
			rightPriority := creditTypePriority(people[j].Type)
			if leftPriority != rightPriority {
				return leftPriority < rightPriority
			}
			if people[i].Order != people[j].Order {
				return people[i].Order < people[j].Order
			}
			return strings.ToLower(strings.TrimSpace(people[i].Name)) < strings.ToLower(strings.TrimSpace(people[j].Name))
		})
		return people
	}

	if castList, ok := credits["cast"].([]interface{}); ok {
		for _, raw := range castList {
			credit, ok := parseCastCredit(raw)
			if !ok {
				continue
			}
			key := creditKey(credit)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			people = append(people, credit)
		}
	}

	if crewList, ok := credits["crew"].([]interface{}); ok {
		for _, raw := range crewList {
			credit, ok := parseCrewCredit(raw)
			if !ok {
				continue
			}
			key := creditKey(credit)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			people = append(people, credit)
		}
	}

	if len(people) == 0 {
		return nil
	}

	sort.SliceStable(people, func(i, j int) bool {
		leftPriority := creditTypePriority(people[i].Type)
		rightPriority := creditTypePriority(people[j].Type)
		if leftPriority != rightPriority {
			return leftPriority < rightPriority
		}
		if people[i].Order != people[j].Order {
			return people[i].Order < people[j].Order
		}
		return strings.ToLower(strings.TrimSpace(people[i].Name)) < strings.ToLower(strings.TrimSpace(people[j].Name))
	})

	return people
}

func parseCastCredit(raw interface{}) (PersonCredit, bool) {
	payload, ok := raw.(map[string]interface{})
	if !ok {
		return PersonCredit{}, false
	}

	name, _ := payload["name"].(string)
	if strings.TrimSpace(name) == "" {
		return PersonCredit{}, false
	}

	credit := PersonCredit{
		TmdbID:      extractNumericID(payload["id"]),
		Name:        strings.TrimSpace(name),
		Type:        "Actor",
		Role:        strings.TrimSpace(firstString(payload["character"], payload["known_for_department"])),
		ProfilePath: strings.TrimSpace(firstString(payload["profile_path"])),
	}
	if order, ok := payload["order"].(float64); ok {
		credit.Order = int(order)
	}
	if strings.EqualFold(strings.TrimSpace(firstString(payload["known_for_department"])), "Acting") && strings.TrimSpace(credit.Role) == "" {
		credit.Role = "Actor"
	}
	return credit, true
}

func parseCrewCredit(raw interface{}) (PersonCredit, bool) {
	payload, ok := raw.(map[string]interface{})
	if !ok {
		return PersonCredit{}, false
	}

	name, _ := payload["name"].(string)
	if strings.TrimSpace(name) == "" {
		return PersonCredit{}, false
	}

	job := strings.TrimSpace(firstString(payload["job"]))
	department := strings.TrimSpace(firstString(payload["department"]))

	creditType := ""
	switch {
	case strings.EqualFold(job, "Director"), strings.EqualFold(department, "Directing"):
		creditType = "Director"
	case strings.EqualFold(department, "Writing"),
		strings.EqualFold(job, "Writer"),
		strings.EqualFold(job, "Screenplay"),
		strings.EqualFold(job, "Teleplay"),
		strings.EqualFold(job, "Story"),
		strings.EqualFold(job, "Novel"),
		strings.EqualFold(job, "Characters"),
		strings.EqualFold(job, "Author"):
		creditType = "Writer"
	default:
		return PersonCredit{}, false
	}

	credit := PersonCredit{
		TmdbID:      extractNumericID(payload["id"]),
		Name:        strings.TrimSpace(name),
		Type:        creditType,
		Role:        job,
		Job:         job,
		ProfilePath: strings.TrimSpace(firstString(payload["profile_path"])),
		Order:       10_000,
	}
	return credit, true
}

func creditKey(credit PersonCredit) string {
	if credit.TmdbID > 0 {
		return fmt.Sprintf("%d:%s:%s", credit.TmdbID, strings.ToLower(credit.Type), strings.ToLower(strings.TrimSpace(credit.Role)))
	}
	return strings.ToLower(strings.TrimSpace(credit.Name)) + ":" + strings.ToLower(credit.Type) + ":" + strings.ToLower(strings.TrimSpace(credit.Role))
}

func creditTypePriority(value string) int {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "actor":
		return 0
	case "gueststar":
		return 1
	case "director":
		return 2
	case "writer":
		return 3
	default:
		return 10
	}
}

func extractNumericID(raw interface{}) int {
	if value, ok := raw.(float64); ok {
		return int(value)
	}
	return 0
}

func firstString(values ...interface{}) string {
	for _, raw := range values {
		if value, ok := raw.(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstEpisodeRuntime(payload map[string]interface{}) int {
	if list, ok := payload["episode_run_time"].([]interface{}); ok && len(list) > 0 {
		if v, ok := list[0].(float64); ok && v > 0 {
			return int(v)
		}
	}
	return 0
}

func extractYear(payload map[string]interface{}, field string) int {
	v, ok := payload[field].(string)
	if !ok || len(v) < 4 {
		return 0
	}
	y, err := strconv.Atoi(v[:4])
	if err != nil {
		return 0
	}
	return y
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// TMDB API response structures (used for search).

type tmdbSearchResponse struct {
	Results []tmdbSearchItem `json:"results"`
}

type tmdbSearchItem struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	Overview      string  `json:"overview"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	VoteAverage   float64 `json:"vote_average"`
	Popularity    float64 `json:"popularity"`
}

func coalesce(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
