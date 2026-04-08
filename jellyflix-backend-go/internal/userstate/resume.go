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

type ResumeOptions struct {
	ParentID          string
	SearchTerm        string
	StartIndex        int
	Limit             int
	IncludeItemTypes  map[string]struct{}
	ExcludeItemTypes  map[string]struct{}
	MediaTypes        map[string]struct{}
	ExcludeActiveItem map[string]struct{}
}

type ResumeEntry struct {
	ItemID   string
	UserData models.UserItemData
}

type rawUserDataRecord struct {
	ItemID              string
	CustomDataKey       string
	Type                string
	MediaType           string
	Name                string
	SeriesName          string
	ParentID            string
	SeriesID            string
	PlaybackPosition    int64
	PlayCount           int
	IsFavorite          bool
	Likes               *bool
	LastPlayedDate      *time.Time
	Played              bool
	RuntimeTicks        int64
	AudioStreamIndex    *int
	SubtitleStreamIndex *int
}

func (s *Store) LoadUserData(ctx context.Context, userID string, itemIDs []string) (map[string]models.UserItemData, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" || len(itemIDs) == 0 {
		return map[string]models.UserItemData{}, nil
	}

	rows, err := s.loadUserDataRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	filter := make(map[string]struct{}, len(itemIDs))
	for _, itemID := range itemIDs {
		filter[canonicalGUID(itemID)] = struct{}{}
	}

	result := make(map[string]models.UserItemData, len(filter))
	for _, row := range rows {
		itemID := canonicalGUID(row.ItemID)
		if _, ok := filter[itemID]; !ok {
			continue
		}
		result[itemID] = mapUserDataRecord(row)
	}

	return result, nil
}

func (s *Store) ListResume(ctx context.Context, userID string, options ResumeOptions) ([]ResumeEntry, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	rows, err := s.loadUserDataRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	allowed := map[string]struct{}(nil)
	if parentID := canonicalGUID(options.ParentID); parentID != "" {
		allowed, err = s.loadAncestorItemFilter(ctx, parentID)
		if err != nil {
			return nil, err
		}
	}

	filtered := make([]ResumeEntry, 0, len(rows))
	for _, row := range rows {
		if row.PlaybackPosition <= 0 || row.RuntimeTicks <= 0 {
			continue
		}
		if row.PlaybackPosition < resumeMinPositionTicks {
			continue
		}

		playedPercent := (float64(row.PlaybackPosition) / float64(row.RuntimeTicks)) * 100
		if playedPercent < resumeMinPercent || playedPercent > resumeMaxPercent {
			continue
		}

		itemID := canonicalGUID(row.ItemID)
		if _, blocked := options.ExcludeActiveItem[itemID]; blocked {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[itemID]; !ok {
				continue
			}
		}
		if !matchesQuerySet(normalizeItemType(row.Type), options.IncludeItemTypes, true) {
			continue
		}
		if matchesQuerySet(normalizeItemType(row.Type), options.ExcludeItemTypes, false) {
			continue
		}
		if !matchesQuerySet(row.MediaType, options.MediaTypes, true) {
			continue
		}
		if !matchesSearchTerms(strings.ToLower(options.SearchTerm), row.Name, row.SeriesName) {
			continue
		}

		filtered = append(filtered, ResumeEntry{
			ItemID:   itemID,
			UserData: mapUserDataRecord(row),
		})
	}

	sort.SliceStable(filtered, func(i, j int) bool {
		left := filtered[i].UserData
		right := filtered[j].UserData
		switch {
		case left.LastPlayedDate != nil && right.LastPlayedDate != nil && !left.LastPlayedDate.Equal(*right.LastPlayedDate):
			return left.LastPlayedDate.After(*right.LastPlayedDate)
		case left.LastPlayedDate != nil:
			return true
		case right.LastPlayedDate != nil:
			return false
		default:
			return left.PlaybackPositionTicks > right.PlaybackPositionTicks
		}
	})

	return paginate(filtered, options.StartIndex, options.Limit), nil
}

