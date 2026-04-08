package segments

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
)

// DetectFromProbe extracts skip candidates from embedded chapter markers when present.
// This is intentionally conservative: it only emits segments for explicit, named chapters.
func DetectFromProbe(probe *ffmpeg.ProbeResult) []Segment {
	if probe == nil || len(probe.Chapters) == 0 {
		return nil
	}

	detected := make([]Segment, 0, len(probe.Chapters))
	for index, chapter := range probe.Chapters {
		segmentType, ok := detectChapterSegmentType(chapter.Title)
		if !ok {
			continue
		}

		startTicks := SecondsToTicks(chapter.StartSeconds)
		endTicks := SecondsToTicks(chapter.EndSeconds)
		if endTicks <= startTicks {
			continue
		}

		detected = append(detected, Segment{
			ID:              fmt.Sprintf("%s-%d-%d", strings.ToLower(string(segmentType)), index+1, startTicks),
			Type:            segmentType,
			StartTicks:      startTicks,
			EndTicks:        endTicks,
			Confidence:      0.99,
			Source:          "embedded_chapters",
			Detector:        "chapter_title",
			DetectorVersion: "1",
		})
	}

	sort.Slice(detected, func(left, right int) bool {
		if detected[left].StartTicks != detected[right].StartTicks {
			return detected[left].StartTicks < detected[right].StartTicks
		}
		return detected[left].EndTicks < detected[right].EndTicks
	})

	return detected
}

func detectChapterSegmentType(title string) (SegmentType, bool) {
	label := compactSegmentLabel(title)
	if label == "" {
		return "", false
	}

	if containsSegmentHint(label,
		"preview",
		"recap",
		"previously",
		"resumo",
		"recapitulation",
	) {
		return SegmentTypePreview, true
	}

	if containsSegmentHint(label,
		"intro",
		"opening",
		"abertura",
		"coldopen",
	) {
		return SegmentTypeIntro, true
	}

	if containsSegmentHint(label,
		"ending",
		"credits",
		"creditos",
		"outro",
		"encerramento",
	) {
		return SegmentTypeOutro, true
	}

	return "", false
}

func containsSegmentHint(label string, hints ...string) bool {
	for _, hint := range hints {
		if strings.Contains(label, hint) {
			return true
		}
	}
	return false
}

// DetectSegments returns chapter-based segments when available, otherwise
// emits low-cost heuristic intro/outro markers for episodic content.
func DetectSegments(mediaType string, probe *ffmpeg.ProbeResult) []Segment {
	if detected := DetectFromProbe(probe); len(detected) > 0 {
		return detected
	}
	return detectHeuristicSegments(mediaType, probe)
}

func detectHeuristicSegments(mediaType string, probe *ffmpeg.ProbeResult) []Segment {
	if probe == nil || probe.DurationSeconds <= 0 {
		return nil
	}

	kind := strings.ToLower(strings.TrimSpace(mediaType))
	if kind != "tv" && kind != "anime" {
		return nil
	}
	if probe.DurationSeconds < 8*60 {
		return nil
	}

	introStart := 15.0
	introEnd := 90.0
	outroWindow := 90.0
	previewEnd := 25.0
	if kind == "anime" {
		introStart = 25.0
		introEnd = 115.0
		outroWindow = 100.0
		previewEnd = 20.0
	}

	segments := make([]Segment, 0, 3)
	if probe.DurationSeconds > introEnd+60 {
		segments = append(segments,
			Segment{
				ID:              fmt.Sprintf("preview-%d", SecondsToTicks(0)),
				Type:            SegmentTypePreview,
				StartTicks:      0,
				EndTicks:        SecondsToTicks(previewEnd),
				Confidence:      0.25,
				Source:          "heuristic_duration",
				Detector:        "duration_profile",
				DetectorVersion: "2",
			},
			Segment{
				ID:              fmt.Sprintf("intro-%d", SecondsToTicks(introStart)),
				Type:            SegmentTypeIntro,
				StartTicks:      SecondsToTicks(introStart),
				EndTicks:        SecondsToTicks(minFloat(probe.DurationSeconds-120, introEnd)),
				Confidence:      0.35,
				Source:          "heuristic_duration",
				Detector:        "duration_profile",
				DetectorVersion: "2",
			},
		)
	}

	outroStart := probe.DurationSeconds - outroWindow
	if outroStart > introEnd+60 {
		segments = append(segments, Segment{
			ID:              fmt.Sprintf("outro-%d", SecondsToTicks(outroStart)),
			Type:            SegmentTypeOutro,
			StartTicks:      SecondsToTicks(outroStart),
			EndTicks:        SecondsToTicks(maxFloat(outroStart+15, probe.DurationSeconds-5)),
			Confidence:      0.32,
			Source:          "heuristic_duration",
			Detector:        "duration_profile",
			DetectorVersion: "2",
		})
	}

	return segments
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func compactSegmentLabel(value string) string {
	if value == "" {
		return ""
	}

	replacer := strings.NewReplacer(
		"á", "a",
		"à", "a",
		"ã", "a",
		"â", "a",
		"é", "e",
		"ê", "e",
		"í", "i",
		"ó", "o",
		"ô", "o",
		"õ", "o",
		"ú", "u",
		"ç", "c",
	)

	normalized := replacer.Replace(strings.ToLower(strings.TrimSpace(value)))
	var builder strings.Builder
	builder.Grow(len(normalized))
	for _, runeValue := range normalized {
		switch {
		case runeValue >= 'a' && runeValue <= 'z':
			builder.WriteRune(runeValue)
		case runeValue >= '0' && runeValue <= '9':
			builder.WriteRune(runeValue)
		}
	}
	return builder.String()
}
