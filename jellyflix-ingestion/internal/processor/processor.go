package processor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-ingestion/internal/config"
	"github.com/jellyflix/jellyflix-ingestion/internal/delivery"
	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
	"github.com/jellyflix/jellyflix-ingestion/internal/gemini"
	"github.com/jellyflix/jellyflix-ingestion/internal/groq"
	"github.com/jellyflix/jellyflix-ingestion/internal/libraryid"
	"github.com/jellyflix/jellyflix-ingestion/internal/metadata"
	"github.com/jellyflix/jellyflix-ingestion/internal/nfo"
	"github.com/jellyflix/jellyflix-ingestion/internal/openrouter"
	"github.com/jellyflix/jellyflix-ingestion/internal/overrides"
	"github.com/jellyflix/jellyflix-ingestion/internal/parser"
	"github.com/jellyflix/jellyflix-ingestion/internal/segments"
	"github.com/jellyflix/jellyflix-ingestion/internal/store"
)

// Processor orchestrates the per-file pipeline:
// parse (AI-first or regex) → override → probe → match (TMDB) → episode → remux/hardlink → NFO → artwork → segments → register → cleanup.
type Processor struct {
	cfg       *config.Config
	ffmpeg    *ffmpeg.Runner
	tmdb      *metadata.Client
	ai        *openrouter.Client
	groq      *groq.Client
	gemini    *gemini.Client
	library   *store.Library
	overrides *overrides.Resolver
	logger    *slog.Logger
}

type forceRefreshContextKey struct{}

func WithForceRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, forceRefreshContextKey{}, true)
}

func forceRefreshEnabled(ctx context.Context) bool {
	value, _ := ctx.Value(forceRefreshContextKey{}).(bool)
	return value
}

// New creates a Processor.
func New(cfg *config.Config, ff *ffmpeg.Runner, tmdb *metadata.Client, ai *openrouter.Client, grq *groq.Client, gem *gemini.Client, lib *store.Library, ovr *overrides.Resolver, logger *slog.Logger) *Processor {
	return &Processor{
		cfg:       cfg,
		ffmpeg:    ff,
		tmdb:      tmdb,
		ai:        ai,
		groq:      grq,
		gemini:    gem,
		library:   lib,
		overrides: ovr,
		logger:    logger,
	}
}

