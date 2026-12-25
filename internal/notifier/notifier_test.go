package notifier

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebhookSlackAndFeishuPayloads(t *testing.T) {
	var lastBody string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			lastBody = string(b)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	msg := Message{
		Title:       "Daily Channel ROI",
		Summary:     "Completed with 0 token cost",
		PreviewURL:  "http://localhost:8080/pipelines/daily_channel_roi",
		Warnings:    []string{"meta spend +25% DoD"},
		RowCount:    42,
		DurationMs:  145,
		GeneratedAt: time.Now().UTC(),
	}

	for _, kind := range []string{"webhook", "slack", "feishu"} {
		sender := &WebhookSender{Kind: kind, URL: "https://hooks.example.test/notify", Client: client}
		if err := sender.Send(context.Background(), msg); err != nil {
			t.Fatalf("Send(%s) failed: %v", kind, err)
		}
		if !strings.Contains(lastBody, "Daily Channel ROI") {
			t.Fatalf("payload for %s missing title: %s", kind, lastBody)
		}
	}
}
