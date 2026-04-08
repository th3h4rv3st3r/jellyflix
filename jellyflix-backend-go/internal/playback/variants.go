package playback

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type StreamSelection struct {
	AudioStreamIndex    *int
	SubtitleStreamIndex *int
}

func (s *Service) OpenSelectedStream(ctx context.Context, itemID string, selection StreamSelection) (*StreamAsset, error) {
	asset, err := s.resolveAsset(ctx, itemID)
	if err != nil {
		return nil, err
	}

	audioStreamIndex, err := normalizeSelectedAudioStreamIndex(asset, selection.AudioStreamIndex)
	if err != nil {
		_ = asset.File.Close()
		return nil, err
	}
	subtitleStreamIndex, err := normalizeSelectedSubtitleStreamIndex(asset, selection.SubtitleStreamIndex)
	if err != nil {
		_ = asset.File.Close()
		return nil, err
	}
	if audioStreamIndex == nil && subtitleStreamIndex == nil {
		return asset, nil
	}

	variantPath, err := ensurePlaybackVariant(ctx, asset, audioStreamIndex, subtitleStreamIndex)
	_ = asset.File.Close()
	if err != nil {
		return nil, err
	}

	file, err := os.Open(variantPath)
	if err != nil {
		return nil, fmt.Errorf("open playback variant %s: %w", variantPath, err)
	}

	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat playback variant %s: %w", variantPath, err)
	}

	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(variantPath)))
	if contentType == "" {
		contentType = "video/mp4"
	}

	return &StreamAsset{
		ItemID:       asset.ItemID,
		Path:         variantPath,
		Name:         asset.Name,
		SegmentsPath: asset.SegmentsPath,
		ContentType:  contentType,
		ETag:         fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UTC().UnixNano()),
		File:         file,
		FileInfo:     info,
		Probe:        asset.Probe,
	}, nil
}

func normalizeSelectedAudioStreamIndex(asset *StreamAsset, selected *int) (*int, error) {
	if asset == nil || asset.Probe == nil || selected == nil {
		return nil, nil
	}

	audioStreams := filterStreamsByType(asset.Probe.Streams, "Audio")
	if len(audioStreams) <= 1 {
		return nil, nil
	}

	if _, ok := findStreamByIndex(asset.Probe.Streams, *selected, "Audio"); !ok {
		return nil, fmt.Errorf("audio stream %d is not available", *selected)
	}

	defaultAudio := asset.Probe.DefaultAudioStreamIndex
	if defaultAudio == nil && len(audioStreams) > 0 {
		value := audioStreams[0].Index
		defaultAudio = &value
	}
	if defaultAudio != nil && *defaultAudio == *selected {
		return nil, nil
	}

	value := *selected
	return &value, nil
}

func normalizeSelectedSubtitleStreamIndex(asset *StreamAsset, selected *int) (*int, error) {
	if asset == nil || asset.Probe == nil || selected == nil {
		return nil, nil
	}

	subtitleStreams := eligibleVariantSubtitleStreams(asset.Probe.Streams)
	if len(subtitleStreams) == 0 {
		return nil, nil
	}

	if _, ok := findStreamByIndex(asset.Probe.Streams, *selected, "Subtitle"); !ok {
		return nil, fmt.Errorf("subtitle stream %d is not available", *selected)
	}

	defaultSub := asset.Probe.DefaultSubtitleStreamIndex
	if defaultSub != nil && *defaultSub == *selected {
		return nil, nil
	}

	value := *selected
	return &value, nil
}

