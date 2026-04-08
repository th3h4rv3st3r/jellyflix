package delivery

import (
	"path/filepath"
	"strings"

	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
	"github.com/jellyflix/jellyflix-ingestion/internal/store"
)

// BuildLibraryItem enriches a persisted library item with delivery metadata from the published asset.
func BuildLibraryItem(
	base store.LibraryItem,
	profileName string,
	publishedPath string,
	probe *ffmpeg.ProbeResult,
	fileSizeBytes int64,
) store.LibraryItem {
	item := base
	item.DeliveryProfile = profileName
	item.Container = strings.TrimPrefix(strings.ToLower(filepath.Ext(publishedPath)), ".")
	item.VideoCodec = firstCodecByType(probe, "video")
	item.AudioCodec = firstCodecByType(probe, "audio")
	item.AudioChannels = firstAudioChannels(probe)
	item.VideoHeight = maxVideoHeight(probe)
	item.DurationSeconds = probeDuration(probe)
	item.FileSizeBytes = fileSizeBytes
	item.PublishStatus = "published"
	item.VerificationStatus = "verified"
	return item
}

func firstCodecByType(probe *ffmpeg.ProbeResult, codecType string) string {
	if probe == nil {
		return ""
	}
	for _, stream := range probe.Streams {
		if stream.CodecType == codecType {
			return stream.CodecName
		}
	}
	return ""
}

func firstAudioChannels(probe *ffmpeg.ProbeResult) int {
	if probe == nil {
		return 0
	}
	for _, stream := range probe.Streams {
		if stream.CodecType == "audio" {
			return stream.Channels
		}
	}
	return 0
}

func probeDuration(probe *ffmpeg.ProbeResult) float64 {
	if probe == nil {
		return 0
	}
	return probe.DurationSeconds
}
