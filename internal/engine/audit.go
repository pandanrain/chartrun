package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

const (
	SandboxSlowExtractThreshold = 5 * time.Second
	FullSlowExtractThreshold    = 30 * time.Second
)

// PipelineAuditReport aggregates static security/performance findings and live DB EXPLAIN plans.
type PipelineAuditReport struct {
	Passed       bool                      `json:"passed"`
	Blocked      bool                      `json:"blocked"`
	BlockCount   int                       `json:"block_count"`
	WarnCount    int                       `json:"warn_count"`
	Findings     []sqlguard.AuditFinding   `json:"findings"`
	ExplainPlans []extractor.ExplainResult `json:"explain_plans,omitempty"`
}

// Summary returns a compact human-readable error message when Blocked is true.
func (r PipelineAuditReport) BlockingSummary() string {
	var parts []string
	for _, f := range r.Findings {
		if f.Severity == "block" {
			if f.Hint != "" {
				parts = append(parts, fmt.Sprintf("[%s] %s (%s)", f.Rule, f.Message, f.Hint))
			} else {
				parts = append(parts, fmt.Sprintf("[%s] %s", f.Rule, f.Message))
			}
		}
	}
	return strings.Join(parts, "; ")
}

// AppendFindings appends additional findings (such as post-run slow-extract warnings) and recalculates counters.
func (r *PipelineAuditReport) AppendFindings(extra ...sqlguard.AuditFinding) {
	if len(extra) == 0 {
		return
	}
	r.Findings = append(r.Findings, extra...)
	r.recompute()
}

func (r *PipelineAuditReport) recompute() {
	r.BlockCount = 0
	r.WarnCount = 0
	for _, f := range r.Findings {
		switch f.Severity {
		case "block":
			r.BlockCount++
		case "warn":
			r.WarnCount++
		}
	}
	r.Blocked = r.BlockCount > 0
	r.Passed = !r.Blocked
}

// AuditPipeline runs both static security/performance validation and live read-only EXPLAIN
// against every SQL extract before executing the pipeline.
func (e *Engine) AuditPipeline(ctx context.Context, req contract.PipelineRunRequest) PipelineAuditReport {
	report := PipelineAuditReport{
		Passed:   true,
		Findings: []sqlguard.AuditFinding{},
	}

	// 1. Static security & structural validation (hard block on failure).
	if err := ValidatePipelineBundle(PipelineBundle{Manifest: req.Manifest}); err != nil {
		report.Findings = append(report.Findings, sqlguard.AuditFinding{
			Category: "security",
			Severity: "block",
			Rule:     "PIPELINE_SECURITY_VALIDATION",
			Message:  err.Error(),
			Hint:     "Fix the read-only SQL / expression / manifest violation before running or deploying.",
		})
		report.recompute()
		return report
	}

	now := e.nowFn()
	mergedParams := ResolveDynamicParams(mergeParams(req.Manifest.Params, req.Params), now)
	// Ensure realistic 30-day date params exist during EXPLAIN when not explicitly provided.
	if isBlankParam(mergedParams["end_date"]) {
		mergedParams["end_date"] = now.Format(dateParamLayout)
	}
	if isBlankParam(mergedParams["start_date"]) {
		mergedParams["start_date"] = now.AddDate(0, 0, -29).Format(dateParamLayout)
	}

	// 2. Static SQL performance/hygiene audit + live DB EXPLAIN per SQL extract.
	for _, spec := range req.Manifest.Extracts {
		if strings.TrimSpace(spec.SQL) == "" {
			continue
		}
		staticFindings := sqlguard.AuditExtractSQL(spec.Name, spec.SQL, spec.PartitionBy)
		report.Findings = append(report.Findings, staticFindings...)

		if e.registry == nil {
			continue
		}
		ds, err := resolveDataSource(spec, req.DataSources)
		if err != nil {
			continue
		}
		ext, err := e.registry.Get(ds.Type)
		if err != nil {
			continue
		}
		explainer, ok := ext.(extractor.Explainer)
		if !ok {
			continue
		}

		extractParams := ResolveDynamicParams(mergeParams(mergedParams, spec.Params), now)
		preparedSQL, err := interpolateSQLParams(spec.SQL, extractParams)
		if err != nil {
			report.Findings = append(report.Findings, sqlguard.AuditFinding{
				Category: "security",
				Severity: "block",
				Rule:     "PARAM_INTERPOLATION_ERROR",
				Extract:  spec.Name,
				Message:  err.Error(),
			})
			continue
		}

		expSpec := spec
		expSpec.SQL = preparedSQL
		expRes, err := explainer.Explain(ctx, contract.ExtractRequest{
			DataSource:       ds,
			DecryptedSecrets: req.Secrets[spec.SourceRef],
			Spec:             expSpec,
			SandboxMode:      true,
		})
		if err != nil {
			report.Findings = append(report.Findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "EXPLAIN_UNAVAILABLE",
				Extract:  spec.Name,
				Message:  fmt.Sprintf("Could not run EXPLAIN for extract %q: %v", spec.Name, err),
			})
			continue
		}
		report.ExplainPlans = append(report.ExplainPlans, expRes)
		report.Findings = append(report.Findings, expRes.Findings...)
	}

	report.recompute()
	return report
}

// AuditRunDurations inspects actual execution durations after a pipeline run and flags slow extracts.
func AuditRunDurations(res contract.PipelineRunResult, sandboxMode bool) []sqlguard.AuditFinding {
	threshold := FullSlowExtractThreshold
	modeLabel := "production"
	if sandboxMode {
		threshold = SandboxSlowExtractThreshold
		modeLabel = "sandbox (LIMIT 100)"
	}
	var findings []sqlguard.AuditFinding
	for _, ex := range res.Extracts {
		if ex.CacheHit {
			continue
		}
		if ex.Duration >= threshold {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "SLOW_EXTRACT",
				Extract:  ex.Name,
				Message:  fmt.Sprintf("Extract %q took %s in %s mode (threshold %s).", ex.Name, ex.Duration.Round(time.Millisecond), modeLabel, threshold),
				Hint:     "Check indexes on WHERE/JOIN columns, narrow the query range, or enable partition_by daily caching.",
			})
		}
	}
	return findings
}
