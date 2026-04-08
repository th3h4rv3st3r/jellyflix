package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
	"github.com/jellyflix/jellyflix-ingestion/internal/gemini"
	"github.com/jellyflix/jellyflix-ingestion/internal/groq"
	"github.com/jellyflix/jellyflix-ingestion/internal/metadata"
	"github.com/jellyflix/jellyflix-ingestion/internal/migration"
	"github.com/jellyflix/jellyflix-ingestion/internal/openrouter"
	"github.com/jellyflix/jellyflix-ingestion/internal/overrides"
	"github.com/jellyflix/jellyflix-ingestion/internal/processor"
	"github.com/jellyflix/jellyflix-ingestion/internal/store"
	"github.com/jellyflix/jellyflix-ingestion/internal/watcher"
	"github.com/jellyflix/jellyflix-ingestion/internal/worker"
)

func main() {
	configPath := flag.String("config", "config.yaml", "Path to configuration file")
	mode := flag.String("mode", "watch", "Execution mode: watch or migrate")
	apply := flag.Bool("apply", false, "Apply changes in migrate mode")
	limit := flag.Int("limit", 0, "Maximum number of files to process in migrate mode (0 = all)")
	filter := flag.String("filter", "", "Case-insensitive substring filter for migrate mode")
	flag.Parse()

	// Set up structured JSON logger.
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	logger.Info("jellyflix-ingestion starting", "config", *configPath, "mode", *mode)

	// Load configuration.
	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// Context with signal-based cancellation for graceful shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cleanupStartupStaging(logger, cfg.MoviesRoot)
	cleanupStartupStaging(logger, cfg.SeriesRoot)

	// Initialize library database.
	library, err := store.OpenLibrary(cfg.LibraryDB)
	if err != nil {
		logger.Error("failed to open library db", "error", err)
		os.Exit(1)
	}
	defer library.Close()

	count, _ := library.Count()
	logger.Info("library database opened", "path", cfg.LibraryDB, "items", count)

	logger.Info("startup prune_missing full scan disabled; relying on watcher deletes and periodic refresh")

	// Initialize FFmpeg runner.
	ff := ffmpeg.NewRunner(
		cfg.FFmpeg.ProbeTimeoutSeconds,
		cfg.FFmpeg.RemuxTimeoutSeconds,
		logger.With("component", "ffmpeg"),
	)

	switch *mode {
	case "migrate":
		svc := migration.New(cfg, ff, library, logger.With("component", "migration"))
		defer svc.Close()
		summary, err := svc.Run(ctx, migration.Options{
			Apply:  *apply,
			Limit:  *limit,
			Filter: *filter,
		})
		if err != nil {
			logger.Error("compatibility migration failed", "error", err)
			os.Exit(1)
		}

		logger.Info("compatibility migration completed",
			"apply", *apply,
			"filter", *filter,
			"limit", *limit,
			"scanned", summary.Scanned,
			"compatible", summary.Compatible,
			"needs_migration", summary.NeedsMigration,
			"migrated", summary.Migrated,
			"indexed", summary.Indexed,
			"previewed", summary.Previewed,
			"failed", summary.Failed,
			"dropped_subtitle_streams", summary.DroppedSubtitle,
		)
		return
	case "watch":
	default:
		logger.Error("unsupported mode", "mode", *mode)
		os.Exit(1)
	}

	// Initialize TMDB HTTP cache.
	cache, err := metadata.OpenCache(cfg.CacheDB)
	if err != nil {
		logger.Error("failed to open tmdb cache", "error", err)
		os.Exit(1)
	}
	defer cache.Close()
	logger.Info("tmdb cache opened", "path", cfg.CacheDB)

	if !cfg.HasTmdbCredentials() {
		logger.Warn("tmdb disabled (TMDB_API_TOKEN/TMDB_API_KEY not set); ingestion will run in degraded mode until credentials are provided")
	}

	// Initialize TMDB client with cache.
	tmdb := metadata.NewClient(
		cfg.TmdbAPIToken,
		cfg.TmdbAPIKey,
		cache,
		logger.With("component", "tmdb"),
	)

	// Initialize OpenRouter client (nil-safe if no API key).
	var ai *openrouter.Client
	if cfg.OpenRouterAPIKey != "" {
		ai = openrouter.New(
			cfg.OpenRouterAPIKey,
			cfg.OpenRouter.Model,
			cfg.OpenRouter.FallbackModel,
			cfg.OpenRouter.TimeoutSeconds,
			cfg.OpenRouter.MaxRetries,
			logger.With("component", "openrouter"),
		)
		logger.Info("openrouter enabled", "model", cfg.OpenRouter.Model, "fallback", cfg.OpenRouter.FallbackModel)
	} else {
		logger.Warn("openrouter disabled (OPENROUTER_API_KEY not set)")
	}

	// Initialize Groq client (fast inference, free tier, 30 RPM).
	var grq *groq.Client
	if cfg.GroqAPIKey != "" {
		grq = groq.New(
			cfg.GroqAPIKey,
			cfg.Groq.Models,
			cfg.Groq.TimeoutSeconds,
			cfg.Groq.MaxRetries,
			logger.With("component", "groq"),
		)
		logger.Info("groq enabled", "models", cfg.Groq.Models)
	} else {
		logger.Warn("groq disabled (GROQ_API_KEY not set)")
	}

	// Initialize Gemini client (Google Gemini 2.5 Flash, free tier).
	var gem *gemini.Client
	if cfg.GeminiAPIKey != "" {
		gem = gemini.New(
			cfg.GeminiAPIKey,
			cfg.Gemini.TimeoutSeconds,
			cfg.Gemini.MaxRetries,
			logger.With("component", "gemini"),
		)
		logger.Info("gemini enabled", "model", "gemini-2.5-flash")
	} else {
		logger.Warn("gemini disabled (GEMINI_API_KEY not set)")
	}

	// AI-first parsing: use AI as primary parser, regex as fallback.
	cfg.AIFirstParsing = os.Getenv("AI_FIRST_PARSING") == "true" || os.Getenv("AI_FIRST_PARSING") == "1"
	if cfg.AIFirstParsing && ai != nil {
		logger.Info("AI-first parsing enabled — AI will parse filenames before regex")
	}

	// Initialize override resolver.
	ovr := overrides.NewResolver(cfg.OverridesPath)
	if ovr.HasRules() {
		logger.Info("overrides loaded", "path", cfg.OverridesPath)
	}

	// Initialize processor.
	proc := processor.New(cfg, ff, tmdb, ai, grq, gem, library, ovr, logger.With("component", "processor"))

	for _, dir := range cfg.InputDirs {
		if err := os.MkdirAll(dir, os.FileMode(cfg.DirMode)); err != nil {
			logger.Error("failed to prepare input directory", "dir", dir, "error", err)
			os.Exit(1)
		}
	}

	// Initialize file watcher with size-based stabilization.
	w := watcher.New(
		cfg.InputDirs,
		cfg.Watcher.StabilizeSeconds,
		cfg.Watcher.PollIntervalSeconds,
		logger.With("component", "watcher"),
	)

	// Also watch the final Movies/Series roots so that files moved or renamed
	// after ingestion are tracked and orphaned items are detected.
	finalDirs := make([]string, 0, 2)
	if cfg.MoviesRoot != "" {
		finalDirs = append(finalDirs, cfg.MoviesRoot)
	}
	if cfg.SeriesRoot != "" {
		finalDirs = append(finalDirs, cfg.SeriesRoot)
	}
	if len(finalDirs) > 0 {
		w.AddObservedDirs(finalDirs)
		logger.Info("watching final media roots for delete/rename only", "dirs", finalDirs)
	}

	// Start watcher in background.
	go func() {
		if err := w.Run(ctx); err != nil && ctx.Err() == nil {
			logger.Error("watcher exited with error", "error", err)
		}
	}()

	// Wrap watcher output to mark files as processing (prevents re-enqueue).
	heavyJobs := make(chan worker.Job, 8)
	movieJobs := make(chan worker.Job, 24)
	seriesJobs := make(chan worker.Job, 96)
	go func() {
		for event := range w.Events() {
			switch event.Kind {
			case watcher.FileEventProcess:
				info, statErr := os.Stat(event.Path)
				if statErr != nil {
					logger.Warn("failed to stat incoming file before queueing", "path", event.Path, "error", statErr)
					continue
				}
				job := classifyJob(event.Path, info.Size(), logger.With("component", "scheduler"))
				if enqueueJob(ctx, logger.With("component", "scheduler"), routeJob(job, heavyJobs, movieJobs, seriesJobs), job, 5*time.Second) {
					w.MarkProcessing(event.Path)
				} else {
					logger.Warn("dropping incoming event due to saturated queue", "path", event.Path, "queue", job.Queue)
				}
			case watcher.FileEventDelete:
				if err := library.DeleteByMediaPath(event.Path); err != nil {
					logger.Warn("failed to remove deleted media from library", "path", event.Path, "error", err)
				} else {
					logger.Info("removed deleted media from library", "path", event.Path)
				}
			}
		}
		close(heavyJobs)
		close(movieJobs)
		close(seriesJobs)
	}()

	if cfg.Refresh.Enabled {
		go runPeriodicRefresh(ctx, cfg, ff, proc, library, w, logger.With("component", "refresh_scheduler"), heavyJobs, movieJobs, seriesJobs)
	}
	go runFailedJobRetries(ctx, library, w, logger.With("component", "failed_retry"), heavyJobs, movieJobs, seriesJobs)

	heavyWorkers, movieWorkers, seriesWorkers := splitWorkers(cfg.MaxWorkers)
	processJob := func(ctx context.Context, job worker.Job) error {
		jobCtx := ctx
		if job.Refresh {
			jobCtx = processor.WithForceRefresh(ctx)
		}
		return proc.Process(jobCtx, job.Path)
	}
	heavyPool := worker.New(heavyWorkers, processJob, logger.With("component", "heavy_worker"))
	moviePool := worker.New(movieWorkers, processJob, logger.With("component", "movie_worker"))
	seriesPool := worker.New(seriesWorkers, processJob, logger.With("component", "series_worker"))
	results := mergeResults(ctx,
		heavyPool.Run(ctx, heavyJobs),
		moviePool.Run(ctx, movieJobs),
		seriesPool.Run(ctx, seriesJobs),
	)

	logger.Info("jellyflix-ingestion ready",
		"workers", cfg.MaxWorkers,
		"heavy_workers", heavyWorkers,
		"movie_workers", movieWorkers,
		"series_workers", seriesWorkers,
		"input_dirs", cfg.InputDirs,
		"movies_root", cfg.MoviesRoot,
		"series_root", cfg.SeriesRoot,
		"keep_source", cfg.KeepSource,
		"normalize_streams", cfg.NormalizeStreams,
	)

	// Drain results until shutdown.
	succeeded := 0
	failed := 0
	for result := range results {
		w.MarkDone(result.Job.Path)
		if result.Error != nil {
			failed++
			retryCount := 1
			if result.Job.RetryCount > 0 {
				retryCount = result.Job.RetryCount + 1
			}
			nextRetryAt := time.Now().Add(time.Duration(minInt(retryCount, 6)*10) * time.Minute).Unix()
			if err := library.UpsertFailedJob(store.FailedJob{Path: result.Job.Path, Queue: result.Job.Queue, Refresh: result.Job.Refresh, RetryCount: retryCount, NextRetryAt: nextRetryAt, LastError: result.Error.Error()}); err != nil {
				logger.Warn("failed to persist failed job", "path", result.Job.Path, "error", err)
			}
			logger.Error("job failed",
				"path", result.Job.Path,
				"error", result.Error,
				"retry_count", retryCount,
				"succeeded", succeeded,
				"failed", failed,
			)
		} else {
			succeeded++
			_ = library.DeleteFailedJob(result.Job.Path)
			logger.Info("job succeeded",
				"path", result.Job.Path,
				"succeeded", succeeded,
				"failed", failed,
			)
		}
	}

	if ctx.Err() != nil {
		if err := library.InterruptRunningJobs("interrupted during shutdown"); err != nil {
			logger.Warn("failed to mark running jobs as interrupted", "error", err)
		}
	}
	logger.Info("jellyflix-ingestion shutdown",
		"total_succeeded", succeeded,
		"total_failed", failed,
	)
}

