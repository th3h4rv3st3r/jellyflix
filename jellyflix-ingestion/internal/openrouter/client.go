package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/jellyflix/jellyflix-ingestion/internal/resilience"
)

const baseURL = "https://openrouter.ai/api/v1/chat/completions"

// ParseResult is the structured response expected from the LLM.
type ParseResult struct {
	Type       string  `json:"type"`
	Title      string  `json:"title"`
	Year       int     `json:"year"`
	Season     int     `json:"season"`
	Episode    int     `json:"episode"`
	TmdbID     int     `json:"tmdb_id"`
	Confidence float64 `json:"confidence"`
}

// Client interacts with the OpenRouter completions API.
type Client struct {
	apiKey        string
	model         string
	fallbackModel string
	timeout       time.Duration
	maxRetries    int
	httpClient    *http.Client
	logger        *slog.Logger
	breaker       *resilience.Breaker
	rateGate      *resilience.RateGate
}

// New creates an OpenRouter client with primary and fallback models.
func New(apiKey, model, fallbackModel string, timeoutSec, maxRetries int, logger *slog.Logger) *Client {
	timeout := time.Duration(timeoutSec) * time.Second
	return &Client{
		apiKey:        apiKey,
		model:         model,
		fallbackModel: fallbackModel,
		timeout:       timeout,
		maxRetries:    maxRetries,
		httpClient:    &http.Client{Timeout: timeout + 5*time.Second},
		logger:        logger,
		breaker:       resilience.NewBreaker("openrouter", 3, 2*time.Minute),
		rateGate:      resilience.NewRateGate(6),
	}
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	ResponseFormat responseFormat `json:"response_format"`
	Temperature    float64        `json:"temperature"`
	MaxTokens      int            `json:"max_tokens"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// systemPrompt is optimized for media identification with Portuguese/Brazilian releases.
// It requests tmdb_id when the model can identify the exact title.
const systemPrompt = `You are a media identification expert. Given a media filename and optional context, return ONLY a valid JSON object with these exact fields:

{
  "type": "movie" | "series" | "anime",
  "title": "clean title (prefer Portuguese title if known for Brazilian releases)",
  "year": 2024,
  "season": 1,
  "episode": 5,
  "tmdb_id": 12345,
  "confidence": 0.95
}

Rules:
- The title MUST be what you would type directly into TheMovieDatabase search box.
- Strip ALL release groups, quality tags, codecs, site names, promo text and numbering noise (e.g., "1080p", "WEB-DL", "x264", "RARBG", "DUAL", "DUBLADO", "LEGENDADO", "Filme 3", "-041").
- For series/anime: title = series name ONLY (no episode info in title).
- For movies inside franchises, keep only the real movie title/subtitle that TMDB expects; remove local pack labels like "Filme 2", "Movie 4", etc.
- Detect anime absolute episode numbering (e.g., "Naruto 142" = season 6, episode 18).
- If you know the exact TMDB ID for this title, include it as an integer. If unsure, use 0.
- Year = release year of the SERIES/MOVIE, not the file release year.
- Prefer the title variant that best matches TMDB search success, not necessarily the filename language.
- Season and episode: extract from filename patterns like S01E05, 1x05, EP05, etc. If not a series/anime, use 0.
- Confidence: your confidence from 0.0 to 1.0.
- Return ONLY the JSON object. No markdown. No code blocks. No explanation.`

// ParseFilename sends a filename to OpenRouter for disambiguation.
// Tries the primary model first, then falls back to the fallback model.
// Returns nil if both models fail after all retries.
func (c *Client) ParseFilename(ctx context.Context, filename string) (*ParseResult, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("openrouter: api key not configured")
	}
	if err := c.breaker.Allow(); err != nil {
		return nil, err
	}
	if err := c.rateGate.Wait(ctx); err != nil {
		return nil, err
	}

	// Try primary model.
	result, err := c.tryModel(ctx, c.model, filename)
	if err == nil {
		c.breaker.Success()
		return result, nil
	}
	c.logger.Warn("primary model exhausted, trying fallback",
		"primary", c.model, "fallback", c.fallbackModel, "error", err)

	// Try fallback model.
	if c.fallbackModel != "" && c.fallbackModel != c.model {
		result, err = c.tryModel(ctx, c.fallbackModel, filename)
		if err == nil {
			return result, nil
		}
		c.logger.Warn("fallback model also exhausted", "fallback", c.fallbackModel, "error", err)
	}

	c.breaker.Failure()
	return nil, fmt.Errorf("openrouter: all models failed for %q: %w", filename, err)
}

func (c *Client) tryModel(ctx context.Context, model, filename string) (*ParseResult, error) {
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(math.Pow(2, float64(attempt-1))*500) * time.Millisecond
			c.logger.Info("openrouter retry", "model", model, "attempt", attempt, "backoff", backoff)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		result, err := c.doRequest(ctx, model, filename)
		if err != nil {
			lastErr = err
			c.logger.Warn("openrouter request failed", "model", model, "attempt", attempt, "error", err)
			continue
		}
		return result, nil
	}
	return nil, fmt.Errorf("model %s: all %d attempts failed: %w", model, c.maxRetries+1, lastErr)
}

func (c *Client) doRequest(ctx context.Context, model, filename string) (*ParseResult, error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	body := chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: filename},
		},
		ResponseFormat: responseFormat{Type: "json_object"},
		Temperature:    0.1,
		MaxTokens:      256,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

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

	var chatResp chatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}

	if chatResp.Error != nil {
		return nil, fmt.Errorf("api error: %s", chatResp.Error.Message)
	}

	if len(chatResp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	content := chatResp.Choices[0].Message.Content
	// Strip markdown code blocks if present.
	content = stripMarkdownCodeBlocks(content)

	var result ParseResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, fmt.Errorf("unmarshal parse result from %q: %w", content, err)
	}

	if result.Title == "" {
		return nil, fmt.Errorf("empty title in response")
	}

	return &result, nil
}

// stripMarkdownCodeBlocks removes ```json ... ``` wrappers that some models add.
func stripMarkdownCodeBlocks(s string) string {
	// Remove ```json prefix.
	if len(s) > 7 && s[:7] == "```json" {
		s = s[7:]
	}
	// Remove ``` prefix without language.
	if len(s) > 3 && s[:3] == "```" {
		s = s[3:]
	}
	// Remove trailing ```.
	if len(s) > 3 && s[len(s)-3:] == "```" {
		s = s[:len(s)-3]
	}
	return s
}
