package migration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-ingestion/internal/config"
	"github.com/jellyflix/jellyflix-ingestion/internal/delivery"
	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
	"github.com/jellyflix/jellyflix-ingestion/internal/libraryid"
	"github.com/jellyflix/jellyflix-ingestion/internal/parser"
	"github.com/jellyflix/jellyflix-ingestion/internal/segments"
	"github.com/jellyflix/jellyflix-ingestion/internal/store"
)

var videoExtensions = map[string]struct{}{
	".avi":  {},
	".m2ts": {},
	".m4v":  {},
	".mkv":  {},
	".mov":  {},
	".mp4":  {},
	".ts":   {},
	".webm": {},
}

// Options configures the legacy compatibility migration run.
type Options struct {
	Apply  bool
	Filter string
	Limit  int
}

// Summary reports the batch outcome.
type Summary struct {
	Scanned         int
	Compatible      int
	NeedsMigration  int
	Migrated        int
	Indexed         int
	Previewed       int
	Failed          int
	DroppedSubtitle int
}

// Service migrates legacy library items to the direct-play profile.
type Service struct {
	cfg     *config.Config
	ffmpeg  *ffmpeg.Runner
	library *store.Library
	legacy  *legacyItemIDLookup
	logger  *slog.Logger
}

// New creates a migration service.
func New(cfg *config.Config, ff *ffmpeg.Runner, library *store.Library, logger *slog.Logger) *Service {
	legacyLookup, err := openLegacyItemIDLookup(cfg)
	if err != nil {
		logger.Warn("legacy migration id lookup disabled", "error", err)
	}

	return &Service{
		cfg:     cfg,
		ffmpeg:  ff,
		library: library,
		legacy:  legacyLookup,
		logger:  logger,
	}
}

// Close releases optional migration-only resources.
func (s *Service) Close() error {
	if s == nil || s.legacy == nil {
		return nil
	}
	return s.legacy.Close()
}

// Run scans the legacy library and optionally rewrites incompatible items.
func (s *Service) Run(ctx context.Context, options Options) (Summary, error) {
	files, err := s.scanFiles()
	if err != nil {
		return Summary{}, err
	}

	planned := s.planFiles(files, options)
	parallelism := s.migrationParallelism(len(planned))

	var summary Summary
	if parallelism <= 1 {
		summary, err = s.runSerial(ctx, planned, options)
	} else {
		summary, err = s.runParallel(ctx, planned, options, parallelism)
	}

	s.logger.Info("compatibility migration finished",
		"apply", options.Apply,
		"filter", options.Filter,
		"limit", options.Limit,
		"parallelism", parallelism,
		"scanned", summary.Scanned,
		"compatible", summary.Compatible,
		"needs_migration", summary.NeedsMigration,
		"migrated", summary.Migrated,
		"indexed", summary.Indexed,
		"previewed", summary.Previewed,
		"failed", summary.Failed,
		"dropped_subtitle_streams", summary.DroppedSubtitle,
	)

	return summary, err
}

type fileOutcome struct {
	compatible             bool
	needsMigration         bool
	migrated               bool
	indexed                bool
	previewed              bool
	droppedSubtitleStreams int
}

type processResult struct {
	path    string
	outcome fileOutcome
	err     error
}

func (s *Service) runSerial(ctx context.Context, planned []string, options Options) (Summary, error) {
	summary := Summary{}

	for _, path := range planned {
		if ctx.Err() != nil {
			return summary, ctx.Err()
		}

		summary.Scanned++
		outcome, err := s.processFile(ctx, path, options)
		s.applyProcessResult(&summary, processResult{path: path, outcome: outcome, err: err})
	}

	return summary, nil
}

func (s *Service) runParallel(ctx context.Context, planned []string, options Options, parallelism int) (Summary, error) {
	summary := Summary{}
	if len(planned) == 0 {
		return summary, nil
	}

	jobs := make(chan string)
	results := make(chan processResult, len(planned))

	var wg sync.WaitGroup
	for workerID := 0; workerID < parallelism; workerID++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			log := s.logger.With("migration_worker_id", id)
			for {
				select {
				case <-ctx.Done():
					log.Info("migration worker stopping", "reason", "context_cancelled")
					return
				case path, ok := <-jobs:
					if !ok {
						return
					}
					outcome, err := s.processFile(ctx, path, options)
					results <- processResult{path: path, outcome: outcome, err: err}
				}
			}
		}(workerID + 1)
	}

	dispatched := 0
