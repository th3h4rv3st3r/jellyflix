package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// StreamInfo describes a single stream in a media file.
type StreamInfo struct {
	Index      int    `json:"index"`
	CodecType  string `json:"codec_type"`
	CodecName  string `json:"codec_name"`
	Language   string `json:"language"`
	Title      string `json:"title"`
	IsDefault  bool   `json:"is_default"`
	IsForced   bool   `json:"is_forced"`
	Channels   int    `json:"channels"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	BitRate    int64  `json:"bit_rate"`
	SampleRate int    `json:"sample_rate"`
}

// ChapterInfo describes a single embedded chapter in a media file.
type ChapterInfo struct {
	StartSeconds float64
	EndSeconds   float64
	Title        string
}

// ProbeResult holds the output of ffprobe.
type ProbeResult struct {
	Path            string
	DurationSeconds float64
	Streams         []StreamInfo
	Chapters        []ChapterInfo
}

// AudioStreams returns only audio streams.
func (p *ProbeResult) AudioStreams() []StreamInfo {
	var out []StreamInfo
	for _, s := range p.Streams {
		if s.CodecType == "audio" {
			out = append(out, s)
		}
	}
	return out
}

// SubtitleStreams returns only subtitle streams.
func (p *ProbeResult) SubtitleStreams() []StreamInfo {
	var out []StreamInfo
	for _, s := range p.Streams {
		if s.CodecType == "subtitle" {
			out = append(out, s)
		}
	}
	return out
}

// Runner wraps ffprobe/ffmpeg subprocess calls with context-enforced timeouts.
type Runner struct {
	probeTimeout time.Duration
	remuxTimeout time.Duration
	logger       *slog.Logger
}

// NewRunner creates a Runner.
func NewRunner(probeTimeoutSec, remuxTimeoutSec int, logger *slog.Logger) *Runner {
	return &Runner{
		probeTimeout: time.Duration(probeTimeoutSec) * time.Second,
		remuxTimeout: time.Duration(remuxTimeoutSec) * time.Second,
		logger:       logger,
	}
}

// ffprobe JSON structures.
type probeOutput struct {
	Format   probeFormat    `json:"format"`
	Streams  []probeStream  `json:"streams"`
	Chapters []probeChapter `json:"chapters"`
}

type probeFormat struct {
	Duration string `json:"duration"`
}

type probeStream struct {
	Index       int               `json:"index"`
	CodecType   string            `json:"codec_type"`
	CodecName   string            `json:"codec_name"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	BitRate     string            `json:"bit_rate"`
	SampleRate  string            `json:"sample_rate"`
	Tags        map[string]string `json:"tags"`
	Disposition map[string]int    `json:"disposition"`
	Channels    int               `json:"channels"`
}

type probeChapter struct {
	StartTime string            `json:"start_time"`
	EndTime   string            `json:"end_time"`
	Tags      map[string]string `json:"tags"`
}

// Probe runs ffprobe on the given file and returns structured stream info.
func (r *Runner) Probe(ctx context.Context, path string) (*ProbeResult, error) {
	probeCtx, cancel := context.WithTimeout(ctx, r.probeTimeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, "ffprobe",
		"-v", "error",
		"-show_format",
		"-show_streams",
		"-show_chapters",
		"-of", "json",
		path,
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	var probe probeOutput
	if err := json.Unmarshal(output, &probe); err != nil {
		return nil, fmt.Errorf("parse ffprobe output for %s: %w", path, err)
	}

	result := &ProbeResult{
		Path: path,
	}

	if probe.Format.Duration != "" {
		if d, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil {
			result.DurationSeconds = d
		}
	}

	for _, s := range probe.Streams {
		tags := s.Tags
		disp := s.Disposition

		stream := StreamInfo{
			Index:      s.Index,
			CodecType:  s.CodecType,
			CodecName:  s.CodecName,
			Language:   normalizeLanguage(tags["language"]),
			Title:      tags["title"],
			IsDefault:  disp["default"] == 1,
			IsForced:   disp["forced"] == 1,
			Channels:   s.Channels,
			Width:      s.Width,
			Height:     s.Height,
			BitRate:    parseInt64(s.BitRate),
			SampleRate: parseInt(s.SampleRate),
		}
		result.Streams = append(result.Streams, stream)
	}

	for _, chapter := range probe.Chapters {
		startSeconds, err := strconv.ParseFloat(chapter.StartTime, 64)
		if err != nil {
			continue
		}

		endSeconds, err := strconv.ParseFloat(chapter.EndTime, 64)
		if err != nil || endSeconds <= startSeconds {
			continue
		}

		result.Chapters = append(result.Chapters, ChapterInfo{
			StartSeconds: startSeconds,
			EndSeconds:   endSeconds,
			Title:        firstTagValue(chapter.Tags, "title"),
		})
	}

	return result, nil
}

// Remux performs a stream-copy remux to normalize metadata and stream defaults.
func (r *Runner) Remux(ctx context.Context, input, output, title string, audioLangs, subLangs []string, probe *ProbeResult) error {
	remuxCtx, cancel := context.WithTimeout(ctx, r.remuxTimeout)
	defer cancel()

	audioStreams := probe.AudioStreams()
	subtitleStreams := probe.SubtitleStreams()
	defaultAudio := chooseDefaultStream(audioLangs, audioStreams)
	defaultSub := chooseDefaultStream(subLangs, subtitleStreams)

	title = sanitizeMetadataValue(title)
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", input,
		"-map", "0",
		"-map_metadata", "-1",
		"-map_chapters", "0",
		"-c", "copy",
		"-metadata", "title=" + title,
		"-metadata:s:t", "filename=attachment",
	}

	for i, s := range audioStreams {
		lang := resolveStreamLanguage(s, audioLangs, len(audioStreams))
		idx := strconv.Itoa(i)
		args = append(args,
			"-metadata:s:a:"+idx, "language="+lang,
			"-metadata:s:a:"+idx, "title="+formatAudioTitle(lang, s.Channels),
		)
		disp := "0"
		if i == defaultAudio {
			disp = "default"
		}
		args = append(args, "-disposition:a:"+idx, disp)
	}

	for i, s := range subtitleStreams {
		lang := resolveStreamLanguage(s, subLangs, len(subtitleStreams))
		idx := strconv.Itoa(i)
		args = append(args,
			"-metadata:s:s:"+idx, "language="+lang,
			"-metadata:s:s:"+idx, "title="+formatSubtitleTitle(lang, s.IsForced),
		)
		disp := "0"
		if i == defaultSub && !s.IsForced {
			disp = "default"
		} else if s.IsForced {
			disp = "+forced"
		}
		args = append(args, "-disposition:s:"+idx, disp)
	}

	args = append(args, output)

	r.logger.Info("ffmpeg remux", "input", input, "output", output)
	cmd := exec.CommandContext(remuxCtx, "ffmpeg", args...)

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg remux %s: %w\noutput: %s", input, err, string(out))
	}

	return nil
}