func classifyJob(path string, sizeBytes int64, logger *slog.Logger) worker.Job {
	lowerPath := strings.ToLower(path)
	lowerBase := strings.ToLower(filepath.Base(path))
	queue := "series"
	priority := 10
	if strings.Contains(lowerPath, "/filmes/") || strings.Contains(lowerPath, "\\filmes\\") {
		queue = "movies"
		priority = 100
	}
	if isHeavyTranscodeCandidate(path, sizeBytes, lowerBase, logger) {
		queue = "heavy"
		priority = 1000
	}
	return worker.Job{Path: path, Queue: queue, Priority: priority}
}

func routeJob(job worker.Job, heavyJobs chan worker.Job, movieJobs chan worker.Job, seriesJobs chan worker.Job) chan worker.Job {
	switch job.Queue {
	case "heavy":
		return heavyJobs
	case "movies":
		return movieJobs
	default:
		return seriesJobs
	}
}

func splitWorkers(total int) (int, int, int) {
	if total <= 1 {
		return 1, 0, 0
	}
	if total == 2 {
		return 1, 0, 1
	}
	heavyWorkers := 1
	movieWorkers := 1
	seriesWorkers := total - heavyWorkers - movieWorkers
	if seriesWorkers < 1 {
		seriesWorkers = 1
	}
	return heavyWorkers, movieWorkers, seriesWorkers
}

