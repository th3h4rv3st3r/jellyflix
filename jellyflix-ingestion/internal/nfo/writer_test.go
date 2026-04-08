package nfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jellyflix/jellyflix-ingestion/internal/metadata"
)

func TestWriteMovieNFOIncludesPeople(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	nfoPath := filepath.Join(tempDir, "movie.nfo")

	match := &metadata.TmdbMatch{
		Title:          "Example Movie",
		OriginalTitle:  "Original Movie",
		Year:           2024,
		Overview:       "Plot",
		TmdbID:         10,
		ImdbID:         "tt123",
		RuntimeMinutes: 100,
		VoteAverage:    8.4,
		Genres:         []string{"Action"},
		People: []metadata.PersonCredit{
			{TmdbID: 100, Name: "Hero Actor", Type: "Actor", Role: "Hero"},
			{TmdbID: 200, Name: "Director Name", Type: "Director", Role: "Director"},
			{TmdbID: 300, Name: "Writer Name", Type: "Writer", Role: "Screenplay"},
		},
	}

	if err := WriteMovieNFO(nfoPath, match, 6000); err != nil {
		t.Fatalf("WriteMovieNFO returned error: %v", err)
	}

	data, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatalf("read nfo: %v", err)
	}
	content := string(data)
	for _, fragment := range []string{
		"<actor>",
		"<name>Hero Actor</name>",
		"<director>Director Name</director>",
		"<credits>Writer Name</credits>",
	} {
		if !strings.Contains(content, fragment) {
			t.Fatalf("expected nfo to contain %q, got:\n%s", fragment, content)
		}
	}
}
