package api

import (
	"testing"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func TestRecommendationSectionTitleUsesPlayedCopy(t *testing.T) {
	t.Parallel()

	title := recommendationSectionTitle(models.Recommendation{
		BaselineItemName:   "Dark",
		RecommendationType: "SimilarToRecentlyPlayed",
	})

	if title != "Porque você assistiu Dark" {
		t.Fatalf("title = %q", title)
	}
}

func TestRecommendationSectionTitleUsesLikedCopy(t *testing.T) {
	t.Parallel()

	title := recommendationSectionTitle(models.Recommendation{
		BaselineItemName:   "Arcane",
		RecommendationType: "SimilarToLikedItem",
	})

	if title != "Baseado em Arcane" {
		t.Fatalf("title = %q", title)
	}
}

func TestRecommendationSectionTitleFallsBackWhenBaselineMissing(t *testing.T) {
	t.Parallel()

	title := recommendationSectionTitle(models.Recommendation{})

	if title != "Recomendados para você" {
		t.Fatalf("title = %q", title)
	}
}