// Process handles a single media file end-to-end.
func (p *Processor) Process(ctx context.Context, filePath string) (err error) {
	reqID := uuid.New().String()[:8]
	log := p.logger.With("request_id", reqID, "path", filePath)
	tracker := startIngestionTracker(p.library, log, reqID, filePath)
	status := "running"
	failureReason := ""

	defer func() {
		if status == "running" {
			if err != nil {
				status = "failed"
				failureReason = err.Error()
			} else {
				status = "completed"
			}
		}
		tracker.Finish(status, failureReason)
	}()

	log.Info("processing started")
	tracker.Event("info", "start", "processing started", map[string]interface{}{
		"request_id": reqID,
		"path":       filePath,
	})

	if _, statErr := os.Stat(filePath); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			status = "skipped"
			tracker.Event("warning", "source_missing", "source file disappeared before processing", map[string]interface{}{"path": filePath})
			log.Warn("source file disappeared before processing, skipping")
			return nil
		}
		return fmt.Errorf("stat source file: %w", statErr)
	}

	// Check if already processed.
	existing, err := p.library.GetByMediaPath(filePath)
	if err != nil {
		log.Error("failed to check if already processed", "error", err)
		return fmt.Errorf("check existing media path: %w", err)
	}
	if existing != nil {
		if !forceRefreshEnabled(ctx) {
			log.Info("already processed, skipping", "item_id", existing.ItemID)
			status = "skipped"
			tracker.SetOutput(existing.ItemID, existing.MediaPath)
			tracker.Event("info", "skip", "already processed, skipping", map[string]interface{}{
				"item_id":    existing.ItemID,
				"media_path": existing.MediaPath,
			})
			return nil
		}
		log.Info("refreshing already cataloged item", "item_id", existing.ItemID)
		tracker.SetOutput(existing.ItemID, existing.MediaPath)
		tracker.Event("info", "refresh", "refreshing already cataloged item", map[string]interface{}{
			"item_id":    existing.ItemID,
			"media_path": existing.MediaPath,
		})
	}

	// Step 1: Parse filename — AI-first if enabled, otherwise regex.
	filename := filepath.Base(filePath)
	parentFolder := filepath.Base(filepath.Dir(filePath))
	var parsed parser.ParsedMedia
	var aiTmdbID int

	if p.cfg.AIFirstParsing && p.ai != nil {
		parsed, aiTmdbID = p.aiFirstParse(ctx, filename, parentFolder, log, tracker)
		if parsed.Title == "" {
			log.Info("AI parsing returned empty title, falling back to regex")
			parsed = parser.Parse(filename)
		}
	} else {
		parsed = parser.Parse(filename)
	}

	if existing != nil && forceRefreshEnabled(ctx) {
		if strings.TrimSpace(existing.Title) != "" {
			parsed.Title = existing.Title
		}
		switch strings.ToLower(strings.TrimSpace(existing.MediaType)) {
		case "movie":
			parsed.Type = parser.MediaTypeMovie
		case "tv":
			parsed.Type = parser.MediaTypeTV
		case "anime":
			parsed.Type = parser.MediaTypeAnime
		}
		parsed.Confidence = maxFloat64(parsed.Confidence, 0.91)
	}

	log.Info("parsed filename",
		"title", parsed.Title,
		"type", parsed.Type,
		"year", parsed.Year,
		"season", parsed.Season,
		"episode", parsed.Episode,
		"confidence", parsed.Confidence,
	)
	tracker.SetParsed(parsed.Title, string(parsed.Type))
	tracker.Event("info", "parse", "parsed filename", map[string]interface{}{
		"title":      parsed.Title,
		"media_type": parsed.Type,
		"year":       parsed.Year,
		"season":     parsed.Season,
		"episode":    parsed.Episode,
		"confidence": parsed.Confidence,
	})

	// Step 2: Apply overrides.
	relativePath := filepath.Base(filepath.Dir(filePath)) + "/" + filename
	rule := p.overrides.Match(relativePath)
	if rule != nil {
		log.Info("override matched", "rule", rule.Match)
		tracker.Event("info", "override", "override matched", map[string]interface{}{
			"rule":           rule.Match,
			"media_type":     rule.MediaType,
			"tmdb_id":        rule.TmdbID,
			"season":         rule.Season,
			"episode_offset": rule.EpisodeOffset,
			"episode_map":    rule.EpisodeMap,
			"title_override": rule.Title,
		})
		op := overrides.Parsed{
			Title:           parsed.Title,
			Year:            parsed.Year,
			MediaType:       string(parsed.Type),
			Season:          parsed.Season,
			Episode:         parsed.Episode,
			EpisodeEnd:      parsed.EpisodeEnd,
			AbsoluteEpisode: parsed.AbsoluteEpisode,
		}
		applied := p.overrides.Apply(op, rule)
		parsed.Title = applied.Title
		parsed.Year = applied.Year
		parsed.Type = parser.MediaType(applied.MediaType)
		parsed.Season = applied.Season
		parsed.Episode = applied.Episode
		parsed.EpisodeEnd = applied.EpisodeEnd
		parsed.AbsoluteEpisode = applied.AbsoluteEpisode
		tracker.SetParsed(parsed.Title, string(parsed.Type))

		if rule.TmdbID > 0 {
			return p.processWithTmdbID(ctx, log, filePath, parsed, rule, tracker)
		}
	}

	if rule == nil || strings.TrimSpace(rule.Title) == "" {
		parsed = p.applyFolderSearchContext(filePath, parsed, log, tracker)
	}

	// Step 3: If AI returned a tmdb_id, try direct lookup — skip search entirely.
	if aiTmdbID > 0 {
		mediaType := "movie"
		if parsed.Type == parser.MediaTypeTV || parsed.Type == parser.MediaTypeAnime {
			mediaType = "tv"
		}
		match, err := p.tmdb.GetByID(ctx, mediaType, aiTmdbID)
		if err == nil && match != nil && match.Title != "" {
			metadata.ApplyPreferredDisplayTitle(match, parsed.Title)
			// Validate title match — AI may hallucinate tmdb_ids.
			if !titlesMatch(parsed.Title, match.Title) {
				log.Warn("AI tmdb_id title mismatch, falling back to search",
					"ai_title", parsed.Title, "tmdb_title", match.Title, "tmdb_id", match.TmdbID)
			} else {
				log.Info("AI-first: direct TMDB match via tmdb_id", "tmdb_id", match.TmdbID, "title", match.Title)
				tracker.SetMatch(match.TmdbID, match.Title)
				tracker.Event("info", "ai_first_direct_tmdb", "direct TMDB match via AI tmdb_id", map[string]interface{}{
					"tmdb_id":    match.TmdbID,
					"tmdb_title": match.Title,
				})
				probe, skipped, pErr := p.probeSource(ctx, filePath, log, tracker)
				if skipped {
					status = "skipped"
					return nil
				}
				if pErr != nil {
					log.Warn("probe failed after direct TMDB match, continuing anyway", "error", pErr)
				}
				return p.finalize(ctx, log, filePath, parsed, probe, match, existing, tracker)
			}
		}
		log.Warn("AI-first: direct TMDB lookup failed, falling back to search", "tmdb_id", aiTmdbID)
	}

	// Step 4: Enrich with AI providers if confidence is low (legacy path for non-AI-first).
	if !p.cfg.AIFirstParsing && parsed.Confidence < 0.6 {
		log.Info("low confidence, querying AI providers", "confidence", parsed.Confidence)
		tracker.Event("info", "ai_enrich_start", "low confidence, querying AI providers", map[string]interface{}{
			"confidence": parsed.Confidence,
			"title":      parsed.Title,
		})
		aiResult, err := p.parseWithProviders(ctx, filename, log)
		if err != nil || aiResult == nil || aiResult.Title == "" {
			log.Warn("AI enrichment failed, using local parser", "error", err)
			tracker.Event("warning", "ai_enrich_failed", "AI enrichment failed, using local parser", map[string]interface{}{
				"error": fmt.Sprint(err),
			})
		} else {
			log.Info("openrouter enriched",
				"ai_title", aiResult.Title,
				"ai_type", aiResult.Type,
				"ai_year", aiResult.Year,
				"ai_confidence", aiResult.Confidence,
			)
			parsed.Title = aiResult.Title
			if aiResult.Year > 0 {
				parsed.Year = aiResult.Year
			}
			switch aiResult.Type {
			case "series":
				parsed.Type = parser.MediaTypeTV
			case "movie":
				parsed.Type = parser.MediaTypeMovie
			case "anime":
				parsed.Type = parser.MediaTypeAnime
			}
			parsed.Confidence = aiResult.Confidence
			tracker.SetParsed(parsed.Title, string(parsed.Type))
			tracker.Event("info", "ai_enrich", "openrouter enriched parse result", map[string]interface{}{
				"title":      parsed.Title,
				"media_type": parsed.Type,
				"year":       parsed.Year,
				"confidence": parsed.Confidence,
			})
		}
	}

	// Step 5: Probe media file.
	probe, skipped, err := p.probeSource(ctx, filePath, log, tracker)
	if skipped {
		status = "skipped"
		return nil
	}
	if err != nil {
		log.Error("ffprobe failed", "error", err)
		tracker.Event("error", "probe", "ffprobe failed", map[string]interface{}{
			"error": err.Error(),
		})
		return fmt.Errorf("ffprobe: %w", err)
	}
	log.Info("probed", "duration", probe.DurationSeconds, "streams", len(probe.Streams))
	tracker.Event("info", "probe", "ffprobe completed", map[string]interface{}{
		"duration_seconds": probe.DurationSeconds,
		"streams":          len(probe.Streams),
	})

	// Step 6: Match via TMDB.
	match, err := p.searchTMDB(ctx, parsed, probe)
	if err != nil {
		if improvedParsed, improvedMatch, improvedErr := p.retryTMDBWithAI(ctx, filePath, parsed, probe, tracker, log); improvedErr == nil && improvedMatch != nil {
			parsed = improvedParsed
			match = improvedMatch
			err = nil
		} else {
			log.Error("tmdb search failed", "error", err)
			tracker.Event("error", "tmdb_match", "tmdb search failed", map[string]interface{}{
				"error": err.Error(),
			})
			return fmt.Errorf("tmdb: %w", err)
		}
	}

	if match.Score < p.cfg.MinScore {
		if improvedParsed, improvedMatch, improvedErr := p.retryTMDBWithAI(ctx, filePath, parsed, probe, tracker, log); improvedErr == nil && improvedMatch != nil && improvedMatch.Score > match.Score {
			parsed = improvedParsed
			match = improvedMatch
		}
	}

	if match.Score < p.cfg.MinScore {
		log.Warn("tmdb match below threshold",
			"score", match.Score, "threshold", p.cfg.MinScore,
			"tmdb_title", match.Title, "tmdb_id", match.TmdbID,
		)
		tracker.Event("warning", "tmdb_match", "tmdb match below threshold", map[string]interface{}{
			"score":      match.Score,
			"threshold":  p.cfg.MinScore,
			"tmdb_title": match.Title,
			"tmdb_id":    match.TmdbID,
		})
		return fmt.Errorf("tmdb score %.3f below threshold %.3f for %q", match.Score, p.cfg.MinScore, parsed.Title)
	}

	match.Title = preferredDisplayTitle(existing, match)

	log.Info("tmdb matched",
		"tmdb_id", match.TmdbID, "tmdb_title", match.Title,
		"tmdb_year", match.Year, "score", match.Score,
	)
	tracker.SetMatch(match.TmdbID, match.Title)
	tracker.Event("info", "tmdb_match", "tmdb matched", map[string]interface{}{
		"tmdb_id":    match.TmdbID,
		"tmdb_title": match.Title,
		"tmdb_year":  match.Year,
		"score":      match.Score,
	})

	return p.finalize(ctx, log, filePath, parsed, probe, match, existing, tracker)
}

