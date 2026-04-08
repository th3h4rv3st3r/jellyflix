package playback

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errUnsafePlaybackPath = errors.New("unsafe playback path")

func resolveSafePlaybackPath(path string, allowedRoots []string) (string, error) {
	cleanPath, err := normalizeExistingAbsolutePlaybackPath(path)
	if err != nil {
		return "", err
	}
	if len(allowedRoots) == 0 {
		return cleanPath, nil
	}

	for _, root := range allowedRoots {
		if isPlaybackPathWithinRoot(cleanPath, root) {
			return cleanPath, nil
		}
	}

	return "", fmt.Errorf("%w: %s", errUnsafePlaybackPath, cleanPath)
}

func normalizeExistingAbsolutePlaybackPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: empty path", errUnsafePlaybackPath)
	}

	cleanPath := filepath.Clean(path)
	if !filepath.IsAbs(cleanPath) {
		return "", fmt.Errorf("%w: non-absolute path %s", errUnsafePlaybackPath, cleanPath)
	}

	resolvedPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return "", err
	}

	resolvedPath = filepath.Clean(resolvedPath)
	if !filepath.IsAbs(resolvedPath) {
		return "", fmt.Errorf("%w: non-absolute resolved path %s", errUnsafePlaybackPath, resolvedPath)
	}

	return resolvedPath, nil
}

func isPlaybackPathWithinRoot(path, root string) bool {
	root = strings.TrimSpace(root)
	if root == "" {
		return false
	}

	rootPath, err := normalizePlaybackRootPath(root)
	if err != nil {
		return false
	}

	relative, err := filepath.Rel(rootPath, path)
	if err != nil {
		return false
	}

	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func normalizePlaybackRootPath(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("%w: empty root", errUnsafePlaybackPath)
	}

	cleanRoot := filepath.Clean(root)
	if !filepath.IsAbs(cleanRoot) {
		return "", fmt.Errorf("%w: non-absolute root %s", errUnsafePlaybackPath, cleanRoot)
	}

	resolvedRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err == nil {
		return filepath.Clean(resolvedRoot), nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return cleanRoot, nil
	}

	return "", err
}
