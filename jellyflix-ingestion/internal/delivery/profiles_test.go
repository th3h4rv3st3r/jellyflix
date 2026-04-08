package delivery

import (
	"testing"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
)

func TestSelectProfileUsesAnimeSDForLowResolutionAnime(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	probe := &ffmpeg.ProbeResult{
		Streams: []ffmpeg.StreamInfo{
			{CodecType: "video", Height: 480},
		},
	}

	selected := SelectProfile(cfg, "anime", probe)
	if selected.Name != "anime_sd" {
		t.Fatalf("expected anime_sd, got %s", selected.Name)
	}
	if selected.Settings.VideoTune != "animation" {
		t.Fatalf("expected animation tune, got %q", selected.Settings.VideoTune)
	}
	if selected.Settings.VideoPreset != "fast" {
		t.Fatalf("expected fast preset, got %q", selected.Settings.VideoPreset)
	}
	if selected.Settings.AudioBitrate != "96k" {
		t.Fatalf("expected 96k audio bitrate, got %q", selected.Settings.AudioBitrate)
	}
}

func TestSelectProfileUsesMovieHDForHighResolutionMovie(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	probe := &ffmpeg.ProbeResult{
		Streams: []ffmpeg.StreamInfo{
			{CodecType: "video", Height: 1080},
		},
	}

	selected := SelectProfile(cfg, "movie", probe)
	if selected.Name != "movie_hd" {
		t.Fatalf("expected movie_hd, got %s", selected.Name)
	}
	if selected.Settings.AudioBitrate != "160k" {
		t.Fatalf("expected 160k audio bitrate, got %q", selected.Settings.AudioBitrate)
	}
}

func TestSelectMigrationProfileUsesFixedTargetWhenProfilesDisabled(t *testing.T) {
	t.Parallel()

	cfg := testConfig()
	cfg.Migration.UseDeliveryProfiles = false
	cfg.Migration.TargetContainer = "mp4"
	cfg.Migration.TargetVideoCodec = "h264"
	cfg.Migration.TargetAudioCodec = "aac"
	cfg.Migration.VideoCRF = 26
	cfg.Migration.VideoPreset = "medium"
	cfg.Migration.AudioBitrate = "80k"
	cfg.Migration.AudioChannels = 2

	selected := SelectMigrationProfile(cfg, "anime", &ffmpeg.ProbeResult{})
	if selected.Name != "migration_fixed" {
		t.Fatalf("expected migration_fixed, got %s", selected.Name)
	}
	if selected.Settings.VideoCRF != 26 {
		t.Fatalf("expected fixed CRF 26, got %d", selected.Settings.VideoCRF)
	}
	if selected.Settings.AudioBitrate != "80k" {
		t.Fatalf("expected fixed audio bitrate 80k, got %q", selected.Settings.AudioBitrate)
	}
}

func TestValidateFootprintAcceptsOutputWithinGrowthBudget(t *testing.T) {
	t.Parallel()

	if err := ValidateFootprint(100, 130, 35); err != nil {
		t.Fatalf("expected footprint to pass, got %v", err)
	}
}

func TestValidateFootprintRejectsOutputAboveGrowthBudget(t *testing.T) {
	t.Parallel()

	if err := ValidateFootprint(100, 150, 35); err == nil {
		t.Fatal("expected footprint validation to fail")
	}
}

func testConfig() *config.Config {
	return &config.Config{
		Delivery: config.DeliveryConfig{
			TargetContainer:       "mp4",
			TargetVideoCodec:      "h264",
			TargetAudioCodec:      "aac",
			VideoCRF:              21,
			VideoPreset:           "medium",
			AudioBitrate:          "128k",
			AudioChannels:         2,
			MaxSizeGrowthPct:      25,
			SDMaxHeight:           576,
			VerifyPublishedAssets: true,
			Profiles: config.DeliveryProfilesConfig{
				AnimeSD: config.DeliveryProfile{
					VideoCRF:         24,
					VideoPreset:      "fast",
					VideoTune:        "animation",
					AudioBitrate:     "96k",
					MaxSizeGrowthPct: 35,
				},
				AnimeHD: config.DeliveryProfile{
					VideoCRF:         23,
					VideoPreset:      "medium",
					VideoTune:        "animation",
					AudioBitrate:     "112k",
					MaxSizeGrowthPct: 30,
				},
				SeriesSD: config.DeliveryProfile{
					VideoCRF:         23,
					VideoPreset:      "medium",
					AudioBitrate:     "112k",
					MaxSizeGrowthPct: 25,
				},
				SeriesHD: config.DeliveryProfile{
					VideoCRF:         22,
					VideoPreset:      "medium",
					AudioBitrate:     "128k",
					MaxSizeGrowthPct: 20,
				},
				MovieSD: config.DeliveryProfile{
					VideoCRF:         22,
					VideoPreset:      "medium",
					AudioBitrate:     "128k",
					MaxSizeGrowthPct: 15,
				},
				MovieHD: config.DeliveryProfile{
					VideoCRF:         23,
					VideoPreset:      "medium",
					AudioBitrate:     "160k",
					MaxSizeGrowthPct: 15,
				},
			},
		},
		Migration: config.MigrationConfig{
			MaxParallelJobs:     3,
			UseDeliveryProfiles: true,
		},
	}
}
