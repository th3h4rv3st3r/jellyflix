package watcher

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// VideoExtensions lists recognized media file extensions.
var VideoExtensions = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".m4v":  true,
	".avi":  true,
	".mov":  true,
	".wmv":  true,
	".ts":   true,
	".m2ts": true,
	".webm": true,
}

type FileEventKind string

const (
	FileEventProcess FileEventKind = "process"
	FileEventDelete  FileEventKind = "delete"
)

type FileEvent struct {
	Path string
	Kind FileEventKind
}

type watchRoot struct {
	path         string
	processFiles bool
	deleteAware  bool
}

// Watcher monitors directories for media changes. Input directories enqueue
// stabilized files for processing. Final library roots are observed only for
// delete/rename events so they do not trigger costly reprocessing of every file.
type Watcher struct {
	roots           []watchRoot
	stabilizePeriod time.Duration
	pollInterval    time.Duration
	output          chan FileEvent
	logger          *slog.Logger
	mu              sync.Mutex
	pending         map[string]int64     // path -> last known size
	pendingSince    map[string]time.Time // path -> when size last changed
	processing      map[string]bool      // path -> currently being processed
	closed          bool                 // true after output channel is closed
}

// New creates a Watcher instance for processing input directories.
func New(dirs []string, stabilizeSeconds int, pollIntervalSeconds int, logger *slog.Logger) *Watcher {
	if stabilizeSeconds < 1 {
		stabilizeSeconds = 3
	}
	if pollIntervalSeconds < 1 {
		pollIntervalSeconds = 10
	}

	roots := make([]watchRoot, 0, len(dirs))
	for _, dir := range dirs {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		roots = append(roots, watchRoot{
			path:         normalizeWatchPath(trimmed),
			processFiles: true,
			deleteAware:  false,
		})
	}

	return &Watcher{
		roots:           roots,
		stabilizePeriod: time.Duration(stabilizeSeconds) * time.Second,
		pollInterval:    time.Duration(pollIntervalSeconds) * time.Second,
		output:          make(chan FileEvent, 64),
		logger:          logger,
		pending:         make(map[string]int64),
		pendingSince:    make(map[string]time.Time),
		processing:      make(map[string]bool),
	}
}

// AddObservedDirs appends final library roots to watch for delete/rename events
// only. Files already present or written inside these roots are not re-enqueued.
func (w *Watcher) AddObservedDirs(dirs []string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for _, dir := range dirs {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			continue
		}
		w.roots = append(w.roots, watchRoot{
			path:         normalizeWatchPath(trimmed),
			processFiles: false,
			deleteAware:  true,
		})
	}
}

// MarkProcessing registers a file as currently being processed so the watcher
// won't re-enqueue it until MarkDone is called.
func (w *Watcher) MarkProcessing(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.processing[normalizeWatchPath(path)] = true
}

// MarkDone removes a file from the processing set so the watcher can re-enqueue
// it if it still exists (e.g., after a failed job in an input directory).
func (w *Watcher) MarkDone(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.processing, normalizeWatchPath(path))
}

// Events returns the channel of watcher events.
func (w *Watcher) Events() <-chan FileEvent {
	return w.output
}

// Run starts the watcher. It blocks until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fsw.Close()

	for _, root := range w.snapshotRoots() {
		if err := addRecursive(fsw, root.path); err != nil {
			w.logger.Warn("failed to watch directory", "dir", root.path, "error", err)
		} else if root.processFiles {
			w.logger.Info("watching input directory", "dir", root.path)
		} else {
			w.logger.Info("watching final media directory for deletions", "dir", root.path)
		}
	}

	w.initialScan()

	stabilizeTicker := time.NewTicker(w.pollInterval)
	defer stabilizeTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.mu.Lock()
			w.closed = true
			w.mu.Unlock()
			close(w.output)
			return ctx.Err()

		case event, ok := <-fsw.Events:
			if !ok {
				return nil
			}
			w.handleEvent(fsw, event)

		case err, ok := <-fsw.Errors:
			if !ok {
				return nil
			}
			w.logger.Error("fsnotify error", "error", err)

		case <-stabilizeTicker.C:
			w.checkStabilized(ctx)
		}
	}
}

func (w *Watcher) snapshotRoots() []watchRoot {
	w.mu.Lock()
	defer w.mu.Unlock()

	roots := make([]watchRoot, len(w.roots))
	copy(roots, w.roots)
	return roots
}

