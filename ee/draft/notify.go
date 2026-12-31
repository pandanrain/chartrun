package draft

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/notifier"
)

// NotifyEvent carries metadata about a newly submitted draft deployment.
type NotifyEvent struct {
	PipelineID string
	Version    int
	CreatedBy  string
	Checksum   string
	BaseURL    string
	WebhookURL string
	Kind       string
	ImageKey   string
	ImageBytes []byte
	HTTPClient *http.Client
}

// SendApprovalNotice dispatches a Slack/Feishu/Webhook approval card for a Pro draft deployment
// using NotifyEvent.WebhookURL or falling back to CHARTRUN_DRAFT_NOTIFY_URL.
func SendApprovalNotice(ctx context.Context, ev NotifyEvent) error {
	targetURL := strings.TrimSpace(ev.WebhookURL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_URL"))
	}
	if targetURL == "" {
		return nil
	}
	kind := strings.TrimSpace(ev.Kind)
	if kind == "" {
		kind = strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_KIND"))
	}
	if kind == "" {
		kind = "webhook"
	}
	base := strings.TrimRight(ev.BaseURL, "/")
	previewURL := fmt.Sprintf("%s/releases?pipeline=%s&version=%d", base, ev.PipelineID, ev.Version)

	author := ev.CreatedBy
	if author == "" {
		author = "unknown"
	}
	sender := &notifier.WebhookSender{
		Kind:   kind,
		URL:    targetURL,
		Client: ev.HTTPClient,
	}
	return sender.Send(ctx, notifier.Message{
		Title:       fmt.Sprintf("[Draft Approval] %s v%d", ev.PipelineID, ev.Version),
		Summary:     fmt.Sprintf("Draft v%d (checksum %s) submitted by %s. Review and click Approve in Chartrun Web Console.", ev.Version, ev.Checksum, author),
		PreviewURL:  previewURL,
		ImageKey:    ev.ImageKey,
		ImageBytes:  ev.ImageBytes,
		GeneratedAt: time.Now().UTC(),
	})
}
