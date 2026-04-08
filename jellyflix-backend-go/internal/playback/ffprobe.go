package playback

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ffprobeCacheLimit = 5000

type FFProbe struct {
	path    string
	timeout time.Duration

	mu    sync.Mutex
	cache map[string]cacheEntry
	order []string // insertion order for simple LRU eviction
}

type cacheEntry struct {
	key  string
	info *AssetInfo
}

type ffprobeOutput struct {
	Streams []ffprobeStream `json:"streams"`
	Format  ffprobeFormat   `json:"format"`
}

type ffprobeFormat struct {
	FormatName string `json:"format_name"`
	Duration   string `json:"duration"`
	BitRate    string `json:"bit_rate"`
}

type ffprobeStream struct {
	Index         int                `json:"index"`
	CodecType     string             `json:"codec_type"`
	CodecName     string             `json:"codec_name"`
	CodecTag      string             `json:"codec_tag_string"`
	Width         *int               `json:"width"`
	Height        *int               `json:"height"`
	Channels      *int               `json:"channels"`
	SampleRateRaw string             `json:"sample_rate"`
	ChannelLayout string             `json:"channel_layout"`
	BitRateRaw    string             `json:"bit_rate"`
	Profile       string             `json:"profile"`
	Level         *float64           `json:"level"`
	PixelFormat   string             `json:"pix_fmt"`
	Disposition   ffprobeDisposition `json:"disposition"`
	Tags          map[string]string  `json:"tags"`
	IsAVC         string             `json:"is_avc"`
}

type ffprobeDisposition struct {
	Default int `json:"default"`
	Forced  int `json:"forced"`
}

func NewFFProbe(path string, timeout time.Duration) *FFProbe {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "ffprobe"
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	return &FFProbe{
		path:    path,
		timeout: timeout,
		cache:   map[string]cacheEntry{},
	}
}

func (p *FFProbe) Probe(ctx context.Context, path string) (*AssetInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat playback asset %s: %w", path, err)
	}

	cacheKey := fmt.Sprintf("%s|%d|%d", strings.ToLower(path), info.Size(), info.ModTime().UTC().UnixNano())

	p.mu.Lock()
	if cached, ok := p.cache[path]; ok && cached.key == cacheKey && cached.info != nil {
		result := *cached.info
		p.mu.Unlock()
		return &result, nil
	}
	p.mu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	command := exec.CommandContext(
		probeCtx,
		p.path,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)

	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	var payload ffprobeOutput
	if err := json.Unmarshal(output, &payload); err != nil {
		return nil, fmt.Errorf("parse ffprobe output for %s: %w", path, err)
	}

	result := &AssetInfo{
		Path:      path,
		Container: detectContainer(payload.Format.FormatName, path),
		Size:      info.Size(),
	}

	if durationSeconds, err := strconv.ParseFloat(strings.TrimSpace(payload.Format.Duration), 64); err == nil && durationSeconds > 0 {
		result.RunTimeTicks = int64(durationSeconds * 10_000_000)
	}
	if bitrate, err := strconv.Atoi(strings.TrimSpace(payload.Format.BitRate)); err == nil && bitrate > 0 {
		result.Bitrate = bitrate
	}

	streams := make([]AssetStream, 0, len(payload.Streams))
	for _, stream := range payload.Streams {
		mapped := mapStream(stream)
		streams = append(streams, mapped)

		switch mapped.Type {
		case "Audio":
			if result.DefaultAudioStreamIndex == nil && mapped.IsDefault {
				index := mapped.Index
				result.DefaultAudioStreamIndex = &index
			}
		case "Subtitle":
			if result.DefaultSubtitleStreamIndex == nil && mapped.IsDefault {
				index := mapped.Index
				result.DefaultSubtitleStreamIndex = &index
			}
		}
	}

	if result.DefaultAudioStreamIndex == nil {
		for _, stream := range streams {
			if stream.Type == "Audio" {
				index := stream.Index
				result.DefaultAudioStreamIndex = &index
				break
			}
		}
	}

	result.Streams = streams

	p.mu.Lock()
	if _, exists := p.cache[path]; !exists {
		if len(p.order) >= ffprobeCacheLimit {
			evictKey := p.order[0]
			delete(p.cache, evictKey)
			p.order = p.order[1:]
		}
		p.order = append(p.order, path)
	}
	p.cache[path] = cacheEntry{key: cacheKey, info: result}
	p.mu.Unlock()

	cloned := *result
	return &cloned, nil
}

