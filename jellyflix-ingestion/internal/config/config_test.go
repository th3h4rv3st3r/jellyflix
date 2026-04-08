package config

import "testing"

func TestDefaultsFavorThroughputFriendlyMigration(t *testing.T) {
	t.Parallel()

	cfg := defaults()

	if cfg.Delivery.VideoPreset != "medium" {
		t.Fatalf("expected delivery preset medium, got %q", cfg.Delivery.VideoPreset)
	}
	if cfg.Migration.VideoPreset != "medium" {
		t.Fatalf("expected migration preset medium, got %q", cfg.Migration.VideoPreset)
	}
	if cfg.Migration.MaxParallelJobs != 3 {
		t.Fatalf("expected migration max parallel jobs 3, got %d", cfg.Migration.MaxParallelJobs)
	}
	if cfg.Delivery.Profiles.AnimeSD.VideoPreset != "fast" {
		t.Fatalf("expected anime_sd preset fast, got %q", cfg.Delivery.Profiles.AnimeSD.VideoPreset)
	}
}

func TestValidateNormalizesMigrationParallelism(t *testing.T) {
	t.Parallel()

	cfg := defaults()
	cfg.InputDirs = []string{"input"}
	cfg.MoviesRoot = "movies"
	cfg.LibraryDB = "library.db"
	cfg.CacheDB = "cache.db"
	cfg.Migration.MaxParallelJobs = 0

	if err := cfg.validate(); err != nil {
		t.Fatalf("validate returned error: %v", err)
	}
	if cfg.Migration.MaxParallelJobs != 1 {
		t.Fatalf("expected migration max parallel jobs to normalize to 1, got %d", cfg.Migration.MaxParallelJobs)
	}
}
