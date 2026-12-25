package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Message represents a deterministic report notification payload.
type Message struct {
	Title          string    `json:"title"`
	Summary        string    `json:"summary"`
	PreviewURL     string    `json:"preview_url,omitempty"`
	ImageURL       string    `json:"image_url,omitempty"`
	ImageKey       string    `json:"image_key,omitempty"` // Uploaded platform image key (e.g. Feishu img_key)
	ImageBytes     []byte    `json:"-"`                   // Optional rendered PNG bytes
	PDFBytes       []byte    `json:"-"`                   // Optional rendered PDF bytes
	AttachmentName string    `json:"-"`
	Warnings       []string  `json:"warnings,omitempty"`
	RowCount       int64     `json:"row_count"`
	DurationMs     int64     `json:"duration_ms"`
	GeneratedAt    time.Time `json:"generated_at"`
}

// Sender dispatches a Message to an external channel (Webhook, Slack, Feishu, Email).
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// WebhookSender posts structured JSON payloads to generic Webhook, Slack, or Feishu endpoints.
type WebhookSender struct {
	Kind   string // "webhook", "slack", "feishu"
	URL    string
	Client *http.Client
}

// Send formats and posts msg to the configured endpoint.
func (s *WebhookSender) Send(ctx context.Context, msg Message) error {
	if strings.TrimSpace(s.URL) == "" {
		return fmt.Errorf("notifier webhook url is empty")
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	payload := buildPayload(s.Kind, msg)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("post %s notification: %w", s.Kind, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s notification returned HTTP %d", s.Kind, resp.StatusCode)
	}
	return nil
}

func buildPayload(kind string, msg Message) any {
	warnText := ""
	if len(msg.Warnings) > 0 {
		warnText = "\nWarnings: " + strings.Join(msg.Warnings, "; ")
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "slack":
		text := fmt.Sprintf("*%s*\n%s (%d rows, %dms)%s", msg.Title, msg.Summary, msg.RowCount, msg.DurationMs, warnText)
		if msg.PreviewURL != "" {
			text += "\n<" + msg.PreviewURL + "|Open in Chartrun>"
		}
		return map[string]any{"text": text}
	case "feishu", "lark":
		content := fmt.Sprintf("%s (%d rows, %dms)%s", msg.Summary, msg.RowCount, msg.DurationMs, warnText)
		if msg.PreviewURL != "" {
			content += "\nPreview: " + msg.PreviewURL
		}
		elements := []map[string]any{
			{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": content}},
		}
		if msg.ImageKey != "" {
			elements = append(elements, map[string]any{
				"tag":     "img",
				"img_key": msg.ImageKey,
				"alt":     map[string]any{"tag": "plain_text", "content": msg.Title},
			})
		}
		return map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"header": map[string]any{
					"title": map[string]any{"tag": "plain_text", "content": msg.Title},
				},
				"elements": elements,
			},
		}
	default:
		return msg
	}
}