// aiFirstParse uses the AI model as the primary parser.
// Returns ParsedMedia and tmdb_id (0 if not provided by AI).
func (p *Processor) aiFirstParse(ctx context.Context, filename, parentFolder string, log *slog.Logger, tracker *ingestionTracker) (parser.ParsedMedia, int) {
	contextualPrompt := strings.Join(filterNonEmpty(
		filename,
		"parent_folder="+parentFolder,
	), "\n")

	tracker.Event("info", "ai_first_parse", "AI-first parsing attempt", map[string]interface{}{
		"filename":      filename,
		"parent_folder": parentFolder,
	})

	aiResult, err := p.parseWithProviders(ctx, contextualPrompt, log)
	if err != nil || aiResult == nil || strings.TrimSpace(aiResult.Title) == "" {
		log.Warn("All AI providers failed, falling back to regex", "error", err)
		tracker.Event("warning", "ai_first_parse_failed", "All AI providers failed", map[string]interface{}{
			"error": fmt.Sprint(err),
		})
		return parser.ParsedMedia{}, 0
	}

	parsed := parser.ParsedMedia{
		Title:      aiResult.Title,
		Year:       aiResult.Year,
		Season:     aiResult.Season,
		Episode:    aiResult.Episode,
		Confidence: aiResult.Confidence,
	}
	switch strings.ToLower(strings.TrimSpace(aiResult.Type)) {
	case "series", "tv":
		parsed.Type = parser.MediaTypeTV
	case "anime":
		parsed.Type = parser.MediaTypeAnime
	default:
		parsed.Type = parser.MediaTypeMovie
	}

	log.Info("AI-first parse succeeded",
		"title", parsed.Title, "type", parsed.Type, "year", parsed.Year,
		"season", parsed.Season, "episode", parsed.Episode,
		"tmdb_id", aiResult.TmdbID, "confidence", parsed.Confidence,
	)
	tracker.SetParsed(parsed.Title, string(parsed.Type))
	tracker.Event("info", "ai_first_parse", "AI-first parse succeeded", map[string]interface{}{
		"title":      parsed.Title,
		"media_type": parsed.Type,
		"year":       parsed.Year,
		"season":     parsed.Season,
		"episode":    parsed.Episode,
		"tmdb_id":    aiResult.TmdbID,
		"confidence": parsed.Confidence,
	})

	return parsed, aiResult.TmdbID
}

func (p *Processor) parseWithProviders(ctx context.Context, prompt string, log *slog.Logger) (*openrouter.ParseResult, error) {
	var lastErr error

	if p.groq != nil {
		log.Info("trying Groq first")
		if grqResult, grqErr := p.groq.ParseFilename(ctx, prompt); grqErr == nil && grqResult != nil && strings.TrimSpace(grqResult.Title) != "" {
			log.Info("Groq succeeded", "title", grqResult.Title)
			return &openrouter.ParseResult{
				Type:       grqResult.Type,
				Title:      grqResult.Title,
				Year:       grqResult.Year,
				Season:     grqResult.Season,
				Episode:    grqResult.Episode,
				TmdbID:     grqResult.TmdbID,
				Confidence: grqResult.Confidence,
			}, nil
		} else {
			lastErr = grqErr
			log.Warn("Groq failed, trying OpenRouter", "error", grqErr)
		}
	}

	if p.ai != nil {
		if aiResult, aiErr := p.ai.ParseFilename(ctx, prompt); aiErr == nil && aiResult != nil && strings.TrimSpace(aiResult.Title) != "" {
			log.Info("OpenRouter succeeded", "title", aiResult.Title)
			return aiResult, nil
		} else {
			if lastErr == nil {
				lastErr = aiErr
			}
			log.Warn("OpenRouter failed, trying Gemini", "error", aiErr)
		}
	}

	if p.gemini != nil {
		if gemResult, gemErr := p.gemini.ParseFilename(ctx, prompt); gemErr == nil && gemResult != nil && strings.TrimSpace(gemResult.Title) != "" {
			log.Info("Gemini succeeded", "title", gemResult.Title)
			return &openrouter.ParseResult{
				Type:       gemResult.Type,
				Title:      gemResult.Title,
				Year:       gemResult.Year,
				Season:     gemResult.Season,
				Episode:    gemResult.Episode,
				TmdbID:     gemResult.TmdbID,
				Confidence: gemResult.Confidence,
			}, nil
		} else {
			if lastErr == nil {
				lastErr = gemErr
			}
		}
	}

	return nil, lastErr
}

func (p *Processor) searchTMDB(ctx context.Context, parsed parser.ParsedMedia, probe *ffmpeg.ProbeResult) (*metadata.TmdbMatch, error) {
	switch parsed.Type {
	case parser.MediaTypeTV, parser.MediaTypeAnime:
		return p.tmdb.SearchBestTV(ctx, parsed.Title, parsed.Year)
	default:
		return p.tmdb.SearchBestMovie(ctx, parsed.Title, parsed.Year, probe.DurationSeconds)
	}
}