dispatchLoop:
	for _, path := range planned {
		select {
		case <-ctx.Done():
			break dispatchLoop
		case jobs <- path:
			dispatched++
			summary.Scanned++
		}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(results)
	}()

	for result := range results {
		s.applyProcessResult(&summary, result)
	}

	if ctx.Err() != nil {
		return summary, ctx.Err()
	}
	if dispatched != summary.Scanned {
		s.logger.Warn("migration dispatch count drift detected", "scanned", summary.Scanned, "dispatched", dispatched)
	}
	return summary, nil
}

func (s *Service) applyProcessResult(summary *Summary, result processResult) {
	summary.DroppedSubtitle += result.outcome.droppedSubtitleStreams
	if result.outcome.compatible {
		summary.Compatible++
	}
	if result.outcome.needsMigration {
		summary.NeedsMigration++
	}
	if result.outcome.indexed {
		summary.Indexed++
	}
	if result.outcome.previewed {
		summary.Previewed++
	}
	if result.outcome.migrated {
		summary.Migrated++
	}
	if result.err != nil {
		summary.Failed++
		s.logger.Error("compatibility migration failed", "path", result.path, "error", result.err)
	}
}

func (s *Service) planFiles(files []string, options Options) []string {
	filter := strings.ToLower(strings.TrimSpace(options.Filter))
	planned := make([]string, 0, len(files))

	for _, path := range files {
		if filter != "" && !strings.Contains(strings.ToLower(path), filter) {
			continue
		}
		planned = append(planned, path)
		if options.Limit > 0 && len(planned) >= options.Limit {
			break
		}
	}

	return planned
}

func (s *Service) migrationParallelism(total int) int {
	if total <= 1 {
		return total
	}

	parallelism := s.cfg.Migration.MaxParallelJobs
	if parallelism < 1 {
		parallelism = 1
	}
	if parallelism > total {
		return total
	}
	return parallelism
}

