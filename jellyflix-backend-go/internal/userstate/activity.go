package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

type ActivityEntry struct {
	ItemID         string
	SeriesID       string
	LastPlayedDate *time.Time
	PlayCount      int
	IsFavorite     bool
}

type TrendingEntry struct {
	ItemID         string
	PlayCount      int
	UserCount      int
	LastPlayedDate *time.Time
}

func (s *Store) ListRecentActivity(ctx context.Context, userID string, limit int) ([]ActivityEntry, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	rows, err := s.loadUserDataRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	result := make([]ActivityEntry, 0, len(rows))
	for _, row := range rows {
		if row.LastPlayedDate == nil && !row.IsFavorite {
			continue
		}
		result = append(result, ActivityEntry{
			ItemID:         canonicalGUID(row.ItemID),
			SeriesID:       canonicalGUID(row.SeriesID),
			LastPlayedDate: cloneTimePtr(row.LastPlayedDate),
			PlayCount:      row.PlayCount,
			IsFavorite:     row.IsFavorite,
		})
	}

	sort.SliceStable(result, func(i, j int) bool {
		switch {
		case result[i].IsFavorite != result[j].IsFavorite:
			return result[i].IsFavorite
		case result[i].LastPlayedDate != nil && result[j].LastPlayedDate != nil && !result[i].LastPlayedDate.Equal(*result[j].LastPlayedDate):
			return result[i].LastPlayedDate.After(*result[j].LastPlayedDate)
		case result[i].LastPlayedDate != nil:
			return true
		case result[j].LastPlayedDate != nil:
			return false
		default:
			return result[i].PlayCount > result[j].PlayCount
		}
	})

	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return dedupeActivityEntries(result), nil
}

func (s *Store) ListTrending(ctx context.Context, since time.Time, limit int) ([]TrendingEntry, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}

	return withReadOnlyDB(ctx, s, func(db *sql.DB) ([]TrendingEntry, error) {
		query := `WITH item_key_map AS (
			     SELECT lower(CustomDataKey) AS NormalizedKey,
			            MIN(ItemId) AS ResolvedItemId
			       FROM UserData
			      WHERE ItemId <> ?
			        AND trim(CustomDataKey) <> ''
			      GROUP BY lower(CustomDataKey)
			 ),
			 resolved_user_data AS (
			     SELECT ud.UserId,
			            CASE
			              WHEN ud.ItemId = ? AND ikm.ResolvedItemId IS NOT NULL THEN ikm.ResolvedItemId
			              ELSE ud.ItemId
			            END AS ResolvedItemId,
			            ud.PlayCount,
			            ud.Played,
			            ud.LastPlayedDate
			       FROM UserData ud
			       LEFT JOIN item_key_map ikm
			              ON ikm.NormalizedKey = lower(ud.CustomDataKey)
			 ),
			 ranked_activity AS (
			     SELECT CASE
			              WHEN bi.Type LIKE '%%.Episode' AND trim(COALESCE(bi.SeriesId, '')) <> '' THEN bi.SeriesId
			              ELSE rud.ResolvedItemId
			            END AS AggregateItemId,
			            rud.UserId,
			            rud.PlayCount,
			            rud.Played,
			            rud.LastPlayedDate
			       FROM resolved_user_data rud
			       JOIN BaseItems bi ON bi.Id = rud.ResolvedItemId
			      WHERE bi.IsVirtualItem = 0
			        AND bi.Type <> 'PLACEHOLDER'
			 )
			 SELECT AggregateItemId,
			        SUM(CASE WHEN Played > 0 THEN CASE WHEN PlayCount > 0 THEN PlayCount ELSE 1 END ELSE 0 END) AS TotalPlayCount,
			        COUNT(DISTINCT UserId) AS UserCount,
			        MAX(NULLIF(trim(COALESCE(LastPlayedDate, '')), '')) AS LatestPlayed
			   FROM ranked_activity
			  WHERE AggregateItemId <> ''
			    AND (Played > 0 OR PlayCount > 0)`

		args := []any{placeholderItemID, placeholderItemID}
		if !since.IsZero() {
			query += ` AND datetime(LastPlayedDate) >= datetime(?)`
			args = append(args, since.UTC().Format("2006-01-02 15:04:05.9999999"))
		}

		query += `
			  GROUP BY AggregateItemId
			  ORDER BY TotalPlayCount DESC, UserCount DESC, LatestPlayed DESC`
		if limit > 0 {
			query += ` LIMIT ?`
			args = append(args, limit)
		}

		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("query trending items: %w", err)
		}
		defer rows.Close()

		result := make([]TrendingEntry, 0, max(limit, 0))
		for rows.Next() {
			var (
				entry         TrendingEntry
				lastPlayedRaw sql.NullString
			)
			if err := rows.Scan(&entry.ItemID, &entry.PlayCount, &entry.UserCount, &lastPlayedRaw); err != nil {
				return nil, fmt.Errorf("scan trending item: %w", err)
			}
			entry.ItemID = canonicalGUID(entry.ItemID)
			if lastPlayedRaw.Valid {
				if parsed, ok := parseLegacyTimestamp(lastPlayedRaw.String); ok {
					entry.LastPlayedDate = &parsed
				}
			}
			result = append(result, entry)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate trending items: %w", err)
		}

		return result, nil
	})
}

func dedupeActivityEntries(entries []ActivityEntry) []ActivityEntry {
	result := make([]ActivityEntry, 0, len(entries))
	seen := map[string]struct{}{}
	for _, entry := range entries {
		id := firstNonEmpty(entry.SeriesID, entry.ItemID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if entry.SeriesID != "" {
			entry.ItemID = entry.SeriesID
		}
		result = append(result, entry)
	}
	return result
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	clone := value.UTC()
	return &clone
}
