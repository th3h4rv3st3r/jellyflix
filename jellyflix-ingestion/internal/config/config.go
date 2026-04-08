package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds all application configuration.
type Config struct {
	InputDirs  []string `yaml:"input_dirs"`
	MoviesRoot string   `yaml:"movies_root"`
	SeriesRoot string   `yaml:"series_root"`
	LibraryDB  string   `yaml:"library_db"`
	CacheDB    string   `yaml:"cache_db"`

	MaxWorkers int     `yaml:"max_workers"`
	MinScore   float64 `yaml:"min_score"`

	PreferredAudioLanguages    []string `yaml:"preferred_audio_languages"`
	PreferredSubtitleLanguages []string `yaml:"preferred_subtitle_languages"`

	OpenRouter OpenRouterConfig `yaml:"openrouter"`
	Groq       GroqConfig       `yaml:"groq"`
	Gemini     GeminiConfig     `yaml:"gemini"`
	FFmpeg     FFmpegConfig     `yaml:"ffmpeg"`
	Watcher    WatcherConfig    `yaml:"watcher"`
	Refresh    RefreshConfig    `yaml:"refresh"`
	Delivery   DeliveryConfig   `yaml:"delivery"`
	Migration  MigrationConfig  `yaml:"migration"`

	DirMode          int    `yaml:"dir_mode"`
	FileMode         int    `yaml:"file_mode"`
	KeepSource       bool   `yaml:"keep_source"`
	NormalizeStreams bool   `yaml:"normalize_streams"`
	OverridesPath    string `yaml:"overrides_path"`

	// Env-only fields (not in YAML).
	OpenRouterAPIKey string `yaml:"-"`
	GroqAPIKey       string `yaml:"-"`
	GeminiAPIKey     string `yaml:"-"`
	TmdbAPIToken     string `yaml:"-"`
	TmdbAPIKey       string `yaml:"-"`
	AIFirstParsing   bool   `yaml:"-"` // AI as primary parser, regex as fallback
}