func isHeavyTranscodeCandidate(path string, sizeBytes int64, lowerBase string, logger *slog.Logger) bool {
	if strings.Contains(lowerBase, "hevc") || strings.Contains(lowerBase, "h265") || strings.Contains(lowerBase, "x265") || strings.Contains(lowerBase, "av1") {
		logger.Info("classified heavy transcode candidate", "path", path, "reason", "name_hint")
		return true
	}
	if sizeBytes >= 2_500_000_000 {
		logger.Info("classified heavy transcode candidate", "path", path, "reason", "large_file", "size_bytes", sizeBytes)
		return true
	}
	return false
}

var episodeTokenRe = regexp.MustCompile(`(?i)s\d{2}e\d{2,4}`)

func runPeriodicRefresh(ctx context.Context, cfg *config.Config, ff *ffmpeg.Runner, proc *processor.Processor, library *store.Library, w *watcher.Watcher, logger *slog.Logger, heavyJobs, movieJobs, seriesJobs chan worker.Job) {
	interval := time.Duration(cfg.Refresh.IntervalMinutes) * time.Minute
	if interval <= 0 {
		interval = 30 * time.Minute
	}

	// Run one refresh pass immediately after startup so the existing library can
	// self-heal without waiting for the first ticker interval.
	runRefreshPass(ctx, cfg, ff, proc, library, w, logger, heavyJobs, movieJobs, seriesJobs)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runRefreshPass(ctx, cfg, ff, proc, library, w, logger, heavyJobs, movieJobs, seriesJobs)
		}
	}
}

