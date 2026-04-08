package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func requestedUserID(r *http.Request) string {
	return strings.TrimSpace(firstNonEmpty(r.PathValue("userId"), queryValueAny(r, "UserId", "userId")))
}

func queryValueAny(r *http.Request, keys ...string) string {
	query := r.URL.Query()
	for _, key := range keys {
		if value := strings.TrimSpace(query.Get(key)); value != "" {
			return value
		}
	}
	return ""
}

func queryList(r *http.Request, keys ...string) []string {
	query := r.URL.Query()
	seen := map[string]struct{}{}
	var result []string
	for _, key := range keys {
		for _, raw := range query[key] {
			for _, value := range strings.Split(raw, ",") {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				normalized := strings.ToLower(value)
				if _, ok := seen[normalized]; ok {
					continue
				}
				seen[normalized] = struct{}{}
				result = append(result, value)
			}
		}
	}
	return result
}

func querySet(r *http.Request, keys ...string) map[string]struct{} {
	values := queryList(r, keys...)
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[strings.ToLower(value)] = struct{}{}
	}
	return result
}

func parseIntQuery(r *http.Request, fallback int, keys ...string) int {
	value := queryValueAny(r, keys...)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func parseOptionalIntQuery(r *http.Request, keys ...string) (*int, error) {
	value := queryValueAny(r, keys...)
	if value == "" {
		return nil, nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func parseBoolQuery(r *http.Request, fallback bool, keys ...string) bool {
	value := strings.ToLower(queryValueAny(r, keys...))
	switch value {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return fallback
	}
}

func parseTimestampQuery(r *http.Request, keys ...string) (time.Time, bool) {
	value := queryValueAny(r, keys...)
	if value == "" {
		return time.Time{}, false
	}

	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, false
	}
	return parsed.UTC(), true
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

func firstNonNilInt(values ...*int) int {
	for _, value := range values {
		if value != nil {
			return *value
		}
	}
	return 0
}
