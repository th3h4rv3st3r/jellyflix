package ffmpeg

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// CompatibilityTarget describes the portable playback profile we normalize to.
type CompatibilityTarget struct {
	Container     string
	VideoCodec    string
	AudioCodec    string
	AudioChannels int
}

// CompatibilityAssessment describes whether a file already satisfies the target profile.
type CompatibilityAssessment struct {
	Compatible              bool
	NeedsContainerMigration bool
	NeedsVideoTranscode     bool
	NeedsAudioTranscode     bool
	DroppedSubtitleStreams  int
	Reasons                 []string
}

// RequiresMigration reports whether the media file must be rewritten for the target profile.
func (a CompatibilityAssessment) RequiresMigration() bool {
	return a.NeedsContainerMigration || a.NeedsVideoTranscode || a.NeedsAudioTranscode
}

// CompatibilityTranscodeOptions configures how a legacy item is rewritten to the target profile.
type CompatibilityTranscodeOptions struct {
	ProfileName                string
	Title                      string
	Target                     CompatibilityTarget
	VideoCRF                   int
	VideoPreset                string
	VideoTune                  string
	VideoProfile               string
	VideoLevel                 string
	VideoPixFmt                string
	VideoMovFlags              string
	AudioBitrate               string
	AudioChannels              int
	PreferredAudioLanguages    []string
	PreferredSubtitleLanguages []string
}

// AssessCompatibility checks whether the file is already in the desired playback profile.
func AssessCompatibility(path string, probe *ProbeResult, target CompatibilityTarget) CompatibilityAssessment {
	assessment := CompatibilityAssessment{}

	desiredExt := "." + strings.TrimPrefix(strings.ToLower(target.Container), ".")
	if strings.ToLower(filepath.Ext(path)) != desiredExt {
		assessment.NeedsContainerMigration = true
		assessment.Reasons = append(assessment.Reasons, "container mismatch")
	}

	video := firstStreamByType(probe.Streams, "video")
	if video == nil {
		assessment.NeedsVideoTranscode = true
		assessment.Reasons = append(assessment.Reasons, "missing video stream")
	} else if strings.ToLower(video.CodecName) != strings.ToLower(target.VideoCodec) {
		assessment.NeedsVideoTranscode = true
		assessment.Reasons = append(assessment.Reasons, "video codec mismatch")
	}

	audioStreams := probe.AudioStreams()
	if len(audioStreams) > 0 {
		for _, stream := range audioStreams {
			if strings.ToLower(stream.CodecName) != strings.ToLower(target.AudioCodec) {
				assessment.NeedsAudioTranscode = true
				assessment.Reasons = append(assessment.Reasons, "audio codec mismatch")
				break
			}
			if target.AudioChannels > 0 && stream.Channels > target.AudioChannels {
				assessment.NeedsAudioTranscode = true
				assessment.Reasons = append(assessment.Reasons, "audio channel layout mismatch")
				break
			}
		}
	}

	for _, stream := range probe.SubtitleStreams() {
		if !isTextSubtitleCodec(stream.CodecName) {
			assessment.DroppedSubtitleStreams++
		}
	}

	assessment.Compatible = !assessment.RequiresMigration()
	return assessment
}

