package discovery

import (
	"sort"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

const (
	recommendationTypeSimilarToRecentlyPlayed = "SimilarToRecentlyPlayed"
	recommendationTypeSimilarToLikedItem      = "SimilarToLikedItem"
)

type RecommendationSeed struct {
	Item       models.BaseItem
	Liked      bool
	PlayedAt   *time.Time
	CategoryID string
}

type scoredItem struct {
	item  models.BaseItem
	score int
}

func Similar(base models.BaseItem, candidates []models.BaseItem, limit int) []models.BaseItem {
	if limit <= 0 {
		limit = 12
	}

	baseClass := contentClass(base)
	if baseClass == "" {
		return nil
	}

	scored := make([]scoredItem, 0, len(candidates))
	seen := map[string]struct{}{}
	baseIdentity := contentIdentity(base)
	for _, candidate := range candidates {
		if !isCandidateEligible(baseClass, baseIdentity, candidate) {
			continue
		}
		score := similarityScore(base, candidate)
		if score <= 0 {
			continue
		}
		id := strings.TrimSpace(candidate.ID)
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		scored = append(scored, scoredItem{item: candidate, score: score})
	}

	sortScoredItems(scored)
	if len(scored) > limit {
		scored = scored[:limit]
	}

	items := make([]models.BaseItem, 0, len(scored))
	for _, candidate := range scored {
		items = append(items, candidate.item)
	}
	return items
}

func Recommendations(seeds []RecommendationSeed, candidates []models.BaseItem, categoryLimit, itemLimit int) []models.Recommendation {
	if categoryLimit <= 0 {
		categoryLimit = 6
	}
	if itemLimit <= 0 {
		itemLimit = 12
	}
	if len(seeds) == 0 || len(candidates) == 0 {
		return nil
	}

	sort.SliceStable(seeds, func(i, j int) bool {
		left := seeds[i]
		right := seeds[j]
		switch {
		case left.Liked != right.Liked:
			return left.Liked
		case left.PlayedAt != nil && right.PlayedAt != nil && !left.PlayedAt.Equal(*right.PlayedAt):
			return left.PlayedAt.After(*right.PlayedAt)
		case left.PlayedAt != nil:
			return true
		case right.PlayedAt != nil:
			return false
		default:
			return strings.ToLower(derefString(left.Item.Name)) < strings.ToLower(derefString(right.Item.Name))
		}
	})

	result := make([]models.Recommendation, 0, categoryLimit)
	consumed := map[string]struct{}{}
	for _, seed := range seeds {
		if len(result) >= categoryLimit {
			break
		}

		similar := Similar(seed.Item, candidates, itemLimit*2)
		if len(similar) == 0 {
			continue
		}

		items := make([]models.BaseItem, 0, itemLimit)
		for _, candidate := range similar {
			id := strings.TrimSpace(candidate.ID)
			if _, ok := consumed[id]; ok {
				continue
			}
			consumed[id] = struct{}{}
			items = append(items, candidate)
			if len(items) >= itemLimit {
				break
			}
		}
		if len(items) == 0 {
			continue
		}

		recommendationType := recommendationTypeSimilarToRecentlyPlayed
		if seed.Liked {
			recommendationType = recommendationTypeSimilarToLikedItem
		}

		result = append(result, models.Recommendation{
			CategoryID:         firstNonEmpty(seed.CategoryID, stableCategoryID(seed.Item.ID, recommendationType)),
			BaselineItemName:   derefString(seed.Item.Name),
			RecommendationType: recommendationType,
			Items:              items,
		})
	}

	return result
}

func contentClass(item models.BaseItem) string {
	itemType := strings.ToLower(strings.TrimSpace(derefString(item.Type)))
	switch itemType {
	case "movie", "video":
		return "movie"
	case "series", "episode", "season":
		return "series"
	default:
		return ""
	}
}

func contentIdentity(item models.BaseItem) string {
	switch contentClass(item) {
	case "series":
		if seriesID := strings.TrimSpace(derefString(item.SeriesID)); seriesID != "" {
			return seriesID
		}
	}
	return strings.TrimSpace(item.ID)
}

func isCandidateEligible(baseClass, baseIdentity string, candidate models.BaseItem) bool {
	if candidate.IsFolder && !strings.EqualFold(derefString(candidate.Type), "Series") {
		return false
	}
	if contentClass(candidate) != baseClass {
		return false
	}
	if contentIdentity(candidate) == baseIdentity {
		return false
	}
	switch baseClass {
	case "movie":
		return strings.EqualFold(derefString(candidate.Type), "Movie")
	case "series":
		return strings.EqualFold(derefString(candidate.Type), "Series")
	default:
		return false
	}
}

func similarityScore(base, candidate models.BaseItem) int {
	score := 0

	score += overlapScore(base.Genres, candidate.Genres, 36)
	score += overlapScore(base.Tags, candidate.Tags, 12)
	score += studioOverlapScore(base.Studios, candidate.Studios, 18)
	score += peopleOverlapScore(base.People, candidate.People, 14)

	if left, right := normalizedString(derefString(base.OfficialRating)), normalizedString(derefString(candidate.OfficialRating)); left != "" && left == right {
		score += 6
	}

	if left, right := derefInt(base.ProductionYear), derefInt(candidate.ProductionYear); left > 0 && right > 0 {
		diff := left - right
		if diff < 0 {
			diff = -diff
		}
		switch {
		case diff == 0:
			score += 8
		case diff <= 2:
			score += 5
		case diff <= 5:
			score += 2
		}
	}

	if left, right := derefFloat32(base.CommunityRating), derefFloat32(candidate.CommunityRating); left > 0 && right > 0 {
		delta := left - right
		if delta < 0 {
			delta = -delta
		}
		switch {
		case delta <= 0.25:
			score += 4
		case delta <= 0.75:
			score += 2
		}
	}

	if score == 0 {
		score += titleHintScore(base, candidate)
	}

	return score
}

func titleHintScore(base, candidate models.BaseItem) int {
	left := normalizedString(derefString(base.Name))
	right := normalizedString(derefString(candidate.Name))
	if left == "" || right == "" {
		return 0
	}
	leftTokens := tokenSet(left)
	rightTokens := tokenSet(right)
	shared := 0
	for token := range leftTokens {
		if _, ok := rightTokens[token]; ok {
			shared++
		}
	}
	return shared * 2
}

func overlapScore(left, right []string, perMatch int) int {
	if len(left) == 0 || len(right) == 0 || perMatch <= 0 {
		return 0
	}
	leftSet := stringSet(left)
	score := 0
	for _, value := range right {
		if _, ok := leftSet[normalizedString(value)]; ok {
			score += perMatch
		}
	}
	return score
}

func studioOverlapScore(left, right []models.NameIDPair, perMatch int) int {
	if len(left) == 0 || len(right) == 0 || perMatch <= 0 {
		return 0
	}
	leftSet := map[string]struct{}{}
	for _, value := range left {
		name := normalizedString(value.Name)
		if name != "" {
			leftSet[name] = struct{}{}
		}
	}
	score := 0
	for _, value := range right {
		if _, ok := leftSet[normalizedString(value.Name)]; ok {
			score += perMatch
		}
	}
	return score
}

func peopleOverlapScore(left, right []models.BaseItemPerson, perMatch int) int {
	if len(left) == 0 || len(right) == 0 || perMatch <= 0 {
		return 0
	}

	leftSet := map[string]struct{}{}
	for _, value := range left {
		key := normalizedString(firstNonEmpty(value.ID, value.Name))
		if key != "" {
			leftSet[key] = struct{}{}
		}
	}

	score := 0
	for _, value := range right {
		key := normalizedString(firstNonEmpty(value.ID, value.Name))
		if key == "" {
			continue
		}
		if _, ok := leftSet[key]; ok {
			score += perMatch
		}
	}
	return score
}

func sortScoredItems(items []scoredItem) {
	sort.SliceStable(items, func(i, j int) bool {
		switch {
		case items[i].score != items[j].score:
			return items[i].score > items[j].score
		case items[i].item.CommunityRating != nil && items[j].item.CommunityRating != nil && *items[i].item.CommunityRating != *items[j].item.CommunityRating:
			return *items[i].item.CommunityRating > *items[j].item.CommunityRating
		case items[i].item.PremiereDate != nil && items[j].item.PremiereDate != nil && !items[i].item.PremiereDate.Equal(*items[j].item.PremiereDate):
			return items[i].item.PremiereDate.After(*items[j].item.PremiereDate)
		default:
			return strings.ToLower(derefString(items[i].item.SortName)) < strings.ToLower(derefString(items[j].item.SortName))
		}
	})
}

func stableCategoryID(itemID, recommendationType string) string {
	return normalizedString(itemID + ":" + recommendationType)
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		if normalized := normalizedString(value); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	return result
}

func tokenSet(value string) map[string]struct{} {
	fields := strings.Fields(value)
	result := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		field = normalizedString(field)
		if field != "" {
			result[field] = struct{}{}
		}
	}
	return result
}

func normalizedString(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func derefInt(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func derefFloat32(value *float32) float32 {
	if value == nil {
		return 0
	}
	return *value
}
