package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/chartrun/internal/cache"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/federation"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

// Engine is the single core execution engine shared by chartrun mcp, chartrun serve, and chartrun cli.
type Engine struct {
	registry   contract.ExtractorRegistry
	cache      *cache.PartitionCache
	limiter    *SourceLimiter
	federation federation.Engine
	nowFn      func() time.Time
}

// New constructs a core Engine with the given extractor registry, partition cache, and federation backend.
func New(
	reg contract.ExtractorRegistry,
	partCache *cache.PartitionCache,
	fed federation.Engine,
) *Engine {
	return &Engine{
		registry:   reg,
		cache:      partCache,
		limiter:    NewSourceLimiter(),
		federation: fed,
		nowFn:      time.Now,
	}
}

// RunPipeline executes all extracts concurrently with per-source rate limiting,
// daily partition caching + singleflight deduplication, then runs DuckDB federation + 7 operators + assertions.
func (e *Engine) RunPipeline(ctx context.Context, req contract.PipelineRunRequest) (contract.PipelineRunResult, error) {
	start := time.Now()
	if len(req.Manifest.Extracts) == 0 {
		return contract.PipelineRunResult{}, fmt.Errorf("pipeline %q has no extracts", req.Manifest.Name)
	}

	now := e.nowFn()
	mergedParams := ResolveDynamicParams(mergeParams(req.Manifest.Params, req.Params), now)
	mergedParams = ApplyDefaultDateParams(mergedParams, req.Manifest, now, 6)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type extractOutcome struct {
		name   string
		paths  []string
		result contract.ExtractResult
		err    error
	}

	outcomes := make([]extractOutcome, len(req.Manifest.Extracts))
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error

	for i, spec := range req.Manifest.Extracts {
		wg.Add(1)
		go func(idx int, sp contract.ExtractSpec) {
			defer wg.Done()
			paths, res, err := e.runExtract(runCtx, sp, req, mergedParams)
			outcomes[idx] = extractOutcome{
				name:   sp.Name,
				paths:  paths,
				result: res,
				err:    err,
			}
			if err != nil {
				errOnce.Do(func() {
					firstErr = fmt.Errorf("extract %q failed: %w", sp.Name, err)
					cancel()
				})
			}
		}(i, spec)
	}
	wg.Wait()

	if firstErr != nil {
		return contract.PipelineRunResult{}, firstErr
	}

	tables := make(map[string][]string, len(outcomes))
	extractResults := make([]contract.ExtractResult, 0, len(outcomes))
	for _, out := range outcomes {
		tables[out.name] = out.paths
		extractResults = append(extractResults, out.result)
	}

	baseSQL := strings.TrimSpace(req.Manifest.Transform.SQL)
	if baseSQL == "" {
		// Default passthrough when a single-extract pipeline uses only operators.
		if len(outcomes) == 1 {
			baseSQL = fmt.Sprintf(`SELECT * FROM "%s"`, outcomes[0].name)
		} else {
			return contract.PipelineRunResult{}, fmt.Errorf("pipeline %q with multiple extracts requires transform.sql", req.Manifest.Name)
		}
	}
	var interpErr error
	baseSQL, interpErr = interpolateSQLParams(baseSQL, mergedParams)
	if interpErr != nil {
		return contract.PipelineRunResult{}, fmt.Errorf("transform params: %w", interpErr)
	}

	outputPath := req.OutputPath
	if outputPath == "" && e.cache != nil {
		// Use a unique path per ad-hoc preview/diff run so concurrent Diff requests never race on the same output file.
		outputPath = filepath.Join(e.cache.RootDir(), "outputs", fmt.Sprintf("%s_%d.parquet", req.Manifest.Name, time.Now().UnixNano()))
		defer os.Remove(outputPath)
	}

	fedOut, err := e.federation.Run(ctx, federation.RunRequest{
		Tables:       tables,
		BaseSQL:      baseSQL,
		Operators:    req.Manifest.Transform.Operators,
		Assertions:   req.Manifest.Assertions,
		OutputPath:   outputPath,
		PreviewLimit: req.PreviewLimit,
	})
	if err != nil {
		return contract.PipelineRunResult{}, err
	}

	return contract.PipelineRunResult{
		PipelineName: req.Manifest.Name,
		OutputPath:   fedOut.OutputPath,
		Columns:      fedOut.Columns,
		RowCount:     fedOut.RowCount,
		PreviewRows:  fedOut.PreviewRows,
		Extracts:     extractResults,
		Assertions:   fedOut.Assertions,
		HasWarnings:  fedOut.HasWarnings,
		Duration:     time.Since(start),
	}, nil
}

