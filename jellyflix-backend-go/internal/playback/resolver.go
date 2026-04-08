package playback

import (
	"context"
	"os"
	"strings"

	"github.com/jellyflix/jellyflix-backend-go/internal/librarydb"
)

type Resolver struct {
	library *librarydb.Store
}

func NewResolver(library *librarydb.Store) *Resolver {
	return &Resolver{
		library: library,
	}
}

func (r *Resolver) ResolvePlaybackItem(ctx context.Context, itemID string) (*ResolvedItem, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, nil
	}

	if r.library != nil {
		record, err := r.library.GetItemByID(ctx, itemID)
		if err != nil {
			return nil, err
		}
		if resolved := resolvedFromLibrary(record); resolved != nil {
			if _, err := os.Stat(resolved.Path); err == nil {
				return resolved, nil
			}
		}
	}

	return nil, nil
}

func resolvedFromLibrary(record *librarydb.LibraryItemRecord) *ResolvedItem {
	if record == nil || strings.TrimSpace(record.MediaPath) == "" {
		return nil
	}

	var runTimeTicks *int64
	if record.DurationSeconds > 0 {
		ticks := int64(record.DurationSeconds * 10_000_000)
		runTimeTicks = &ticks
	}

	var size *int64
	if record.FileSizeBytes > 0 {
		value := record.FileSizeBytes
		size = &value
	}

	return &ResolvedItem{
		ItemID:       record.ItemID,
		Name:         record.Title,
		Path:         record.MediaPath,
		RunTimeTicks: runTimeTicks,
		Size:         size,
		SegmentsPath: record.SegmentsPath,
		Source:       "library_db",
	}
}