func (s *Service) processFile(ctx context.Context, mediaPath string, options Options) (fileOutcome, error) {
	log := s.logger.With("path", mediaPath)
	tracker := startMigrationTracker(s.library, log, mediaPath)
	status := "running"
	failureReason := ""

	defer func() {
		if status == "running" {
			status = "completed"
		}
		tracker.Finish(status, failureReason)
	}()

	mediaType := s.resolveDeliveryMediaType(mediaPath, s.mediaTypeForPath(mediaPath))
	title := s.deriveTitle(mediaPath, mediaType)
	tracker.SetParsed(title, mediaType)
	tracker.Event("info", "migration_scan", "legacy item queued for compatibility scan", map[string]interface{}{
		"media_type": mediaType,
		"title":      title,
	})

	probe, err := s.ffmpeg.Probe(ctx, mediaPath)
	if err != nil {
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_probe", "ffprobe failed during compatibility migration", map[string]interface{}{
			"error": err.Error(),
		})
		return fileOutcome{}, fmt.Errorf("probe %s: %w", mediaPath, err)
	}

	selectedProfile := delivery.SelectMigrationProfile(s.cfg, mediaType, probe)
	target := delivery.Target(selectedProfile)
	assessment := ffmpeg.AssessCompatibility(mediaPath, probe, target)
	outcome := fileOutcome{
		compatible:             assessment.Compatible,
		needsMigration:         assessment.RequiresMigration(),
		droppedSubtitleStreams: assessment.DroppedSubtitleStreams,
	}

	tracker.Event("info", "migration_probe", "compatibility profile assessed", map[string]interface{}{
		"profile":                   selectedProfile.Name,
		"duration_seconds":          probe.DurationSeconds,
		"streams":                   len(probe.Streams),
		"compatible":                assessment.Compatible,
		"needs_container_migration": assessment.NeedsContainerMigration,
		"needs_video_transcode":     assessment.NeedsVideoTranscode,
		"needs_audio_transcode":     assessment.NeedsAudioTranscode,
		"dropped_subtitle_streams":  assessment.DroppedSubtitleStreams,
		"reasons":                   assessment.Reasons,
	})

	legacySegmentsPath := segments.SidecarPath(mediaPath)
	legacySidecar, hasSidecar, err := loadSidecar(legacySegmentsPath)
	if err != nil {
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_sidecar", "failed to read existing segments sidecar", map[string]interface{}{
			"segments_path": legacySegmentsPath,
			"error":         err.Error(),
		})
		return outcome, err
	}

	existingItem, err := s.library.GetByMediaPath(mediaPath)
	if err != nil {
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_index_lookup", "failed to read existing library item", map[string]interface{}{
			"error": err.Error(),
		})
		return outcome, err
	}

	outputPath := s.outputPath(mediaPath, target.Container)
	itemID, err := s.resolveItemID(ctx, mediaPath, outputPath, existingItem, legacySidecar, hasSidecar)
	if err != nil {
		status = "failed"
		failureReason = err.Error()
		return outcome, err
	}
	title = s.resolvePersistedTitle(existingItem, title)
	nfoPath := s.detectNFOPath(mediaPath, mediaType)

	if !assessment.RequiresMigration() {
		if !options.Apply {
			status = "preview"
			outcome.previewed = true
			tracker.SetOutput(itemID, mediaPath)
			tracker.Event("info", "migration_preview", "item already satisfies compatibility target", map[string]interface{}{
				"item_id":       itemID,
				"media_path":    mediaPath,
				"segments_path": legacySegmentsPath,
			})
			return outcome, nil
		}

		segmentsPath, err := s.writeRefreshedSidecar(itemID, mediaPath, legacySegmentsPath, legacySidecar.Segments)
		if err != nil {
			status = "failed"
			failureReason = err.Error()
			tracker.Event("error", "migration_sidecar", "failed to refresh sidecar for compatible item", map[string]interface{}{
				"error": err.Error(),
			})
			return outcome, err
		}

		sizeBytes := int64(0)
		if info, statErr := os.Stat(mediaPath); statErr == nil {
			sizeBytes = info.Size()
		}

		if err := s.upsertPublishedLibraryItem(itemID, mediaType, title, mediaPath, nfoPath, segmentsPath, selectedProfile.Name, probe, sizeBytes); err != nil {
			status = "failed"
			failureReason = err.Error()
			tracker.Event("error", "migration_index", "failed to upsert compatible library item", map[string]interface{}{
				"error": err.Error(),
			})
			return outcome, err
		}

		outcome.indexed = true
		tracker.SetOutput(itemID, mediaPath)
		tracker.Event("info", "migration_index", "compatible item indexed", map[string]interface{}{
			"item_id":       itemID,
			"media_path":    mediaPath,
			"segments_path": segmentsPath,
		})
		return outcome, nil
	}

	if !options.Apply {
		status = "preview"
		outcome.previewed = true
		tracker.Event("info", "migration_preview", "legacy item requires compatibility migration", map[string]interface{}{
			"item_id":                  itemID,
			"media_path":               mediaPath,
			"output_path":              outputPath,
			"reasons":                  assessment.Reasons,
			"dropped_subtitle_streams": assessment.DroppedSubtitleStreams,
		})
		return outcome, nil
	}

	if existingOutput, err := s.library.GetByMediaPath(outputPath); err == nil && existingOutput != nil && existingOutput.ItemID != itemID {
		status = "failed"
		failureReason = "library item already registered for target path"
		return outcome, fmt.Errorf("target path already indexed by another item: %s", outputPath)
	}

	if outputPath != mediaPath {
		if _, err := os.Stat(outputPath); err == nil {
			status = "failed"
			failureReason = "target output already exists"
			return outcome, fmt.Errorf("target output already exists: %s", outputPath)
		} else if !os.IsNotExist(err) {
			status = "failed"
			failureReason = err.Error()
			return outcome, fmt.Errorf("stat target output %s: %w", outputPath, err)
		}
	}

	stagedPath := s.stagePath(outputPath)
	transcodeOptions := delivery.MigrationOptions(s.cfg, selectedProfile, title)

	tracker.Event("info", "migration_convert", "starting compatibility rewrite", map[string]interface{}{
		"profile":                  selectedProfile.Name,
		"input_path":               mediaPath,
		"output_path":              outputPath,
		"staged_path":              stagedPath,
		"reasons":                  assessment.Reasons,
		"dropped_subtitle_streams": assessment.DroppedSubtitleStreams,
	})

	if err := s.ffmpeg.ConvertToCompatibility(ctx, mediaPath, stagedPath, probe, transcodeOptions); err != nil {
		_ = os.Remove(stagedPath)
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_convert", "compatibility rewrite failed", map[string]interface{}{
			"error": err.Error(),
		})
		return outcome, err
	}

	if err := os.Chmod(stagedPath, os.FileMode(s.cfg.FileMode)); err != nil {
		log.Warn("failed to chmod staged compatibility file", "error", err)
	}

	verifiedProbe, verifiedSize, err := s.verifyMigratedAsset(ctx, tracker, mediaPath, stagedPath, selectedProfile)
	if err != nil {
		_ = os.Remove(stagedPath)
		status = "failed"
		failureReason = err.Error()
		return outcome, err
	}

	if outputPath == mediaPath {
		if err := s.archiveOrRemoveOriginal(mediaPath); err != nil {
			_ = os.Remove(stagedPath)
			status = "failed"
			failureReason = err.Error()
			return outcome, err
		}
	}

	if err := os.Rename(stagedPath, outputPath); err != nil {
		_ = os.Remove(stagedPath)
		status = "failed"
		failureReason = err.Error()
		return outcome, fmt.Errorf("promote migrated output %s: %w", outputPath, err)
	}

	if outputPath != mediaPath {
		if err := s.archiveOrRemoveOriginal(mediaPath); err != nil {
			status = "failed"
			failureReason = err.Error()
			return outcome, err
		}
	}

	segmentsPath, err := s.writeRefreshedSidecar(itemID, outputPath, segments.SidecarPath(outputPath), legacySidecar.Segments)
	if err != nil {
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_sidecar", "failed to write migrated sidecar", map[string]interface{}{
			"error": err.Error(),
		})
		return outcome, err
	}

	if legacySegmentsPath != segmentsPath {
		if err := s.archiveOrRemoveSidecar(legacySegmentsPath); err != nil {
			status = "failed"
			failureReason = err.Error()
			return outcome, err
		}
	}

	if err := s.upsertPublishedLibraryItem(itemID, mediaType, title, outputPath, nfoPath, segmentsPath, selectedProfile.Name, verifiedProbe, verifiedSize); err != nil {
		status = "failed"
		failureReason = err.Error()
		tracker.Event("error", "migration_index", "failed to upsert migrated library item", map[string]interface{}{
			"error": err.Error(),
		})
		return outcome, err
	}

	outcome.migrated = true
	outcome.indexed = true
	tracker.SetOutput(itemID, outputPath)
	tracker.Event("info", "migration_complete", "legacy item migrated to compatibility profile", map[string]interface{}{
		"item_id":       itemID,
		"media_path":    outputPath,
		"segments_path": segmentsPath,
		"reasons":       assessment.Reasons,
	})
	return outcome, nil
}

