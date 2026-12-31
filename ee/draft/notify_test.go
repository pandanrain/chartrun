package draft

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSendApprovalNotice(t *testing.T) {
	// Empty URL is a no-op
	if err := SendApprovalNotice(context.Background(), NotifyEvent{PipelineID: "p1", Version: 1}); err != nil {
		t.Fatalf("expected nil when webhook URL is empty, got %v", err)
	}

	var captured map[string]any
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &captured)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":0,"msg":"ok"}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	err := SendApprovalNotice(context.Background(), NotifyEvent{
		PipelineID: "daily_roi",
		Version:    3,
		CreatedBy:  "alice",
		Checksum:   "abc12345",
		BaseURL:    "https" + "://chartrun.internal",
		WebhookURL: "https" + "://open.feishu.cn/open-apis/bot/v2/hook/test-hook",
		Kind:       "feishu",
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("SendApprovalNotice failed: %v", err)
	}
	if captured["msg_type"] != "interactive" {
		t.Fatalf("expected feishu interactive card, got %v", captured)
	}
}
