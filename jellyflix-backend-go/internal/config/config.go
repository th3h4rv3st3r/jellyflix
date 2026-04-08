package config

import (
	"crypto/sha256"
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type Config struct {
	ListenAddr             string
	LibraryDBPath          string
	BrandingConfigPath     string
	AuthDBPath             string
	RuntimeMoviesRoot      string
	RuntimeSeriesRoot      string
	NativeAuthTokenKey     string
	NativeAuthTokenTTL     time.Duration
	FFprobePath            string
	FFprobeTimeout         time.Duration
	PublishedServerURL     string
	ServerName             string
	ServerVersion          string
	ServerID               string
	StartupWizardCompleted bool
	AllowAnonymousSegments bool
}

func Load() Config {
	cfg := Config{
		ListenAddr:             getenv("LISTEN_ADDR", ":8080"),
		LibraryDBPath:          getenv("LIBRARY_DB_PATH", "/app/data/library.db"),
		BrandingConfigPath:     getenv("BRANDING_CONFIG_PATH", "/app/config/branding.json"),
		AuthDBPath:             getenv("AUTH_DB_PATH", ""),
		RuntimeMoviesRoot:      getenv("RUNTIME_MOVIES_ROOT", "/app/media/movies"),
		RuntimeSeriesRoot:      getenv("RUNTIME_SERIES_ROOT", "/app/media/series"),
		NativeAuthTokenKey:     getenvSecret("NATIVE_AUTH_TOKEN_KEY"),
		NativeAuthTokenTTL:     getenvDurationHours("NATIVE_AUTH_TOKEN_TTL_HOURS", 30*24*time.Hour),
		FFprobePath:            getenv("FFPROBE_PATH", "ffprobe"),
		FFprobeTimeout:         getenvDurationSeconds("FFPROBE_TIMEOUT_SECONDS", 5*time.Second),
		PublishedServerURL:     getenv("PUBLISHED_SERVER_URL", ""),
		ServerName:             getenv("SERVER_NAME", "Jellyflix"),
		ServerVersion:          getenv("SERVER_VERSION", "10.12.0"),
		ServerID:               getenv("SERVER_ID", ""),
		StartupWizardCompleted: getenvBool("STARTUP_WIZARD_COMPLETED", true),
		AllowAnonymousSegments: getenvBool("ALLOW_ANONYMOUS_SEGMENTS", true),
	}

	if cfg.ServerID == "" {
		cfg.ServerID = deriveStableServerID(cfg.PublishedServerURL, cfg.ServerName)
	}

	return cfg
}

func (c Config) SystemInfo() models.SystemInfoResponse {
	return models.SystemInfoResponse{
		ID:                     c.ServerID,
		ServerName:             c.ServerName,
		Version:                c.ServerVersion,
		ProductName:            "jellyfin",
		OperatingSystem:        "Linux",
		LocalAddress:           c.PublishedServerURL,
		WanAddress:             c.PublishedServerURL,
		StartupWizardCompleted: c.StartupWizardCompleted,
	}
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.ListenAddr) == "" {
		return errorf("LISTEN_ADDR is required")
	}
	if strings.TrimSpace(c.LibraryDBPath) == "" {
		return errorf("LIBRARY_DB_PATH is required")
	}
	if strings.TrimSpace(c.FFprobePath) == "" {
		return errorf("FFPROBE_PATH is required")
	}
	if strings.TrimSpace(c.NativeAuthTokenKey) != "" && len(strings.TrimSpace(c.NativeAuthTokenKey)) < 32 {
		return errorf("NATIVE_AUTH_TOKEN_KEY must be at least 32 characters when configured")
	}
	return nil
}

func deriveStableServerID(publishedServerURL, serverName string) string {
	seed := publishedServerURL
	if seed == "" {
		seed = serverName
	}

	hash := sha256.Sum256([]byte(seed))
	var uuidBytes [16]byte
	copy(uuidBytes[:], hash[:16])
	binary.BigEndian.PutUint16(uuidBytes[6:8], (binary.BigEndian.Uint16(uuidBytes[6:8])&0x0fff)|0x4000)
	uuidBytes[8] = (uuidBytes[8] & 0x3f) | 0x80
	return uuid.UUID(uuidBytes).String()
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

func getenv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getenvBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvDurationSeconds(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func getenvDurationHours(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	hours, err := strconv.Atoi(value)
	if err != nil || hours <= 0 {
		return fallback
	}
	return time.Duration(hours) * time.Hour
}

func errorf(message string) error {
	return &configError{message: message}
}

type configError struct {
	message string
}

func (e *configError) Error() string {
	return e.message
}
