package discovery

import (
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func TestSimilarReturnsHighestScoringMatches(t *testing.T) {
	t.Parallel()

	base := movie("base", "Interstellar", []string{"Sci-Fi", "Drama"}, []string{"Warner"}, []string{"space"}, 2014)
	candidates := []models.BaseItem{
		movie("exact-genre", "Arrival", []string{"Sci-Fi", "Drama"}, []string{"Paramount"}, []string{"space"}, 2016),
		movie("shared-studio", "Tenet", []string{"Sci-Fi"}, []string{"Warner"}, nil, 2020),
		movie("weak", "The Notebook", []string{"Romance"}, []string{"New Line"}, nil, 2004),
		series("wrong-type", "Dark", []string{"Sci-Fi"}, []string{"Netflix"}, nil, 2017),
	}

	got := Similar(base, candidates, 2)
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].ID != "exact-genre" {
		t.Fatalf("got[0].ID = %q, want exact-genre", got[0].ID)
	}
	if got[1].ID != "shared-studio" {
		t.Fatalf("got[1].ID = %q, want shared-studio", got[1].ID)
	}
}

func TestRecommendationsGroupsPlayedAndLikedSeeds(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 4, 12, 0, 0, 0, time.UTC)
	basePlayed := movie("played", "Duna", []string{"Sci-Fi"}, []string{"Warner"}, nil, 2021)
	baseLiked := movie("liked", "Blade Runner 2049", []string{"Sci-Fi"}, []string{"Sony"}, nil, 2017)
	candidates := []models.BaseItem{
		movie("cand-a", "Arrival", []string{"Sci-Fi"}, []string{"Paramount"}, nil, 2016),
		movie("cand-b", "Tenet", []string{"Sci-Fi"}, []string{"Warner"}, nil, 2020),
		movie("cand-c", "Looper", []string{"Sci-Fi"}, []string{"Sony"}, nil, 2012),
	}

	got := Recommendations([]RecommendationSeed{
		{Item: basePlayed, PlayedAt: &now, CategoryID: "played:1"},
		{Item: baseLiked, Liked: true, CategoryID: "liked:1"},
	}, candidates, 4, 2)

	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].RecommendationType != recommendationTypeSimilarToLikedItem {
		t.Fatalf("got[0].RecommendationType = %q, want %q", got[0].RecommendationType, recommendationTypeSimilarToLikedItem)
	}
	if got[1].RecommendationType != recommendationTypeSimilarToRecentlyPlayed {
		t.Fatalf("got[1].RecommendationType = %q, want %q", got[1].RecommendationType, recommendationTypeSimilarToRecentlyPlayed)
	}
	if len(got[0].Items) == 0 || len(got[1].Items) == 0 {
		t.Fatal("expected recommendation groups to contain items")
	}
	if got[0].Items[0].ID == got[1].Items[0].ID {
		t.Fatal("expected recommendation groups to deduplicate consumed items")
	}
}

func TestSimilarUsesSharedPeopleAsSignal(t *testing.T) {
	t.Parallel()

	base := movie("base", "Interstellar", []string{"Sci-Fi"}, []string{"Warner"}, nil, 2014)
	base.People = []models.BaseItemPerson{{Name: "Matthew McConaughey", ID: "person:matthew", Type: "Actor"}}

	peopleMatch := movie("people", "Mud", []string{"Drama"}, []string{"Lionsgate"}, nil, 2012)
	peopleMatch.People = []models.BaseItemPerson{{Name: "Matthew McConaughey", ID: "person:matthew", Type: "Actor"}}

	weakMatch := movie("weak", "The Notebook", []string{"Romance"}, []string{"New Line"}, nil, 2004)

	got := Similar(base, []models.BaseItem{weakMatch, peopleMatch}, 2)
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	if got[0].ID != "people" {
		t.Fatalf("got[0].ID = %q, want people", got[0].ID)
	}
}

func movie(id, name string, genres, studios, tags []string, year int) models.BaseItem {
	return models.BaseItem{
		ID:             id,
		Name:           stringPtr(name),
		Type:           stringPtr("Movie"),
		MediaType:      stringPtr("Video"),
		Genres:         genres,
		Studios:        studioPairs(studios),
		Tags:           tags,
		ProductionYear: intPtr(year),
		SortName:       stringPtr(name),
	}
}

func series(id, name string, genres, studios, tags []string, year int) models.BaseItem {
	return models.BaseItem{
		ID:             id,
		Name:           stringPtr(name),
		Type:           stringPtr("Series"),
		MediaType:      stringPtr("Video"),
		IsFolder:       true,
		Genres:         genres,
		Studios:        studioPairs(studios),
		Tags:           tags,
		ProductionYear: intPtr(year),
		SortName:       stringPtr(name),
	}
}

func studioPairs(values []string) []models.NameIDPair {
	result := make([]models.NameIDPair, 0, len(values))
	for _, value := range values {
		result = append(result, models.NameIDPair{Name: value, ID: value})
	}
	return result
}

func stringPtr(value string) *string {
	return &value
}

func intPtr(value int) *int {
	return &value
}