func chooseDefaultStream(languages []string, streams []StreamInfo) int {
	if len(streams) == 0 {
		return -1
	}
	bestIdx := -1
	bestRank := 10_000

	for i, s := range streams {
		lang := normalizeLanguage(s.Language)
		if lang == "" {
			lang = "und"
		}
		rank := len(languages) + 10
		for j, preferred := range languages {
			if lang == preferred {
				rank = j
				break
			}
		}
		rank = rank * 100
		if s.Channels > 0 {
			rank -= s.Channels
		}
		if rank < bestRank {
			bestRank = rank
			bestIdx = i
		}
	}
	return bestIdx
}

var languageAliases = map[string]string{
	"por": "pt", "pob": "pt-br", "pb": "pt-br", "ptbr": "pt-br", "pt-br": "pt-br",
	"eng": "en", "spa": "es", "fre": "fr", "ger": "de", "jpn": "ja",
}

func normalizeLanguage(lang string) string {
	if lang == "" {
		return ""
	}
	key := strings.TrimSpace(strings.ToLower(lang))
	if alias, ok := languageAliases[key]; ok {
		return alias
	}
	return key
}

var languageTitleHints = map[string][]string{
	"pt-br": {"pt-br", "portugues brasil", "brazilian", "brasil"},
	"pt":    {"portuguese", "portugues"},
	"en":    {"english", "ingles"},
	"es":    {"spanish", "espanol"},
	"ja":    {"japanese", "japones"},
}

func inferLanguageFromTitle(title string) string {
	if title == "" {
		return ""
	}
	lower := strings.ToLower(title)
	for lang, patterns := range languageTitleHints {
		for _, p := range patterns {
			if strings.Contains(lower, p) {
				return lang
			}
		}
	}
	return ""
}

func resolveStreamLanguage(stream StreamInfo, preferred []string, totalStreams int) string {
	lang := normalizeLanguage(stream.Language)
	if lang == "" {
		lang = inferLanguageFromTitle(stream.Title)
	}
	if lang == "" && totalStreams == 1 && len(preferred) > 0 {
		lang = normalizeLanguage(preferred[0])
	}
	if lang == "" {
		lang = "und"
	}
	return lang
}

var languageLabels = map[string]string{
	"pt-br": "Portuguese (Brazil)", "pt": "Portuguese", "en": "English", "es": "Spanish",
}

func formatAudioTitle(lang string, channels int) string {
	label, ok := languageLabels[lang]
	if !ok {
		label = strings.ToUpper(lang)
	}
	if channels > 0 {
		return label + " " + channelLayout(channels)
	}
	return label
}

func sanitizeMetadataValue(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, value)
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if len(value) > 180 {
		value = value[:180]
	}
	return value
}

func formatSubtitleTitle(lang string, forced bool) string {
	label, ok := languageLabels[lang]
	if !ok {
		label = strings.ToUpper(lang)
	}
	if forced {
		return label + " Forced"
	}
	return label
}

func channelLayout(ch int) string {
	switch ch {
	case 1:
		return "1.0"
	case 2:
		return "2.0"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	default:
		return strconv.Itoa(ch) + "ch"
	}
}

func parseInt(value string) int {
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}

func parseInt64(value string) int64 {
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func firstTagValue(tags map[string]string, keys ...string) string {
	if len(tags) == 0 {
		return ""
	}

	for _, key := range keys {
		for tagKey, tagValue := range tags {
			if strings.EqualFold(strings.TrimSpace(tagKey), strings.TrimSpace(key)) {
				return strings.TrimSpace(tagValue)
			}
		}
	}

	for _, tagValue := range tags {
		if strings.TrimSpace(tagValue) != "" {
			return strings.TrimSpace(tagValue)
		}
	}

	return ""
}