func (w *Watcher) initialScan() {
	for _, root := range w.snapshotRoots() {
		if !root.processFiles {
			continue
		}
		w.scanTree(root)
	}
}

func (w *Watcher) handleEvent(fsw *fsnotify.Watcher, event fsnotify.Event) {
	path := normalizeWatchPath(event.Name)
	root, ok := w.rootForPath(path)
	if !ok {
		return
	}

	if event.Has(fsnotify.Create) {
		info, err := os.Stat(path)
		if err != nil {
			return
		}
		if info.IsDir() {
			_ = addRecursive(fsw, path)
			if root.processFiles {
				w.scanTree(watchRoot{path: path, processFiles: true})
			}
			return
		}
		if root.processFiles && isVideoFile(path) {
			w.trackFile(path)
		}
		return
	}

	if event.Has(fsnotify.Write) && root.processFiles && isVideoFile(path) {
		w.trackFile(path)
		return
	}

	if (event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)) && root.deleteAware && isVideoFile(path) {
		w.clearPathState(path)
		w.emit(FileEvent{Path: path, Kind: FileEventDelete})
	}
}

// trackFile records the file's current size and resets its stabilization timer.
func (w *Watcher) trackFile(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}

	path = normalizeWatchPath(path)

	w.mu.Lock()
	defer w.mu.Unlock()

	prevSize, known := w.pending[path]
	currentSize := info.Size()

	if !known || currentSize != prevSize {
		w.pending[path] = currentSize
		w.pendingSince[path] = time.Now()
	}
}

func (w *Watcher) clearPathState(path string) {
	path = normalizeWatchPath(path)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.pending, path)
	delete(w.pendingSince, path)
	delete(w.processing, path)
}

// checkStabilized promotes files whose size has been stable for the stabilize period.
func (w *Watcher) checkStabilized(ctx context.Context) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	snapshot := make(map[string]time.Time, len(w.pendingSince))
	for path, since := range w.pendingSince {
		snapshot[path] = since
	}
	w.mu.Unlock()

	now := time.Now()
	ready := make([]string, 0, len(snapshot))

	for path, since := range snapshot {
		if now.Sub(since) < w.stabilizePeriod {
			continue
		}

		info, err := os.Stat(path)
		if err != nil {
			w.clearPathState(path)
			continue
		}

		w.mu.Lock()
		if info.Size() == w.pending[path] {
			ready = append(ready, path)
			delete(w.pending, path)
			delete(w.pendingSince, path)
		} else {
			w.pending[path] = info.Size()
			w.pendingSince[path] = now
		}
		w.mu.Unlock()
	}

	for _, path := range ready {
		w.mu.Lock()
		isClosed := w.closed
		isProcessing := w.processing[path]
		w.mu.Unlock()
		if isClosed {
			return
		}
		if isProcessing {
			continue
		}

		w.logger.Info("file stabilized, enqueuing", "path", path)
		select {
		case w.output <- FileEvent{Path: path, Kind: FileEventProcess}:
		case <-ctx.Done():
			return
		}
	}
}

func isVideoFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return VideoExtensions[ext]
}

func (w *Watcher) scanTree(root watchRoot) {
	_ = filepath.WalkDir(root.path, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if root.processFiles && isVideoFile(path) {
			w.trackFile(path)
		}
		return nil
	})
}

func (w *Watcher) rootForPath(path string) (watchRoot, bool) {
	path = normalizeWatchPath(path)
	roots := w.snapshotRoots()
	bestIndex := -1
	bestLength := -1
	for index, root := range roots {
		if isWithinWatchRoot(path, root.path) && len(root.path) > bestLength {
			bestIndex = index
			bestLength = len(root.path)
		}
	}
	if bestIndex < 0 {
		return watchRoot{}, false
	}
	return roots[bestIndex], true
}

func addRecursive(fsw *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return fsw.Add(path)
		}
		return nil
	})
}

func normalizeWatchPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	clean := filepath.Clean(path)
	return filepath.ToSlash(clean)
}

func isWithinWatchRoot(path, root string) bool {
	path = normalizeWatchPath(path)
	root = normalizeWatchPath(root)
	if path == "" || root == "" {
		return false
	}
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+"/")
}

func (w *Watcher) emit(event FileEvent) {
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return
	}

	select {
	case w.output <- event:
	default:
		w.logger.Warn("watcher event dropped because output channel is full", "path", event.Path, "kind", event.Kind)
	}
}