func (p *Processor) retryTMDBWithAI(
	ctx context.Context,
	filePath string,
	parsed parser.ParsedMedia,
	probe *ffmpeg.ProbeResult,
	tracker *ingestionTracker,
	log *slog.Logger,
) (parser.ParsedMedia, *metadata.TmdbMatch, error) {
	if p.ai == nil && p.groq == nil && p.gemini == nil {
		return parsed, nil, fmt.Errorf("no AI providers are configured")
	}

	filename := filepath.Base(filePath)
	parentFolder := filepath.Base(filepath.Dir(filePath))
	contextualPrompt := strings.Join(filterNonEmpty(
		filename,
		"parent_folder="+parentFolder,
		"detected_title="+parsed.Title,
		"cleaned_name="+parsed.CleanedName,
		fmt.Sprintf("media_type=%s", parsed.Type),
		optionalYearHint(parsed.Year),
		optionalEpisodeHint(parsed.Season, parsed.Episode, parsed.AbsoluteEpisode),
	), "\n")

	tracker.Event("info", "ai_tmdb_retry_start", "retrying TMDB match with contextual AI hints", map[string]interface{}{
		"filename":      filename,
		"parent_folder": parentFolder,
		"title":         parsed.Title,
		"cleaned_name":  parsed.CleanedName,
		"media_type":    parsed.Type,
		"year":          parsed.Year,
	})

	aiResult, err := p.parseWithProviders(ctx, contextualPrompt, log)
	if err != nil {
		tracker.Event("warning", "ai_tmdb_retry_failed", "contextual AI retry failed", map[string]interface{}{
			"error": fmt.Sprint(err),
		})
		return parsed, nil, err
	}
	if aiResult == nil || strings.TrimSpace(aiResult.Title) == "" {
		return parsed, nil, fmt.Errorf("ai returned no better candidate")
	}

	candidate := parsed
	candidate.Title = aiResult.Title
	if aiResult.Year > 0 {
		candidate.Year = aiResult.Year
	}
	switch strings.ToLower(strings.TrimSpace(aiResult.Type)) {
	case "series", "tv":
		candidate.Type = parser.MediaTypeTV
	case "anime":
		candidate.Type = parser.MediaTypeAnime
	case "movie":
		candidate.Type = parser.MediaTypeMovie
	}
	if aiResult.Confidence > 0 {
		candidate.Confidence = aiResult.Confidence
	}

	match, searchErr := p.searchTMDB(ctx, candidate, probe)
	if searchErr == nil && match != nil {
		log.Info("tmdb matched after contextual AI retry",
			"tmdb_id", match.TmdbID, "tmdb_title", match.Title, "score", match.Score,
		)
		tracker.SetParsed(candidate.Title, string(candidate.Type))
		tracker.SetMatch(match.TmdbID, match.Title)
		tracker.Event("info", "ai_tmdb_retry_match", "tmdb matched after contextual AI retry", map[string]interface{}{
			"candidate_title": candidate.Title,
			"tmdb_id":         match.TmdbID,
			"tmdb_title":      match.Title,
			"score":           match.Score,
		})
		return candidate, match, nil
	}

	// Try alternate media types.
	if parsed.Type == parser.MediaTypeTV || parsed.Type == parser.MediaTypeAnime {
		if movieMatch, movieErr := p.tmdb.SearchBestMovie(ctx, candidate.Title, candidate.Year, probe.DurationSeconds); movieErr == nil && movieMatch != nil && movieMatch.Score >= p.cfg.MinScore {
			candidate.Type = parser.MediaTypeMovie
			log.Info("tmdb matched as movie after AI fallback", "tmdb_id", movieMatch.TmdbID, "score", movieMatch.Score)
			tracker.SetParsed(candidate.Title, string(candidate.Type))
			tracker.SetMatch(movieMatch.TmdbID, movieMatch.Title)
			return candidate, movieMatch, nil
		}
	}
	if parsed.Type == parser.MediaTypeMovie {
		if tvMatch, tvErr := p.tmdb.SearchBestTV(ctx, candidate.Title, candidate.Year); tvErr == nil && tvMatch != nil && tvMatch.Score >= p.cfg.MinScore {
			candidate.Type = parser.MediaTypeTV
			log.Info("tmdb matched as TV after AI fallback", "tmdb_id", tvMatch.TmdbID, "score", tvMatch.Score)
			tracker.SetParsed(candidate.Title, string(candidate.Type))
			tracker.SetMatch(tvMatch.TmdbID, tvMatch.Title)
			return candidate, tvMatch, nil
		}
	}

	tracker.Event("warning", "ai_tmdb_retry_no_match", "all AI retry strategies failed", map[string]interface{}{
		"title": candidate.Title, "year": candidate.Year,
	})
	return parsed, nil, fmt.Errorf("all AI retry strategies failed for %q", candidate.Title)
}

func filterNonEmpty(values ...string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		result = append(result, trimmed)
	}
	return result
}

func optionalYearHint(year int) string {
	if year <= 0 {
		return ""
	}
	return fmt.Sprintf("year=%d", year)
}

func optionalEpisodeHint(season, episode, absoluteEpisode int) string {
	parts := make([]string, 0, 3)
	if season > 0 {
		parts = append(parts, fmt.Sprintf("season=%d", season))
	}
	if episode > 0 {
		parts = append(parts, fmt.Sprintf("episode=%d", episode))
	}
	if absoluteEpisode > 0 {
		parts = append(parts, fmt.Sprintf("absolute_episode=%d", absoluteEpisode))
	}
	return strings.Join(parts, ",")
}

func (p *Processor) applyFolderSearchContext(filePath string, parsed parser.ParsedMedia, log *slog.Logger, tracker *ingestionTracker) parser.ParsedMedia {
	if parsed.Type != parser.MediaTypeTV && parsed.Type != parser.MediaTypeAnime {
		return parsed
	}

	folderTitle, folderYear := deriveSeriesFolderCandidate(filePath)
	if strings.TrimSpace(folderTitle) == "" {
		return parsed
	}

	if strings.EqualFold(strings.TrimSpace(parsed.Title), strings.TrimSpace(folderTitle)) {
		if parsed.Year == 0 && folderYear > 0 {
			parsed.Year = folderYear
		}
		return parsed
	}

	log.Info("using series folder as TMDB search seed",
		"previous_title", parsed.Title,
		"folder_title", folderTitle,
		"year", folderYear,
	)
	tracker.SetParsed(folderTitle, string(parsed.Type))
	tracker.Event("info", "folder_search_seed", "using series folder as TMDB search seed", map[string]interface{}{
		"previous_title": parsed.Title,
		"folder_title":   folderTitle,
		"year":           folderYear,
	})
	parsed.Title = folderTitle
	if parsed.Year == 0 && folderYear > 0 {
		parsed.Year = folderYear
	}
	return parsed
}

func deriveSeriesFolderCandidate(filePath string) (string, int) {
	parent := filepath.Base(filepath.Dir(filePath))
	grandparent := filepath.Base(filepath.Dir(filepath.Dir(filePath)))
	candidate := strings.TrimSpace(parent)
	if looksLikeSeasonFolder(parent) && strings.TrimSpace(grandparent) != "" && grandparent != "." {
		candidate = strings.TrimSpace(grandparent)
	}
	if candidate == "" || candidate == "." {
		return "", 0
	}

	parsed := parser.Parse(candidate)
	title := strings.TrimSpace(parsed.Title)
	if title == "" {
		title = candidate
	}
	return title, parsed.Year
}

func looksLikeSeasonFolder(name string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	if trimmed == "" {
		return false
	}
	return strings.Contains(trimmed, "season") || strings.Contains(trimmed, "temporada")
}

func (p *Processor) processWithTmdbID(ctx context.Context, log *slog.Logger, filePath string, parsed parser.ParsedMedia, rule *overrides.Rule, tracker *ingestionTracker) error {
	probe, err := p.ffmpeg.Probe(ctx, filePath)
	if err != nil {
		tracker.Event("error", "probe", "ffprobe failed", map[string]interface{}{"error": err.Error()})
		return fmt.Errorf("ffprobe: %w", err)
	}
	tracker.Event("info", "probe", "ffprobe completed", map[string]interface{}{
		"duration_seconds": probe.DurationSeconds,
		"streams":          len(probe.Streams),
	})

	mediaType := rule.MediaType
	if mediaType == "" {
		mediaType = string(parsed.Type)
	}

	match, err := p.tmdb.GetByID(ctx, mediaType, rule.TmdbID)
	if err != nil {
		tracker.Event("error", "tmdb_override_match", "tmdb get by override failed", map[string]interface{}{
			"tmdb_id": rule.TmdbID, "error": err.Error(),
		})
		return fmt.Errorf("tmdb get by id %d: %w", rule.TmdbID, err)
	}

	metadata.ApplyPreferredDisplayTitle(match, parsed.Title)

	log.Info("tmdb matched via override", "tmdb_id", match.TmdbID, "tmdb_title", match.Title)
	tracker.SetMatch(match.TmdbID, match.Title)
	tracker.Event("info", "tmdb_override_match", "tmdb matched via override", map[string]interface{}{
		"tmdb_id": match.TmdbID, "tmdb_title": match.Title, "media_type": mediaType,
	})

	return p.finalize(ctx, log, filePath, parsed, probe, match, nil, tracker)
}