func (s *Service) scanFiles() ([]string, error) {
	candidates := make([]string, 0, 512)

	for _, root := range s.cfg.Migration.ScanRoots {
		root = filepath.Clean(root)
		if root == "" {
			continue
		}

		if _, err := os.Stat(root); err != nil {
			if os.IsNotExist(err) {
				s.logger.Warn("migration scan root does not exist", "root", root)
				continue
			}
			return nil, fmt.Errorf("stat migration root %s: %w", root, err)
		}

		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				base := filepath.Base(path)
				if strings.HasPrefix(base, ".") && path != root {
					return filepath.SkipDir
				}
				if s.shouldSkipDir(path) {
					return filepath.SkipDir
				}
				return nil
			}

			if _, ok := videoExtensions[strings.ToLower(filepath.Ext(path))]; !ok {
				return nil
			}
			candidates = append(candidates, path)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scan migration root %s: %w", root, err)
		}
	}

	sort.Strings(candidates)
	return candidates, nil
}

func (s *Service) shouldSkipDir(path string) bool {
	cleanPath := filepath.Clean(path)
	backupRoot := filepath.Clean(s.cfg.Migration.BackupRoot)
	if backupRoot != "" && isWithinRoot(cleanPath, backupRoot) {
		return true
	}
	return strings.Contains(strings.ToLower(cleanPath), ".jellyflix-ingestion-staging")
}

