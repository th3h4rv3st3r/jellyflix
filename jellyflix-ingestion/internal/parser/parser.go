package parser

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// MediaType classifies a parsed filename.
type MediaType string

const (
	MediaTypeMovie MediaType = "movie"
	MediaTypeTV    MediaType = "tv"
	MediaTypeAnime MediaType = "anime"
)

// ParsedMedia holds the structured result of parsing a media filename.
type ParsedMedia struct {
	Title           string
	Year            int
	Type            MediaType
	Season          int
	Episode         int
	EpisodeEnd      int
	AbsoluteEpisode int
	CleanedName     string
	Confidence      float64
}

// Compiled patterns — ported directly from the Python jellymeta naming.py.
var (
	noisePatterns = compileNoise()
	promoPatterns = compilePromo()

	domainRe     = regexp.MustCompile(`(?i)\b(?:https?://)?(?:www\.)?[a-z0-9][a-z0-9.-]+\.[a-z]{2,}(?:/[^\s]*)?\b`)
	bracketRe    = regexp.MustCompile(`[\[\(\{](.*?)[\]\)\}]`)
	tokenRe      = regexp.MustCompile(`(?i)[a-z0-9]+`)
	seasonPackRe = regexp.MustCompile(`(?i)\b(?:\d{1,2}\s*(?:ª|a)?\s*temporada(?:\s+completa)?|temporada\s*\d{1,2}(?:\s+completa)?|season\s*\d{1,2})\b`)
	yearRe       = regexp.MustCompile(`\b(19\d{2}|20\d{2}|21\d{2})\b`)

	seriesRe   = regexp.MustCompile(`(?i)\bS\s*(?P<season>\d{1,2})\s*[._-]?\s*E\s*(?P<episode>\d{1,4})(?:\s*[-E]\s*(?P<episode_end>\d{1,4}))?\b`)
	seriesXRe  = regexp.MustCompile(`(?i)\b(?P<season>\d{1,2})\s*x\s*(?P<episode>\d{1,4})(?:-(?P<episode_end>\d{1,4}))?\b`)
	animeAbsRe = regexp.MustCompile(`(?i)(?:^|[\s._-])(?:ep|episode|ep\.|epis[oó]dio)\s*0*(?P<episode>\d{1,4})(?:v\d)?(?:$|[\s._-])`)

	numLetterBoundary = regexp.MustCompile(`(?i)\b(\d{1,4})([a-z])`)
	letterNumBoundary = regexp.MustCompile(`(?i)([a-z])(\d{1,4})\b`)
	dashSpaceRe       = regexp.MustCompile(`\s+-\s+`)
	multiSpaceRe      = regexp.MustCompile(`\s+`)
)

var noiseTokens = []string{
	`\b(?:ups?(?:caled?)?)?2160p\b`, `\b(?:ups?(?:caled?)?)?1080p\b`,
	`\b(?:ups?(?:caled?)?)?720p\b`, `\b(?:ups?(?:caled?)?)?480p\b`,
	`\bbluray\b`, `\bbrrip\b`, `\bweb[-_. ]?dl\b`, `\bwebrip\b`, `\bhdtv\b`,
	`\bremux\b`, `\bx264\b`, `\bx265\b`, `\bh\.?264\b`, `\bh\.?265\b`,
	`\bhevc\b`, `\baac\b`, `\bac3\b`, `\bdts(?:[-_. ]?hd)?\b`,
	`\btruehd\b`, `\batmos\b`, `\bdual(?:[-_. ]?audio)?\b`,
	`\bmulti\b`, `\bleg(?:endado)?\b`, `\bdublado\b`, `\bproper\b`,
	`\brepack\b`, `\bextended\b`, `\buncut\b`, `\bimax\b`,
	`\b10bit\b`, `\bhdr\b`, `\bhdr10(?:\+)?\b`, `\bdv\b`,
	`\bdolby[-_. ]?vision\b`, `\bddp(?:[ ._-]?(?:2[ ._-]0|5[ ._-]1|7[ ._-]1))?\b`,
	`\beac3\b`, `\b(?:2[ ._-]0|5[ ._-]1|7[ ._-]1)\b`,
	`\bsubs?\b`, `\binternal\b`,
	`\bsem[-_. ]?intro\b`, `\bno[-_. ]?intro\b`, `\bintro[-_. ]?removid[ao]\b`,
}