func runRefreshPass(ctx context.Context, cfg *config.Config, ff *ffmpeg.Runner, proc *processor.Processor, library *store.Library, w *watcher.Watcher, logger *slog.Logger, heavyJobs, movieJobs, seriesJobs chan worker.Job) {
	roots := []struct{ path, mediaType string }{}
	if cfg.Refresh.IncludeMovies && strings.TrimSpace(cfg.MoviesRoot) != "" {
		roots = append(roots, struct{ path, mediaType string }{cfg.MoviesRoot, "movie"})
	}
	if strings.TrimSpace(cfg.SeriesRoot) != "" {
		roots = append(roots, struct{ path, mediaType string }{cfg.SeriesRoot, "series"})
	}
	maxJobs := cfg.Refresh.MaxJobsPerRun
	queued := 0
	now := time.Now().UTC().Unix()
	cooldown := int64(cfg.Refresh.CooldownMinutes * 60)

	for _, root := range roots {
		_ = filepath.WalkDir(root.path, func(path string, d os.DirEntry, err error) error {
			if err != nil || queued >= maxJobs {
				return nil
			}
			if d.IsDir() {
				if shouldSkipRefreshDir(path, root.path) {
					return filepath.SkipDir
				}
				return nil
			}
			if shouldSkipRefreshFile(path, root.path) || !isVideoPath(path) {
				return nil
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			state, _ := library.GetScanState(path)
			item, _ := library.GetByMediaPath(path)
			suspicious := isSuspiciousLibraryItem(path, root.mediaType, item)
			changed := state != nil && (state.SizeBytes != info.Size() || state.ModUnix != info.ModTime().UTC().Unix())
			unhealthy := state != nil && strings.TrimSpace(state.HealthStatus) != "" && !strings.EqualFold(strings.TrimSpace(state.HealthStatus), "healthy")
			if state == nil && !suspicious {
				_ = library.UpsertScanState(store.ScanState{Path: path, SizeBytes: info.Size(), ModUnix: info.ModTime().UTC().Unix(), LastScannedAt: now, LastQueuedAt: 0, HealthStatus: "healthy", CachedTitle: safeItemTitle(item), CachedMediaType: safeItemMediaType(root.mediaType, item)})
				return nil
			}
			shouldRefresh := changed || suspicious || unhealthy
			if !shouldRefresh {
				lastQueued := int64(0)
				if state != nil {
					lastQueued = state.LastQueuedAt
				}
				_ = library.UpsertScanState(store.ScanState{Path: path, SizeBytes: info.Size(), ModUnix: info.ModTime().UTC().Unix(), LastScannedAt: now, LastQueuedAt: lastQueued, HealthStatus: state.HealthStatus, CachedTitle: state.CachedTitle, CachedMediaType: state.CachedMediaType, AudioStreams: state.AudioStreams, SubtitleStreams: state.SubtitleStreams, SegmentCount: state.SegmentCount, IssueFlags: state.IssueFlags})
				return nil
			}
			if state != nil && cooldown > 0 && state.LastQueuedAt > 0 && now-state.LastQueuedAt < cooldown {
				_ = library.UpsertScanState(store.ScanState{Path: path, SizeBytes: info.Size(), ModUnix: info.ModTime().UTC().Unix(), LastScannedAt: now, LastQueuedAt: state.LastQueuedAt, HealthStatus: state.HealthStatus, CachedTitle: state.CachedTitle, CachedMediaType: state.CachedMediaType, AudioStreams: state.AudioStreams, SubtitleStreams: state.SubtitleStreams, SegmentCount: state.SegmentCount, IssueFlags: state.IssueFlags})
				return nil
			}
			job := classifyJob(path, info.Size(), logger)
			job.Refresh = true
			if enqueueJob(ctx, logger, routeJob(job, heavyJobs, movieJobs, seriesJobs), job, 10*time.Second) {
				queued++
				w.MarkProcessing(path)
				logger.Info("queued periodic refresh job", "path", path, "queue", job.Queue, "priority", job.Priority)
				_ = library.UpsertScanState(store.ScanState{Path: path, SizeBytes: info.Size(), ModUnix: info.ModTime().UTC().Unix(), LastScannedAt: now, LastQueuedAt: now, HealthStatus: "queued", CachedTitle: safeItemTitle(item), CachedMediaType: safeItemMediaType(root.mediaType, item), IssueFlags: refreshIssueFlags(path, root.mediaType, item, state)})
			} else {
				logger.Warn("skipping refresh enqueue due to queue saturation", "path", path, "queue", job.Queue)
				_ = library.UpsertScanState(store.ScanState{Path: path, SizeBytes: info.Size(), ModUnix: info.ModTime().UTC().Unix(), LastScannedAt: now, LastQueuedAt: 0, HealthStatus: "deferred", CachedTitle: safeItemTitle(item), CachedMediaType: safeItemMediaType(root.mediaType, item), IssueFlags: refreshIssueFlags(path, root.mediaType, item, state)})
			}
			return nil
		})
	}
	if queued > 0 {
		logger.Info("periodic refresh pass queued jobs", "count", queued)
	}
}

func shouldSkipRefreshDir(path, root string) bool {
	clean := filepath.Clean(path)
	base := filepath.Base(clean)
	if base == ".jellyflix-ingestion-staging" || base == ".staging-remux" || strings.HasPrefix(base, ".") {
		return true
	}
	if filepath.Clean(root) == clean {
		return false
	}
	return false
}

func shouldSkipRefreshFile(path, root string) bool {
	clean := filepath.Clean(path)
	parts := strings.Split(filepath.ToSlash(clean), "/")
	for _, part := range parts {
		if part == ".jellyflix-ingestion-staging" || part == ".staging-remux" {
			return true
		}
	}
	return false
}

func safeItemTitle(item *store.LibraryItem) string {
	if item == nil {
		return ""
	}
	return item.Title
}

func safeItemMediaType(fallback string, item *store.LibraryItem) string {
	if item == nil || strings.TrimSpace(item.MediaType) == "" {
		return fallback
	}
	return item.MediaType
}

func refreshIssueFlags(path, mediaType string, item *store.LibraryItem, state *store.ScanState) string {
	issues := make([]string, 0, 4)
	if item == nil {
		issues = append(issues, "missing_item")
	}
	if isSuspiciousLibraryItem(path, mediaType, item) {
		issues = append(issues, "suspicious")
	}
	if state == nil {
		issues = append(issues, "untracked")
		return strings.Join(issues, ",")
	}
	if state.CachedTitle != safeItemTitle(item) {
		issues = append(issues, "title_changed")
	}
	if strings.TrimSpace(state.IssueFlags) != "" {
		issues = append(issues, state.IssueFlags)
	}
	return strings.Join(issues, ",")
}

func isVideoPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return watcher.VideoExtensions[ext]
}

