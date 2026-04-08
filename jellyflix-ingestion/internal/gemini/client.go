package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-ingestion/internal/resilience"
)

const geminiURL = "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent"

// ParseResult is the structured response expected from Gemini.
type ParseResult struct {
	Type       string  `json:"type"`
	Title      string  `json:"title"`
	Year       int     `json:"year"`
	Season     int     `json:"season"`
	Episode    int     `json:"episode"`
	TmdbID     int     `json:"tmdb_id"`
	Confidence float64 `json:"confidence"`
}

// Client interacts with the Google Gemini API.
type Client struct {
	apiKey     string
	timeout    time.Duration
	maxRetries int
	httpClient *http.Client
	logger     *slog.Logger
	breaker    *resilience.Breaker
	rateGate   *resilience.RateGate
}

// New creates a Gemini client.
func New(apiKey string, timeoutSec, maxRetries int, logger *slog.Logger) *Client {
	timeout := time.Duration(timeoutSec) * time.Second
	return &Client{
		apiKey:     apiKey,
		timeout:    timeout,
		maxRetries: maxRetries,
		httpClient: &http.Client{Timeout: timeout + 10*time.Second},
		logger:     logger,
		breaker:    resilience.NewBreaker("gemini", 3, 3*time.Minute),
		rateGate:   resilience.NewRateGate(4),
	}
}

const systemPrompt = `You are a media identification expert. Given ONLY a media filename, return ONLY a valid JSON object with these exact fields:
{"type":"movie"|"series"|"anime","title":"clean title","year":2024,"season":0,"episode":0,"tmdb_id":0,"confidence":0.95}

Rules:
- The title MUST be what you would type directly into TheMovieDatabase search box.
- Strip ALL release groups, quality tags, codecs, site names, promo text and numbering noise (e.g., "1080p", "BDRip", "HEVC", "Trial Áudio", "DUAL", "Filme 3", "-040").
- For series/anime: title = series name ONLY (no episode info in title).
- For movies inside franchises, keep only the real movie title/subtitle that TMDB expects; remove local pack labels like "Filme 2", "Movie 4", etc.
- If you know the exact TMDB ID, include it. If unsure, use 0.
- Year = release year of the SERIES/MOVIE.
- Prefer the title variant that best matches TMDB search success, not necessarily the filename language.
- Return ONLY the JSON. No markdown. No explanation.`

type geminiRequest struct {
	Contents         []geminiContent `json:"contents"`
	GenerationConfig struct {
		Temperature      float64 `json:"temperature"`
		MaxOutputTokens  int     `json:"maxOutputTokens"`
		ResponseMimeType string  `json:"responseMimeType"`
	} `json:"generationConfig"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ParseFilename sends a filename to Gemini for disambiguation.
func (c *Client) ParseFilename(ctx context.Context, filename string) (*ParseResult, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("gemini: api key not configured")
	}
	if err := c.breaker.Allow(); err != nil {
		return nil, err
	}
	if err := c.rateGate.Wait(ctx); err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(math.Pow(2, float64(attempt-1))*500) * time.Millisecond
			c.logger.Info("gemini retry", "attempt", attempt, "backoff", backoff)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		result, err := c.doRequest(ctx, filename)
		if err == nil {
			c.breaker.Success()
			return result, nil
		}
		lastErr = err
		c.logger.Warn("gemini request failed", "attempt", attempt, "error", err)
	}

	c.breaker.Failure()
	return nil, fmt.Errorf("gemini: all %d attempts failed: %w", c.maxRetries+1, lastErr)
}

func (c *Client) doRequest(ctx context.Context, filename string) (*ParseResult, error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	url := fmt.Sprintf("%s?key=%s", geminiURL, c.apiKey)

	reqBody := geminiRequest{
		Contents: []geminiContent{
			{Parts: []geminiPart{{Text: systemPrompt + "\n\nFilename: " + filename}}},
		},
	}
	reqBody.GenerationConfig.Temperature = 0.1
	reqBody.GenerationConfig.MaxOutputTokens = 256
	reqBody.GenerationConfig.ResponseMimeType = "application/json"

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, string(respBody))
	}

	var gemResp geminiResponse
	if err := json.Unmarshal(respBody, &gemResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}

	if gemResp.Error != nil {
		return nil, fmt.Errorf("api error: %s", gemResp.Error.Message)
	}

	if len(gemResp.Candidates) == 0 || len(gemResp.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("no content in response")
	}

	content := gemResp.Candidates[0].Content.Parts[0].Text
	content = stripMarkdown(content)

	var result ParseResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, fmt.Errorf("unmarshal parse result from %q: %w", content, err)
	}

	if result.Title == "" {
		return nil, fmt.Errorf("empty title in response")
	}

	return &result, nil
}

func stripMarkdown(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```json") {
		s = s[7:]
	} else if strings.HasPrefix(s, "```") {
		s = s[3:]
	}
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "```") {
		s = s[:len(s)-3]
	}
	return strings.TrimSpace(s)
}
