package overrides

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Rule defines a single override entry matching files by glob pattern.
type Rule struct {
	Match         string                       `json:"match"`
	MediaType     string                       `json:"media_type,omitempty"`
	Title         string                       `json:"title,omitempty"`
	TmdbID        int                          `json:"tmdb_id,omitempty"`
	Season        *int                         `json:"season,omitempty"`
	EpisodeOffset *int                         `json:"episode_offset,omitempty"`
	EpisodeMap    map[string]map[string]int     `json:"episode_map,omitempty"`
}

// Parsed holds the effective parsed name after overrides are applied.
type Parsed struct {
	Title           string
	Year            int
	MediaType       string
	Season          int
	Episode         int
	EpisodeEnd      int
	AbsoluteEpisode int
}

// Resolver loads and applies override rules from a JSON file.
type Resolver struct {
	rules []Rule
}

// NewResolver creates an override resolver from a JSON file.
// If the file doesn't exist, an empty resolver is returned.
func NewResolver(path string) *Resolver {
	r := &Resolver{}
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" {
		return r
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if ext != ".json" && ext != ".yaml" && ext != ".yml" {
		return r
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return r
	}

	var payload struct {
		Rules []Rule `json:"rules" yaml:"rules"`
	}
	if ext == ".json" {
		if err := json.Unmarshal(data, &payload); err != nil {
			return r
		}
	} else {
		// YAML support without introducing unsafe file loading behavior elsewhere.
		if err := yaml.Unmarshal(data, &payload); err != nil {
			return r
		}
	}
	r.rules = payload.Rules
	return r
}

// Match finds the first override rule that matches the given relative path.
func (r *Resolver) Match(relativePath string) *Rule {
	normalized := strings.ReplaceAll(relativePath, "\\", "/")
	for i := range r.rules {
		if globMatch(normalized, r.rules[i].Match) {
			return &r.rules[i]
		}
	}
	return nil
}

// Apply modifies a Parsed struct according to a matched rule.
func (r *Resolver) Apply(p Parsed, rule *Rule) Parsed {
	if rule == nil {
		return p
	}

	if rule.Title != "" {
		p.Title = rule.Title
	}
	if rule.MediaType != "" {
		p.MediaType = rule.MediaType
	}
	if rule.Season != nil {
		p.Season = *rule.Season
		if p.AbsoluteEpisode > 0 && p.Episode == 0 {
			p.Episode = p.AbsoluteEpisode
		}
	}

	// Episode map: absolute episode → (season, episode).
	if p.AbsoluteEpisode > 0 && len(rule.EpisodeMap) > 0 {
		key := strconv.Itoa(p.AbsoluteEpisode)
		if mapped, ok := rule.EpisodeMap[key]; ok {
			if s, ok := mapped["season"]; ok {
				p.Season = s
			}
			if e, ok := mapped["episode"]; ok {
				p.Episode = e
			}
			if rule.MediaType != "" {
				p.MediaType = rule.MediaType
			} else {
				p.MediaType = "tv"
			}
		}
	}

	// Episode offset.
	if rule.EpisodeOffset != nil {
		offset := *rule.EpisodeOffset
		if p.Episode > 0 {
			p.Episode += offset
		} else if p.AbsoluteEpisode > 0 {
			p.Episode = p.AbsoluteEpisode + offset
		}
	}

	return p
}

// globMatch applies case-insensitive slash-based pattern matching.
func globMatch(name, pattern string) bool {
	normalizedName := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	normalizedPattern := strings.ToLower(strings.ReplaceAll(pattern, "\\", "/"))
	matched, err := path.Match(normalizedPattern, normalizedName)
	if err != nil {
		return false
	}
	return matched
}

// HasRules returns true if there are any override rules loaded.
func (r *Resolver) HasRules() bool {
	return len(r.rules) > 0
}

// ExampleFile returns the path convention for the overrides file.
func ExampleFile() string {
	return filepath.Join(".", "overrides.json")
}
