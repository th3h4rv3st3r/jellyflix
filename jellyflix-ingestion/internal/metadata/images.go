package metadata

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Image language priority used for TMDB image selection.
var (
	PosterLanguagePriority   = []string{"pt", "en", "", "__any__"}
	BackdropLanguagePriority = []string{"", "pt", "en", "__any__"}
	ImageLanguageFilter      = "pt-BR,pt,en-US,en,null"
)

// tmdbImage represents a single TMDB image entry.
type tmdbImage struct {
	FilePath    string  `json:"file_path"`
	ISO639_1    string  `json:"iso_639_1"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
}

// imageQualityKey computes a sort key for image quality ranking.
func imageQualityKey(img tmdbImage) int64 {
	area := int64(img.Width) * int64(img.Height)
	return area*1000000 + int64(img.VoteCount)*1000 + int64(img.VoteAverage*100)
}

// resolveImagePath selects the best image from the TMDB images payload.
// Falls back to the direct field value if no images are found.
func resolveImagePath(images []tmdbImage, fallback string, preferredLangs []string) string {
	prepared := make([]tmdbImage, 0, len(images))
	for _, img := range images {
		if img.FilePath != "" {
			prepared = append(prepared, img)
		}
	}
	if len(prepared) == 0 {
		return fallback
	}

	for _, lang := range preferredLangs {
		if lang == "__any__" {
			if best := pickBest(prepared); best != "" {
				return best
			}
			continue
		}

		var candidates []tmdbImage
		for _, img := range prepared {
			normalized := normalizeImageLanguage(img.ISO639_1)
			if lang == "" && normalized == "" {
				candidates = append(candidates, img)
			} else if normalized == lang {
				candidates = append(candidates, img)
			}
		}
		if best := pickBest(candidates); best != "" {
			return best
		}
	}

	return fallback
}

func pickBest(images []tmdbImage) string {
	if len(images) == 0 {
		return ""
	}
	best := images[0]
	bestKey := imageQualityKey(best)
	for _, img := range images[1:] {
		k := imageQualityKey(img)
		if k > bestKey {
			best = img
			bestKey = k
		}
	}
	return best.FilePath
}

func normalizeImageLanguage(lang string) string {
	if lang == "" {
		return ""
	}
	return strings.TrimSpace(strings.ToLower(lang))
}

// DownloadImage downloads a TMDB image to the local filesystem.
// It skips download if the destination exists and the new image is not higher quality.
func DownloadImage(imageBaseURL, tmdbPath string, destination string) error {
	if tmdbPath == "" {
		return nil
	}

	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return fmt.Errorf("create image dir %s: %w", dir, err)
	}

	resp, err := sharedImageHTTPClient.Get(imageBaseURL + tmdbPath)
	if err != nil {
		return fmt.Errorf("download image %s: %w", tmdbPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download image %s: HTTP %d", tmdbPath, resp.StatusCode)
	}

	// Read into memory to check dimensions before writing.
	data, err := io.ReadAll(io.LimitReader(resp.Body, 50*1024*1024)) // 50MB max
	if err != nil {
		return fmt.Errorf("read image %s: %w", tmdbPath, err)
	}

	// If file exists, only replace if new image is larger.
	if existing, err := os.ReadFile(destination); err == nil {
		if len(data) <= len(existing) {
			return nil // Existing image is same size or larger
		}
	}

	tmpPath := destination + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o664); err != nil {
		return fmt.Errorf("write image %s: %w", tmpPath, err)
	}

	return os.Rename(tmpPath, destination)
}