func mapStream(stream ffprobeStream) AssetStream {
	title := resolveStreamTitle(stream.Tags)

	var sampleRate *int
	if parsed, err := strconv.Atoi(strings.TrimSpace(stream.SampleRateRaw)); err == nil && parsed > 0 {
		sampleRate = &parsed
	}

	var bitrate *int
	if parsed, err := strconv.Atoi(strings.TrimSpace(stream.BitRateRaw)); err == nil && parsed > 0 {
		bitrate = &parsed
	}

	var isAVC *bool
	if stream.CodecName == "h264" {
		value := stream.IsAVC == "true" || strings.EqualFold(stream.CodecTag, "avc1")
		isAVC = &value
	}

	return AssetStream{
		Index:         stream.Index,
		Type:          mapCodecType(stream.CodecType),
		Codec:         strings.ToLower(strings.TrimSpace(stream.CodecName)),
		CodecTag:      strings.TrimSpace(stream.CodecTag),
		Language:      normalizeLanguage(stream.Tags),
		Title:         title,
		IsDefault:     stream.Disposition.Default == 1,
		IsForced:      stream.Disposition.Forced == 1,
		Width:         stream.Width,
		Height:        stream.Height,
		Channels:      stream.Channels,
		ChannelLayout: strings.TrimSpace(stream.ChannelLayout),
		BitRate:       bitrate,
		SampleRate:    sampleRate,
		Profile:       strings.TrimSpace(stream.Profile),
		Level:         stream.Level,
		IsAVC:         isAVC,
		PixelFormat:   strings.TrimSpace(stream.PixelFormat),
	}
}

var playbackLanguageAliases = map[string]string{
	"por": "pt",
	"pob": "pt-br",
	"pb":  "pt-br",
	"ptbr": "pt-br",
	"pt-br": "pt-br",
	"pt_br": "pt-br",
	"eng": "en",
	"spa": "es",
	"fre": "fr",
	"fra": "fr",
	"ger": "de",
	"deu": "de",
	"ita": "it",
	"jpn": "ja",
}

var playbackLanguageTitleHints = map[string][]string{
	"pt-br": {"pt-br", "pt_br", "ptbr", "brazilian", "brasil", "brasileir", "portugues brasil", "portuguese brazil", "dublad"},
	"pt":    {"portugues", "português", "portuguese"},
	"en":    {"english", "ingles", "inglês"},
	"es":    {"spanish", "espanhol", "español", "espanol"},
	"fr":    {"french", "frances", "francês"},
	"de":    {"german", "alemao", "alemão"},
	"it":    {"italian", "italiano"},
	"ja":    {"japanese", "japones", "japonês", "original"},
}

var genericHandlerNames = map[string]struct{}{
	"":                        {},
	"soundhandler":            {},
	"videohandler":            {},
	"subtitlehandler":         {},
	"core media audio":        {},
	"core media video":        {},
	"core media subtitle":     {},
	"gpac iso audio handler":  {},
	"gpac iso video handler":  {},
	"gpac iso text handler":   {},
	"iso media file produced": {},
}

func detectContainer(formatName, path string) string {
	for _, part := range strings.Split(strings.ToLower(strings.TrimSpace(formatName)), ",") {
		part = strings.TrimSpace(part)
		switch part {
		case "mov", "mp4", "m4a", "3gp", "3g2", "mj2":
			return "mp4"
		case "matroska", "webm":
			return "mkv"
		case "mpegts":
			return "ts"
		}
		if part != "" {
			return part
		}
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" {
		return "mp4"
	}
	return ext
}

func mapCodecType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "video":
		return "Video"
	case "audio":
		return "Audio"
	case "subtitle":
		return "Subtitle"
	default:
		return "Unknown"
	}
}

func normalizeLanguage(tags map[string]string) string {
	if value := normalizeLanguageValue(firstTag(tags, "language")); value != "" {
		return value
	}

	if value := inferLanguageFromTitle(resolveStreamTitle(tags)); value != "" {
		return value
	}

	return ""
}

func normalizeLanguageValue(value string) string {
	key := strings.TrimSpace(strings.ToLower(value))
	if key == "" || key == "und" {
		return ""
	}
	if alias, ok := playbackLanguageAliases[key]; ok {
		return alias
	}
	return key
}

func inferLanguageFromTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return ""
	}

	lower := strings.ToLower(title)
	for language, patterns := range playbackLanguageTitleHints {
		for _, pattern := range patterns {
			if strings.Contains(lower, pattern) {
				return language
			}
		}
	}

	return ""
}

func resolveStreamTitle(tags map[string]string) string {
	for _, key := range []string{"title", "handler_name", "handler"} {
		value := firstTag(tags, key)
		if value == "" {
			continue
		}
		if _, generic := genericHandlerNames[strings.ToLower(strings.TrimSpace(value))]; generic {
			continue
		}
		return value
	}
	return ""
}

func firstTag(tags map[string]string, key string) string {
	if len(tags) == 0 {
		return ""
	}
	for currentKey, value := range tags {
		if strings.EqualFold(strings.TrimSpace(currentKey), key) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