func (s *Store) loadUserDataRows(ctx context.Context, userID string) ([]rawUserDataRecord, error) {
	return withReadOnlyDB(ctx, s, func(db *sql.DB) ([]rawUserDataRecord, error) {
		rows, err := db.QueryContext(
			ctx,
			`WITH item_key_map AS (
			     SELECT lower(CustomDataKey) AS NormalizedKey,
			            MIN(ItemId) AS ResolvedItemId
			       FROM UserData
			      WHERE ItemId <> ?
			        AND trim(CustomDataKey) <> ''
			      GROUP BY lower(CustomDataKey)
			 ),
			 resolved_user_data AS (
			     SELECT CASE
			              WHEN ud.ItemId = ? AND ikm.ResolvedItemId IS NOT NULL THEN ikm.ResolvedItemId
			              ELSE ud.ItemId
			            END AS ResolvedItemId,
			            ud.CustomDataKey,
			            ud.PlaybackPositionTicks,
			            ud.PlayCount,
			            ud.IsFavorite,
			            ud.Likes,
			            ud.LastPlayedDate,
			            ud.Played,
			            ud.AudioStreamIndex,
			            ud.SubtitleStreamIndex
			       FROM UserData ud
			       LEFT JOIN item_key_map ikm
			              ON ikm.NormalizedKey = lower(ud.CustomDataKey)
			      WHERE ud.UserId = ?
			 )
			 SELECT rud.ResolvedItemId,
			        rud.CustomDataKey,
			        bi.Type,
			        COALESCE(bi.MediaType, ''),
			        COALESCE(bi.Name, ''),
			        COALESCE(bi.SeriesName, ''),
			        COALESCE(bi.ParentId, ''),
			        COALESCE(bi.SeriesId, ''),
			        rud.PlaybackPositionTicks,
			        rud.PlayCount,
			        rud.IsFavorite,
			        rud.Likes,
			        rud.LastPlayedDate,
			        rud.Played,
			        COALESCE(bi.RunTimeTicks, 0),
			        rud.AudioStreamIndex,
			        rud.SubtitleStreamIndex
			   FROM resolved_user_data rud
			   JOIN BaseItems bi ON bi.Id = rud.ResolvedItemId
			  WHERE bi.IsVirtualItem = 0
			    AND bi.Type <> 'PLACEHOLDER'`,
			placeholderItemID,
			placeholderItemID,
			userID,
		)
		if err != nil {
			return nil, fmt.Errorf("query user data rows: %w", err)
		}
		defer rows.Close()

		result := make([]rawUserDataRecord, 0, 64)
		for rows.Next() {
			record, err := scanUserDataRow(rows)
			if err != nil {
				return nil, err
			}
			result = append(result, record)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate user data rows: %w", err)
		}
		return collapseUserDataRows(result), nil
	})
}

func scanUserDataRow(rows *sql.Rows) (rawUserDataRecord, error) {
	var record rawUserDataRecord
	var likes sql.NullBool
	var lastPlayed sql.NullString
	var audioIndex sql.NullInt64
	var subtitleIndex sql.NullInt64

	if err := rows.Scan(
		&record.ItemID,
		&record.CustomDataKey,
		&record.Type,
		&record.MediaType,
		&record.Name,
		&record.SeriesName,
		&record.ParentID,
		&record.SeriesID,
		&record.PlaybackPosition,
		&record.PlayCount,
		&record.IsFavorite,
		&likes,
		&lastPlayed,
		&record.Played,
		&record.RuntimeTicks,
		&audioIndex,
		&subtitleIndex,
	); err != nil {
		return rawUserDataRecord{}, fmt.Errorf("scan user data row: %w", err)
	}

	if likes.Valid {
		value := likes.Bool
		record.Likes = &value
	}
	if lastPlayed.Valid {
		if parsed, ok := parseLegacyTimestamp(lastPlayed.String); ok {
			record.LastPlayedDate = &parsed
		}
	}
	if audioIndex.Valid {
		value := int(audioIndex.Int64)
		record.AudioStreamIndex = &value
	}
	if subtitleIndex.Valid {
		value := int(subtitleIndex.Int64)
		record.SubtitleStreamIndex = &value
	}

	record.ItemID = canonicalGUID(record.ItemID)
	record.CustomDataKey = strings.TrimSpace(record.CustomDataKey)
	record.ParentID = canonicalGUID(record.ParentID)
	record.SeriesID = canonicalGUID(record.SeriesID)
	return record, nil
}

func collapseUserDataRows(rows []rawUserDataRecord) []rawUserDataRecord {
	if len(rows) == 0 {
		return nil
	}

	mergedByItem := make(map[string]rawUserDataRecord, len(rows))
	for _, row := range rows {
		itemID := canonicalGUID(row.ItemID)
		if itemID == "" || isPlaceholderItemID(itemID) {
			continue
		}

		current, ok := mergedByItem[itemID]
		if !ok {
			mergedByItem[itemID] = row
			continue
		}
		mergedByItem[itemID] = mergeUserDataRecords(current, row)
	}

	result := make([]rawUserDataRecord, 0, len(mergedByItem))
	for _, row := range mergedByItem {
		result = append(result, row)
	}

	sort.SliceStable(result, func(i, j int) bool {
		left := result[i].LastPlayedDate
		right := result[j].LastPlayedDate
		switch {
		case left != nil && right != nil && !left.Equal(*right):
			return left.After(*right)
		case left != nil:
			return true
		case right != nil:
			return false
		case result[i].PlaybackPosition != result[j].PlaybackPosition:
			return result[i].PlaybackPosition > result[j].PlaybackPosition
		case result[i].PlayCount != result[j].PlayCount:
			return result[i].PlayCount > result[j].PlayCount
		default:
			return result[i].ItemID < result[j].ItemID
		}
	})

	return result
}

