package api

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSafeFilePathAllowsPathWithinRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "poster.jpg")
	if err := os.WriteFile(path, []byte("jpeg"), 0o644); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	resolved, err := resolveSafeFilePath(path, []string{root})
	if err != nil {
		t.Fatalf("resolve safe file path: %v", err)
	}
	if resolved == "" {
		t.Fatal("expected resolved path")
	}
}

func TestResolveSafeFilePathRejectsPathOutsideAllowedRoots(t *testing.T) {
	t.Parallel()

	allowedRoot := t.TempDir()
	outsideRoot := t.TempDir()
	path := filepath.Join(outsideRoot, "poster.jpg")
	if err := os.WriteFile(path, []byte("jpeg"), 0o644); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	_, err := resolveSafeFilePath(path, []string{allowedRoot})
	if !errors.Is(err, errUnsafeFilePath) {
		t.Fatalf("expected unsafe file path error, got %v", err)
	}
}
