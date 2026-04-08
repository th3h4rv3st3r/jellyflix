package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type FolderAggregate struct {
	TotalItemCount    int
	UnplayedItemCount int
	Played            bool
	PlayedPercentage  *float64
}

type folderDescendantRecord struct {
	ParentID  string
	ItemID    string
	Type      string
	MediaType string
}

func (s *Store) LoadFolderAggregates(ctx context.Context, userID string, parentIDs []string) (map[string]FolderAggregate, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" || len(parentIDs) == 0 {
		return map[string]FolderAggregate{}, nil
	}

	normalizedParentIDs := dedupeCanonicalIDs(parentIDs)
	if len(normalizedParentIDs) == 0 {
		return map[string]FolderAggregate{}, nil
	}

	descendants, err := s.loadFolderDescendants(ctx, normalizedParentIDs)
	if err != nil {
		return nil, err
	}
	if len(descendants) == 0 {
		return map[string]FolderAggregate{}, nil
	}

	itemIDs := make([]string, 0, len(descendants))
	seenItemIDs := map[string]struct{}{}
	for _, leafItems := range descendants {
		for itemID := range leafItems {
			if _, ok := seenItemIDs[itemID]; ok {
				continue
			}
			seenItemIDs[itemID] = struct{}{}
			itemIDs = append(itemIDs, itemID)
		}
	}

	userData, err := s.LoadUserData(ctx, userID, itemIDs)
	if err != nil {
		return nil, err
	}

	result := make(map[string]FolderAggregate, len(normalizedParentIDs))
	for _, parentID := range normalizedParentIDs {
		leafItems := descendants[parentID]
		if len(leafItems) == 0 {
			continue
		}

		total := len(leafItems)
		unplayed := 0
		for itemID := range leafItems {
			data, ok := userData[itemID]
			if !ok || !data.Played {
				unplayed++
			}
		}

		playedPercentage := 100 - (float64(unplayed)/float64(total))*100
		result[parentID] = FolderAggregate{
			TotalItemCount:    total,
			UnplayedItemCount: unplayed,
			Played:            unplayed == 0,
			PlayedPercentage:  &playedPercentage,
		}
	}

	return result, nil
}

func (s *Store) loadFolderDescendants(ctx context.Context, parentIDs []string) (map[string]map[string]struct{}, error) {
	return withReadOnlyDB(ctx, s, func(db *sql.DB) (map[string]map[string]struct{}, error) {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(parentIDs)), ",")
		query := fmt.Sprintf(
			`SELECT ai.ParentItemId, bi.Id, COALESCE(bi.Type, ''), COALESCE(bi.MediaType, '')
			   FROM AncestorIds ai
			   JOIN BaseItems bi ON bi.Id = ai.ItemId
			  WHERE ai.ParentItemId IN (%s)
			    AND bi.IsVirtualItem = 0`,
			placeholders,
		)

		args := make([]any, 0, len(parentIDs))
		for _, parentID := range parentIDs {
			args = append(args, parentID)
		}

		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("query folder descendants: %w", err)
		}
		defer rows.Close()

		result := make(map[string]map[string]struct{}, len(parentIDs))
		for rows.Next() {
			var record folderDescendantRecord
			if err := rows.Scan(&record.ParentID, &record.ItemID, &record.Type, &record.MediaType); err != nil {
				return nil, fmt.Errorf("scan folder descendant: %w", err)
			}

			if !strings.EqualFold(strings.TrimSpace(record.MediaType), "Video") {
				continue
			}
			switch normalizeItemType(record.Type) {
			case "Folder", "CollectionFolder", "Series", "Season":
				continue
			}

			parentID := canonicalGUID(record.ParentID)
			itemID := canonicalGUID(record.ItemID)
			if parentID == "" || itemID == "" {
				continue
			}

			set, ok := result[parentID]
			if !ok {
				set = map[string]struct{}{}
				result[parentID] = set
			}
			set[itemID] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate folder descendants: %w", err)
		}

		return result, nil
	})
}

func dedupeCanonicalIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		canonical := canonicalGUID(value)
		if canonical == "" {
			continue
		}
		if _, ok := seen[canonical]; ok {
			continue
		}
		seen[canonical] = struct{}{}
		result = append(result, canonical)
	}
	return result
}