func (e *Engine) runExtract(
	ctx context.Context,
	spec contract.ExtractSpec,
	req contract.PipelineRunRequest,
	pipelineParams map[string]any,
) ([]string, contract.ExtractResult, error) {
	start := time.Now()
	ds, err := resolveDataSource(spec, req.DataSources)
	if err != nil {
		return nil, contract.ExtractResult{}, err
	}
	secrets := req.Secrets[spec.SourceRef]
	params := ResolveDynamicParams(mergeParams(pipelineParams, spec.Params), e.nowFn())
	spec.Params = params

	// Check daily incremental partition cache eligibility.
	startDate, hasStart := params["start_date"].(string)
	endDate, hasEnd := params["end_date"].(string)
	if !req.BypassCache && e.cache != nil && strings.TrimSpace(spec.PartitionBy) != "" && hasStart && hasEnd {
		return e.runPartitionedExtract(ctx, ds, secrets, spec, req.SandboxMode, startDate, endDate, start)
	}

	// Non-partitioned extract with Singleflight deduplication.
	fingerprint := extractFingerprint(spec)
	qHash := cache.QueryHash(ds.Name, fingerprint, params)
	sfKey := fmt.Sprintf("full:%s:%s", ds.Name, qHash)

	destPath := ""
	if e.cache != nil {
		destPath = e.cache.UnpartitionedPath(ds.Name, qHash)
	} else {
		destPath = filepath.Join(".chartrun", "cache", "runs", ds.Name, qHash+".parquet")
	}

	var extractRes contract.ExtractResult
	path, shared, err := e.doSingleflight(ctx, sfKey, func(sfCtx context.Context) (string, error) {
		release, err := e.limiter.Acquire(sfCtx, ds.Name, ds.MaxConcurrency, ds.QPSLimit)
		if err != nil {
			return "", err
		}
		defer release()

		preparedSpec := spec
		if preparedSpec.SQL != "" {
			var interpErr error
			preparedSpec.SQL, interpErr = interpolateSQLParams(preparedSpec.SQL, params)
			if interpErr != nil {
				return "", interpErr
			}
		}
		res, err := extractor.ExtractToParquet(sfCtx, e.registry, contract.ExtractRequest{
			DataSource:       ds,
			DecryptedSecrets: secrets,
			Spec:             preparedSpec,
			SandboxMode:      req.SandboxMode,
		}, destPath)
		if err != nil {
			return "", err
		}
		extractRes = res
		return res.ParquetPath, nil
	})
	if err != nil {
		return nil, contract.ExtractResult{}, err
	}

	if shared {
		extractRes = contract.ExtractResult{
			Name:        spec.Name,
			ParquetPath: path,
			CacheHit:    true,
			Duration:    time.Since(start),
		}
	}
	return []string{path}, extractRes, nil
}

