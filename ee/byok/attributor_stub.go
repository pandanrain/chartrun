//go:build !pro

package byok

import (
	"context"
	"net/http"
)

// Config configures the BYOK (Bring Your Own Key) anomaly attribution client.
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

// Attributor is a no-op stub in Community builds.
type Attributor struct{}

// New returns a disabled BYOK attributor in Community builds.
func New(_ Config) *Attributor { return &Attributor{} }

// Enabled always returns false in Community builds.
func (a *Attributor) Enabled() bool { return false }

// Explain returns empty string in Community builds.
func (a *Attributor) Explain(_ context.Context, _ AttributionRequest) (string, error) {
	return "", nil
}