func (s *Service) mediaTypeForPath(mediaPath string) string {
	switch {
	case isWithinRoot(mediaPath, s.cfg.MoviesRoot):
		return "movie"
	case isWithinRoot(mediaPath, s.cfg.SeriesRoot):
		return "tv"
	default:
		return "movie"
	}
}

func (s *Service) deriveTitle(mediaPath, mediaType string) string {
	parsed := parser.Parse(filepath.Base(mediaPath))
	if parsed.Title != "" {
		return parsed.Title
	}

	if mediaType == "movie" {
		return filepath.Base(filepath.Dir(mediaPath))
	}

	return strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
}

func (s *Service) resolvePersistedTitle(existing *store.LibraryItem, fallback string) string {
	if existing != nil && strings.TrimSpace(existing.Title) != "" {
		return existing.Title
	}
	return fallback
}

func (s *Service) resolveItemID(
	ctx context.Context,
	sourcePath string,
	outputPath string,
	existing *store.LibraryItem,
	legacySidecar segments.SidecarFile,
	hasSidecar bool,
) (string, error) {
	if existing != nil && existing.ItemID != "" {
		return existing.ItemID, nil
	}
	if hasSidecar && legacySidecar.ItemID != "" {
		return legacySidecar.ItemID, nil
	}
	if s.legacy != nil {
		for _, candidate := range []string{sourcePath, outputPath} {
			if itemID, err := s.legacy.FindByRuntimePath(ctx, candidate); err != nil {
				s.logger.Warn("legacy migration id lookup failed; falling back to derived id", "path", candidate, "error", err)
				break
			} else if itemID != "" {
				return itemID, nil
			}
		}
	}
	return libraryid.FromMediaPath(outputPath), nil
}

func (s *Service) detectNFOPath(mediaPath, mediaType string) string {
	dir := filepath.Dir(mediaPath)
	if mediaType == "movie" {
		movieNFO := filepath.Join(dir, "movie.nfo")
		if fileExists(movieNFO) {
			return movieNFO
		}
	}

	baseNFO := strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + ".nfo"
	if fileExists(baseNFO) {
		return baseNFO
	}

	if mediaType == "movie" {
		return filepath.Join(dir, "movie.nfo")
	}

	return baseNFO
}

func (s *Service) outputPath(mediaPath, targetContainer string) string {
	targetExt := "." + strings.TrimPrefix(strings.ToLower(targetContainer), ".")
	if strings.EqualFold(filepath.Ext(mediaPath), targetExt) {
		return mediaPath
	}
	return strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + targetExt
}

func (s *Service) stagePath(outputPath string) string {
	dir := filepath.Dir(outputPath)
	ext := filepath.Ext(outputPath)
	base := strings.TrimSuffix(filepath.Base(outputPath), ext)
	return filepath.Join(dir, "."+base+".compat-"+uuid.New().String()[:8]+ext)
}

func (s *Service) writeRefreshedSidecar(itemID, mediaPath, segmentsPath string, existingSegments []segments.Segment) (string, error) {
	sidecar, err := segments.NewSidecar(itemID, mediaPath, existingSegments)
	if err != nil {
		return "", fmt.Errorf("build sidecar for %s: %w", mediaPath, err)
	}

	if err := segments.WriteSidecar(segmentsPath, sidecar); err != nil {
		return "", fmt.Errorf("write sidecar %s: %w", segmentsPath, err)
	}
	if err := os.Chmod(segmentsPath, os.FileMode(s.cfg.FileMode)); err != nil {
		s.logger.Warn("failed to chmod segments sidecar", "path", segmentsPath, "error", err)
	}

	return segmentsPath, nil
}

