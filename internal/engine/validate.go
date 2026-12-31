package engine

import (
	"fmt"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/federation"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

// ValidatePipelineBundle statically verifies a PipelineBundle before it can be deployed:
//   - manifest has at least one extract
//   - every SQL extract passes strict read-only sqlguard validation
//   - transform.sql + operators compile and pass DuckDB read-only sqlguard validation
//   - every sql_expr assertion passes expression validation
func ValidatePipelineBundle(bundle PipelineBundle) error {
	m := bundle.Manifest
	if len(m.Extracts) == 0 {
		return fmt.Errorf("manifest must define at least one extract")
	}

	guard := sqlguard.New()
	seenExtract := make(map[string]struct{}, len(m.Extracts))
	for i, ex := range m.Extracts {
		name := strings.TrimSpace(ex.Name)
		if name == "" {
			return fmt.Errorf("extracts[%d] is missing name", i)
		}
		if _, dup := seenExtract[name]; dup {
			return fmt.Errorf("duplicate extract name %q", name)
		}
		seenExtract[name] = struct{}{}

		if strings.TrimSpace(ex.SQL) != "" {
			probeSQL := sqlguard.ReplacePlaceholdersForValidation(ex.SQL)
			if _, err := guard.ValidateAndRewrite(probeSQL, contract.GuardOptions{
				AllowCTEs:    true,
				EnforceLimit: false,
			}); err != nil {
				return fmt.Errorf("extract %q SQL failed read-only validation: %w", name, err)
			}
		}
	}

	baseSQL := strings.TrimSpace(m.Transform.SQL)
	if baseSQL == "" {
		if len(m.Extracts) == 1 {
			baseSQL = fmt.Sprintf(`SELECT * FROM "%s"`, m.Extracts[0].Name)
		} else {
			return fmt.Errorf("pipeline with multiple extracts requires transform.sql")
		}
	}
	probeBase := sqlguard.ReplacePlaceholdersForValidation(baseSQL)
	compiled, err := federation.CompilePipelineSQL(probeBase, m.Transform.Operators)
	if err != nil {
		return fmt.Errorf("transform/operators validation failed: %w", err)
	}
	if _, err := guard.ValidateAndRewrite(compiled, contract.GuardOptions{
		AllowCTEs:      true,
		EnforceLimit:   false,
		DisallowedFunc: sqlguard.DuckDBDisallowedFuncs,
	}); err != nil {
		return fmt.Errorf("transform SQL failed read-only validation: %w", err)
	}

	for i, a := range m.Assertions {
		if strings.EqualFold(strings.TrimSpace(a.Type), "sql_expr") {
			if err := sqlguard.ValidateExpression(a.Expr); err != nil {
				return fmt.Errorf("assertions[%d] (%s) invalid sql_expr: %w", i, a.Name, err)
			}
		}
	}

	return nil
}
