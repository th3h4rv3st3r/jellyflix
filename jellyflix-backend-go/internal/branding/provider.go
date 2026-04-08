package branding

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type Provider struct {
	config models.BrandingConfiguration
}

type fileConfig struct {
	LoginDisclaimer     *string `json:"loginDisclaimer"`
	CustomCSS           *string `json:"customCss"`
	SplashscreenEnabled bool    `json:"splashscreenEnabled"`
}

func Load(path string) (*Provider, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Provider{}, nil
		}
		return nil, err
	}

	var raw fileConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		normalized := normalizeLegacyJSON(string(data))
		if normalized == "" || json.Unmarshal([]byte(normalized), &raw) != nil {
			return &Provider{}, err
		}
	}

	return &Provider{
		config: models.BrandingConfiguration{
			LoginDisclaimer:     raw.LoginDisclaimer,
			CustomCss:           raw.CustomCSS,
			SplashscreenEnabled: raw.SplashscreenEnabled,
		},
	}, nil
}

func normalizeLegacyJSON(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}

	replacer := strings.NewReplacer(
		`\\`, `\`,
		`\ `, `"`,
		`\,`, `,`,
		`\:`, `:`,
		`\"`, `"`,
	)
	normalized := replacer.Replace(trimmed)
	normalized = strings.ReplaceAll(normalized, "{ ", "{")
	normalized = strings.ReplaceAll(normalized, ", ", ",")
	if !strings.Contains(normalized, `"loginDisclaimer"`) {
		normalized = strings.ReplaceAll(normalized, "{loginDisclaimer", `{"loginDisclaimer"`)
		normalized = strings.ReplaceAll(normalized, ",customCss", `,"customCss"`)
		normalized = strings.ReplaceAll(normalized, ",splashscreenEnabled", `,"splashscreenEnabled"`)
	}
	return normalized
}

func (p *Provider) Configuration() models.BrandingConfiguration {
	if p == nil {
		return models.BrandingConfiguration{}
	}
	return p.config
}

func (p *Provider) CustomCSS() string {
	if p == nil || p.config.CustomCss == nil {
		return ""
	}
	return *p.config.CustomCss
}