func ensurePlaybackVariant(ctx context.Context, asset *StreamAsset, audioStreamIndex, subtitleStreamIndex *int) (string, error) {
	if asset == nil || asset.Probe == nil {
		return "", errors.New("playback asset is not available")
	}

	cacheDir := filepath.Join(os.TempDir(), "jellyflix-playback-cache", sanitizeVariantPathPart(asset.ItemID))
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", fmt.Errorf("create playback variant cache dir: %w", err)
	}

	// Build cache key from selections.
	audioPart := "default"
	if audioStreamIndex != nil {
		audioPart = fmt.Sprintf("a%d", *audioStreamIndex)
	}
	subPart := "default"
	if subtitleStreamIndex != nil {
		subPart = fmt.Sprintf("s%d", *subtitleStreamIndex)
	}
	cacheKey := sanitizeVariantPathPart(strings.Trim(asset.ETag, `"`))
	finalPath := filepath.Join(cacheDir, fmt.Sprintf("%s-%s-%s.mp4", cacheKey, audioPart, subPart))
	if info, err := os.Stat(finalPath); err == nil && info.Size() > 0 {
		return finalPath, nil
	} else if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("stat playback variant %s: %w", finalPath, err)
	}

	videoStreamIndex, ok := firstStreamIndexByType(asset.Probe.Streams, "Video")
	if !ok {
		return "", errors.New("no compatible video stream found")
	}

	subtitleStreams := eligibleVariantSubtitleStreams(asset.Probe.Streams)

	tempFile, err := os.CreateTemp(cacheDir, "*.mp4")
	if err != nil {
		return "", fmt.Errorf("create playback variant temp file: %w", err)
	}
	tempPath := tempFile.Name()
	_ = tempFile.Close()
	_ = os.Remove(tempPath)

	args := []string{
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-i", asset.Path,
	}

	var selectedSubtitle *AssetStream
	if subtitleStreamIndex != nil {
		stream, ok := findStreamByIndex(asset.Probe.Streams, *subtitleStreamIndex, "Subtitle")
		if !ok {
			return "", fmt.Errorf("subtitle stream %d is not available", *subtitleStreamIndex)
		}
		selectedSubtitle = &stream
		if strings.TrimSpace(stream.ExternalPath) != "" {
			args = append(args, "-i", stream.ExternalPath)
		}
	}

	args = append(args,
		"-map", fmt.Sprintf("0:%d", videoStreamIndex),
		"-map_metadata", "-1",
		"-map_chapters", "0",
		"-c:v", "copy",
	)

	// Audio: select specific stream or copy all.
	if audioStreamIndex != nil {
		selectedAudio, ok := findStreamByIndex(asset.Probe.Streams, *audioStreamIndex, "Audio")
		if !ok {
			return "", fmt.Errorf("audio stream %d is not available", *audioStreamIndex)
		}
		args = append(args, "-map", fmt.Sprintf("0:%d", selectedAudio.Index))
		args = append(args, "-c:a", "copy")
		if selectedAudio.Language != "" {
			args = append(args, "-metadata:s:a:0", "language="+selectedAudio.Language)
		}
		if title := strings.TrimSpace(selectedAudio.Title); title != "" {
			args = append(args, "-metadata:s:a:0", "title="+title)
		}
	} else {
		// Copy all audio streams.
		for _, stream := range filterStreamsByType(asset.Probe.Streams, "Audio") {
			args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
		}
		args = append(args, "-c:a", "copy")
	}

	// Subtitles: select specific stream or copy all text-compatible.
	if subtitleStreamIndex != nil {
		selectedSub := *selectedSubtitle
		if strings.TrimSpace(selectedSub.ExternalPath) != "" {
			args = append(args, "-map", "1:0")
		} else {
			args = append(args, "-map", fmt.Sprintf("0:%d", selectedSub.Index))
		}
		args = append(args, "-c:s", "mov_text")
		if selectedSub.Language != "" {
			args = append(args, "-metadata:s:s:0", "language="+selectedSub.Language)
		}
		if title := strings.TrimSpace(selectedSub.Title); title != "" {
			args = append(args, "-metadata:s:s:0", "title="+title)
		}
		if selectedSub.IsForced {
			args = append(args, "-disposition:s:0", "+forced")
		}
	} else {
		// Copy all text-compatible subtitle streams.
		for _, stream := range subtitleStreams {
			args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
		}
		if len(subtitleStreams) > 0 {
			args = append(args, "-c:s", "mov_text")
			for i, stream := range subtitleStreams {
				if stream.Language != "" {
					args = append(args, "-metadata:s:s:"+strconv.Itoa(i), "language="+stream.Language)
				}
				if title := strings.TrimSpace(stream.Title); title != "" {
					args = append(args, "-metadata:s:s:"+strconv.Itoa(i), "title="+title)
				}
				if stream.IsForced {
					args = append(args, "-disposition:s:"+strconv.Itoa(i), "+forced")
				}
			}
		} else {
			args = append(args, "-sn")
		}
	}

	args = append(args,
		"-movflags", "+faststart",
		tempPath,
	)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(tempPath)
		details := strings.TrimSpace(string(output))
		if details != "" {
			return "", fmt.Errorf("build playback variant for %s: %w: %s", asset.ItemID, err, details)
		}
		return "", fmt.Errorf("build playback variant for %s: %w", asset.ItemID, err)
	}

	if err := os.Rename(tempPath, finalPath); err != nil {
		if info, statErr := os.Stat(finalPath); statErr == nil && info.Size() > 0 {
			_ = os.Remove(tempPath)
			return finalPath, nil
		}
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("commit playback variant %s: %w", finalPath, err)
	}

	return finalPath, nil
}

func filterStreamsByType(streams []AssetStream, streamType string) []AssetStream {
	result := make([]AssetStream, 0, len(streams))
	for _, stream := range streams {
		if stream.Type == streamType {
			result = append(result, stream)
		}
	}
	return result
}

func findStreamByIndex(streams []AssetStream, index int, streamType string) (AssetStream, bool) {
	for _, stream := range streams {
		if stream.Index == index && stream.Type == streamType {
			return stream, true
		}
	}
	return AssetStream{}, false
}

func firstStreamIndexByType(streams []AssetStream, streamType string) (int, bool) {
	for _, stream := range streams {
		if stream.Type == streamType {
			return stream.Index, true
		}
	}
	return 0, false
}

func eligibleVariantSubtitleStreams(streams []AssetStream) []AssetStream {
	result := make([]AssetStream, 0, len(streams))
	for _, stream := range streams {
		if stream.Type != "Subtitle" {
			continue
		}
		if !isVariantSubtitleCodec(stream.Codec) {
			continue
		}
		result = append(result, stream)
	}
	return result
}

func isVariantSubtitleCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "text":
		return true
	default:
		return false
	}
}

func sanitizeVariantPathPart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "variant"
	}

	replacer := strings.NewReplacer(
		"/", "-",
		"\\", "-",
		":", "-",
		"*", "-",
		"?", "-",
		"\"", "",
		"<", "-",
		">", "-",
		"|", "-",
		" ", "-",
	)
	value = replacer.Replace(value)
	value = strings.Trim(value, ".-")
	if value == "" {
		return "variant"
	}
	return value
}
