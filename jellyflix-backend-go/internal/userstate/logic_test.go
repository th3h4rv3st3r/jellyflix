package userstate

import (
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func TestCollectHomeSectionsPreservesDefaultsAndOverridesKnownSlots(t *testing.T) {
	t.Parallel()

	sections := collectHomeSections(map[string]string{
		"homesection1": "nextup",
		"homesection3": "resume",
	})

	if got, want := sections[0], "smalllibrarytiles"; got != want {
		t.Fatalf("sections[0] = %q, want %q", got, want)
	}
	if got, want := sections[1], "nextup"; got != want {
		t.Fatalf("sections[1] = %q, want %q", got, want)
	}
	if got, want := sections[3], "resume"; got != want {
		t.Fatalf("sections[3] = %q, want %q", got, want)
	}
}

func TestSelectNextUpCandidateReturnsCurrentEpisodeWhenResumableEnabled(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	episodes := []episodeRecord{
		{ItemID: "EP1", Name: "Episode 1", ParentIndexNumber: intPtr(1), IndexNumber: intPtr(1)},
		{
			ItemID:            "EP2",
			Name:              "Episode 2",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(2),
			LastActivity:      &now,
			UserData:          models.UserItemData{ItemID: "EP2", PlaybackPositionTicks: 120, Played: false},
		},
		{ItemID: "EP3", Name: "Episode 3", ParentIndexNumber: intPtr(1), IndexNumber: intPtr(3)},
	}

	candidate, activity := selectNextUpCandidate(episodes, true, false, time.Time{})
	if candidate == nil || candidate.ItemID != "EP2" {
		t.Fatalf("candidate = %#v, want EP2", candidate)
	}
	if activity == nil || !activity.Equal(now) {
		t.Fatalf("activity = %#v, want %v", activity, now)
	}
}

func TestSelectNextUpCandidateAdvancesWhenResumableDisabled(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	episodes := []episodeRecord{
		{ItemID: "EP1", Name: "Episode 1", ParentIndexNumber: intPtr(1), IndexNumber: intPtr(1), UserData: models.UserItemData{ItemID: "EP1", Played: true}},
		{
			ItemID:            "EP2",
			Name:              "Episode 2",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(2),
			LastActivity:      &now,
			UserData:          models.UserItemData{ItemID: "EP2", PlaybackPositionTicks: 120, Played: false},
		},
		{ItemID: "EP3", Name: "Episode 3", ParentIndexNumber: intPtr(1), IndexNumber: intPtr(3)},
	}

	candidate, _ := selectNextUpCandidate(episodes, false, false, time.Time{})
	if candidate == nil || candidate.ItemID != "EP3" {
		t.Fatalf("candidate = %#v, want EP3", candidate)
	}
}

func TestSelectNextUpCandidateReturnsLatestEpisodeWhenExplicitlyMarkedUnplayed(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 4, 12, 0, 0, 0, time.UTC)
	older := now.Add(-2 * time.Hour)
	episodes := []episodeRecord{
		{
			ItemID:            "EP1",
			Name:              "Episode 1",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(1),
			LastActivity:      &older,
			UserData:          models.UserItemData{ItemID: "EP1", Played: true, PlayCount: 1},
		},
		{
			ItemID:            "EP2",
			Name:              "Episode 2",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(2),
			LastActivity:      &now,
			UserData:          models.UserItemData{ItemID: "EP2", Played: false, PlayCount: 0, PlaybackPositionTicks: 0},
		},
		{
			ItemID:            "EP3",
			Name:              "Episode 3",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(3),
			UserData:          models.UserItemData{ItemID: "EP3", Played: false, PlayCount: 0},
		},
	}

	candidate, activity := selectNextUpCandidate(episodes, false, false, time.Time{})
	if candidate == nil || candidate.ItemID != "EP2" {
		t.Fatalf("candidate = %#v, want EP2", candidate)
	}
	if activity == nil || !activity.Equal(now) {
		t.Fatalf("activity = %#v, want %v", activity, now)
	}
}

