package delivery

import (
	"strings"

	"github.com/jellyflix/jellyflix-ingestion/internal/config"
	"github.com/jellyflix/jellyflix-ingestion/internal/ffmpeg"
)

// SelectedProfile is the resolved delivery profile chosen for one media item.
type SelectedProfile struct {
	Name     string
	Settings config.DeliveryProfile
}

// SelectProfile resolves the most appropriate hot delivery profile for a media item.
func SelectProfile(cfg *config.Config, mediaType string, probe *ffmpeg.ProbeResult) SelectedProfile {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	height := maxVideoHeight(probe)
	isSD := height > 0 && height <= cfg.Delivery.SDMaxHeight

	switch mediaType {
	case "anime":
		if isSD {
			return SelectedProfile{Name: "anime_sd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.AnimeSD)}
		}
		return SelectedProfile{Name: "anime_hd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.AnimeHD)}
	case "movie":
		if isSD {
			return SelectedProfile{Name: "movie_sd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.MovieSD)}
		}
		return SelectedProfile{Name: "movie_hd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.MovieHD)}
	default:
		if isSD {
			return SelectedProfile{Name: "series_sd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.SeriesSD)}
		}
		return SelectedProfile{Name: "series_hd", Settings: mergeProfile(cfg.Delivery, cfg.Delivery.Profiles.SeriesHD)}
	}
}

// SelectMigrationProfile resolves the migration profile. When disabled, it keeps the explicit migration target.
func SelectMigrationProfile(cfg *config.Config, mediaType string, probe *ffmpeg.ProbeResult) SelectedProfile {
	if !cfg.Migration.UseDeliveryProfiles {
		return SelectedProfile{
			Name: "migration_fixed",
			Settings: config.DeliveryProfile{
				TargetContainer:  cfg.Migration.TargetContainer,
				TargetVideoCodec: cfg.Migration.TargetVideoCodec,
				TargetAudioCodec: cfg.Migration.TargetAudioCodec,
				VideoCRF:         cfg.Migration.VideoCRF,
				VideoPreset:      cfg.Migration.VideoPreset,
				VideoTune:        cfg.Migration.VideoTune,
				AudioBitrate:     cfg.Migration.AudioBitrate,
				AudioChannels:    cfg.Migration.AudioChannels,
			},
		}
	}

	selected := SelectProfile(cfg, mediaType, probe)
	selected.Name = "migration_" + selected.Name
	return selected
}

// Target converts the selected profile into a compatibility target.
func Target(selected SelectedProfile) ffmpeg.CompatibilityTarget {
	return ffmpeg.CompatibilityTarget{
		Container:     selected.Settings.TargetContainer,
		VideoCodec:    selected.Settings.TargetVideoCodec,
		AudioCodec:    selected.Settings.TargetAudioCodec,
		AudioChannels: selected.Settings.AudioChannels,
	}
}

// Options converts the selected profile into ffmpeg conversion options.
func Options(selected SelectedProfile, title string, audioLanguages, subtitleLanguages []string) ffmpeg.CompatibilityTranscodeOptions {
	return ffmpeg.CompatibilityTranscodeOptions{
		ProfileName:                selected.Name,
		Title:                      title,
		Target:                     Target(selected),
		VideoCRF:                   selected.Settings.VideoCRF,
		VideoPreset:                selected.Settings.VideoPreset,
		VideoTune:                  selected.Settings.VideoTune,
		VideoProfile:               selected.Settings.VideoProfile,
		VideoLevel:                 selected.Settings.VideoLevel,
		VideoPixFmt:                selected.Settings.VideoPixFmt,
		VideoMovFlags:              selected.Settings.VideoMovFlags,
		AudioBitrate:               selected.Settings.AudioBitrate,
		AudioChannels:              selected.Settings.AudioChannels,
		PreferredAudioLanguages:    audioLanguages,
		PreferredSubtitleLanguages: subtitleLanguages,
	}
}

// MigrationOptions converts a selected migration profile into ffmpeg compatibility options.
func MigrationOptions(cfg *config.Config, selected SelectedProfile, title string) ffmpeg.CompatibilityTranscodeOptions {
	return Options(selected, title, cfg.PreferredAudioLanguages, cfg.PreferredSubtitleLanguages)
}

func mergeProfile(base config.DeliveryConfig, override config.DeliveryProfile) config.DeliveryProfile {
	resolved := config.DeliveryProfile{
		TargetContainer:  base.TargetContainer,
		TargetVideoCodec: base.TargetVideoCodec,
		TargetAudioCodec: base.TargetAudioCodec,
		VideoCRF:         base.VideoCRF,
		VideoPreset:      base.VideoPreset,
		VideoTune:        base.VideoTune,
		VideoProfile:     base.VideoProfile,
		VideoLevel:       base.VideoLevel,
		VideoPixFmt:      base.VideoPixFmt,
		VideoMovFlags:    base.VideoMovFlags,
		AudioBitrate:     base.AudioBitrate,
		AudioChannels:    base.AudioChannels,
		MaxSizeGrowthPct: base.MaxSizeGrowthPct,
	}

	if override.TargetContainer != "" {
		resolved.TargetContainer = override.TargetContainer
	}
	if override.TargetVideoCodec != "" {
		resolved.TargetVideoCodec = override.TargetVideoCodec
	}
	if override.TargetAudioCodec != "" {
		resolved.TargetAudioCodec = override.TargetAudioCodec
	}
	if override.VideoCRF > 0 {
		resolved.VideoCRF = override.VideoCRF
	}
	if override.VideoPreset != "" {
		resolved.VideoPreset = override.VideoPreset
	}
	if override.VideoTune != "" {
		resolved.VideoTune = override.VideoTune
	}
	if override.VideoProfile != "" {
		resolved.VideoProfile = override.VideoProfile
	}
	if override.VideoLevel != "" {
		resolved.VideoLevel = override.VideoLevel
	}
	if override.VideoPixFmt != "" {
		resolved.VideoPixFmt = override.VideoPixFmt
	}
	if override.VideoMovFlags != "" {
		resolved.VideoMovFlags = override.VideoMovFlags
	}
	if override.AudioBitrate != "" {
		resolved.AudioBitrate = override.AudioBitrate
	}
	if override.AudioChannels > 0 {
		resolved.AudioChannels = override.AudioChannels
	}
	if override.MaxSizeGrowthPct > 0 {
		resolved.MaxSizeGrowthPct = override.MaxSizeGrowthPct
	}

	return resolved
}

func maxVideoHeight(probe *ffmpeg.ProbeResult) int {
	if probe == nil {
		return 0
	}

	maxHeight := 0
	for _, stream := range probe.Streams {
		if stream.CodecType == "video" && stream.Height > maxHeight {
			maxHeight = stream.Height
		}
	}

	return maxHeight
}