func compileNoise() []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, 0, len(noiseTokens))
	for _, p := range noiseTokens {
		patterns = append(patterns, regexp.MustCompile("(?i)"+p))
	}
	return patterns
}

func compilePromo() []*regexp.Regexp {
	promos := []string{
		`(?i)\bbaixe\b.*$`,
		`(?i)\bbaixado\b.*$`,
		`(?i)\bdownload(?:ed)?\b.*$`,
		`(?i)\bvisit(?:e)?\b.*$`,
		`(?i)\bacesse\b.*$`,
		`(?i)\b(?:bludv|comandotorrents\w*)\b.*$`,
		`(?i)\bgrupo do telegram\b.*$`,
		`(?i)\bdiscord\b.*$`,
		`(?i)\bsite oficial\b.*$`,
		// Brazilian release groups and sites
		`(?i)\bwww\.[a-z0-9.-]+\b`,
		`(?i)\b[a-z0-9-]*filmes[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*torrent[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*dublado[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*legendado[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*pirate[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*wolver[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]*thepirate[a-z0-9.-]*\b`,
		`(?i)\b[a-z0-9-]+\.com\b`,
		`(?i)\b[a-z0-9-]+\.net\b`,
		`(?i)\b[a-z0-9-]+\.org\b`,
	}
	patterns := make([]*regexp.Regexp, 0, len(promos))
	for _, p := range promos {
		patterns = append(patterns, regexp.MustCompile(p))
	}
	return patterns
}

// Parse takes a filename (without directory path) and extracts structured media metadata.
func Parse(filename string) ParsedMedia {
	ext := strings.ToLower(fileExt(filename))
	var stem string
	if _, ok := videoExts[ext]; ok {
		stem = filename[:len(filename)-len(ext)]
	} else {
		stem = filename
	}

	stem = cleanStem(stem)
	stem, _ = stripNoise(stem)

	result := ParsedMedia{
		Type:       MediaTypeMovie,
		Confidence: 0.8,
	}

	// Try SxxExx or NxNN patterns.
	if m := findNamedGroups(seriesRe, stem); m != nil {
		result.Type = MediaTypeTV
		result.Season = atoi(m["season"])
		result.Episode = atoi(m["episode"])
		if v, ok := m["episode_end"]; ok && v != "" {
			result.EpisodeEnd = atoi(v)
		}
		stem = normalizeSpace(stem[:seriesRe.FindStringIndex(stem)[0]] + " " + stem[seriesRe.FindStringIndex(stem)[1]:])
		result.Confidence = 0.9
	} else if m := findNamedGroups(seriesXRe, stem); m != nil {
		result.Type = MediaTypeTV
		result.Season = atoi(m["season"])
		result.Episode = atoi(m["episode"])
		if v, ok := m["episode_end"]; ok && v != "" {
			result.EpisodeEnd = atoi(v)
		}
		loc := seriesXRe.FindStringIndex(stem)
		stem = normalizeSpace(stem[:loc[0]] + " " + stem[loc[1]:])
		result.Confidence = 0.85
	} else {
		// Try year extraction first.
		if ym := yearRe.FindStringSubmatch(stem); ym != nil {
			result.Year = atoi(ym[1])
			loc := yearRe.FindStringIndex(stem)
			stem = normalizeSpace(stem[:loc[0]] + " " + stem[loc[1]:])
		}

		// Try anime absolute numbering.
		if matches := animeAbsRe.FindAllStringSubmatchIndex(stem, -1); len(matches) > 0 {
			last := matches[len(matches)-1]
			epStr := stem[last[2]:last[3]]
			ep := atoi(epStr)
			result.Type = MediaTypeAnime
			result.AbsoluteEpisode = ep
			result.Episode = ep
			stem = normalizeSpace(stem[:last[0]] + " " + stem[last[1]:])
			result.Confidence = 0.7 // Anime naming is inherently ambiguous
		}
	}

	// Second pass for year if not found above.
	if result.Type != MediaTypeTV && result.Year == 0 {
		if ym := yearRe.FindStringSubmatch(stem); ym != nil {
			result.Year = atoi(ym[1])
			loc := yearRe.FindStringIndex(stem)
			stem = normalizeSpace(stem[:loc[0]] + " " + stem[loc[1]:])
		}
	}

	title := stem
	if title == "" {
		title = cleanStem(filename)
	}

	result.Title = title
	result.CleanedName = title

	// Lower confidence for very short or very generic titles.
	if len(title) < 3 {
		result.Confidence = 0.3
	}

	return result
}

