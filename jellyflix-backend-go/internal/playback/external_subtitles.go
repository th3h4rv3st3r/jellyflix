package playback

import (
  "fmt"
  "os"
  "path/filepath"
  "regexp"
  "strings"
)

var externalSubtitleExtensions = map[string]string{
  ".srt": "subrip",
  ".vtt": "webvtt",
  ".ass": "ass",
  ".ssa": "ssa",
}

var episodeTokenRe = regexp.MustCompile(`(?i)s\s*(\d{1,2})\s*[._ -]?\s*e\s*(\d{1,4})|(?i)(\d{1,2})x(\d{1,4})`)
var absoluteEpisodeTokenRe = regexp.MustCompile(`(?i)(?:^|[^0-9])(\d{2,4})(?:[^0-9]|$)`)

func discoverExternalSubtitleStreams(mediaPath string, existing []AssetStream) []AssetStream {
  dir := filepath.Dir(mediaPath)
  baseName := strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))

  entries, err := os.ReadDir(dir)
  if err != nil {
    return nil
  }

  nextIndex := nextExternalSubtitleIndex(existing)
  result := make([]AssetStream, 0, 4)
  lowerBase := strings.ToLower(baseName)
  baseEpisodeKey := extractEpisodeToken(baseName)

  for _, entry := range entries {
    if entry.IsDir() {
      continue
    }

    ext := strings.ToLower(filepath.Ext(entry.Name()))
    codec, ok := externalSubtitleExtensions[ext]
    if !ok {
      continue
    }

    subtitleBase := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
    if !subtitleMatchesMediaName(lowerBase, baseEpisodeKey, subtitleBase) {
      continue
    }

    suffix := deriveSubtitleSuffix(baseName, subtitleBase)
    language := normalizeLanguageValue(suffix)
    if language == "" {
      language = inferLanguageFromTitle(suffix)
    }

    title := strings.TrimSpace(suffix)
    if title == "" && language != "" {
      title = language
    }

    lowerSuffix := strings.ToLower(suffix)
    forced := strings.Contains(lowerSuffix, "forced") || strings.Contains(lowerSuffix, "forcada") || strings.Contains(lowerSuffix, "forçada")

    result = append(result, AssetStream{
      Index:        nextIndex,
      Type:         "Subtitle",
      Codec:        codec,
      Language:     language,
      Title:        title,
      IsDefault:    false,
      IsForced:     forced,
      ExternalPath: filepath.Join(dir, entry.Name()),
    })
    nextIndex++
  }

  return result
}

func subtitleMatchesMediaName(lowerBase, baseEpisodeKey, subtitleBase string) bool {
  lowerSubtitleBase := strings.ToLower(subtitleBase)
  if lowerSubtitleBase == lowerBase ||
    strings.HasPrefix(lowerSubtitleBase, lowerBase+".") ||
    strings.HasPrefix(lowerSubtitleBase, lowerBase+" ") ||
    strings.HasPrefix(lowerSubtitleBase, lowerBase+"-") ||
    strings.HasPrefix(lowerSubtitleBase, lowerBase+"_") {
    return true
  }

  subtitleEpisodeKey := extractEpisodeToken(subtitleBase)
  if baseEpisodeKey != "" && subtitleEpisodeKey != "" && baseEpisodeKey == subtitleEpisodeKey {
    baseCore := normalizeSubtitleMatchKey(removeEpisodeToken(lowerBase))
    subtitleCore := normalizeSubtitleMatchKey(removeEpisodeToken(lowerSubtitleBase))
    return baseCore != "" && subtitleCore != "" && (strings.Contains(subtitleCore, baseCore) || strings.Contains(baseCore, subtitleCore))
  }

  return false
}

func deriveSubtitleSuffix(baseName, subtitleBase string) string {
  trimmed := strings.TrimSpace(subtitleBase)
  if trimmed == "" {
    return ""
  }

  if strings.HasPrefix(strings.ToLower(trimmed), strings.ToLower(baseName)) {
    suffix := strings.TrimSpace(trimmed[len(baseName):])
    suffix = strings.Trim(suffix, " ._-[]()")
    return suffix
  }

  withoutEpisode := strings.TrimSpace(removeEpisodeToken(trimmed))
  normalizedBase := normalizeSubtitleMatchKey(baseName)
  if normalizedBase != "" {
    normalizedWithoutEpisode := normalizeSubtitleMatchKey(withoutEpisode)
    if strings.Contains(normalizedWithoutEpisode, normalizedBase) {
      // Strip obvious release-group/site noise only; keep any language hint if present.
      cleanup := strings.ReplaceAll(strings.ToLower(withoutEpisode), strings.ToLower(baseName), "")
      cleanup = strings.Trim(cleanup, " ._-[]()")
      return cleanup
    }
  }

  return ""
}

func extractEpisodeToken(value string) string {
  matches := episodeTokenRe.FindStringSubmatch(strings.ToLower(value))
  if len(matches) >= 3 && matches[1] != "" && matches[2] != "" {
    return fmt.Sprintf("s%02se%03s", matches[1], matches[2])
  }
  if len(matches) >= 5 && matches[3] != "" && matches[4] != "" {
    return fmt.Sprintf("s%02se%03s", matches[3], matches[4])
  }
  abs := absoluteEpisodeTokenRe.FindStringSubmatch(strings.ToLower(value))
  if len(abs) >= 2 && abs[1] != "" {
    return "abs" + abs[1]
  }
  return ""
}

func removeEpisodeToken(value string) string {
  lower := strings.ToLower(value)
  cleaned := episodeTokenRe.ReplaceAllString(lower, " ")
  return strings.Join(strings.Fields(cleaned), " ")
}

func normalizeSubtitleMatchKey(value string) string {
  replacer := strings.NewReplacer("-", " ", "_", " ", ".", " ", "[", " ", "]", " ", "(", " ", ")", " ")
  normalized := strings.ToLower(replacer.Replace(value))
  return strings.Join(strings.Fields(normalized), " ")
}

func nextExternalSubtitleIndex(existing []AssetStream) int {
  maxIndex := 0
  for _, stream := range existing {
    if stream.Index >= maxIndex {
      maxIndex = stream.Index + 1
    }
  }
  if maxIndex < 1000 {
    return 1000
  }
  return maxIndex
}

func formatExternalSubtitleLabel(language, title string, forced bool) string {
  parts := make([]string, 0, 2)
  if title != "" {
    parts = append(parts, title)
  } else if language != "" {
    parts = append(parts, language)
  } else {
    parts = append(parts, "Subtitle")
  }
  if forced {
    parts = append(parts, "Forced")
  }
  return fmt.Sprintf("%s", strings.Join(parts, " - "))
}
