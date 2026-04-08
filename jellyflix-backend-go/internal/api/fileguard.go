package api

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errUnsafeFilePath = errors.New("unsafe file path")

func (s *Server) catalogImageRoots() []string {
	return []string{
		s.cfg.RuntimeMoviesRoot,
		s.cfg.RuntimeSeriesRoot,
	}
}

func (s *Server) userImageRoots() []string {
	return []string{
		filepath.Dir(strings.TrimSpace(s.cfg.AuthDBPath)),
	}
}

func openSafeFile(path string, allowedRoots []string) (*os.File, string, error) {
	safePath, err := resolveSafeFilePath(path, allowedRoots)
	if err != nil {
		return nil, "", err
	}

	file, err := os.Open(safePath)
	if err != nil {
		return nil, "", err
	}

	return file, safePath, nil
}

func resolveSafeFilePath(path string, allowedRoots []string) (string, error) {
	cleanPath, err := normalizeExistingAbsolutePath(path)
	if err != nil {
		return "", err
	}

	for _, root := range allowedRoots {
		if isPathWithinRoot(cleanPath, root) {
			return cleanPath, nil
		}
	}

	return "", fmt.Errorf("%w: %s", errUnsafeFilePath, cleanPath)
}

func normalizeExistingAbsolutePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: empty path", errUnsafeFilePath)
	}

	cleanPath := filepath.Clean(path)
	if !filepath.IsAbs(cleanPath) {
		return "", fmt.Errorf("%w: non-absolute path %s", errUnsafeFilePath, cleanPath)
	}

	resolvedPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return "", err
	}

	resolvedPath = filepath.Clean(resolvedPath)
	if !filepath.IsAbs(resolvedPath) {
		return "", fmt.Errorf("%w: non-absolute resolved path %s", errUnsafeFilePath, resolvedPath)
	}

	return resolvedPath, nil
}

func isPathWithinRoot(path, root string) bool {
	root = strings.TrimSpace(root)
	if root == "" {
		return false
	}

	rootPath, err := normalizeRootPath(root)
	if err != nil {
		return false
	}

	relative, err := filepath.Rel(rootPath, path)
	if err != nil {
		return false
	}

	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func normalizeRootPath(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("%w: empty root", errUnsafeFilePath)
	}

	cleanRoot := filepath.Clean(root)
	if !filepath.IsAbs(cleanRoot) {
		return "", fmt.Errorf("%w: non-absolute root %s", errUnsafeFilePath, cleanRoot)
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