func cleanStem(stem string) string {
	v := stem

	// Run promo patterns FIRST (before replacing dots/underscores).
	// This catches things like "WOLVERDONFILMES.COM" before it becomes "WOLVERDONFILMES COM".
	for _, p := range promoPatterns {
		v = p.ReplaceAllString(v, " ")
	}

	// Remove domains that might have been missed.
	v = domainRe.ReplaceAllString(v, " ")

	// Now replace dots and underscores with spaces.
	v = strings.ReplaceAll(v, "_", " ")
	v = strings.ReplaceAll(v, ".", " ")

	// Separate digits from letters at word boundaries.
	v = numLetterBoundary.ReplaceAllString(v, "$1 $2")
	v = letterNumBoundary.ReplaceAllString(v, "$1 $2")

	// Handle bracketed groups.
	v = bracketRe.ReplaceAllStringFunc(v, func(match string) string {
		inner := match[1 : len(match)-1]
		inner = normalizeSpace(inner)
		if isGarbageBracket(inner) {
			return " "
		}
		return " " + inner + " "
	})

	v = dashSpaceRe.ReplaceAllString(v, " ")
	v = seasonPackRe.ReplaceAllString(v, " ")
	return normalizeSpace(v)
}

func stripNoise(name string) (string, []string) {
	var tokens []string
	cleaned := name
	for _, re := range noisePatterns {
		matches := re.FindAllString(cleaned, -1)
		tokens = append(tokens, matches...)
		cleaned = re.ReplaceAllString(cleaned, " ")
	}
	return normalizeSpace(cleaned), tokens
}

func isGarbageBracket(inner string) bool {
	tokens := tokenRe.FindAllString(strings.ToLower(inner), -1)
	if len(tokens) == 0 {
		return false
	}
	hits := 0
	for _, tok := range tokens {
		if tok == "www" || tok == "http" || tok == "https" {
			return true
		}
		for _, re := range noisePatterns {
			if re.MatchString(tok) {
				hits++
				break
			}
		}
	}
	if domainRe.MatchString(inner) {
		return true
	}
	threshold := len(tokens) / 2
	if threshold < 1 {
		threshold = 1
	}
	return hits >= threshold
}

func normalizeSpace(v string) string {
	v = multiSpaceRe.ReplaceAllString(v, " ")
	return strings.Trim(v, " -_.,:;[]()\u007B\u007D")
}

func findNamedGroups(re *regexp.Regexp, s string) map[string]string {
	match := re.FindStringSubmatch(s)
	if match == nil {
		return nil
	}
	result := make(map[string]string)
	for i, name := range re.SubexpNames() {
		if i != 0 && name != "" {
			result[name] = match[i]
		}
	}
	return result
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func fileExt(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[i:]
		}
	}
	return ""
}

var videoExts = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true,
	".mov": true, ".wmv": true, ".ts": true, ".m2ts": true, ".webm": true,
}

// Slugify produces a URL-safe slug from a string.
func Slugify(value string) string {
	// Normalize unicode.
	b := norm.NFKD.Bytes([]byte(value))
	var sb strings.Builder
	for _, r := range string(b) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			sb.WriteRune(unicode.ToLower(r))
		} else {
			sb.WriteRune('-')
		}
	}
	result := multiSpaceRe.ReplaceAllString(sb.String(), "-")
	result = strings.Trim(result, "-")
	if result == "" {
		return "media"
	}
	return result
}

// SanitizeComponent cleans a string for use in filesystem paths.
func SanitizeComponent(value string) string {
	value = strings.ReplaceAll(value, "/", " ")
	value = strings.ReplaceAll(value, "\\", " ")
	value = strings.ReplaceAll(value, ":", " -")
	for _, c := range []string{"<", ">", "\"", "|", "?", "*"} {
		value = strings.ReplaceAll(value, c, "")
	}
	return normalizeSpace(value)
}