// finalize handles the common pipeline after TMDB matching.
func (p *Processor) finalize(ctx context.Context, log *slog.Logger, filePath string, parsed parser.ParsedMedia, probe *ffmpeg.ProbeResult, match *metadata.TmdbMatch, existing *store.LibraryItem, tracker *ingestionTracker) error {
	// Resolve episode for TV/anime.
	var episode *metadata.EpisodeMatch
	if parsed.Type == parser.MediaTypeTV || parsed.Type == parser.MediaTypeAnime {
		season := parsed.Season
		if season == 0 {
			season = 1
		}
		epNum := parsed.Episode
		if parsed.Type == parser.MediaTypeAnime && parsed.AbsoluteEpisode > 0 {
			epNum = parsed.AbsoluteEpisode
		}
		if epNum > 0 {
			var err error
			episode, err = p.tmdb.GetEpisode(ctx, match.TmdbID, season, epNum)
			if err != nil {
				log.Warn("tmdb episode not found, using phantom", "season", season, "episode", epNum, "error", err)
				episode = metadata.PhantomEpisode(match, season, epNum, parsed.CleanedName)
				tracker.Event("warning", "episode_lookup", "tmdb episode not found, using phantom", map[string]interface{}{
					"season": season, "episode": epNum, "error": err.Error(),
				})
			} else {
				log.Info("episode resolved", "episode_title", episode.EpisodeTitle, "air_date", episode.AirDate)
				tracker.Event("info", "episode_lookup", "episode resolved", map[string]interface{}{
					"title": episode.EpisodeTitle, "air_date": episode.AirDate,
					"season": episode.SeasonNumber, "episode": episode.EpisodeNumber,
				})
			}
		}
	}

	// Compute destination paths.
	selectedProfile := delivery.SelectProfile(p.cfg, string(parsed.Type), probe)
	target := delivery.Target(selectedProfile)
	destDir, destPath, nfoPath := p.computeDestination(parsed, match, target.Container)
	refreshingExisting := forceRefreshEnabled(ctx) && existing != nil
	if refreshingExisting {
		destPath = existing.MediaPath
		destDir = filepath.Dir(destPath)
		if strings.TrimSpace(existing.NfoPath) != "" {
			nfoPath = existing.NfoPath
		} else if parsed.Type == parser.MediaTypeMovie {
			nfoPath = filepath.Join(destDir, "movie.nfo")
		} else {
			baseName := strings.TrimSuffix(filepath.Base(destPath), filepath.Ext(destPath))
			nfoPath = filepath.Join(destDir, baseName+".nfo")
		}
	}
	tracker.Event("info", "destination", "resolved destination paths", map[string]interface{}{
		"destination_dir": destDir, "destination_path": destPath, "nfo_path": nfoPath,
	})

	if err := os.MkdirAll(destDir, os.FileMode(p.cfg.DirMode)); err != nil {
		return fmt.Errorf("mkdir %s: %w", destDir, err)
	}

	var (
		verifiedProbe *ffmpeg.ProbeResult
		verifiedSize  int64
		stagingDir    string
		err          error
	)

	if refreshingExisting {
		if probe == nil {
			refreshedProbe, skipped, probeErr := p.probeSource(ctx, destPath, log, tracker)
			if skipped {
				return nil
			}
			if probeErr != nil {
				return fmt.Errorf("probe existing asset: %w", probeErr)
			}
			probe = refreshedProbe
		}
		info, err := os.Stat(destPath)
		if err != nil {
			return fmt.Errorf("stat existing destination: %w", err)
		}
		verifiedProbe = probe
		verifiedSize = info.Size()
		log.Info("refresh metadata-only mode", "path", destPath, "profile", selectedProfile.Name)
		tracker.Event("info", "delivery_refresh", "refresh metadata-only mode", map[string]interface{}{
			"path": destPath,
			"profile": selectedProfile.Name,
		})
	} else {
		// Stage directory.
		stagingDir = filepath.Join(filepath.Dir(destDir), ".jellyflix-ingestion-staging")
		if err := os.MkdirAll(stagingDir, os.FileMode(p.cfg.DirMode)); err != nil {
			return fmt.Errorf("mkdir staging %s: %w", stagingDir, err)
		}

		ext := "." + strings.TrimPrefix(strings.ToLower(target.Container), ".")
		if ext == "" {
			ext = ".mp4"
		}
		stagedPath := filepath.Join(stagingDir, "staging-"+uuid.New().String()[:8]+ext)

		assessment := ffmpeg.AssessCompatibility(filePath, probe, target)
		log.Info("delivery asset assessment",
			"profile", selectedProfile.Name,
			"needs_container", assessment.NeedsContainerMigration,
			"needs_video", assessment.NeedsVideoTranscode,
			"needs_audio", assessment.NeedsAudioTranscode,
			"reasons", assessment.Reasons,
		)
		tracker.Event("info", "delivery_assess", "compatibility assessment", map[string]interface{}{
			"profile":               selectedProfile.Name,
			"needs_container":       assessment.NeedsContainerMigration,
			"needs_video_transcode": assessment.NeedsVideoTranscode,
			"needs_audio_transcode": assessment.NeedsAudioTranscode,
			"reasons":               assessment.Reasons,
		})

		if !assessment.RequiresMigration() && assessment.NeedsContainerMigration {
			log.Info("container-only migration, remuxing with stream copy")
			if err := p.ffmpeg.Remux(ctx, filePath, stagedPath, match.Title, p.cfg.PreferredAudioLanguages, p.cfg.PreferredSubtitleLanguages, probe); err != nil {
				cleanupFile(stagedPath)
				return fmt.Errorf("remux delivery asset: %w", err)
			}
		} else if !assessment.RequiresMigration() {
			log.Info("file fully compatible, using hardlink")
			if err := os.Link(filePath, stagedPath); err != nil {
				if err := copyFile(filePath, stagedPath); err != nil {
					cleanupFile(stagedPath)
					return fmt.Errorf("copy compatible file: %w", err)
				}
			}
		} else {
			log.Info("normalizing delivery asset via transcode",
				"profile", selectedProfile.Name,
				"target_container", target.Container,
				"target_video_codec", target.VideoCodec,
				"target_audio_codec", target.AudioCodec,
			)
			tracker.Event("info", "delivery_normalize", "transcoding delivery asset", map[string]interface{}{
				"profile":               selectedProfile.Name,
				"staging_path":          stagedPath,
				"target_container":      target.Container,
				"target_video_codec":    target.VideoCodec,
				"target_audio_codec":    target.AudioCodec,
				"target_audio_channels": target.AudioChannels,
			})

			if err := p.ffmpeg.ConvertToCompatibility(ctx, filePath, stagedPath, probe, delivery.Options(selectedProfile, match.Title, p.cfg.PreferredAudioLanguages, p.cfg.PreferredSubtitleLanguages)); err != nil {
				cleanupFile(stagedPath)
				return fmt.Errorf("normalize delivery asset: %w", err)
			}
		}

		verifiedProbe, verifiedSize, err = p.verifyPublishedAsset(ctx, log, tracker, filePath, stagedPath, selectedProfile)
		if err != nil {
			cleanupFile(stagedPath)
			return err
		}

		if err := os.MkdirAll(filepath.Dir(destPath), os.FileMode(p.cfg.DirMode)); err != nil {
			cleanupFile(stagedPath)
			return fmt.Errorf("ensure dest dir: %w", err)
		}
		if err := os.Rename(stagedPath, destPath); err != nil {
			cleanupFile(stagedPath)
			return fmt.Errorf("rename to dest: %w", err)
		}
		_ = os.Chmod(destPath, os.FileMode(p.cfg.FileMode))
		if stagingDir != "" {
			_ = os.Remove(stagingDir)
		}
	}

	// Write NFO files.
	switch parsed.Type {
	case parser.MediaTypeTV, parser.MediaTypeAnime:
		seriesDir := filepath.Dir(destDir)
		if parsed.Season == 0 {
			seriesDir = destDir
		}
		tvshowNFO := filepath.Join(seriesDir, "tvshow.nfo")
		if err := nfo.WriteSeriesNFO(tvshowNFO, match); err != nil {
			log.Error("write tvshow.nfo failed", "error", err)
		} else {
			_ = os.Chmod(tvshowNFO, os.FileMode(p.cfg.FileMode))
		}

		if episode != nil {
			if err := nfo.WriteEpisodeNFO(nfoPath, nfo.EpisodeInfo{
				SeriesTitle: match.Title,
				Title:       episode.EpisodeTitle,
				Season:      episode.SeasonNumber,
				Episode:     episode.EpisodeNumber,
				Plot:        episode.Overview,
				TmdbID:      match.TmdbID,
				AirDate:     episode.AirDate,
				Rating:      episode.VoteAverage,
				People:      episode.People,
			}); err != nil {
				log.Error("write episode nfo failed", "error", err)
			} else {
				_ = os.Chmod(nfoPath, os.FileMode(p.cfg.FileMode))
			}
		}

		imageBase := p.tmdb.ImageBaseURL(ctx)
		if err := metadata.DownloadImage(imageBase, match.PosterPath, filepath.Join(seriesDir, "poster.jpg")); err != nil {
			log.Warn("download series poster failed", "error", err)
		}
		if err := metadata.DownloadImage(imageBase, match.BackdropPath, filepath.Join(seriesDir, "backdrop.jpg")); err != nil {
			log.Warn("download series backdrop failed", "error", err)
		}
		if episode != nil {
			if episode.SeasonPosterPath != "" {
				seasonPosterName := fmt.Sprintf("season%02d-poster.jpg", episode.SeasonNumber)
				if err := metadata.DownloadImage(imageBase, episode.SeasonPosterPath, filepath.Join(destDir, seasonPosterName)); err != nil {
					log.Warn("download season poster failed", "error", err, "season", episode.SeasonNumber)
				}
			}
			if episode.StillPath != "" {
				thumbName := strings.TrimSuffix(filepath.Base(destPath), filepath.Ext(destPath)) + "-thumb.jpg"
				if err := metadata.DownloadImage(imageBase, episode.StillPath, filepath.Join(destDir, thumbName)); err != nil {
					log.Warn("download episode still failed", "error", err, "episode", episode.EpisodeNumber)
				}
			}
		}

	default:
		if err := nfo.WriteMovieNFO(nfoPath, match, probe.DurationSeconds); err != nil {
			log.Error("write movie.nfo failed", "error", err)
		} else {
			_ = os.Chmod(nfoPath, os.FileMode(p.cfg.FileMode))
		}

		imageBase := p.tmdb.ImageBaseURL(ctx)
		if err := metadata.DownloadImage(imageBase, match.PosterPath, filepath.Join(destDir, "poster.jpg")); err != nil {
			log.Warn("download movie poster failed", "error", err)
		}
		if err := metadata.DownloadImage(imageBase, match.BackdropPath, filepath.Join(destDir, "backdrop.jpg")); err != nil {
			log.Warn("download movie backdrop failed", "error", err)
		}
	}

	log.Info("nfo + artwork written", "nfo", nfoPath)
	tracker.Event("info", "metadata_write", "nfo and artwork written", map[string]interface{}{"nfo_path": nfoPath})

	// Write segments sidecar.
	itemID := libraryid.FromMediaPath(destPath)
	if refreshingExisting && strings.TrimSpace(existing.ItemID) != "" {
		itemID = existing.ItemID
	}
	segmentsPath := segments.SidecarPath(destPath)
	if refreshingExisting && strings.TrimSpace(existing.SegmentsPath) != "" {
		segmentsPath = existing.SegmentsPath
	}
	detectedSegments := segments.DetectSegments(string(parsed.Type), verifiedProbe)
	sidecar, err := segments.NewSidecar(itemID, destPath, detectedSegments)
	if err != nil {
		log.Warn("build segments sidecar failed", "error", err)
		tracker.Event("warning", "segments", "build segments sidecar failed", map[string]interface{}{"error": err.Error()})
		segmentsPath = ""
	} else if err := segments.WriteSidecar(segmentsPath, sidecar); err != nil {
		log.Warn("write segments sidecar failed", "error", err)
		tracker.Event("warning", "segments", "write segments sidecar failed", map[string]interface{}{"error": err.Error()})
		segmentsPath = ""
	} else {
		tracker.Event("info", "segments", "segments sidecar written", map[string]interface{}{
			"segments_path": segmentsPath, "segments_count": len(sidecar.Segments), "version": sidecar.Version,
		})
	}

	// Register in library.db.
	item := delivery.BuildLibraryItem(store.LibraryItem{
		ItemID: itemID, MediaType: string(parsed.Type), Title: match.Title,
		MediaPath: destPath, NfoPath: nfoPath, SegmentsPath: segmentsPath,
	}, selectedProfile.Name, destPath, verifiedProbe, verifiedSize)

	if err := p.library.Upsert(item); err != nil {
		log.Error("library upsert failed", "error", err)
		tracker.Event("error", "library_upsert", "library upsert failed", map[string]interface{}{"error": err.Error()})
		return fmt.Errorf("library upsert: %w", err)
	}
	if info, statErr := os.Stat(destPath); statErr == nil {
		state := buildHealthyScanState(destPath, info, item, verifiedProbe, len(detectedSegments))
		if err := p.library.UpsertScanState(state); err != nil {
			log.Warn("failed to update scan state", "path", destPath, "error", err)
		}
	}
	tracker.SetOutput(itemID, destPath)
	tracker.Event("info", "library_upsert", "library item upserted", map[string]interface{}{
		"item_id": itemID, "media_type": parsed.Type, "title": match.Title,
		"destination": destPath, "segments_path": segmentsPath,
	})

	_ = os.Chmod(destPath, os.FileMode(p.cfg.FileMode))
	if segmentsPath != "" {
		_ = os.Chmod(segmentsPath, os.FileMode(p.cfg.FileMode))
	}

	// Source cleanup.
	if !refreshingExisting && !p.cfg.KeepSource {
		p.cleanupSource(log, filePath, destDir)
		tracker.Event("info", "cleanup", "source cleanup completed", map[string]interface{}{"source_path": filePath})
	}

	if stagingDir != "" {
		_ = os.Remove(stagingDir)
	}

	log.Info("processing completed", "item_id", itemID, "destination", destPath, "tmdb_title", match.Title)
	tracker.Event("info", "completed", "processing completed", map[string]interface{}{
		"item_id": itemID, "destination": destPath, "tmdb_title": match.Title, "segments_path": segmentsPath,
	})
	return nil
}