// OpenRouterConfig holds OpenRouter API settings.
type OpenRouterConfig struct {
	Model          string `yaml:"model"`
	FallbackModel  string `yaml:"fallback_model"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
	MaxRetries     int    `yaml:"max_retries"`
}

// GroqConfig holds Groq API settings.
type GroqConfig struct {
	Models         []string `yaml:"models"`
	TimeoutSeconds int      `yaml:"timeout_seconds"`
	MaxRetries     int      `yaml:"max_retries"`
}

// GeminiConfig holds Google Gemini API settings.
type GeminiConfig struct {
	TimeoutSeconds int `yaml:"timeout_seconds"`
	MaxRetries     int `yaml:"max_retries"`
}

// FFmpegConfig holds FFmpeg/FFprobe timeouts.
type FFmpegConfig struct {
	ProbeTimeoutSeconds int `yaml:"probe_timeout_seconds"`
	RemuxTimeoutSeconds int `yaml:"remux_timeout_seconds"`
}

// WatcherConfig holds directory watcher settings.
type WatcherConfig struct {
	StabilizeSeconds    int `yaml:"stabilize_seconds"`
	PollIntervalSeconds int `yaml:"poll_interval_seconds"`
}

// RefreshConfig controls periodic repair scans of the final library roots.
type RefreshConfig struct {
	Enabled          bool `yaml:"enabled"`
	IncludeMovies    bool `yaml:"include_movies"`
	IntervalMinutes  int  `yaml:"interval_minutes"`
	MaxJobsPerRun    int  `yaml:"max_jobs_per_run"`
	CooldownMinutes  int  `yaml:"cooldown_minutes"`
}

// DeliveryProfile describes one concrete hot playback encoding profile.
type DeliveryProfile struct {
	TargetContainer  string `yaml:"target_container"`
	TargetVideoCodec string `yaml:"target_video_codec"`
	TargetAudioCodec string `yaml:"target_audio_codec"`
	VideoCRF         int    `yaml:"video_crf"`
	VideoPreset      string `yaml:"video_preset"`
	VideoTune        string `yaml:"video_tune"`
	VideoProfile     string `yaml:"video_profile"`
	VideoLevel       string `yaml:"video_level"`
	VideoPixFmt      string `yaml:"video_pix_fmt"`
	VideoMovFlags    string `yaml:"video_mov_flags"`
	AudioBitrate     string `yaml:"audio_bitrate"`
	AudioChannels    int    `yaml:"audio_channels"`
	MaxSizeGrowthPct int    `yaml:"max_size_growth_pct"`
}

// DeliveryProfilesConfig groups profile overrides by content class.
type DeliveryProfilesConfig struct {
	AnimeSD  DeliveryProfile `yaml:"anime_sd"`
	AnimeHD  DeliveryProfile `yaml:"anime_hd"`
	SeriesSD DeliveryProfile `yaml:"series_sd"`
	SeriesHD DeliveryProfile `yaml:"series_hd"`
	MovieSD  DeliveryProfile `yaml:"movie_sd"`
	MovieHD  DeliveryProfile `yaml:"movie_hd"`
}

// DeliveryConfig controls the hot playback asset written during normal ingestion.
type DeliveryConfig struct {
	TargetContainer       string                 `yaml:"target_container"`
	TargetVideoCodec      string                 `yaml:"target_video_codec"`
	TargetAudioCodec      string                 `yaml:"target_audio_codec"`
	VideoCRF              int                    `yaml:"video_crf"`
	VideoPreset           string                 `yaml:"video_preset"`
	VideoTune             string                 `yaml:"video_tune"`
	VideoProfile          string                 `yaml:"video_profile"`
	VideoLevel            string                 `yaml:"video_level"`
	VideoPixFmt           string                 `yaml:"video_pix_fmt"`
	VideoMovFlags         string                 `yaml:"video_mov_flags"`
	AudioBitrate          string                 `yaml:"audio_bitrate"`
	AudioChannels         int                    `yaml:"audio_channels"`
	MaxSizeGrowthPct      int                    `yaml:"max_size_growth_pct"`
	SDMaxHeight           int                    `yaml:"sd_max_height"`
	VerifyPublishedAssets bool                   `yaml:"verify_published_assets"`
	Profiles              DeliveryProfilesConfig `yaml:"profiles"`
}

// MigrationConfig controls compatibility migration of the legacy library.
type MigrationConfig struct {
	ScanRoots           []string `yaml:"scan_roots"`
	LegacyLibraryDB     string   `yaml:"legacy_library_db"`
	LegacyMoviesRoot    string   `yaml:"legacy_movies_root"`
	LegacySeriesRoot    string   `yaml:"legacy_series_root"`
	MaxParallelJobs     int      `yaml:"max_parallel_jobs"`
	TargetContainer     string   `yaml:"target_container"`
	TargetVideoCodec    string   `yaml:"target_video_codec"`
	TargetAudioCodec    string   `yaml:"target_audio_codec"`
	VideoCRF            int      `yaml:"video_crf"`
	VideoPreset         string   `yaml:"video_preset"`
	VideoTune           string   `yaml:"video_tune"`
	AudioBitrate        string   `yaml:"audio_bitrate"`
	AudioChannels       int      `yaml:"audio_channels"`
	UseDeliveryProfiles bool     `yaml:"use_delivery_profiles"`
	KeepOriginal        bool     `yaml:"keep_original"`
	BackupRoot          string   `yaml:"backup_root"`
}

// Load reads configuration from a YAML file and overlays env vars.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	cfg := defaults()

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	cfg.OpenRouterAPIKey = getenvSecret("OPENROUTER_API_KEY")
	cfg.GroqAPIKey = getenvSecret("GROQ_API_KEY")
	cfg.GeminiAPIKey = getenvSecret("GEMINI_API_KEY")
	cfg.TmdbAPIToken = getenvSecret("TMDB_API_TOKEN")
	cfg.TmdbAPIKey = getenvSecret("TMDB_API_KEY")

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func getenvSecret(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value != "" {
		return value
	}
	filePath := strings.TrimSpace(os.Getenv(key + "_FILE"))
	if filePath == "" {
		return ""
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func defaults() *Config {
	return &Config{
		MaxWorkers:                 3,
		MinScore:                   0.74,
		DirMode:                    0o775,
		FileMode:                   0o664,
		KeepSource:                 false,
		NormalizeStreams:           true,
		OverridesPath:              "overrides.json",
		PreferredAudioLanguages:    []string{"pt-br", "pt", "en"},
		PreferredSubtitleLanguages: []string{"pt-br", "pt", "en"},
		OpenRouter: OpenRouterConfig{
			Model:          "qwen/qwen3.6-plus:free",
			FallbackModel:  "minimax/minimax-m2.5:free",
			TimeoutSeconds: 10,
			MaxRetries:     2,
		},
		Groq: GroqConfig{
			Models:         []string{"llama-3.1-8b-instant", "llama-3.3-70b-versatile"},
			TimeoutSeconds: 8,
			MaxRetries:     1,
		},
		Gemini: GeminiConfig{
			TimeoutSeconds: 15,
			MaxRetries:     2,
		},
		FFmpeg: FFmpegConfig{
			ProbeTimeoutSeconds: 60,
			RemuxTimeoutSeconds: 14400,
		},
		Watcher: WatcherConfig{
			StabilizeSeconds:    3,
			PollIntervalSeconds: 10,
		},
		Refresh: RefreshConfig{
			Enabled:         true,
			IncludeMovies:   false,
			IntervalMinutes: 30,
			MaxJobsPerRun:   40,
			CooldownMinutes: 360,
		},
		Delivery: DeliveryConfig{
			TargetContainer:       "mp4",
			TargetVideoCodec:      "h264",
			TargetAudioCodec:      "aac",
			VideoCRF:              22,
			VideoPreset:           "medium",
			VideoTune:             "film",
			VideoProfile:          "high",
			VideoLevel:            "4.1",
			VideoPixFmt:           "yuv420p",
			VideoMovFlags:         "+faststart",
			AudioBitrate:          "160k",
			AudioChannels:         2,
			MaxSizeGrowthPct:      30,
			SDMaxHeight:           576,
			VerifyPublishedAssets: true,
			Profiles: DeliveryProfilesConfig{
				AnimeSD: DeliveryProfile{
					VideoCRF:         26,
					VideoPreset:      "medium",
					VideoTune:        "animation",
					AudioBitrate:     "128k",
					MaxSizeGrowthPct: 35,
				},
				AnimeHD: DeliveryProfile{
					VideoCRF:         25,
					VideoPreset:      "medium",
					VideoTune:        "animation",
					AudioBitrate:     "128k",
					MaxSizeGrowthPct: 35,
				},
				SeriesSD: DeliveryProfile{
					VideoCRF:         24,
					VideoPreset:      "medium",
					AudioBitrate:     "128k",
					MaxSizeGrowthPct: 51,
				},
				SeriesHD: DeliveryProfile{
					VideoCRF:         23,
					VideoPreset:      "medium",
					AudioBitrate:     "160k",
					MaxSizeGrowthPct: 35,
				},
				MovieSD: DeliveryProfile{
					VideoCRF:         22,
					VideoPreset:      "fast",
					AudioBitrate:     "160k",
					MaxSizeGrowthPct: 18,
				},
				MovieHD: DeliveryProfile{
					VideoCRF:         22,
					VideoPreset:      "fast",
					AudioBitrate:     "192k",
					MaxSizeGrowthPct: 18,
				},
			},
		},
		Migration: MigrationConfig{
			MaxParallelJobs:     3,
			TargetContainer:     "mp4",
			TargetVideoCodec:    "h264",
			TargetAudioCodec:    "aac",
			VideoCRF:            21,
			VideoPreset:         "fast",
			AudioBitrate:        "160k",
			AudioChannels:       2,
			UseDeliveryProfiles: true,
			KeepOriginal:        false,
		},
	}
}

func (c *Config) validate() error {
	if len(c.InputDirs) == 0 {
		return fmt.Errorf("config: input_dirs must have at least one entry")
	}
	if c.MoviesRoot == "" && c.SeriesRoot == "" {
		return fmt.Errorf("config: at least one of movies_root or series_root must be set")
	}
	if c.LibraryDB == "" {
		return fmt.Errorf("config: library_db path is required")
	}
	if c.CacheDB == "" {
		// Default cache_db next to library_db.
		c.CacheDB = filepath.Join(filepath.Dir(c.LibraryDB), "tmdb_cache.db")
	}
	if c.Refresh.IntervalMinutes <= 0 {
		c.Refresh.IntervalMinutes = 30
	}
	if c.Refresh.MaxJobsPerRun <= 0 {
		c.Refresh.MaxJobsPerRun = 40
	}
	if c.Refresh.CooldownMinutes <= 0 {
		c.Refresh.CooldownMinutes = 360
	}
	if c.Delivery.TargetContainer == "" {
		c.Delivery.TargetContainer = "mp4"
	}
	if c.Delivery.TargetVideoCodec == "" {
		c.Delivery.TargetVideoCodec = "h264"
	}
	if c.Delivery.TargetAudioCodec == "" {
		c.Delivery.TargetAudioCodec = "aac"
	}
	if c.Delivery.VideoCRF <= 0 {
		c.Delivery.VideoCRF = 21
	}
	if c.Delivery.VideoPreset == "" {
		c.Delivery.VideoPreset = "medium"
	}
	if c.Delivery.AudioBitrate == "" {
		c.Delivery.AudioBitrate = "128k"
	}
	if c.Delivery.AudioChannels <= 0 {
		c.Delivery.AudioChannels = 2
	}
	if c.Delivery.MaxSizeGrowthPct < 0 {
		c.Delivery.MaxSizeGrowthPct = 0
	}
	if c.Delivery.SDMaxHeight <= 0 {
		c.Delivery.SDMaxHeight = 576
	}
	if len(c.Migration.ScanRoots) == 0 {
		if c.MoviesRoot != "" {
			c.Migration.ScanRoots = append(c.Migration.ScanRoots, c.MoviesRoot)
		}
		if c.SeriesRoot != "" {
			c.Migration.ScanRoots = append(c.Migration.ScanRoots, c.SeriesRoot)
		}
	}
	if c.Migration.TargetContainer == "" {
		c.Migration.TargetContainer = c.Delivery.TargetContainer
	}
	if c.Migration.TargetVideoCodec == "" {
		c.Migration.TargetVideoCodec = c.Delivery.TargetVideoCodec
	}
	if c.Migration.TargetAudioCodec == "" {
		c.Migration.TargetAudioCodec = c.Delivery.TargetAudioCodec
	}
	if c.Migration.VideoCRF <= 0 {
		c.Migration.VideoCRF = c.Delivery.VideoCRF
	}
	if c.Migration.VideoPreset == "" {
		c.Migration.VideoPreset = c.Delivery.VideoPreset
	}
	if c.Migration.VideoTune == "" {
		c.Migration.VideoTune = c.Delivery.VideoTune
	}
	if c.Migration.AudioBitrate == "" {
		c.Migration.AudioBitrate = c.Delivery.AudioBitrate
	}
	if c.Migration.AudioChannels <= 0 {
		c.Migration.AudioChannels = c.Delivery.AudioChannels
	}
	if c.Migration.MaxParallelJobs < 1 {
		c.Migration.MaxParallelJobs = 1
	}
	if c.Migration.KeepOriginal && c.Migration.BackupRoot == "" {
		c.Migration.BackupRoot = filepath.Join(c.LibraryDBDir(), "migration-backups")
	}
	if c.MaxWorkers < 1 {
		c.MaxWorkers = 1
	}
	if c.MinScore <= 0 {
		c.MinScore = 0.74
	}
	return nil
}

// LibraryDBDir returns the directory containing the library database.
func (c *Config) LibraryDBDir() string {
	return filepath.Dir(c.LibraryDB)
}

// HasTmdbCredentials reports whether TMDB integration is configured.
func (c *Config) HasTmdbCredentials() bool {
	return c.TmdbAPIToken != "" || c.TmdbAPIKey != ""
}
