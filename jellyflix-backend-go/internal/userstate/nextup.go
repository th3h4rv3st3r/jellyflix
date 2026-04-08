package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type NextUpOptions struct {
	ParentID         string
	SeriesID         string
	StartIndex       int
	Limit            int
	NextUpDateCutoff time.Time
	EnableResumable  bool
	EnableRewatching bool
}

type NextUpEntry struct {
	ItemID       string
	UserData     models.UserItemData
	LastActivity time.Time
}

type episodeRecord struct {
	ItemID                string
	Name                  string
	SeriesID              string
	SeriesName            string
	SeriesPresentationKey string
	ParentID              string
	ParentIndexNumber     *int
	IndexNumber           *int
	PremiereDate          *time.Time
	LastActivity          *time.Time
	UserData              models.UserItemData
}

func (s *Store) ListNextUp(ctx context.Context, userID string, options NextUpOptions) ([]NextUpEntry, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	rows, err := s.loadUserDataRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	userDataByEpisode := make(map[string]models.UserItemData, len(rows))
	for _, row := range rows {
		if normalizeItemType(row.Type) != "Episode" {
			continue
		}
		userDataByEpisode[canonicalGUID(row.ItemID)] = mapUserDataRecord(row)
	}

	episodes, err := s.loadEpisodes(ctx, options)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string][]episodeRecord, 64)
	for _, episode := range episodes {
		key := firstNonEmpty(episode.SeriesPresentationKey, episode.SeriesID)
		if key == "" {
			continue
		}
		if data, ok := userDataByEpisode[canonicalGUID(episode.ItemID)]; ok {
			episode.UserData = data
			if data.LastPlayedDate != nil {
				ts := data.LastPlayedDate.UTC()
				episode.LastActivity = &ts
			}
		}
		grouped[key] = append(grouped[key], episode)
	}

	candidates := make([]NextUpEntry, 0, len(grouped))
	for _, episodesForSeries := range grouped {
		sortEpisodes(episodesForSeries)
		candidate, activity := selectNextUpCandidate(episodesForSeries, options.EnableResumable, options.EnableRewatching, options.NextUpDateCutoff)
		if candidate == nil || activity == nil {
			continue
		}

		data := candidate.UserData
		if data.ItemID == "" {
			data = models.UserItemData{
				Key:        strings.ReplaceAll(candidate.ItemID, "-", ""),
				ItemID:     candidate.ItemID,
				Played:     false,
				PlayCount:  0,
				IsFavorite: false,
			}
		}

		candidates = append(candidates, NextUpEntry{
			ItemID:       candidate.ItemID,
			UserData:     data,
			LastActivity: activity.UTC(),
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if !candidates[i].LastActivity.Equal(candidates[j].LastActivity) {
			return candidates[i].LastActivity.After(candidates[j].LastActivity)
		}
		return candidates[i].ItemID < candidates[j].ItemID
	})

	return paginate(candidates, options.StartIndex, options.Limit), nil
}

func (s *Store) loadEpisodes(ctx context.Context, options NextUpOptions) ([]episodeRecord, error) {
	parentFilter, err := s.loadAncestorItemFilter(ctx, options.ParentID)
	if err != nil {
		return nil, err
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) ([]episodeRecord, error) {
		rows, err := db.QueryContext(
			ctx,
			`SELECT Id,
			        COALESCE(Name, ''),
			        COALESCE(SeriesId, ''),
			        COALESCE(SeriesName, ''),
			        COALESCE(SeriesPresentationUniqueKey, ''),
			        COALESCE(ParentId, ''),
			        ParentIndexNumber,
			        IndexNumber,
			        PremiereDate
			   FROM BaseItems
			  WHERE Type = 'MediaBrowser.Controller.Entities.TV.Episode'
			    AND IsVirtualItem = 0`,
		)
		if err != nil {
			return nil, fmt.Errorf("query episodes: %w", err)
		}
		defer rows.Close()

		result := make([]episodeRecord, 0, 256)
		for rows.Next() {
			record, err := scanEpisodeRecord(rows)
			if err != nil {
				return nil, err
			}
			if options.SeriesID != "" && canonicalGUID(record.SeriesID) != canonicalGUID(options.SeriesID) {
				continue
			}
			if parentFilter != nil {
				if _, ok := parentFilter[canonicalGUID(record.ItemID)]; !ok {
					continue
				}
			}
			result = append(result, record)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate episodes: %w", err)
		}
		return result, nil
	})
}

