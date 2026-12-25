//go:build pro

package byok

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestBYOKAttributorExplain(t *testing.T) {
	var seenAuth string
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			seenAuth = req.Header.Get("Authorization")
			respJSON := `{"choices":[{"message":{"content":"TikTok spend spiked 3x while orders stayed flat; verify campaign UTM mapping."}}]}`
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(respJSON)),
			}, nil
		}),
	}

	attr := New(Config{
		APIKey:  "sk-test-byok",
		BaseURL: "https://example.invalid/v1",
		Model:   "gpt-4o-mini",
		Client:  client,
	})
	if !attr.Enabled() {
		t.Fatal("expected attributor to be enabled")
	}

	out, err := attr.Explain(context.Background(), AttributionRequest{
		ReportName:   "daily_exec_brief",
		PipelineName: "daily_channel_roi",
		Warnings:     []string{"roi_sanity: roi dropped below 0.5"},
		SampleRows:   []map[string]any{{"dt": "2026-12-24", "channel": "tiktok", "roi": 0.32}},
	})
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if seenAuth != "Bearer sk-test-byok" {
		t.Fatalf("unexpected auth header %q", seenAuth)
	}
	if !strings.Contains(out, "TikTok spend spiked") {
		t.Fatalf("unexpected attribution output: %q", out)
	}
}