func (e *Engine) runPartitionedExtract(
	ctx context.Context,
	ds contract.DataSource,
	secrets map[string]string,
	spec contract.ExtractSpec,
	sandboxMode bool,
	startDate string,
	endDate string,
	startedAt time.Time,
) ([]string, contract.ExtractResult, error) {
	immDur, err := cache.ParseImmutableDuration(spec.ImmutableAfter)
	if err != nil {
		return nil, contract.ExtractResult{}, err
	}

	fingerprint := extractFingerprint(spec)
	qHash := cache.QueryHash(ds.Name, fingerprint, spec.Params, "start_date", "end_date")
	plan, err := e.cache.PlanDaily(ds.Name, qHash, startDate, endDate, immDur, e.nowFn())
	if err != nil {
		return nil, contract.ExtractResult{}, err
	}

	allPaths := append([]string{}, plan.CachedPaths...)
	var totalRows int64

	for _, miss := range plan.MissRanges {
		rangeParams := mergeParams(spec.Params, map[string]any{
			"start_date": miss.Start,
			"end_date":   miss.End,
		})
		destPath := e.cache.PartitionPath(ds.Name, qHash, miss.Start)
		isMultiDay := miss.Start != miss.End
		if isMultiDay {
			destPath = e.cache.PartitionPath(ds.Name, qHash, "_range_"+miss.Start+"__"+miss.End)
		}
		sfKey := fmt.Sprintf("part:%s:%s:%s:%s", ds.Name, qHash, miss.Start, miss.End)

		joinedPaths, _, err := e.doSingleflight(ctx, sfKey, func(sfCtx context.Context) (string, error) {
			release, err := e.limiter.Acquire(sfCtx, ds.Name, ds.MaxConcurrency, ds.QPSLimit)
			if err != nil {
				return "", err
			}
			defer release()

			rangeSpec := spec
			rangeSpec.Params = rangeParams
			if rangeSpec.SQL != "" {
				var interpErr error
				rangeSpec.SQL, interpErr = interpolateSQLParams(rangeSpec.SQL, rangeParams)
				if interpErr != nil {
					return "", interpErr
				}
			}

			res, err := extractor.ExtractToParquet(sfCtx, e.registry, contract.ExtractRequest{
				DataSource:       ds,
				DecryptedSecrets: secrets,
				Spec:             rangeSpec,
				SandboxMode:      sandboxMode,
			}, destPath)
			if err != nil {
				return "", err
			}
			totalRows += res.RowCount

			// Split multi-day extract inside singleflight so concurrent Diff/Preview requests
			// never race on or delete the temporary _range_*.parquet file out from under each other.
			if isMultiDay && e.federation != nil {
				partDir := filepath.Dir(res.ParquetPath)
				dailyPaths, splitErr := e.federation.SplitParquetByDate(sfCtx, res.ParquetPath, spec.PartitionBy, partDir)
				if splitErr == nil && len(dailyPaths) > 0 {
					_ = os.Remove(res.ParquetPath)
					return strings.Join(dailyPaths, "\n"), nil
				}
			}
			return res.ParquetPath, nil
		})
		if err != nil {
			return nil, contract.ExtractResult{}, err
		}

		for _, p := range strings.Split(joinedPaths, "\n") {
			if strings.TrimSpace(p) != "" {
				allPaths = append(allPaths, p)
			}
		}
	}

	return allPaths, contract.ExtractResult{
		Name:        spec.Name,
		ParquetPath: strings.Join(allPaths, ","),
		RowCount:    totalRows,
		CacheHit:    plan.CacheHits > 0 && len(plan.MissRanges) == 0,
		Duration:    time.Since(startedAt),
	}, nil
}

// ReadSnapshotPreview reads an existing snapshot Parquet directly via DuckDB (<10ms).
func (e *Engine) ReadSnapshotPreview(ctx context.Context, parquetPath string, limit int) ([]string, []map[string]any, int64, error) {
	if e.federation == nil {
		return nil, nil, 0, fmt.Errorf("federation engine not configured")
	}
	return e.federation.ReadParquetPreview(ctx, parquetPath, limit)
}

func (e *Engine) doSingleflight(ctx context.Context, key string, fn func(context.Context) (string, error)) (string, bool, error) {
	if e.cache != nil {
		return e.cache.DoSingleflight(ctx, key, fn)
	}
	val, err := fn(ctx)
	return val, false, err
}

func resolveDataSource(spec contract.ExtractSpec, sources map[string]contract.DataSource) (contract.DataSource, error) {
	if spec.SourceRef != "" {
		if ds, ok := sources[spec.SourceRef]; ok {
			return ds, nil
		}
	}
	// Convenience inference for local self-contained CSV/Script extracts in dry-run mode.
	if spec.Script != nil {
		name := spec.SourceRef
		if name == "" {
			name = "script_" + spec.Name
		}
		return contract.DataSource{ID: name, Name: name, Type: contract.SourceScript, MaxConcurrency: 4}, nil
	}
	if spec.CSV != nil {
		name := spec.SourceRef
		if name == "" {
			name = "csv_" + spec.Name
		}
		return contract.DataSource{ID: name, Name: name, Type: contract.SourceCSV, MaxConcurrency: 4}, nil
	}
	return contract.DataSource{}, fmt.Errorf("datasource %q not found", spec.SourceRef)
}

func mergeParams(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

func extractFingerprint(spec contract.ExtractSpec) string {
	b, _ := json.Marshal(struct {
		SQL    string                        `json:"sql,omitempty"`
		HTTP   *contract.HTTPExtractConfig   `json:"http,omitempty"`
		Script *contract.ScriptExtractConfig `json:"script,omitempty"`
		CSV    *contract.CSVExtractConfig    `json:"csv,omitempty"`
	}{
		SQL:    spec.SQL,
		HTTP:   spec.HTTP,
		Script: spec.Script,
		CSV:    spec.CSV,
	})
	return string(b)
}

func interpolateSQLParams(sql string, params map[string]any) (string, error) {
	return sqlguard.InterpolateParams(sql, params)
}