func mergeUserDataRecords(current, next rawUserDataRecord) rawUserDataRecord {
	merged := current

	if preferUserDataRecord(next, current) {
		merged = next
	}

	if next.IsFavorite {
		merged.IsFavorite = true
	}
	if next.PlayCount > merged.PlayCount {
		merged.PlayCount = next.PlayCount
	}
	if next.PlaybackPosition > merged.PlaybackPosition {
		merged.PlaybackPosition = next.PlaybackPosition
	}
	if next.Played {
		merged.Played = true
	}
	if next.RuntimeTicks > merged.RuntimeTicks {
		merged.RuntimeTicks = next.RuntimeTicks
	}
	if merged.Likes == nil && next.Likes != nil {
		value := *next.Likes
		merged.Likes = &value
	}
	if merged.AudioStreamIndex == nil && next.AudioStreamIndex != nil {
		value := *next.AudioStreamIndex
		merged.AudioStreamIndex = &value
	}
	if merged.SubtitleStreamIndex == nil && next.SubtitleStreamIndex != nil {
		value := *next.SubtitleStreamIndex
		merged.SubtitleStreamIndex = &value
	}
	if merged.LastPlayedDate == nil && next.LastPlayedDate != nil {
		ts := next.LastPlayedDate.UTC()
		merged.LastPlayedDate = &ts
	}

	return merged
}

func preferUserDataRecord(left, right rawUserDataRecord) bool {
	switch {
	case left.LastPlayedDate != nil && right.LastPlayedDate != nil && !left.LastPlayedDate.Equal(*right.LastPlayedDate):
		return left.LastPlayedDate.After(*right.LastPlayedDate)
	case left.LastPlayedDate != nil && right.LastPlayedDate == nil:
		return true
	case left.LastPlayedDate == nil && right.LastPlayedDate != nil:
		return false
	case left.PlaybackPosition != right.PlaybackPosition:
		return left.PlaybackPosition > right.PlaybackPosition
	case left.PlayCount != right.PlayCount:
		return left.PlayCount > right.PlayCount
	case left.Played != right.Played:
		return left.Played
	case strings.EqualFold(left.CustomDataKey, strings.ToLower(left.ItemID)) && !strings.EqualFold(right.CustomDataKey, strings.ToLower(right.ItemID)):
		return true
	case !strings.EqualFold(left.CustomDataKey, strings.ToLower(left.ItemID)) && strings.EqualFold(right.CustomDataKey, strings.ToLower(right.ItemID)):
		return false
	default:
		return false
	}
}

func mapUserDataRecord(row rawUserDataRecord) models.UserItemData {
	data := models.UserItemData{
		Key:                   resolvedUserDataKey(row),
		ItemID:                canonicalGUID(row.ItemID),
		PlaybackPositionTicks: row.PlaybackPosition,
		PlayCount:             row.PlayCount,
		IsFavorite:            row.IsFavorite,
		Likes:                 row.Likes,
		Played:                row.Played,
		LastPlayedDate:        row.LastPlayedDate,
	}
	if row.RuntimeTicks > 0 && row.PlaybackPosition > 0 {
		playedPercentage := (float64(row.PlaybackPosition) / float64(row.RuntimeTicks)) * 100
		data.PlayedPercentage = &playedPercentage
	}
	return data
}

func resolvedUserDataKey(row rawUserDataRecord) string {
	key := strings.TrimSpace(row.CustomDataKey)
	if key != "" {
		return key
	}
	return strings.ToLower(strings.ReplaceAll(canonicalGUID(row.ItemID), "-", ""))
}

func (s *Store) loadAncestorItemFilter(ctx context.Context, parentID string) (map[string]struct{}, error) {
	parentID = canonicalGUID(parentID)
	if s == nil || s.db == nil || parentID == "" {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) (map[string]struct{}, error) {
		rows, err := db.QueryContext(ctx, `SELECT ItemId FROM AncestorIds WHERE ParentItemId = ?`, parentID)
		if err != nil {
			return nil, fmt.Errorf("query ancestor ids: %w", err)
		}
		defer rows.Close()

		result := map[string]struct{}{parentID: {}}
		for rows.Next() {
			var itemID string
			if err := rows.Scan(&itemID); err != nil {
				return nil, fmt.Errorf("scan ancestor id: %w", err)
			}
			result[canonicalGUID(itemID)] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate ancestor ids: %w", err)
		}
		return result, nil
	})
}
