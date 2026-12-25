package federation

import (
	"strings"
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
)

func TestCompileAllSevenStandardOperators(t *testing.T) {
	ops := []contract.OperatorSpec{
		{
			Type: contract.OpProjectMap,
			Params: map[string]any{
				"columns": []any{
					map[string]any{"from": "dt", "to": "dt", "cast": "DATE"},
					map[string]any{"from": "raw_channel", "to": "channel"},
					map[string]any{"from": "gmv", "to": "gmv", "cast": "DOUBLE"},
					map[string]any{"from": "spend", "to": "spend_usd", "cast": "DOUBLE"},
				},
			},
		},
		{
			Type: contract.OpDedupe,
			Params: map[string]any{
				"keys":     []string{"dt", "channel"},
				"order_by": "gmv DESC",
			},
		},
		{
			Type: contract.OpNormalizeNulls,
			Params: map[string]any{
				"defaults": map[string]any{"gmv": 0, "spend_usd": 0, "channel": "unknown"},
			},
		},
		{
			Type: contract.OpMapValues,
			Params: map[string]any{
				"column": "channel",
				"mapping": map[string]string{
					"tiktok_ads": "tiktok",
					"fb_ads":     "meta",
				},
			},
		},
		{
			Type: contract.OpFillDateGaps,
			Params: map[string]any{
				"date_column": "dt",
				"group_by":    []string{"channel"},
				"zero_fill":   []string{"gmv", "spend_usd"},
			},
		},
		{
			Type: contract.OpTopNWithOthers,
			Params: map[string]any{
				"dimension":    "channel",
				"metric":       "gmv",
				"n":            5,
				"others_label": "Others",
				"group_by":     []string{"dt"},
				"sum_columns":  []string{"gmv", "spend_usd"},
			},
		},
		{
			Type: contract.OpDeriveColumns,
			Params: map[string]any{
				"columns": map[string]string{
					"roi": "gmv / NULLIF(spend_usd, 0)",
				},
			},
		},
	}

	compiled, err := CompilePipelineSQL("SELECT dt, raw_channel, gmv, spend FROM raw_joined", ops)
	if err != nil {
		t.Fatalf("CompilePipelineSQL failed: %v", err)
	}

	expectedFragments := []string{
		"_step_0 AS",
		"CAST(\"dt\" AS DATE) AS \"dt\"",
		"QUALIFY ROW_NUMBER() OVER (PARTITION BY \"dt\", \"channel\" ORDER BY gmv DESC) = 1",
		"COALESCE(\"spend_usd\", 0) AS \"spend_usd\"",
		"CASE \"channel\" WHEN 'fb_ads' THEN 'meta' WHEN 'tiktok_ads' THEN 'tiktok' ELSE \"channel\" END",
		"generate_series(",
		"THEN _src.\"channel\" ELSE 'Others' END",
		"(gmv / NULLIF(spend_usd, 0)) AS \"roi\"",
		"SELECT * FROM _step_7",
	}
	for _, frag := range expectedFragments {
		if !strings.Contains(compiled, frag) {
			t.Fatalf("compiled SQL missing expected fragment %q:\n%s", frag, compiled)
		}
	}
}