func isSuspiciousLibraryItem(path, mediaType string, item *store.LibraryItem) bool {
	if item == nil {
		return true
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		return true
	}
	lowerTitle := strings.ToLower(title)
	if strings.Contains(lowerTitle, " os cavaleiros do zod") || strings.Contains(lowerTitle, " breaking bad breaking bad") || strings.Contains(lowerTitle, "podcast") {
		return true
	}
	if mediaType == "movie" {
		base := strings.ToLower(filepath.Base(path))
		if strings.Contains(base, "podcast") {
			return true
		}
		return false
	}
	if mediaType != "movie" {
		if !strings.Contains(path, string(filepath.Separator)+"Season ") {
			return true
		}
		if !episodeTokenRe.MatchString(strings.ToLower(filepath.Base(path))) {
			return true
		}
		if strings.TrimSpace(item.SegmentsPath) == "" {
			return true
		}
	}
	return false
}

func cleanupStartupStaging(logger *slog.Logger, root string) {
	root = strings.TrimSpace(root)
	if root == "" {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		base := filepath.Base(filepath.Clean(path))
		if base != ".jellyflix-ingestion-staging" && base != ".staging-remux" {
			return nil
		}
		logger.Info("cleaning stale staging directory", "path", path)
		if removeErr := os.RemoveAll(path); removeErr != nil {
			logger.Warn("failed to clean stale staging directory", "path", path, "error", removeErr)
		}
		return filepath.SkipDir
	})
}