func (p *Processor) computeDestination(parsed parser.ParsedMedia, match *metadata.TmdbMatch, container string) (destDir, destPath, nfoPath string) {
	sanitizedTitle := parser.SanitizeComponent(match.Title)
	ext := "." + strings.TrimPrefix(strings.ToLower(container), ".")
	if ext == "" {
		ext = ".mp4"
	}

	switch parsed.Type {
	case parser.MediaTypeTV, parser.MediaTypeAnime:
		if match.Year > 0 {
			destDir = filepath.Join(p.cfg.SeriesRoot, fmt.Sprintf("%s (%d)", sanitizedTitle, match.Year))
		} else {
			destDir = filepath.Join(p.cfg.SeriesRoot, sanitizedTitle)
		}
		if parsed.Season > 0 {
			seasonDir := fmt.Sprintf("Season %02d", parsed.Season)
			destDir = filepath.Join(destDir, seasonDir)
		}
		var baseName string
		if parsed.Season > 0 && parsed.Episode > 0 {
			baseName = fmt.Sprintf("%s S%02dE%02d", sanitizedTitle, parsed.Season, parsed.Episode)
		} else if parsed.Episode > 0 {
			baseName = fmt.Sprintf("%s E%03d", sanitizedTitle, parsed.Episode)
		} else {
			baseName = sanitizedTitle
		}
		destPath = filepath.Join(destDir, baseName+ext)
		nfoPath = filepath.Join(destDir, baseName+".nfo")

	default:
		if match.Year > 0 {
			destDir = filepath.Join(p.cfg.MoviesRoot, fmt.Sprintf("%s (%d)", sanitizedTitle, match.Year))
		} else {
			destDir = filepath.Join(p.cfg.MoviesRoot, sanitizedTitle)
		}
		baseName := filepath.Base(destDir)
		destPath = filepath.Join(destDir, baseName+ext)
		nfoPath = filepath.Join(destDir, "movie.nfo")
	}

	return destDir, destPath, nfoPath
}

