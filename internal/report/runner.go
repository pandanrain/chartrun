package report

import (
	"context"
	"fmt"
	"time"
)

// SensorSpec defines an upstream data-readiness probe executed before running a scheduled report.
type SensorSpec struct {
	SourceRef         string `json:"source_ref" yaml:"source_ref"`
	SQL               string `json:"sql" yaml:"sql"`
	ExpectedMin       int64  `json:"expected_min" yaml:"expected_min"`
	MaxRetries        int    `json:"max_retries,omitempty" yaml:"max_retries,omitempty"`
	InitialBackoffSec int    `json:"initial_backoff_sec,omitempty" yaml:"initial_backoff_sec,omitempty"`
}

// PanelSpec positions a pipeline chart inside a multi-chart report grid (12-column grid).
type PanelSpec struct {
	PipelineID string         `json:"pipeline_id" yaml:"pipeline_id"`
	Title      string         `json:"title,omitempty" yaml:"title,omitempty"`
	ColSpan    int            `json:"col_span,omitempty" yaml:"col_span,omitempty"` // 1..12
	Params     map[string]any `json:"params,omitempty" yaml:"params,omitempty"`
}

// NotifyTarget configures a push destination for a report.
type NotifyTarget struct {
	Type       string `json:"type" yaml:"type"` // webhook, slack, feishu, email
	URL        string `json:"url,omitempty" yaml:"url,omitempty"`
	Channel    string `json:"channel,omitempty" yaml:"channel,omitempty"`
	AttachPNG  bool   `json:"attach_png,omitempty" yaml:"attach_png,omitempty"`
	AttachPDF  bool   `json:"attach_pdf,omitempty" yaml:"attach_pdf,omitempty"`
	OnWarnOnly bool   `json:"on_warn_only,omitempty" yaml:"on_warn_only,omitempty"`
}

// ReportSpec is loaded from reports/<name>.yaml for Pro multi-chart scheduled briefs.
type ReportSpec struct {
	Name            string         `json:"name" yaml:"name"`
	Title           string         `json:"title" yaml:"title"`
	Schedule        string         `json:"schedule" yaml:"schedule"`
	Enabled         bool           `json:"enabled" yaml:"enabled"`
	ReadinessSensor *SensorSpec    `json:"readiness_sensor,omitempty" yaml:"readiness_sensor,omitempty"`
	Panels          []PanelSpec    `json:"panels" yaml:"panels"`
	Notify          []NotifyTarget `json:"notify,omitempty" yaml:"notify,omitempty"`
}

// ProbeFunc checks whether upstream data is ready (returns true when ready).
type ProbeFunc func(ctx context.Context) (bool, error)

// WaitReadiness polls probeFn with exponential backoff up to maxRetries.
func WaitReadiness(ctx context.Context, probeFn ProbeFunc, maxRetries int, initialBackoff time.Duration) error {
	if maxRetries <= 0 {
		maxRetries = 1
	}
	if initialBackoff <= 0 {
		initialBackoff = 5 * time.Second
	}

	backoff := initialBackoff
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		ready, err := probeFn(ctx)
		if err == nil && ready {
			return nil
		}
		lastErr = err
		if attempt == maxRetries {
			break
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
	}
	if lastErr != nil {
		return fmt.Errorf("readiness sensor failed after %d retries: %w", maxRetries, lastErr)
	}
	return fmt.Errorf("readiness sensor timed out after %d retries (upstream data not ready)", maxRetries)
}
