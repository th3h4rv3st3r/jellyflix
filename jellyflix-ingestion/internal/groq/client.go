package groq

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

const baseURL = "https://api.groq.com/openai/v1/chat/completions"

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

// Client interacts with the Groq API.
type Client struct {
	apiKey     string
	models     []string
	timeout    time.Duration
	maxRetries int
	httpClient *http.Client
	logger     *slog.Logger
	breaker    *resilience.Breaker
	rateGate   *resilience.RateGate
}

// New creates a Groq client with multiple model fallbacks.
// Models are tried in order: first successful response wins.
func New(apiKey string, models []string, timeoutSec, maxRetries int, logger *slog.Logger) *Client {
	if len(models) == 0 {
		models = []string{"llama-3.3-70b-versatile", "llama-3.1-8b-instant", "mixtral-8x7b-32768"}
	}
	timeout := time.Duration(timeoutSec) * time.Second
	return &Client{
		apiKey:     apiKey,
		models:     models,
		timeout:    timeout,
		maxRetries: maxRetries,
		httpClient: &http.Client{Timeout: timeout + 10*time.Second},
		logger:     logger,
		breaker:    resilience.NewBreaker("groq", 3, 2*time.Minute),
		rateGate:   resilience.NewRateGate(25),
	}
}

const systemPrompt = `You are a media identification expert. Given ONLY a media filename, return ONLY a valid JSON object with these exact fields:
{"type":"movie"|"series"|"anime","title":"clean title","year":2024,"season":0,"episode":0,"tmdb_id":0,"confidence":0.95}

Rules:
- The title MUST be what you would type directly into TheMovieDatabase search box.
- Strip ALL release groups, quality tags, codecs, site names, promo text and numbering noise (e.g., "1080p", "BDRip", "HEVC", "AC3", "Mini-MemoriadaTV", "DartinhuRMZ", "Filme 3", "-041").
- For series/anime: title = series name ONLY (no episode info in title).
- For movies inside franchises, keep only the real movie title/subtitle that TMDB expects; remove local pack labels like "Filme 2", "Movie 4", etc.
- If you know the exact TMDB ID, include it. If unsure, use 0.
- Year = release year of the SERIES/MOVIE.
- Prefer the title variant that best matches TMDB search success, not necessarily the filename language.
- Return ONLY the JSON. No markdown. No explanation.`

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens"`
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

// ParseFilename sends a filename to Groq for disambiguation.
// Tries each model in order until one succeeds.
func (c *Client) ParseFilename(ctx context.Context, filename string) (*ParseResult, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("groq: api key not configured")
	}
	if err := c.breaker.Allow(); err != nil {
		return nil, err
	}
	if err := c.rateGate.Wait(ctx); err != nil {
		return nil, err
	}

	var lastErr error
	for _, model := range c.models {
		result, err := c.tryModel(ctx, model, filename)
		if err == nil {
			c.breaker.Success()
			return result, nil
		}
		lastErr = err
		c.logger.Warn("groq model failed", "model", model, "error", err)
	}

	c.breaker.Failure()
	return nil, fmt.Errorf("groq: all models failed: %w", lastErr)
}

func (c *Client) tryModel(ctx context.Context, model, filename string) (*ParseResult, error) {
	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(math.Pow(2, float64(attempt-1))*500) * time.Millisecond
			c.logger.Info("groq retry", "model", model, "attempt", attempt, "backoff", backoff)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		result, err := c.doRequest(ctx, model, filename)
		if err == nil {
			return result, nil
		}
		lastErr = err
		// Don't retry on 400 (bad request) — model doesn't support the format.
		if strings.Contains(err.Error(), "http 400") {
			return nil, err
		}
		c.logger.Warn("groq request failed", "model", model, "attempt", attempt, "error", err)
	}
	return nil, fmt.Errorf("model %s: all %d attempts failed: %w", model, c.maxRetries+1, lastErr)
}

func (c *Client) doRequest(ctx context.Context, model, filename string) (*ParseResult, error) {
	result, raw, err := c.sendRequest(ctx, model, filename, true)
	if err == nil {
		return result, nil
	}
	if strings.Contains(err.Error(), "json_validate_failed") || strings.Contains(err.Error(), "http 400") {
		c.logger.Info("groq model rejected json_object format, retrying plain text", "model", model)
		result, _, secondErr := c.sendRequest(ctx, model, filename, false)
		return result, secondErr
	}
	return nil, fmt.Errorf("%w (raw=%s)", err, raw)
}

func (c *Client) sendRequest(ctx context.Context, model, filename string, forceJSON bool) (*ParseResult, string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	body := chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: filename},
		},
		Temperature: 0.1,
		MaxTokens:   256,
	}
	if forceJSON {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, baseURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, string(respBody), fmt.Errorf("http %d: %s", resp.StatusCode, string(respBody))
	}

	var chatResp chatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, string(respBody), fmt.Errorf("unmarshal response: %w", err)
	}

	if chatResp.Error != nil {
		return nil, string(respBody), fmt.Errorf("api error: %s", chatResp.Error.Message)
	}

	if len(chatResp.Choices) == 0 {
		return nil, string(respBody), fmt.Errorf("no choices in response")
	}

	content := stripMarkdown(chatResp.Choices[0].Message.Content)
	var result ParseResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, content, fmt.Errorf("unmarshal parse result from %q: %w", content, err)
	}
	if result.Title == "" {
		return nil, content, fmt.Errorf("empty title in response")
	}
	return &result, content, nil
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