// titlesMatch checks if two titles refer to the same movie, handling PT-BR vs EN differences.
func preferredDisplayTitle(existing *store.LibraryItem, match *metadata.TmdbMatch) string {
	if match == nil {
		return ""
	}
	if existing == nil {
		return match.Title
	}
	existingTitle := strings.TrimSpace(existing.Title)
	if existingTitle == "" {
		return match.Title
	}
	lower := strings.ToLower(existingTitle)
	if strings.Contains(lower, " podcast") || strings.Contains(lower, " os cavaleiros do zod") || strings.Contains(lower, " breaking bad breaking bad") {
		return match.Title
	}
	return existingTitle
}

func maxFloat64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func titlesMatch(aiTitle, tmdbTitle string) bool {
	if aiTitle == "" || tmdbTitle == "" {
		return false
	}
	a := strings.ToLower(strings.TrimSpace(aiTitle))
	b := strings.ToLower(strings.TrimSpace(tmdbTitle))
	if a == b {
		return true
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		return true
	}
	aWords := strings.Fields(a)
	bWords := strings.Fields(b)
	stopWords := map[string]bool{"o": true, "a": true, "os": true, "as": true, "um": true, "uma": true, "de": true, "do": true, "da": true, "dos": true, "das": true, "e": true, "ou": true, "the": true, "an": true, "of": true, "in": true, "to": true, "for": true, "is": true}
	aKey := []string{}
	for _, w := range aWords {
		w = strings.Trim(w, ".,;:!?-()[]{}")
		if len(w) > 2 && !stopWords[w] {
			aKey = append(aKey, w)
		}
	}
	bKey := []string{}
	for _, w := range bWords {
		w = strings.Trim(w, ".,;:!?-()[]{}")
		if len(w) > 2 && !stopWords[w] {
			bKey = append(bKey, w)
		}
	}
	if len(aKey) == 0 || len(bKey) == 0 {
		return false
	}
	matches := 0
	for _, aw := range aKey {
		for _, bw := range bKey {
			if aw == bw {
				matches++
				break
			}
		}
	}
	minMatch := 2
	if len(aKey) < minMatch {
		minMatch = len(aKey)
	}
	if len(bKey) < minMatch {
		minMatch = len(bKey)
	}
	return matches >= minMatch
}

func (p *Processor) cleanupSource(log *slog.Logger, sourcePath, destDir string) {
	sourceDir := filepath.Dir(sourcePath)
	if sourceDir == destDir {
		return
	}

	if err := os.Remove(sourcePath); err != nil {
		log.Warn("failed to remove source", "error", err)
		return
	}
	log.Info("source removed", "path", sourcePath)

	// Extract clean base name from destDir for subtitle renaming.
	// destDir points at the published media directory for the item.
	cleanBaseName := filepath.Base(destDir)

	subtitleExts := map[string]bool{".srt": true, ".sub": true, ".ass": true, ".idx": true, ".ssa": true}
	junkExts := map[string]bool{".txt": true, ".url": true, ".nfo": true, ".jpg": true, ".jpeg": true, ".png": true, ".sfv": true, ".diz": true}

	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		full := filepath.Join(sourceDir, entry.Name())

		if subtitleExts[ext] {
			// Rename subtitle to match clean title: "X-Men: O Filme (2000).forced.srt"
			// Preserve tags like "forced", "pt-BR", etc. from the original name.
			origName := strings.TrimSuffix(entry.Name(), ext)
			tags := extractSubtitleTags(origName)
			newName := cleanBaseName
			if len(tags) > 0 {
				newName = cleanBaseName + "." + strings.Join(tags, ".")
			}
			dest := filepath.Join(destDir, newName+ext)
			if err := os.Rename(full, dest); err != nil {
				log.Warn("failed to move subtitle", "src", full, "dst", dest, "error", err)
			} else {
				_ = os.Chmod(dest, os.FileMode(p.cfg.FileMode))
				log.Info("subtitle moved and renamed", "src", entry.Name(), "dst", newName+ext)
			}
			continue
		}

		if junkExts[ext] {
			_ = os.Remove(full)
		}
	}

	_ = os.Remove(sourceDir)
}