func (s *Service) upsertPublishedLibraryItem(
	itemID,
	mediaType,
	title,
	mediaPath,
	nfoPath,
	segmentsPath,
	profileName string,
	probe *ffmpeg.ProbeResult,
	fileSizeBytes int64,
) error {
	item := delivery.BuildLibraryItem(store.LibraryItem{
		ItemID:       itemID,
		MediaType:    mediaType,
		Title:        title,
		MediaPath:    mediaPath,
		NfoPath:      nfoPath,
		SegmentsPath: segmentsPath,
	}, profileName, mediaPath, probe, fileSizeBytes)

	return s.library.Upsert(item)
}

func (s *Service) archiveOrRemoveOriginal(path string) error {
	if path == "" {
		return nil
	}
	if s.cfg.Migration.KeepOriginal {
		backupPath, err := s.backupPath(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(backupPath), os.FileMode(s.cfg.DirMode)); err != nil {
			return fmt.Errorf("create backup dir %s: %w", filepath.Dir(backupPath), err)
		}
		if err := os.Rename(path, backupPath); err != nil {
			return fmt.Errorf("move original to backup %s: %w", backupPath, err)
		}
		return nil
	}

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove original %s: %w", path, err)
	}
	return nil
}

func (s *Service) archiveOrRemoveSidecar(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat sidecar %s: %w", path, err)
	}
	return s.archiveOrRemoveOriginal(path)
}

func (s *Service) backupPath(path string) (string, error) {
	root := s.findScanRoot(path)
	if root == "" {
		root = filepath.Dir(path)
	}

	relative, err := filepath.Rel(root, path)
	if err != nil {
		return "", fmt.Errorf("compute backup path for %s: %w", path, err)
	}

	target := filepath.Join(s.cfg.Migration.BackupRoot, filepath.Base(root), relative)
	if _, err := os.Stat(target); err == nil {
		ext := filepath.Ext(target)
		base := strings.TrimSuffix(target, ext)
		target = fmt.Sprintf("%s-%s%s", base, time.Now().UTC().Format("20060102150405"), ext)
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat backup target %s: %w", target, err)
	}

	return target, nil
}

func (s *Service) findScanRoot(path string) string {
	for _, root := range s.cfg.Migration.ScanRoots {
		if isWithinRoot(path, root) {
			return filepath.Clean(root)
		}
	}
	return ""
}

