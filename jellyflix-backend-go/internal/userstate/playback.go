package userstate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type userDataTarget struct {
	ItemID              string
	CustomDataKey       string
	PlayCount           int
	Played              int
	AudioStreamIndex    *int
	SubtitleStreamIndex *int
}

func (s *Store) UpsertPlaybackProgress(ctx context.Context, update models.PlaybackUserDataUpdate) error {
	update.UserID = canonicalGUID(update.UserID)
	update.ItemID = canonicalGUID(update.ItemID)
	if s == nil || s.db == nil || update.UserID == "" || update.ItemID == "" {
		return nil
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin user data tx: %w", err)
		}
		defer rollback(tx)

		targets, err := loadUserDataTargets(ctx, tx, update.UserID, update.ItemID)
		if err != nil {
			return struct{}{}, err
		}

		playCount := maxPlayCount(targets)
		if update.IncrementPlayCount {
			playCount++
		}

		position := update.PlaybackPosition
		played := 0
		if update.Completed {
			position = 0
			played = 1
		} else if anyTargetPlayed(targets) && position <= 0 {
			played = 1
		}

		audioStreamIndex := update.AudioStreamIndex
		if audioStreamIndex == nil {
			audioStreamIndex = firstAudioStreamIndex(targets)
		}
		subtitleStreamIndex := update.SubtitleStreamIndex
		if subtitleStreamIndex == nil {
			subtitleStreamIndex = firstSubtitleStreamIndex(targets)
		}

		if err := persistUserDataTargets(
			ctx,
			tx,
			update.UserID,
			targets,
			update.LastPlayedDate.UTC(),
			playCount,
			position,
			played,
			audioStreamIndex,
			subtitleStreamIndex,
		); err != nil {
			return struct{}{}, err
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit user data tx: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

func (s *Store) SetPlayedState(ctx context.Context, userID, itemID string, played bool, changedAt time.Time) error {
	return s.SetPlayedStates(ctx, userID, []string{itemID}, played, changedAt)
}

func (s *Store) SetPlayedStates(ctx context.Context, userID string, itemIDs []string, played bool, changedAt time.Time) error {
	userID = canonicalGUID(userID)
	itemIDs = dedupeCanonicalIDs(itemIDs)
	if s == nil || s.db == nil || userID == "" || len(itemIDs) == 0 {
		return nil
	}

	if changedAt.IsZero() {
		changedAt = time.Now().UTC()
	} else {
		changedAt = changedAt.UTC()
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin played state tx: %w", err)
		}
		defer rollback(tx)

		for _, itemID := range itemIDs {
			targets, err := loadUserDataTargets(ctx, tx, userID, itemID)
			if err != nil {
				return struct{}{}, err
			}

			playCount := 0
			if played {
				playCount = max(maxPlayCount(targets), 1)
			}

			playedValue := 0
			if played {
				playedValue = 1
			}

			if err := persistUserDataTargets(
				ctx,
				tx,
				userID,
				targets,
				changedAt,
				playCount,
				0,
				playedValue,
				firstAudioStreamIndex(targets),
				firstSubtitleStreamIndex(targets),
			); err != nil {
				return struct{}{}, err
			}
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit played state tx: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

func CompletionState(positionTicks, runtimeTicks int64) (completed bool, incrementPlayCount bool) {
	if runtimeTicks <= 0 || positionTicks <= 0 {
		return false, false
	}

	playedPercent := (float64(positionTicks) / float64(runtimeTicks)) * 100
	if playedPercent >= resumeMaxPercent {
		return true, true
	}

	return false, false
}

func LastPlayedTimestamp(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}

func loadUserDataTargets(ctx context.Context, tx *sql.Tx, userID, itemID string) ([]userDataTarget, error) {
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
		        ud.CustomDataKey,
		        ud.PlayCount,
		        ud.Played,
		        ud.AudioStreamIndex,
		        ud.SubtitleStreamIndex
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
		return nil, fmt.Errorf("load existing user data targets: %w", err)
	}
	defer rows.Close()

	result := make([]userDataTarget, 0, 4)
	seen := make(map[string]struct{}, 4)
	for rows.Next() {
		var (
			target        userDataTarget
			audioIndex    sql.NullInt64
			subtitleIndex sql.NullInt64
		)
		if err := rows.Scan(
			&target.ItemID,
			&target.CustomDataKey,
			&target.PlayCount,
			&target.Played,
			&audioIndex,
			&subtitleIndex,
		); err != nil {
			return nil, fmt.Errorf("scan existing user data target: %w", err)
		}

		target.ItemID = canonicalGUID(target.ItemID)
		target.CustomDataKey = strings.TrimSpace(target.CustomDataKey)
		if audioIndex.Valid {
			value := int(audioIndex.Int64)
			target.AudioStreamIndex = &value
		}
		if subtitleIndex.Valid {
			value := int(subtitleIndex.Int64)
			target.SubtitleStreamIndex = &value
		}

		key := target.ItemID + "|" + strings.ToLower(target.CustomDataKey)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate existing user data targets: %w", err)
	}

	if len(result) == 0 {
		result = append(result, userDataTarget{
			ItemID:        itemID,
			CustomDataKey: strings.ToLower(itemID),
		})
	}

	return result, nil
}

func persistUserDataTargets(ctx context.Context, tx *sql.Tx, userID string, targets []userDataTarget, changedAt time.Time, playCount int, position int64, played int, audioStreamIndex, subtitleStreamIndex *int) error {
	if len(targets) == 0 {
		return fmt.Errorf("persist user data targets: no targets resolved")
	}

	timestamp := changedAt.UTC().Format("2006-01-02 15:04:05.9999999")
	for _, target := range targets {
		itemID := canonicalGUID(target.ItemID)
		if itemID == "" {
			return fmt.Errorf("persist user data targets: empty item id")
		}
		customDataKey := strings.TrimSpace(target.CustomDataKey)
		if customDataKey == "" {
			customDataKey = strings.ToLower(itemID)
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO UserData (
			     ItemId, UserId, CustomDataKey, AudioStreamIndex, IsFavorite, LastPlayedDate, Likes, PlayCount, PlaybackPositionTicks, Played, Rating, SubtitleStreamIndex, RetentionDate
			 ) VALUES (?, ?, ?, ?, 0, ?, NULL, ?, ?, ?, NULL, ?, NULL)
			 ON CONFLICT(ItemId, UserId, CustomDataKey) DO UPDATE SET
			     AudioStreamIndex = excluded.AudioStreamIndex,
			     LastPlayedDate = excluded.LastPlayedDate,
			     PlayCount = excluded.PlayCount,
			     PlaybackPositionTicks = excluded.PlaybackPositionTicks,
			     Played = excluded.Played,
			     SubtitleStreamIndex = excluded.SubtitleStreamIndex`,
			itemID,
			userID,
			customDataKey,
			audioStreamIndex,
			timestamp,
			playCount,
			position,
			played,
			subtitleStreamIndex,
		); err != nil {
			return fmt.Errorf("upsert user data: %w", err)
		}
	}

	return nil
}

func maxPlayCount(targets []userDataTarget) int {
	maxValue := 0
	for _, target := range targets {
		if target.PlayCount > maxValue {
			maxValue = target.PlayCount
		}
	}
	return maxValue
}

func anyTargetPlayed(targets []userDataTarget) bool {
	for _, target := range targets {
		if target.Played > 0 {
			return true
		}
	}
	return false
}

func firstAudioStreamIndex(targets []userDataTarget) *int {
	for _, target := range targets {
		if target.AudioStreamIndex != nil {
			value := *target.AudioStreamIndex
			return &value
		}
	}
	return nil
}

func firstSubtitleStreamIndex(targets []userDataTarget) *int {
	for _, target := range targets {
		if target.SubtitleStreamIndex != nil {
			value := *target.SubtitleStreamIndex
			return &value
		}
	}
	return nil
}
