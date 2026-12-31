package engine

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
)

const dateParamLayout = "2006-01-02"

var relativeDateExprRe = regexp.MustCompile(`^(today|yesterday)\s*([+-])\s*(\d+)\s*([dwm]?)$`)

// ResolveDynamicParams evaluates supported relative date expressions (e.g. "today", "yesterday",
// "today-6d", "today-1d", "today-29d", "today-1m", "month_start", "last_month_start", "last_month_end",
// "year_start") in string parameter values against now, returning a new parameter map.
// Non-matching strings and non-string values are preserved verbatim.
func ResolveDynamicParams(params map[string]any, now time.Time) map[string]any {
	if len(params) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		if s, ok := v.(string); ok {
			if resolved, matched := ResolveDynamicDateExpr(s, now); matched {
				out[k] = resolved
				continue
			}
		}
		out[k] = v
	}
	return out
}

// ResolveDynamicDateExpr resolves a single dynamic date expression string to YYYY-MM-DD.
// Returns ("", false) when raw is not a recognized dynamic date token.
func ResolveDynamicDateExpr(raw string, now time.Time) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}

	switch s {
	case "today":
		return now.Format(dateParamLayout), true
	case "yesterday":
		return now.AddDate(0, 0, -1).Format(dateParamLayout), true
	case "tomorrow":
		return now.AddDate(0, 0, 1).Format(dateParamLayout), true
	case "month_start", "start_of_month":
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format(dateParamLayout), true
	case "last_month_start":
		return time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, now.Location()).Format(dateParamLayout), true
	case "last_month_end":
		return time.Date(now.Year(), now.Month(), 0, 0, 0, 0, 0, now.Location()).Format(dateParamLayout), true
	case "year_start", "start_of_year":
		return time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, now.Location()).Format(dateParamLayout), true
	}

	m := relativeDateExprRe.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	base := now
	if m[1] == "yesterday" {
		base = now.AddDate(0, 0, -1)
	}
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return "", false
	}
	if m[2] == "-" {
		n = -n
	}
	switch m[4] {
	case "", "d":
		return base.AddDate(0, 0, n).Format(dateParamLayout), true
	case "w":
		return base.AddDate(0, 0, n*7).Format(dateParamLayout), true
	case "m":
		return addMonthsClamped(base, n).Format(dateParamLayout), true
	default:
		return "", false
	}
}

// addMonthsClamped shifts base by months and clamps the day to the target month's last day
// (e.g., 2026-12-31 minus 1 month -> 2026-11-30 instead of Go's AddDate overflow to 2026-12-01).
func addMonthsClamped(base time.Time, months int) time.Time {
	firstOfTarget := time.Date(base.Year(), base.Month()+time.Month(months), 1, 0, 0, 0, 0, base.Location())
	lastDay := firstOfTarget.AddDate(0, 1, -1).Day()
	day := base.Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(firstOfTarget.Year(), firstOfTarget.Month(), day, 0, 0, 0, 0, base.Location())
}

// ApplyDefaultDateParams fills missing start_date / end_date parameters when a pipeline
// references them in SQL (or uses partition_by) without static defaults in manifest.yaml.
func ApplyDefaultDateParams(params map[string]any, manifest contract.PipelineManifest, now time.Time, lookbackDays int) map[string]any {
	out := make(map[string]any, len(params)+2)
	for k, v := range params {
		out[k] = v
	}

	needsStart, needsEnd := manifestDateParamRefs(manifest)
	if needsEnd && isBlankParam(out["end_date"]) {
		out["end_date"] = now.Format(dateParamLayout)
	}
	if needsStart && isBlankParam(out["start_date"]) {
		if lookbackDays < 0 {
			lookbackDays = 6
		}
		out["start_date"] = now.AddDate(0, 0, -lookbackDays).Format(dateParamLayout)
	}
	return out
}

func isBlankParam(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

func manifestDateParamRefs(m contract.PipelineManifest) (hasStart bool, hasEnd bool) {
	check := func(sql string) {
		if sql == "" {
			return
		}
		if strings.Contains(sql, "param.start_date") || strings.Contains(sql, "${start_date}") {
			hasStart = true
		}
		if strings.Contains(sql, "param.end_date") || strings.Contains(sql, "${end_date}") {
			hasEnd = true
		}
	}
	for _, ex := range m.Extracts {
		check(ex.SQL)
		if strings.TrimSpace(ex.PartitionBy) != "" {
			hasStart = true
			hasEnd = true
		}
	}
	check(m.Transform.SQL)
	return hasStart, hasEnd
}
