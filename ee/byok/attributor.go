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

const (
	ModeAPI        = "api"
	ModeCLI        = "cli"
	defaultBaseURL = "https://api.openai.com/v1"
	defaultModel   = "gpt-4o-mini"
)

// CLIRunFunc invokes a local CLI agent engine (via agentshim) with a read-only prompt
// and returns the final assistant text response.
type CLIRunFunc func(ctx context.Context, engine, model, prompt string) (string, error)

// Config configures the AI anomaly attribution client (BYOK OpenAI-compatible API or local CLI via agentshim).
// Only invoked when an assertion emits a warning in a licensed Pro build.
type Config struct {
	Mode       string // "api" (default) | "cli"
	APIKey     string
	BaseURL    string
	Model      string
	CLIEngine  string
	CLIModel   string
	CLIRunFunc CLIRunFunc
	Client     *http.Client
}

// AttributionRequest describes an assertion warning event to diagnose.
type AttributionRequest struct {
	ReportName   string
	PipelineName string
	Warnings     []string
	SampleRows   []map[string]any
}

// Attributor calls either an OpenAI-compatible HTTP endpoint or a local CLI engine
// to produce a concise root-cause hint for assertion warnings.
type Attributor struct {
	mode       string
	apiKey     string
	baseURL    string
	model      string
	cliEngine  string
	cliModel   string
	cliRunFunc CLIRunFunc
	client     *http.Client
}

// NormalizeMode returns "cli" or "api" (defaulting to "api").
func NormalizeMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), ModeCLI) {
		return ModeCLI
	}
	return ModeAPI
}

// New initializes an Attributor, falling back to CHARTRUN_BYOK_* environment variables.
func New(cfg Config) *Attributor {
	mode := strings.TrimSpace(cfg.Mode)
	if mode == "" {
		mode = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_MODE"))
	}
	mode = NormalizeMode(mode)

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
	cliEngine := strings.TrimSpace(cfg.CLIEngine)
	if cliEngine == "" {
		cliEngine = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_CLI_ENGINE"))
	}
	cliModel := strings.TrimSpace(cfg.CLIModel)
	if cliModel == "" {
		cliModel = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_CLI_MODEL"))
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Attributor{
		mode:       mode,
		apiKey:     key,
		baseURL:    strings.TrimRight(base, "/"),
		model:      model,
		cliEngine:  cliEngine,
		cliModel:   cliModel,
		cliRunFunc: cfg.CLIRunFunc,
		client:     client,
	}
}

// Mode returns the active attribution mode ("api" or "cli").
func (a *Attributor) Mode() string {
	if a == nil {
		return ModeAPI
	}
	return a.mode
}

// Enabled reports whether attribution is configured and ready to invoke.
func (a *Attributor) Enabled() bool {
	if a == nil {
		return false
	}
	if a.mode == ModeCLI {
		return a.cliEngine != "" && a.cliRunFunc != nil
	}
	return a.apiKey != ""
}

// Explain asks the configured AI backend for a concise anomaly attribution summary.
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

	if a.mode == ModeCLI {
		cliPrompt := "You are a concise data engineering anomaly analyst. Do not run tools or modify files; answer directly in plain text.\n\n" + prompt
		reply, err := a.cliRunFunc(ctx, a.cliEngine, a.cliModel, cliPrompt)
		if err != nil {
			return "", fmt.Errorf("cli attribution (%s) failed: %w", a.cliEngine, err)
		}
		return strings.TrimSpace(reply), nil
	}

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
