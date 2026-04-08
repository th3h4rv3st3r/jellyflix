package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Store) SetFavoriteState(ctx context.Context, userID, itemID string, favorite bool) error {
	userID = canonicalGUID(userID)
	itemID = canonicalGUID(itemID)
	if s == nil || s.db == nil || userID == "" || itemID == "" {
		return nil
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin favorite state tx: %w", err)
		}
		defer rollback(tx)

		targets, err := loadFavoriteTargets(ctx, tx, userID, itemID)
		if err != nil {
			return struct{}{}, err
		}
		if len(targets) == 0 {
			return struct{}{}, nil
		}

		if err := persistFavoriteTargets(ctx, tx, userID, targets, favorite); err != nil {
			return struct{}{}, err
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit favorite state tx: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

func (s *Store) ListFavoriteItemIDs(ctx context.Context, userID string) ([]string, error) {
	userID = canonicalGUID(userID)
	if s == nil || s.db == nil || userID == "" {
		return nil, nil
	}

	rows, err := s.loadUserDataRows(ctx, userID)
	if err != nil {
		return nil, err
	}

	result := make([]string, 0, len(rows))
	seen := map[string]struct{}{}
	for _, row := range rows {
		if !row.IsFavorite {
			continue
		}
		itemID := canonicalGUID(row.ItemID)
		if itemID == "" {
			continue
		}
		if _, ok := seen[itemID]; ok {
			continue
		}
		seen[itemID] = struct{}{}
		result = append(result, itemID)
	}

	return result, nil
}

func loadFavoriteTargets(ctx context.Context, tx *sql.Tx, userID, itemID string) ([]userDataTarget, error) {
	rows, err := tx.QueryContext(
		ctx,
		`WITH item_key_map AS (
		     SELECT lower(CustomDataKey) AS NormalizedKey,
		            MIN(ItemId) AS ResolvedItemId
		       FROM UserData
		      WHERE ItemId <> ?
		        AND trim(CustomDataKey) <> ''
		      GROUP BY lower(CustomDataKey)
		 )
		 SELECT ud.ItemId,
		        ud.CustomDataKey
		   FROM UserData ud
		   LEFT JOIN item_key_map ikm
		          ON ikm.NormalizedKey = lower(ud.CustomDataKey)
		  WHERE ud.UserId = ?
		    AND (
		         ud.ItemId = ?
		         OR (ud.ItemId = ? AND ikm.ResolvedItemId = ?)
		    )`,
		placeholderItemID,
		userID,
		itemID,
		placeholderItemID,
		itemID,
	)
	if err != nil {
		return nil, fmt.Errorf("load favorite targets: %w", err)
	}
	defer rows.Close()

	result := make([]userDataTarget, 0, 4)
	seen := map[string]struct{}{}
	for rows.Next() {
		var target userDataTarget
		if err := rows.Scan(&target.ItemID, &target.CustomDataKey); err != nil {
			return nil, fmt.Errorf("scan favorite target: %w", err)
		}
		target.ItemID = canonicalGUID(target.ItemID)
		target.CustomDataKey = strings.TrimSpace(target.CustomDataKey)
		key := target.ItemID + "|" + strings.ToLower(target.CustomDataKey)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate favorite targets: %w", err)
	}

	if len(result) == 0 {
		result = append(result, userDataTarget{
			ItemID:        itemID,
			CustomDataKey: strings.ToLower(itemID),
		})
	}

	return result, nil
}

func persistFavoriteTargets(ctx context.Context, tx *sql.Tx, userID string, targets []userDataTarget, favorite bool) error {
	favoriteValue := boolToInt(favorite)
	for _, target := range targets {
		itemID := canonicalGUID(target.ItemID)
		if itemID == "" {
			return fmt.Errorf("persist favorite targets: empty item id")
		}
		customDataKey := strings.TrimSpace(target.CustomDataKey)
		if customDataKey == "" {
			customDataKey = strings.ToLower(itemID)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO UserData (
			     ItemId, UserId, CustomDataKey, IsFavorite, PlayCount, PlaybackPositionTicks, Played
			 ) VALUES (?, ?, ?, ?, 0, 0, 0)
			 ON CONFLICT(ItemId, UserId, CustomDataKey) DO UPDATE SET
			     IsFavorite = excluded.IsFavorite`,
			itemID,
			userID,
			customDataKey,
			favoriteValue,
		); err != nil {
			return fmt.Errorf("upsert favorite target: %w", err)
		}
	}

	return nil
}
