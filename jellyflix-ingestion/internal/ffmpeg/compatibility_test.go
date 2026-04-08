package ffmpeg

import "testing"

func TestAssessCompatibilityCompatibleMP4(t *testing.T) {
	t.Parallel()

	probe := &ProbeResult{
		Streams: []StreamInfo{
			{Index: 0, CodecType: "video", CodecName: "h264"},
			{Index: 1, CodecType: "audio", CodecName: "aac"},
			{Index: 2, CodecType: "subtitle", CodecName: "mov_text"},
		},
	}

	assessment := AssessCompatibility("/library/Movie (2026).mp4", probe, CompatibilityTarget{
		Container:     "mp4",
		VideoCodec:    "h264",
		AudioCodec:    "aac",
		AudioChannels: 2,
	})

	if !assessment.Compatible {
		t.Fatalf("expected compatible assessment, got %+v", assessment)
	}
	if assessment.RequiresMigration() {
		t.Fatalf("expected no migration required, got %+v", assessment)
	}
	if assessment.DroppedSubtitleStreams != 0 {
		t.Fatalf("expected no dropped subtitles, got %d", assessment.DroppedSubtitleStreams)
	}
}

func TestAssessCompatibilityDetectsLegacyProfile(t *testing.T) {
	t.Parallel()

	probe := &ProbeResult{
		Streams: []StreamInfo{
			{Index: 0, CodecType: "video", CodecName: "av1"},
			{Index: 1, CodecType: "audio", CodecName: "opus"},
			{Index: 2, CodecType: "subtitle", CodecName: "hdmv_pgs_subtitle"},
		},
	}

	assessment := AssessCompatibility("/library/Show S01E01.mkv", probe, CompatibilityTarget{
		Container:     "mp4",
		VideoCodec:    "h264",
		AudioCodec:    "aac",
		AudioChannels: 2,
	})

	if assessment.Compatible {
		t.Fatalf("expected incompatible assessment, got %+v", assessment)
	}
	if !assessment.NeedsContainerMigration {
		t.Fatalf("expected container migration, got %+v", assessment)
	}
	if !assessment.NeedsVideoTranscode {
		t.Fatalf("expected video transcode, got %+v", assessment)
	}
	if !assessment.NeedsAudioTranscode {
		t.Fatalf("expected audio transcode, got %+v", assessment)
	}
	if assessment.DroppedSubtitleStreams != 1 {
		t.Fatalf("expected one dropped subtitle stream, got %d", assessment.DroppedSubtitleStreams)
	}
}

func TestAssessCompatibilityDetectsMultichannelAACForStereoTarget(t *testing.T) {
	t.Parallel()

	probe := &ProbeResult{
		Streams: []StreamInfo{
			{Index: 0, CodecType: "video", CodecName: "h264"},
			{Index: 1, CodecType: "audio", CodecName: "aac", Channels: 6},
		},
	}

	assessment := AssessCompatibility("/library/Movie (2026).mp4", probe, CompatibilityTarget{
		Container:     "mp4",
		VideoCodec:    "h264",
		AudioCodec:    "aac",
		AudioChannels: 2,
	})

	if assessment.Compatible {
		t.Fatalf("expected incompatible assessment, got %+v", assessment)
	}
	if !assessment.NeedsAudioTranscode {
		t.Fatalf("expected audio transcode for multichannel source, got %+v", assessment)
	}
}

func TestResolveStreamLanguageFallsBackToPreferredForSingleStream(t *testing.T) {
	t.Parallel()

	lang := resolveStreamLanguage(StreamInfo{}, []string{"pt-br", "pt", "en"}, 1)
	if lang != "pt-br" {
		t.Fatalf("expected pt-br fallback, got %q", lang)
	}
}
