package metadata

import "testing"

func TestBuildMatchExtractsCredits(t *testing.T) {
	t.Parallel()

	payload := map[string]interface{}{
		"id":           float64(10),
		"title":        "Example Movie",
		"release_date": "2024-01-02",
		"overview":     "Plot",
		"vote_average": float64(8.3),
		"popularity":   float64(10),
		"genres":       []interface{}{map[string]interface{}{"name": "Action"}},
		"external_ids": map[string]interface{}{"imdb_id": "tt123"},
		"credits": map[string]interface{}{
			"cast": []interface{}{
				map[string]interface{}{"id": float64(100), "name": "Hero Actor", "character": "Hero", "order": float64(0)},
			},
			"crew": []interface{}{
				map[string]interface{}{"id": float64(200), "name": "Director Name", "job": "Director", "department": "Directing"},
				map[string]interface{}{"id": float64(300), "name": "Writer Name", "job": "Screenplay", "department": "Writing"},
			},
		},
	}

	match := buildMatch("movie", payload, 0.9)
	if match == nil {
		t.Fatal("expected match")
	}
	if len(match.People) != 3 {
		t.Fatalf("expected 3 people, got %d", len(match.People))
	}
	if match.People[0].Name != "Hero Actor" || match.People[0].Type != "Actor" {
		t.Fatalf("unexpected actor credit: %+v", match.People[0])
	}
	if match.People[1].Type != "Director" {
		t.Fatalf("unexpected director credit: %+v", match.People[1])
	}
	if match.People[2].Type != "Writer" {
		t.Fatalf("unexpected writer credit: %+v", match.People[2])
	}
}
