//go:build pro

package draft

import (
	"context"
	"fmt"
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
}

// SendApprovalNotice dispatches a Slack/Feishu/Webhook approval card for a Pro draft deployment
// when CHARTRUN_DRAFT_NOTIFY_URL is configured.
func SendApprovalNotice(ctx context.Context, ev NotifyEvent) error {
	targetURL := strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_URL"))
	if targetURL == "" {
		return nil
	}
	kind := strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_KIND"))
	if kind == "" {
		kind = "webhook"
	}
	base := strings.TrimRight(ev.BaseURL, "/")
	previewURL := fmt.Sprintf("%s/?pipeline=%s&version=%d", base, ev.PipelineID, ev.Version)

	author := ev.CreatedBy
	if author == "" {
		author = "unknown"
	}
	sender := &notifier.WebhookSender{
		Kind: kind,
		URL:  targetURL,
	}
	return sender.Send(ctx, notifier.Message{
		Title:       fmt.Sprintf("[Draft Approval] %s v%d", ev.PipelineID, ev.Version),
		Summary:     fmt.Sprintf("Draft v%d (checksum %s) submitted by %s. Review and click Approve in Chartrun Web Console.", ev.Version, ev.Checksum, author),
		PreviewURL:  previewURL,
		GeneratedAt: time.Now().UTC(),
	})
}
