package userstate

import (
	"crypto/md5"
	"database/sql"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"
)

const (
	defaultPrimaryImageSize = 250
	defaultSkipForwardMs    = 30000
	defaultSkipBackwardMs   = 10000
	resumeMinPercent        = 0.1
	resumeMaxPercent        = 95.0
	resumeMinPositionTicks  = int64(5 * 10_000_000)
	placeholderItemID       = "00000000-0000-0000-0000-000000000001"
)

var defaultHomeSections = []string{
	"smalllibrarytiles",
	"resume",
	"nextup",
	"latestmedia",
	"none",
	"none",
	"none",
	"none",
}

func displayPreferencesItemID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := uuid.Parse(raw); err == nil {
		return strings.ToUpper(parsed.String())
	}

	encoded := utf16.Encode([]rune(raw))
	bytes := make([]byte, len(encoded)*2)
	for i, value := range encoded {
		binary.LittleEndian.PutUint16(bytes[i*2:], value)
	}

	sum := md5.Sum(bytes)
	id, err := uuid.FromBytes(sum[:])
	if err != nil {
		return ""
	}
	return strings.ToUpper(id.String())
}

func homeSectionTypeValue(name string) int {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "smalllibrarytiles":
		return 1
	case "librarybuttons":
		return 2
	case "activerecordings":
		return 3
	case "resume":
		return 4
	case "resumeaudio":
		return 5
	case "latestmedia":
		return 6
	case "nextup":
		return 7
	case "livetv":
		return 8
	case "resumebook":
		return 9
	default:
		return 0
	}
}

func homeSectionTypeName(value int) string {
	switch value {
	case 1:
		return "smalllibrarytiles"
	case 2:
		return "librarybuttons"
	case 3:
		return "activerecordings"
	case 4:
		return "resume"
	case 5:
		return "resumeaudio"
	case 6:
		return "latestmedia"
	case 7:
		return "nextup"
	case 8:
		return "livetv"
	case 9:
		return "resumebook"
	default:
		return "none"
	}
}

func parseLegacyTimestamp(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}

	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.9999999",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseIntOrDefault(value string, fallback int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func parseBoolOrDefault(value string, fallback bool) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func normalizeClient(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "emby"
	}
	return value
}

func canonicalGUID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if parsed, err := uuid.Parse(value); err == nil {
		return strings.ToUpper(parsed.String())
	}
	return strings.ToUpper(value)
}

func isPlaceholderItemID(value string) bool {
	return canonicalGUID(value) == placeholderItemID
}

func compareNullableInt(left, right *int) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return -1
	}
	if right == nil {
		return 1
	}
	if *left < *right {
		return -1
	}
	if *left > *right {
		return 1
	}
	return 0
}

func sanitizeCustomPrefsForStorage(input map[string]string) map[string]string {
	result := make(map[string]string, len(input))
	for key, value := range input {
		normalizedKey := strings.TrimSpace(key)
		switch {
		case normalizedKey == "":
			continue
		case strings.EqualFold(normalizedKey, "chromecastVersion"),
			strings.EqualFold(normalizedKey, "skipForwardLength"),
			strings.EqualFold(normalizedKey, "skipBackLength"),
			strings.EqualFold(normalizedKey, "skipBackwardLength"),
			strings.EqualFold(normalizedKey, "enableNextVideoInfoOverlay"),
			strings.EqualFold(normalizedKey, "tvhome"),
			strings.EqualFold(normalizedKey, "dashboardTheme"),
			strings.HasPrefix(strings.ToLower(normalizedKey), "homesection"):
			continue
		default:
			result[normalizedKey] = value
		}
	}
	return result
}

func collectHomeSections(customPrefs map[string]string) []string {
	sections := make([]string, len(defaultHomeSections))
	copy(sections, defaultHomeSections)

	for key, value := range customPrefs {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if !strings.HasPrefix(normalized, "homesection") {
			continue
		}
		order, err := strconv.Atoi(strings.TrimPrefix(normalized, "homesection"))
		if err != nil || order < 0 || order >= len(sections) {
			continue
		}
		sections[order] = strings.ToLower(strings.TrimSpace(value))
		if sections[order] == "" {
			sections[order] = defaultHomeSections[order]
		}
	}

	return sections
}

func paginate[T any](items []T, startIndex, limit int) []T {
	if startIndex < 0 {
		startIndex = 0
	}
	if limit <= 0 {
		limit = len(items)
	}
	if startIndex > len(items) {
		startIndex = len(items)
	}
	endIndex := startIndex + limit
	if endIndex > len(items) {
		endIndex = len(items)
	}
	return items[startIndex:endIndex]
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func normalizeItemType(value string) string {
	value = strings.TrimSpace(value)
	switch {
	case strings.HasSuffix(value, ".Movies.Movie"):
		return "Movie"
	case strings.HasSuffix(value, ".TV.Series"):
		return "Series"
	case strings.HasSuffix(value, ".TV.Season"):
		return "Season"
	case strings.HasSuffix(value, ".TV.Episode"):
		return "Episode"
	case strings.HasSuffix(value, ".CollectionFolder"):
		return "CollectionFolder"
	case strings.HasSuffix(value, ".Folder"):
		return "Folder"
	}
	if value == "" {
		return ""
	}
	parts := strings.Split(value, ".")
	return strings.TrimSpace(parts[len(parts)-1])
}

func matchesQuerySet(value string, filter map[string]struct{}, defaultWhenEmpty bool) bool {
	if len(filter) == 0 {
		return defaultWhenEmpty
	}
	_, ok := filter[strings.ToLower(strings.TrimSpace(value))]
	return ok
}

func matchesSearchTerms(searchTerm string, values ...string) bool {
	if searchTerm == "" {
		return true
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(strings.TrimSpace(value)), searchTerm) {
			return true
		}
	}
	return false
}

func rollback(tx *sql.Tx) {
	if tx != nil {
		_ = tx.Rollback()
	}
}

func sortStableStrings(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	return result
}

func fmtSectionKey(order int) string {
	return fmt.Sprintf("homesection%d", order)
}
