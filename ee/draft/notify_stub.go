//go:build !pro

package draft

import "context"

// NotifyEvent carries metadata about a newly submitted draft deployment.
type NotifyEvent struct {
	PipelineID string
	Version    int
	CreatedBy  string
	Checksum   string
	BaseURL    string
}

// SendApprovalNotice is a no-op in Community builds.
func SendApprovalNotice(_ context.Context, _ NotifyEvent) error {
	return nil
}
