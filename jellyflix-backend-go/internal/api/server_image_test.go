package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/branding"
	"github.com/jellyflix/jellyflix-backend-go/internal/catalog"
	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func TestHandleImageAllowsUnauthenticatedItemImageRequests(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	imagePath := filepath.Join(tempDir, "poster.jpg")
	if err := os.WriteFile(imagePath, []byte("jpeg"), 0o644); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	server := New(
		config.Config{
			ServerID:          "server-id",
			ServerName:        "Rembrandt",
			RuntimeMoviesRoot: tempDir,
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&branding.Provider{},
		nil,
		stubCatalogReader{
			image: &catalog.ImageFile{
				Path:         imagePath,
				ContentType:  "image/jpeg",
				ETag:         "test-etag",
				LastModified: time.Unix(1, 0).UTC(),
			},
		},
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Items/item-1/Images/Primary", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("expected image/jpeg content type, got %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != imageCacheControlValue {
		t.Fatalf("expected cache control %q, got %q", imageCacheControlValue, got)
	}
}

func TestHandleImageRejectsPathOutsideAllowedRoots(t *testing.T) {
	t.Parallel()

	allowedDir := t.TempDir()
	outsideDir := t.TempDir()
	imagePath := filepath.Join(outsideDir, "poster.jpg")
	if err := os.WriteFile(imagePath, []byte("jpeg"), 0o644); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	server := New(
		config.Config{
			ServerID:          "server-id",
			ServerName:        "Rembrandt",
			RuntimeMoviesRoot: allowedDir,
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&branding.Provider{},
		nil,
		stubCatalogReader{
			image: &catalog.ImageFile{
				Path:         imagePath,
				ContentType:  "image/jpeg",
				ETag:         "test-etag",
				LastModified: time.Unix(1, 0).UTC(),
			},
		},
		nil,
		nil,
		nil,
		nil,
		nil,
	)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Items/item-1/Images/Primary", nil)

	server.Handler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", recorder.Code)
	}
}

type stubCatalogReader struct {
	image *catalog.ImageFile
}

func (s stubCatalogReader) GetRootFolder(context.Context, string) (*models.BaseItem, error) {
	return nil, nil
}

func (s stubCatalogReader) GetUserViews(context.Context, string) (models.QueryResult[models.BaseItem], error) {
	return models.QueryResult[models.BaseItem]{}, nil
}

func (s stubCatalogReader) GetItem(context.Context, string, string) (*models.BaseItem, error) {
	return nil, nil
}

func (s stubCatalogReader) GetItems(context.Context, string, catalog.QueryOptions) (models.QueryResult[models.BaseItem], error) {
	return models.QueryResult[models.BaseItem]{}, nil
}

func (s stubCatalogReader) GetLatest(context.Context, string, catalog.LatestOptions) ([]models.BaseItem, error) {
	return nil, nil
}

func (s stubCatalogReader) GetImage(context.Context, string, string, int) (*catalog.ImageFile, error) {
	return s.image, nil
}

func (s stubCatalogReader) GetFiltersLegacy(context.Context, catalog.FilterOptions) (models.QueryFiltersLegacy, error) {
	return models.QueryFiltersLegacy{}, nil
}

func (s stubCatalogReader) GetFilters(context.Context, catalog.FilterOptions) (models.QueryFilters, error) {
	return models.QueryFilters{}, nil
}

func (s stubCatalogReader) GetStudios(context.Context, string, catalog.StudioOptions) (models.QueryResult[models.BaseItem], error) {
	return models.QueryResult[models.BaseItem]{}, nil
}

func (s stubCatalogReader) GetPersons(context.Context, string, catalog.PersonOptions) (models.QueryResult[models.BaseItem], error) {
	return models.QueryResult[models.BaseItem]{}, nil
}

func (s stubCatalogReader) GetStudioImage(context.Context, string, string, int) (*catalog.ImageFile, error) {
	return nil, nil
}