func loadSidecar(path string) (segments.SidecarFile, bool, error) {
	sidecar, err := segments.ReadSidecar(path)
	if err == nil {
		return sidecar, true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return segments.SidecarFile{}, false, nil
	}
	return segments.SidecarFile{}, false, err
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isWithinRoot(path, root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func (s *Service) resolveDeliveryMediaType(mediaPath, fallback string) string {
	parsed := parser.Parse(filepath.Base(mediaPath))
	if parsed.Type != "" {
		return string(parsed.Type)
	}
	return fallback
}

func (s *Service) verifyMigratedAsset(
	ctx context.Context,
	tracker *migrationTracker,
	sourcePath,
	stagedPath string,
	selectedProfile delivery.SelectedProfile,
) (*ffmpeg.ProbeResult, int64, error) {
	if !s.cfg.Delivery.VerifyPublishedAssets {
		info, err := os.Stat(stagedPath)
		if err != nil {
			return nil, 0, fmt.Errorf("stat staged migrated asset: %w", err)
		}
		probe, err := s.ffmpeg.Probe(ctx, stagedPath)
		if err != nil {
			return nil, 0, fmt.Errorf("verify migrated asset probe: %w", err)
		}
		return probe, info.Size(), nil
	}

	probe, err := s.ffmpeg.Probe(ctx, stagedPath)
	if err != nil {
		tracker.Event("error", "migration_verify", "failed to probe staged migrated asset", map[string]interface{}{
			"profile": selectedProfile.Name,
			"path":    stagedPath,
			"error":   err.Error(),
		})
		return nil, 0, fmt.Errorf("verify migrated asset probe: %w", err)
	}

	assessment := ffmpeg.AssessCompatibility(stagedPath, probe, delivery.Target(selectedProfile))
	if assessment.RequiresMigration() {
		tracker.Event("error", "migration_verify", "staged migrated asset failed compatibility verification", map[string]interface{}{
			"profile":               selectedProfile.Name,
			"path":                  stagedPath,
			"needs_container":       assessment.NeedsContainerMigration,
			"needs_video_transcode": assessment.NeedsVideoTranscode,
			"needs_audio_transcode": assessment.NeedsAudioTranscode,
			"reasons":               assessment.Reasons,
		})
		return nil, 0, fmt.Errorf("verify migrated asset: staged output still incompatible for profile %s (%s)", selectedProfile.Name, strings.Join(assessment.Reasons, ", "))
	}

	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat source migrated asset: %w", err)
	}

	stagedInfo, err := os.Stat(stagedPath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat staged migrated asset: %w", err)
	}

	if err := delivery.ValidateFootprint(sourceInfo.Size(), stagedInfo.Size(), selectedProfile.Settings.MaxSizeGrowthPct); err != nil {
		tracker.Event("error", "migration_verify", "staged migrated asset exceeded footprint budget", map[string]interface{}{
			"profile":             selectedProfile.Name,
			"path":                stagedPath,
			"input_bytes":         sourceInfo.Size(),
			"output_bytes":        stagedInfo.Size(),
			"max_growth_pct":      selectedProfile.Settings.MaxSizeGrowthPct,
			"verification_reason": err.Error(),
		})
		return nil, 0, err
	}

	tracker.Event("info", "migration_verify", "staged migrated asset verified", map[string]interface{}{
		"profile":          selectedProfile.Name,
		"path":             stagedPath,
		"duration_seconds": probe.DurationSeconds,
		"streams":          len(probe.Streams),
		"input_bytes":      sourceInfo.Size(),
		"output_bytes":     stagedInfo.Size(),
	})
	return probe, stagedInfo.Size(), nil
}

type migrationTracker struct {
	jobID   string
	library *store.Library
	logger  *slog.Logger
}

func startMigrationTracker(library *store.Library, logger *slog.Logger, sourcePath string) *migrationTracker {
	if library == nil {
		return nil
	}

	jobID := uuid.New().String()
	record := store.IngestionJobRecord{
		JobID:      jobID,
		RequestID:  "migration-" + jobID[:8],
		SourcePath: sourcePath,
		SourceName: filepath.Base(sourcePath),
		Status:     "running",
	}

	if err := library.CreateIngestionJob(record); err != nil {
		logger.Warn("failed to create migration job", "error", err)
		return nil
	}

	return &migrationTracker{
		jobID:   jobID,
		library: library,
		logger:  logger.With("migration_job_id", jobID),
	}
}

func (t *migrationTracker) SetParsed(detectedTitle, mediaType string) {
	if t == nil {
		return
	}
	if err := t.library.SetIngestionParsed(t.jobID, detectedTitle, mediaType); err != nil {
		t.logger.Warn("failed to persist parsed migration state", "error", err)
	}
}

func (t *migrationTracker) SetOutput(itemID, destinationPath string) {
	if t == nil {
		return
	}
	if err := t.library.SetIngestionOutput(t.jobID, itemID, destinationPath); err != nil {
		t.logger.Warn("failed to persist migration output", "error", err)
	}
}

func (t *migrationTracker) Event(level, eventType, message string, payload interface{}) {
	if t == nil {
		return
	}
	if err := t.library.AppendIngestionEvent(t.jobID, level, eventType, message, payload); err != nil {
		t.logger.Warn("failed to persist migration event", "event_type", eventType, "error", err)
	}
}

func (t *migrationTracker) Finish(status, failureReason string) {
	if t == nil {
		return
	}
	if err := t.library.FinalizeIngestionJob(t.jobID, status, failureReason); err != nil {
		t.logger.Warn("failed to finalize migration job", "status", status, "error", err)
	}
}
