package migration

import (
	"testing"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
)

func TestPlanFilesAppliesFilterAndLimitInOrder(t *testing.T) {
	t.Parallel()

	svc := &Service{}
	files := []string{
		"/library/Shows/Elementary/Season 01/S01E01.mkv",
		"/library/Shows/Yu-Gi-Oh GX/Season 01/S01E01.mkv",
		"/library/Shows/Yu-Gi-Oh GX/Season 01/S01E02.mkv",
		"/library/Movies/Peaky.mkv",
	}

	planned := svc.planFiles(files, Options{
		Filter: "yu-gi-oh gx",
		Limit:  1,
	})

	if len(planned) != 1 {
		t.Fatalf("expected exactly 1 planned file, got %d", len(planned))
	}
	if planned[0] != files[1] {
		t.Fatalf("expected first GX episode to be planned, got %q", planned[0])
	}
}

func TestMigrationParallelismClampsToConfiguredLimit(t *testing.T) {
	t.Parallel()

	svc := &Service{
		cfg: &config.Config{
			Migration: config.MigrationConfig{
				MaxParallelJobs: 3,
			},
		},
	}

	if got := svc.migrationParallelism(10); got != 3 {
		t.Fatalf("expected parallelism 3, got %d", got)
	}
	if got := svc.migrationParallelism(2); got != 2 {
		t.Fatalf("expected parallelism 2 for two files, got %d", got)
	}
	if got := svc.migrationParallelism(0); got != 0 {
		t.Fatalf("expected parallelism 0 for no files, got %d", got)
	}
}
