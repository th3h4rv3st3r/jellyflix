package userstate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func (s *Store) GetDisplayPreferences(ctx context.Context, userID, displayPreferencesID, client string) (*models.DisplayPreferences, error) {
	userID = canonicalGUID(userID)
	client = normalizeClient(client)
	itemID := displayPreferencesItemID(displayPreferencesID)
	if s == nil || s.db == nil || userID == "" || itemID == "" {
		return nil, nil
	}

	return withWriteDB(ctx, s, func(db *sql.DB) (*models.DisplayPreferences, error) {
		if err := ensureDisplayPreferencesDefaults(ctx, db, userID, itemID, client); err != nil {
			return nil, err
		}
		return loadDisplayPreferences(ctx, db, userID, itemID, client)
	})
}

func (s *Store) UpdateDisplayPreferences(ctx context.Context, userID, displayPreferencesID, client string, prefs models.DisplayPreferences) error {
	userID = canonicalGUID(userID)
	client = normalizeClient(client)
	itemID := displayPreferencesItemID(displayPreferencesID)
	if s == nil || s.db == nil || userID == "" || itemID == "" {
		return nil
	}

	_, err := withWriteDB(ctx, s, func(db *sql.DB) (struct{}, error) {
		if err := ensureDisplayPreferencesDefaults(ctx, db, userID, itemID, client); err != nil {
			return struct{}{}, err
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return struct{}{}, fmt.Errorf("begin display preferences tx: %w", err)
		}
		defer rollback(tx)

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE DisplayPreferences
			 SET ShowSidebar = ?,
			     ShowBackdrop = ?,
			     ScrollDirection = ?,
			     IndexBy = ?,
			     SkipForwardLength = ?,
			     SkipBackwardLength = ?,
			     ChromecastVersion = ?,
			     EnableNextVideoInfoOverlay = ?,
			     DashboardTheme = ?,
			     TvHome = ?
			 WHERE UserId = ? AND ItemId = ? AND Client = ?`,
			boolToInt(prefs.ShowSidebar),
			boolToInt(prefs.ShowBackdrop),
			prefs.ScrollDirection,
			nullableString(prefs.IndexBy),
			parseIntOrDefault(prefs.CustomPrefs["skipForwardLength"], defaultSkipForwardMs),
			parseIntOrDefault(firstNonEmpty(prefs.CustomPrefs["skipBackLength"], prefs.CustomPrefs["skipBackwardLength"]), defaultSkipBackwardMs),
			parseIntOrDefault(prefs.CustomPrefs["chromecastVersion"], 0),
			boolToInt(parseBoolOrDefault(prefs.CustomPrefs["enableNextVideoInfoOverlay"], true)),
			firstNonEmpty(prefs.CustomPrefs["dashboardTheme"], ""),
			firstNonEmpty(prefs.CustomPrefs["tvhome"], ""),
			userID,
			itemID,
			client,
		); err != nil {
			return struct{}{}, fmt.Errorf("update display preferences: %w", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE ItemDisplayPreferences
			 SET ViewType = ?,
			     RememberIndexing = ?,
			     IndexBy = ?,
			     RememberSorting = ?,
			     SortBy = ?,
			     SortOrder = ?
			 WHERE UserId = ? AND ItemId = ? AND Client = ?`,
			0,
			boolToInt(prefs.RememberIndexing),
			nullableString(prefs.IndexBy),
			boolToInt(prefs.RememberSorting),
			firstNonEmpty(prefs.SortBy, "SortName"),
			prefs.SortOrder,
			userID,
			itemID,
			client,
		); err != nil {
			return struct{}{}, fmt.Errorf("update item display preferences: %w", err)
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM HomeSection WHERE DisplayPreferencesId = (SELECT Id FROM DisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?)`, userID, itemID, client); err != nil {
			return struct{}{}, fmt.Errorf("clear home sections: %w", err)
		}

		for order, section := range collectHomeSections(prefs.CustomPrefs) {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO HomeSection (DisplayPreferencesId, "Order", Type)
				 VALUES ((SELECT Id FROM DisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?), ?, ?)`,
				userID,
				itemID,
				client,
				order,
				homeSectionTypeValue(section),
			); err != nil {
				return struct{}{}, fmt.Errorf("insert home section %d: %w", order, err)
			}
		}

		customPrefs := sanitizeCustomPrefsForStorage(prefs.CustomPrefs)
		if _, err := tx.ExecContext(ctx, `DELETE FROM CustomItemDisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?`, userID, itemID, client); err != nil {
			return struct{}{}, fmt.Errorf("clear custom item display preferences: %w", err)
		}

		for _, key := range sortStableStrings(mapKeys(customPrefs)) {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO CustomItemDisplayPreferences (Client, ItemId, Key, UserId, Value) VALUES (?, ?, ?, ?, ?)`,
				client,
				itemID,
				key,
				userID,
				customPrefs[key],
			); err != nil {
				return struct{}{}, fmt.Errorf("insert custom display preference %q: %w", key, err)
			}
		}

		if err := tx.Commit(); err != nil {
			return struct{}{}, fmt.Errorf("commit display preferences tx: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

func ensureDisplayPreferencesDefaults(ctx context.Context, db *sql.DB, userID, itemID, client string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin defaults tx: %w", err)
	}
	defer rollback(tx)

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO DisplayPreferences (
		     UserId, Client, ShowSidebar, ShowBackdrop, ScrollDirection, IndexBy, SkipForwardLength, SkipBackwardLength, ChromecastVersion, EnableNextVideoInfoOverlay, DashboardTheme, TvHome, ItemId
		 ) VALUES (?, ?, 0, 1, 0, NULL, ?, ?, 0, 1, NULL, NULL, ?)
		 ON CONFLICT(UserId, ItemId, Client) DO NOTHING`,
		userID,
		client,
		defaultSkipForwardMs,
		defaultSkipBackwardMs,
		itemID,
	); err != nil {
		return fmt.Errorf("insert default display preferences: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO ItemDisplayPreferences (
		     UserId, ItemId, Client, ViewType, RememberIndexing, IndexBy, RememberSorting, SortBy, SortOrder
		 ) VALUES (?, ?, ?, 0, 0, NULL, 0, 'SortName', 0)
		 ON CONFLICT DO NOTHING`,
		userID,
		itemID,
		client,
	); err != nil {
		return fmt.Errorf("insert default item display preferences: %w", err)
	}

	var displayID int64
	if err := tx.QueryRowContext(ctx, `SELECT Id FROM DisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?`, userID, itemID, client).Scan(&displayID); err != nil {
		return fmt.Errorf("query display preferences id: %w", err)
	}

	var homeSectionCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM HomeSection WHERE DisplayPreferencesId = ?`, displayID).Scan(&homeSectionCount); err != nil {
		return fmt.Errorf("count home sections: %w", err)
	}

	if homeSectionCount == 0 {
		for order, section := range defaultHomeSections {
			if _, err := tx.ExecContext(ctx, `INSERT INTO HomeSection (DisplayPreferencesId, "Order", Type) VALUES (?, ?, ?)`, displayID, order, homeSectionTypeValue(section)); err != nil {
				return fmt.Errorf("insert default home section %d: %w", order, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit defaults tx: %w", err)
	}
	return nil
}

func loadDisplayPreferences(ctx context.Context, db *sql.DB, userID, itemID, client string) (*models.DisplayPreferences, error) {
	row := db.QueryRowContext(
		ctx,
		`SELECT dp.ShowSidebar,
		        dp.ShowBackdrop,
		        dp.ScrollDirection,
		        COALESCE(dp.IndexBy, ''),
		        dp.SkipForwardLength,
		        dp.SkipBackwardLength,
		        dp.ChromecastVersion,
		        dp.EnableNextVideoInfoOverlay,
		        COALESCE(dp.DashboardTheme, ''),
		        COALESCE(dp.TvHome, ''),
		        idp.RememberIndexing,
		        COALESCE(idp.IndexBy, ''),
		        idp.RememberSorting,
		        COALESCE(idp.SortBy, 'SortName'),
		        idp.SortOrder
		   FROM DisplayPreferences dp
		   JOIN ItemDisplayPreferences idp
		     ON idp.UserId = dp.UserId
		    AND idp.ItemId = dp.ItemId
		    AND idp.Client = dp.Client
		  WHERE dp.UserId = ? AND dp.ItemId = ? AND dp.Client = ?
		  LIMIT 1`,
		userID,
		itemID,
		client,
	)

	var showSidebar int
	var showBackdrop int
	var scrollDirection int
	var displayIndexBy string
	var skipForward int
	var skipBackward int
	var chromecastVersion int
	var enableNextVideoInfoOverlay int
	var dashboardTheme string
	var tvHome string
	var rememberIndexing int
	var itemIndexBy string
	var rememberSorting int
	var sortBy string
	var sortOrder int
	if err := row.Scan(
		&showSidebar,
		&showBackdrop,
		&scrollDirection,
		&displayIndexBy,
		&skipForward,
		&skipBackward,
		&chromecastVersion,
		&enableNextVideoInfoOverlay,
		&dashboardTheme,
		&tvHome,
		&rememberIndexing,
		&itemIndexBy,
		&rememberSorting,
		&sortBy,
		&sortOrder,
	); err != nil {
		return nil, fmt.Errorf("scan display preferences: %w", err)
	}

	customPrefs := map[string]string{
		"chromecastVersion":          fmt.Sprintf("%d", chromecastVersion),
		"skipForwardLength":          fmt.Sprintf("%d", skipForward),
		"skipBackLength":             fmt.Sprintf("%d", skipBackward),
		"enableNextVideoInfoOverlay": fmt.Sprintf("%t", enableNextVideoInfoOverlay != 0),
	}
	if tvHome != "" {
		customPrefs["tvhome"] = tvHome
	}
	if dashboardTheme != "" {
		customPrefs["dashboardTheme"] = dashboardTheme
	}

	homeRows, err := db.QueryContext(ctx, `SELECT "Order", Type FROM HomeSection WHERE DisplayPreferencesId = (SELECT Id FROM DisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ?) ORDER BY "Order" ASC`, userID, itemID, client)
	if err != nil {
		return nil, fmt.Errorf("query home sections: %w", err)
	}
	defer homeRows.Close()

	homeSectionCount := 0
	for homeRows.Next() {
		var order int
		var sectionType int
		if err := homeRows.Scan(&order, &sectionType); err != nil {
			return nil, fmt.Errorf("scan home section: %w", err)
		}
		customPrefs[fmtSectionKey(order)] = homeSectionTypeName(sectionType)
		homeSectionCount++
	}
	if err := homeRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate home sections: %w", err)
	}
	if homeSectionCount == 0 {
		for order, section := range defaultHomeSections {
			customPrefs[fmtSectionKey(order)] = section
		}
	}

	customRows, err := db.QueryContext(ctx, `SELECT Key, COALESCE(Value, '') FROM CustomItemDisplayPreferences WHERE UserId = ? AND ItemId = ? AND Client = ? ORDER BY Key`, userID, itemID, client)
	if err != nil {
		return nil, fmt.Errorf("query custom display preferences: %w", err)
	}
	defer customRows.Close()

	for customRows.Next() {
		var key string
		var value string
		if err := customRows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("scan custom display preference: %w", err)
		}
		customPrefs[key] = value
	}
	if err := customRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate custom display preferences: %w", err)
	}

	return &models.DisplayPreferences{
		ID:                 itemID,
		SortBy:             sortBy,
		IndexBy:            firstNonEmpty(itemIndexBy, displayIndexBy),
		RememberIndexing:   rememberIndexing != 0,
		PrimaryImageHeight: defaultPrimaryImageSize,
		PrimaryImageWidth:  defaultPrimaryImageSize,
		CustomPrefs:        customPrefs,
		ScrollDirection:    scrollDirection,
		ShowBackdrop:       showBackdrop != 0,
		RememberSorting:    rememberSorting != 0,
		SortOrder:          sortOrder,
		ShowSidebar:        showSidebar != 0,
		Client:             client,
	}, nil
}

func mapKeys(input map[string]string) []string {
	result := make([]string, 0, len(input))
	for key := range input {
		result = append(result, key)
	}
	return result
}
