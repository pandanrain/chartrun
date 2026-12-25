//go:build pro

package byok

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.openai.com/v1"
const defaultModel = "gpt-4o-mini"

// Config configures the BYOK (Bring Your Own Key) anomaly attribution client.
// Only invoked when an assertion emits a warning in a licensed Pro build.
type Config struct {
	APIKey  string
	BaseURL string
	Model   string
	Client  *http.Client
}

// AttributionRequest describes an assertion warning event to diagnose.
type AttributionRequest struct {
	ReportName   string
	PipelineName string
	Warnings     []string
	SampleRows   []map[string]any
}

// Attributor calls an OpenAI-compatible endpoint with the user's own API key
// to produce a concise root-cause hint for assertion warnings.
type Attributor struct {
	apiKey  string
	baseURL string
	model   string
	client  *http.Client
}

// New initializes a BYOK Attributor, falling back to CHARTRUN_BYOK_* environment variables.
func New(cfg Config) *Attributor {
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_API_KEY"))
	}
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_BASE_URL"))
	}
	if base == "" {
		base = defaultBaseURL
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_MODEL"))
	}
	if model == "" {
		model = defaultModel
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Attributor{
		apiKey:  key,
		baseURL: strings.TrimRight(base, "/"),
		model:   model,
		client:  client,
	}
}

// Enabled reports whether a BYOK API key is configured.
func (a *Attributor) Enabled() bool {
	return a != nil && a.apiKey != ""
}

// Explain asks the configured BYOK model for a concise anomaly attribution summary.
func (a *Attributor) Explain(ctx context.Context, req AttributionRequest) (string, error) {
	if !a.Enabled() || len(req.Warnings) == 0 {
		return "", nil
	}
	sampleJSON, _ := json.Marshal(req.SampleRows)
	prompt := fmt.Sprintf(
		"Report: %s\nPipeline: %s\nAssertion Warnings:\n- %s\n\nRecent Sample Rows (JSON):\n%s\n\nProvide a concise 2-3 sentence root-cause attribution and recommended next check.",
		req.ReportName,
		req.PipelineName,
		strings.Join(req.Warnings, "\n- "),
		string(sampleJSON),
	)

	payload := map[string]any{
		"model": a.model,
		"messages": []map[string]string{
			{"role": "system", "content": "You are a concise data engineering anomaly analyst."},
			{"role": "user", "content": prompt},
		},
		"temperature": 0.2,
		"max_tokens":  220,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+a.apiKey)

	resp, err := a.client.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("byok request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("byok endpoint returned HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("decode byok response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", nil
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}