func scanEpisodeRecord(rows *sql.Rows) (episodeRecord, error) {
	var record episodeRecord
	var parentIndex sql.NullInt64
	var indexNumber sql.NullInt64
	var premiereDate sql.NullString

	if err := rows.Scan(
		&record.ItemID,
		&record.Name,
		&record.SeriesID,
		&record.SeriesName,
		&record.SeriesPresentationKey,
		&record.ParentID,
		&parentIndex,
		&indexNumber,
		&premiereDate,
	); err != nil {
		return episodeRecord{}, fmt.Errorf("scan episode row: %w", err)
	}

	if parentIndex.Valid {
		value := int(parentIndex.Int64)
		record.ParentIndexNumber = &value
	}
	if indexNumber.Valid {
		value := int(indexNumber.Int64)
		record.IndexNumber = &value
	}
	if premiereDate.Valid {
		if parsed, ok := parseLegacyTimestamp(premiereDate.String); ok {
			record.PremiereDate = &parsed
		}
	}

	record.ItemID = canonicalGUID(record.ItemID)
	record.SeriesID = canonicalGUID(record.SeriesID)
	record.ParentID = canonicalGUID(record.ParentID)
	return record, nil
}

func sortEpisodes(episodes []episodeRecord) {
	sort.SliceStable(episodes, func(i, j int) bool {
		left := episodes[i]
		right := episodes[j]
		if compareNullableInt(left.ParentIndexNumber, right.ParentIndexNumber) != 0 {
			return compareNullableInt(left.ParentIndexNumber, right.ParentIndexNumber) < 0
		}
		if compareNullableInt(left.IndexNumber, right.IndexNumber) != 0 {
			return compareNullableInt(left.IndexNumber, right.IndexNumber) < 0
		}
		return strings.ToLower(left.Name) < strings.ToLower(right.Name)
	})
}

func selectNextUpCandidate(episodes []episodeRecord, enableResumable, enableRewatching bool, cutoff time.Time) (*episodeRecord, *time.Time) {
	if len(episodes) == 0 {
		return nil, nil
	}

	if enableResumable {
		var resumable *episodeRecord
		for i := range episodes {
			episode := &episodes[i]
			if episode.UserData.Played || episode.UserData.PlaybackPositionTicks <= 0 || episode.LastActivity == nil {
				continue
			}
			if !cutoff.IsZero() && episode.LastActivity.Before(cutoff) {
				continue
			}
			if resumable == nil || episode.LastActivity.After(*resumable.LastActivity) {
				resumable = episode
			}
		}
		if resumable != nil {
			return resumable, resumable.LastActivity
		}
	}

	lastWatchedIndex := -1
	var lastWatchedActivity *time.Time
	for i := range episodes {
		episode := &episodes[i]
		if !episode.UserData.Played && episode.UserData.PlayCount <= 0 {
			continue
		}
		if episode.LastActivity != nil {
			if !cutoff.IsZero() && episode.LastActivity.Before(cutoff) {
				continue
			}
			lastWatchedActivity = episode.LastActivity
		}
		lastWatchedIndex = i
	}

	if lastWatchedIndex < 0 {
		if !enableRewatching {
			return nil, nil
		}
		now := time.Now().UTC()
		return &episodes[0], &now
	}

	anchor := &episodes[lastWatchedIndex]
	if !anchor.UserData.Played {
		if lastWatchedActivity == nil {
			now := time.Now().UTC()
			lastWatchedActivity = &now
		}
		return anchor, lastWatchedActivity
	}

	for i := lastWatchedIndex + 1; i < len(episodes); i++ {
		if !episodes[i].UserData.Played {
			if lastWatchedActivity == nil {
				now := time.Now().UTC()
				lastWatchedActivity = &now
			}
			return &episodes[i], lastWatchedActivity
		}
	}

	if enableRewatching {
		if lastWatchedActivity == nil {
			now := time.Now().UTC()
			lastWatchedActivity = &now
		}
		return &episodes[0], lastWatchedActivity
	}
	return nil, nil
}

func indexOfEpisode(episodes []episodeRecord, itemID string) int {
	itemID = canonicalGUID(itemID)
	for i := range episodes {
		if canonicalGUID(episodes[i].ItemID) == itemID {
			return i
		}
	}
	return -1
}