// extractSubtitleTags extracts meaningful tags from a subtitle filename.
// E.g., "Movie.Name.2020.1080p.forced.pt-BR" → ["forced", "pt-BR"]
func buildHealthyScanState(path string, info os.FileInfo, item store.LibraryItem, probe *ffmpeg.ProbeResult, segmentCount int) store.ScanState {
	audioStreams := 0
	subtitleStreams := 0
	if probe != nil {
		audioStreams = len(probe.AudioStreams())
		subtitleStreams = len(probe.SubtitleStreams())
	}
	return store.ScanState{
		Path:            path,
		SizeBytes:       info.Size(),
		ModUnix:         info.ModTime().UTC().Unix(),
		LastScannedAt:   time.Now().UTC().Unix(),
		LastQueuedAt:    time.Now().UTC().Unix(),
		HealthStatus:    "healthy",
		CachedTitle:     item.Title,
		CachedMediaType: item.MediaType,
		AudioStreams:    audioStreams,
		SubtitleStreams: subtitleStreams,
		SegmentCount:    segmentCount,
		IssueFlags:      "",
	}
}

func extractSubtitleTags(name string) []string {
	knownTags := map[string]bool{
		"forced": true, "default": true, "sdh": true,
		"pt-br": true, "ptbr": true, "pob": true,
		"pt": true, "por": true,
		"en": true, "eng": true,
		"es": true, "spa": true,
		"fr": true, "fra": true,
		"ja": true, "jpn": true,
		"it": true, "ita": true,
		"de": true, "ger": true,
	}

	parts := strings.Split(name, ".")
	tags := make([]string, 0, len(parts))
	for _, part := range parts {
		lower := strings.ToLower(strings.TrimSpace(part))
		if knownTags[lower] {
			// Normalize pt-br variants
			if lower == "ptbr" || lower == "pob" {
				lower = "pt-BR"
			}
			tags = append(tags, lower)
		}
	}
	return tags
}

func cleanupFile(path string) {
	_ = os.Remove(path)
	parent := filepath.Dir(path)
	if parent != "" && parent != "." && parent != string(filepath.Separator) {
		_ = os.Remove(parent)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = out.ReadFrom(in)
	return err
}

func (p *Processor) probeSource(ctx context.Context, filePath string, log *slog.Logger, tracker *ingestionTracker) (*ffmpeg.ProbeResult, bool, error) {
	probe, err := p.ffmpeg.Probe(ctx, filePath)
	if err == nil {
		return probe, false, nil
	}
	if _, statErr := os.Stat(filePath); errors.Is(statErr, os.ErrNotExist) {
		tracker.Event("warning", "source_missing", "source file disappeared before probe completed", map[string]interface{}{"path": filePath})
		log.Warn("source file disappeared before probe completed, skipping")
		return nil, true, nil
	}
	log.Warn("ffprobe failed, retrying once", "error", err)
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-time.After(10 * time.Second):
	}
	probe, retryErr := p.ffmpeg.Probe(ctx, filePath)
	if retryErr == nil {
		return probe, false, nil
	}
	return nil, false, retryErr
}

func (p *Processor) verifyPublishedAsset(
	ctx context.Context,
	log *slog.Logger,
	tracker *ingestionTracker,
	sourcePath,
	stagedPath string,
	selectedProfile delivery.SelectedProfile,
) (*ffmpeg.ProbeResult, int64, error) {
	if !p.cfg.Delivery.VerifyPublishedAssets {
		info, err := os.Stat(stagedPath)
		if err != nil {
			return nil, 0, fmt.Errorf("stat staged delivery asset: %w", err)
		}
		probe, err := p.ffmpeg.Probe(ctx, stagedPath)
		if err != nil {
			return nil, 0, fmt.Errorf("verify delivery asset probe: %w", err)
		}
		return probe, info.Size(), nil
	}

	probe, err := p.ffmpeg.Probe(ctx, stagedPath)
	if err != nil {
		tracker.Event("error", "delivery_verify", "failed to probe staged delivery asset", map[string]interface{}{
			"profile": selectedProfile.Name, "path": stagedPath, "error": err.Error(),
		})
		return nil, 0, fmt.Errorf("verify delivery asset probe: %w", err)
	}

	assessment := ffmpeg.AssessCompatibility(stagedPath, probe, delivery.Target(selectedProfile))
	if assessment.RequiresMigration() {
		tracker.Event("error", "delivery_verify", "staged delivery asset failed compatibility verification", map[string]interface{}{
			"profile": selectedProfile.Name, "path": stagedPath,
			"needs_container":       assessment.NeedsContainerMigration,
			"needs_video_transcode": assessment.NeedsVideoTranscode,
			"needs_audio_transcode": assessment.NeedsAudioTranscode,
			"reasons":               assessment.Reasons,
		})
		return nil, 0, fmt.Errorf("verify delivery asset: staged output still incompatible for profile %s (%s)", selectedProfile.Name, strings.Join(assessment.Reasons, ", "))
	}

	sourceInfo, err := os.Stat(sourcePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, fmt.Errorf("stat source delivery asset: %w", err)
	}

	stagedInfo, err := os.Stat(stagedPath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat staged delivery asset: %w", err)
	}

	inputBytes := int64(0)
	if sourceInfo != nil {
		inputBytes = sourceInfo.Size()
		if err := delivery.ValidateFootprint(sourceInfo.Size(), stagedInfo.Size(), selectedProfile.Settings.MaxSizeGrowthPct); err != nil {
			tracker.Event("error", "delivery_verify", "staged delivery asset exceeded footprint budget", map[string]interface{}{
				"profile": selectedProfile.Name, "path": stagedPath,
				"input_bytes": sourceInfo.Size(), "output_bytes": stagedInfo.Size(),
				"max_growth_pct": selectedProfile.Settings.MaxSizeGrowthPct, "verification_reason": err.Error(),
			})
			return nil, 0, err
		}
	} else {
		log.Warn("source file disappeared after transcode; skipping footprint validation", "path", sourcePath)
		tracker.Event("warning", "delivery_verify_source_missing", "source file disappeared after transcode; skipping footprint validation", map[string]interface{}{"path": sourcePath})
	}

	log.Info("delivery asset verified",
		"profile", selectedProfile.Name, "path", stagedPath,
		"duration_seconds", probe.DurationSeconds,
		"input_bytes", inputBytes, "output_bytes", stagedInfo.Size(),
	)
	tracker.Event("info", "delivery_verify", "staged delivery asset verified", map[string]interface{}{
		"profile": selectedProfile.Name, "path": stagedPath,
		"duration_seconds": probe.DurationSeconds, "streams": len(probe.Streams),
		"input_bytes": inputBytes, "output_bytes": stagedInfo.Size(),
	})
	return probe, stagedInfo.Size(), nil
}