func TestSelectNextUpCandidateUsesFurthestWatchedEpisodeAsAnchor(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 4, 14, 0, 0, 0, time.UTC)
	older := now.Add(-4 * time.Hour)
	episodes := []episodeRecord{
		{
			ItemID:            "EP1",
			Name:              "Episode 1",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(1),
			LastActivity:      &older,
			UserData:          models.UserItemData{ItemID: "EP1", Played: true, PlayCount: 1},
		},
		{
			ItemID:            "EP2",
			Name:              "Episode 2",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(2),
			LastActivity:      &now,
			UserData:          models.UserItemData{ItemID: "EP2", Played: false, PlayCount: 0},
		},
		{
			ItemID:            "EP3",
			Name:              "Episode 3",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(3),
			LastActivity:      &older,
			UserData:          models.UserItemData{ItemID: "EP3", Played: true, PlayCount: 1},
		},
		{
			ItemID:            "EP4",
			Name:              "Episode 4",
			ParentIndexNumber: intPtr(1),
			IndexNumber:       intPtr(4),
			UserData:          models.UserItemData{ItemID: "EP4", Played: false, PlayCount: 0},
		},
	}

	candidate, activity := selectNextUpCandidate(episodes, false, false, time.Time{})
	if candidate == nil || candidate.ItemID != "EP4" {
		t.Fatalf("candidate = %#v, want EP4", candidate)
	}
	if activity == nil || !activity.Equal(older) {
		t.Fatalf("activity = %#v, want %v", activity, older)
	}
}

func TestCollapseUserDataRowsPrefersLatestDirectEntryPerItem(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 4, 1, 0, 0, 0, time.UTC)
	older := now.Add(-2 * time.Hour)

	rows := collapseUserDataRows([]rawUserDataRecord{
		{
			ItemID:           placeholderItemID,
			CustomDataKey:    "72775001001",
			Type:             "MediaBrowser.Controller.Entities.TV.Episode",
			PlaybackPosition: 700,
		},
		{
			ItemID:         "05AD53EF-9F6C-72BF-E0BD-3D57B733E6C6",
			CustomDataKey:  "72775001001",
			Type:           "MediaBrowser.Controller.Entities.TV.Episode",
			PlayCount:      1,
			LastPlayedDate: &older,
		},
		{
			ItemID:           "05AD53EF-9F6C-72BF-E0BD-3D57B733E6C6",
			CustomDataKey:    "05ad53ef-9f6c-72bf-e0bd-3d57b733e6c6",
			Type:             "MediaBrowser.Controller.Entities.TV.Episode",
			PlayCount:        3,
			PlaybackPosition: 1200,
			LastPlayedDate:   &now,
		},
	})

	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1", len(rows))
	}
	if got, want := rows[0].ItemID, "05AD53EF-9F6C-72BF-E0BD-3D57B733E6C6"; got != want {
		t.Fatalf("rows[0].ItemID = %q, want %q", got, want)
	}
	if got, want := rows[0].PlayCount, 3; got != want {
		t.Fatalf("rows[0].PlayCount = %d, want %d", got, want)
	}
	if got, want := rows[0].PlaybackPosition, int64(1200); got != want {
		t.Fatalf("rows[0].PlaybackPosition = %d, want %d", got, want)
	}
	if rows[0].LastPlayedDate == nil || !rows[0].LastPlayedDate.Equal(now) {
		t.Fatalf("rows[0].LastPlayedDate = %#v, want %v", rows[0].LastPlayedDate, now)
	}
}

func TestMapUserDataRecordPreservesResolvedCustomKey(t *testing.T) {
	t.Parallel()

	record := rawUserDataRecord{
		ItemID:        "05AD53EF-9F6C-72BF-E0BD-3D57B733E6C6",
		CustomDataKey: "72775001001",
	}

	data := mapUserDataRecord(record)
	if got, want := data.Key, "72775001001"; got != want {
		t.Fatalf("data.Key = %q, want %q", got, want)
	}
}

func intPtr(value int) *int {
	return &value
}