func enqueueJob(ctx context.Context, logger *slog.Logger, target chan worker.Job, job worker.Job, wait time.Duration) bool {
	if wait <= 0 {
		wait = 5 * time.Second
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case target <- job:
		return true
	case <-ctx.Done():
		return false
	case <-timer.C:
		logger.Warn("queue saturated", "path", job.Path, "queue", job.Queue, "priority", job.Priority)
		return false
	}
}

func runFailedJobRetries(ctx context.Context, library *store.Library, w *watcher.Watcher, logger *slog.Logger, heavyJobs, movieJobs, seriesJobs chan worker.Job) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			jobs, err := library.ListDueFailedJobs(time.Now().Unix(), 20)
			if err != nil {
				logger.Warn("failed to load due failed jobs", "error", err)
				continue
			}
			for _, job := range jobs {
				queued := worker.Job{Path: job.Path, Queue: job.Queue, Priority: 500, Refresh: job.Refresh}
				if enqueueJob(ctx, logger, routeJob(queued, heavyJobs, movieJobs, seriesJobs), queued, 2*time.Second) {
					w.MarkProcessing(job.Path)
					logger.Info("requeued failed job", "path", job.Path, "queue", job.Queue, "retry_count", job.RetryCount)
				}
			}
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func mergeResults(ctx context.Context, channels ...<-chan worker.Result) <-chan worker.Result {
	out := make(chan worker.Result, 64)
	var wg sync.WaitGroup
	for _, ch := range channels {
		current := ch
		if current == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for result := range current {
				select {
				case out <- result:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}
