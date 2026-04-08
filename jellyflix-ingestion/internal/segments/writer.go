package segments

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// SegmentType classifies the segment.
type SegmentType string

const (
	SegmentTypeIntro   SegmentType = "Intro"
	SegmentTypeOutro   SegmentType = "Outro"
	SegmentTypePreview SegmentType = "Preview"
)

// Segment describes a temporal region in a media file.
type Segment struct {
	ID              string      `json:"id,omitempty"`
	Type            SegmentType `json:"type"`
	StartTicks      int64       `json:"start_ticks"`
	EndTicks        int64       `json:"end_ticks"`
	Confidence      float64     `json:"confidence,omitempty"`
	Source          string      `json:"source,omitempty"`
	Detector        string      `json:"detector,omitempty"`
	DetectorVersion string      `json:"detector_version,omitempty"`
	CreatedAtUTC    string      `json:"created_at_utc,omitempty"`
}

// SidecarFile is the JSON sidecar written alongside media files.
type SidecarFile struct {
	Version       int       `json:"version"`
	ItemID        string    `json:"item_id"`
	MediaPath     string    `json:"media_path,omitempty"`
	MediaSize     int64     `json:"media_size,omitempty"`
	MediaMTimeUTC string    `json:"media_mtime_utc,omitempty"`
	UpdatedAtUTC  string    `json:"updated_at_utc"`
	Segments      []Segment `json:"segments"`
}

const ticksPerSecond = 10_000_000
const CurrentSidecarVersion = 1

// SecondsToTicks converts a duration in seconds to .NET ticks.
func SecondsToTicks(seconds float64) int64 {
	return int64(seconds * float64(ticksPerSecond))
}

// NewSidecar creates a versioned segments sidecar snapshot for a media file.
func NewSidecar(itemID, mediaPath string, segments []Segment) (SidecarFile, error) {
	if segments == nil {
		segments = []Segment{}
	}

	sidecar := SidecarFile{
		Version:      CurrentSidecarVersion,
		ItemID:       itemID,
		MediaPath:    mediaPath,
		UpdatedAtUTC: time.Now().UTC().Format(time.RFC3339),
		Segments:     segments,
	}

	info, err := os.Stat(mediaPath)
	if err != nil {
		return SidecarFile{}, fmt.Errorf("stat media path %s: %w", mediaPath, err)
	}

	sidecar.MediaSize = info.Size()
	sidecar.MediaMTimeUTC = info.ModTime().UTC().Format(time.RFC3339)

	for i := range sidecar.Segments {
		if sidecar.Segments[i].CreatedAtUTC == "" {
			sidecar.Segments[i].CreatedAtUTC = sidecar.UpdatedAtUTC
		}
	}

	return sidecar, nil
}

// WriteSidecar writes a segments JSON sidecar file.
func WriteSidecar(path string, sidecar SidecarFile) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return fmt.Errorf("create segments dir %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(sidecar, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal segments: %w", err)
	}

	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o664); err != nil {
		return fmt.Errorf("write segments %s: %w", tmpPath, err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename segments %s: %w", path, err)
	}

	return nil
}

// ReadSidecar reads an existing segments sidecar.
func ReadSidecar(path string) (SidecarFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SidecarFile{}, fmt.Errorf("read segments %s: %w", path, err)
	}

	var sidecar SidecarFile
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return SidecarFile{}, fmt.Errorf("parse segments %s: %w", path, err)
	}

	if sidecar.Segments == nil {
		sidecar.Segments = []Segment{}
	}

	return sidecar, nil
}

// SidecarPath returns the conventional segments sidecar path for a media file.
// Example: /path/to/Movie (2024).mkv → /path/to/Movie (2024)-segments.json
func SidecarPath(mediaPath string) string {
	ext := filepath.Ext(mediaPath)
	base := mediaPath[:len(mediaPath)-len(ext)]
	return base + "-segments.json"
}