// ConvertToCompatibility rewrites a media file to the configured target profile.
func (r *Runner) ConvertToCompatibility(ctx context.Context, input, output string, probe *ProbeResult, options CompatibilityTranscodeOptions) error {
	assessment := AssessCompatibility(input, probe, options.Target)
	video := firstStreamByType(probe.Streams, "video")
	if video == nil {
		return fmt.Errorf("convert compatibility %s: no video stream found", input)
	}

	audioStreams := probe.AudioStreams()
	subtitleStreams := eligibleSubtitleStreams(probe.SubtitleStreams())
	defaultAudio := chooseDefaultStream(options.PreferredAudioLanguages, audioStreams)
	defaultSub := chooseDefaultStream(options.PreferredSubtitleLanguages, subtitleStreams)

	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", input,
		"-map", fmt.Sprintf("0:%d", video.Index),
	}

	for _, stream := range audioStreams {
		args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
	}
	for _, stream := range subtitleStreams {
		args = append(args, "-map", fmt.Sprintf("0:%d", stream.Index))
	}

	args = append(args,
		"-map_metadata", "-1",
		"-map_chapters", "0",
		"-max_muxing_queue_size", "4096",
		"-metadata", "title="+options.Title,
	)

	if assessment.NeedsVideoTranscode {
		args = append(args,
			"-c:v", videoEncoder(options.Target.VideoCodec),
			"-preset", options.VideoPreset,
			"-crf", strconv.Itoa(options.VideoCRF),
		)
		if strings.TrimSpace(options.VideoProfile) != "" {
			args = append(args, "-profile:v", options.VideoProfile)
		}
		if strings.TrimSpace(options.VideoLevel) != "" {
			args = append(args, "-level", options.VideoLevel)
		}
		pixFmt := options.VideoPixFmt
		if pixFmt == "" {
			pixFmt = "yuv420p"
		}
		args = append(args, "-pix_fmt", pixFmt)
		if strings.TrimSpace(options.VideoTune) != "" {
			args = append(args, "-tune", options.VideoTune)
		}
	} else {
		args = append(args, "-c:v", "copy")
	}

	if len(audioStreams) > 0 {
		if assessment.NeedsAudioTranscode {
			args = append(args,
				"-c:a", audioEncoder(options.Target.AudioCodec),
				"-b:a", options.AudioBitrate,
			)
			if options.AudioChannels > 0 {
				args = append(args, "-ac", strconv.Itoa(options.AudioChannels))
			}
		} else {
			args = append(args, "-c:a", "copy")
		}
	}

	for i, stream := range audioStreams {
		lang := resolveStreamLanguage(stream, options.PreferredAudioLanguages, len(audioStreams))
		channels := effectiveAudioChannels(stream.Channels, assessment.NeedsAudioTranscode, options.AudioChannels)
		args = append(args,
			"-metadata:s:a:"+strconv.Itoa(i), "language="+lang,
			"-metadata:s:a:"+strconv.Itoa(i), "title="+formatAudioTitle(lang, channels),
		)

		disposition := "0"
		if i == defaultAudio {
			disposition = "default"
		}
		args = append(args, "-disposition:a:"+strconv.Itoa(i), disposition)
	}

	if len(subtitleStreams) > 0 {
		args = append(args, "-c:s", subtitleEncoder(options.Target.Container))
		for i, stream := range subtitleStreams {
			lang := resolveStreamLanguage(stream, options.PreferredSubtitleLanguages, len(subtitleStreams))

			args = append(args,
				"-metadata:s:s:"+strconv.Itoa(i), "language="+lang,
				"-metadata:s:s:"+strconv.Itoa(i), "title="+formatSubtitleTitle(lang, stream.IsForced),
			)

			disposition := "0"
			if i == defaultSub && !stream.IsForced {
				disposition = "default"
			} else if stream.IsForced {
				disposition = "+forced"
			}
			args = append(args, "-disposition:s:"+strconv.Itoa(i), disposition)
		}
	}

	if strings.EqualFold(options.Target.Container, "mp4") {
		movFlags := options.VideoMovFlags
		if movFlags == "" {
			movFlags = "+faststart"
		}
		args = append(args, "-movflags", movFlags)
	}

	args = append(args, output)

	r.logger.Info("ffmpeg compatibility migration", "input", input, "output", output, "profile", options.ProfileName, "assessment", assessment.Reasons)
	return r.runFFmpeg(ctx, args, input)
}

func (r *Runner) runFFmpeg(ctx context.Context, args []string, input string) error {
	remuxCtx, cancel := context.WithTimeout(ctx, r.remuxTimeout)
	defer cancel()

	cmd := exec.CommandContext(remuxCtx, "ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg compatibility migration %s: %w\noutput: %s", input, err, string(out))
	}

	return nil
}

func firstStreamByType(streams []StreamInfo, codecType string) *StreamInfo {
	for i := range streams {
		if streams[i].CodecType == codecType {
			return &streams[i]
		}
	}

	return nil
}

func eligibleSubtitleStreams(streams []StreamInfo) []StreamInfo {
	out := make([]StreamInfo, 0, len(streams))
	for _, stream := range streams {
		if isTextSubtitleCodec(stream.CodecName) {
			out = append(out, stream)
		}
	}
	return out
}

func isTextSubtitleCodec(codec string) bool {
	switch strings.ToLower(codec) {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "text":
		return true
	default:
		return false
	}
}

func videoEncoder(codec string) string {
	switch strings.ToLower(codec) {
	case "h264":
		return "libx264"
	default:
		return codec
	}
}

func audioEncoder(codec string) string {
	switch strings.ToLower(codec) {
	case "aac":
		return "aac"
	default:
		return codec
	}
}

func subtitleEncoder(container string) string {
	switch strings.ToLower(strings.TrimPrefix(container, ".")) {
	case "mp4", "m4v":
		return "mov_text"
	default:
		return "subrip"
	}
}

func effectiveAudioChannels(sourceChannels int, transcoded bool, targetChannels int) int {
	if transcoded && targetChannels > 0 {
		return targetChannels
	}
	return sourceChannels
}
