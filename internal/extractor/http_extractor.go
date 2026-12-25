package extractor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
)

const defaultMaxHTTPBodyBytes = 10 << 20 // 10 MiB

// HTTPExtractor executes declarative REST/GraphQL requests with server-side secret injection.
type HTTPExtractor struct {
	client *http.Client
}

var _ contract.Extractor = (*HTTPExtractor)(nil)

func NewHTTPExtractor(client *http.Client) *HTTPExtractor {
	if client == nil {
		client = &http.Client{}
	}
	return &HTTPExtractor{client: client}
}

func (e *HTTPExtractor) Type() contract.SourceType {
	return contract.SourceHTTP
}

func (e *HTTPExtractor) Extract(ctx context.Context, req contract.ExtractRequest) (contract.RecordStream, error) {
	if req.Spec.HTTP == nil {
		return nil, fmt.Errorf("http extractor requires spec.http configuration")
	}
	cfg := req.Spec.HTTP

	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost {
		return nil, fmt.Errorf("http extractor only permits GET or POST, got %q", method)
	}

	rawURL := cfg.URL
	if baseURL, ok := req.DataSource.Config["base_url"].(string); ok && baseURL != "" && !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rawURL, "/")
	}
	rawURL = interpolateTemplate(rawURL, req.DecryptedSecrets, req.Spec.Params)

	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse http url: %w", err)
	}
	if len(cfg.QueryParams) > 0 {
		q := parsedURL.Query()
		for k, v := range cfg.QueryParams {
			q.Set(k, interpolateTemplate(v, req.DecryptedSecrets, req.Spec.Params))
		}
		parsedURL.RawQuery = q.Encode()
	}

	var bodyReader io.Reader
	if cfg.Body != "" {
		bodyStr := interpolateTemplate(cfg.Body, req.DecryptedSecrets, req.Spec.Params)
		bodyReader = strings.NewReader(bodyStr)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, parsedURL.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build http request: %w", err)
	}

	// Inject datasource-level default headers first, then request-specific headers.
	if dsHeaders, ok := req.DataSource.Config["headers"].(map[string]any); ok {
		for k, v := range dsHeaders {
			httpReq.Header.Set(k, interpolateTemplate(fmt.Sprint(v), req.DecryptedSecrets, req.Spec.Params))
		}
	}
	for k, v := range cfg.Headers {
		httpReq.Header.Set(k, interpolateTemplate(v, req.DecryptedSecrets, req.Spec.Params))
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("execute http request: %w", err)
	}
	defer resp.Body.Close()

	maxBytes := cfg.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxHTTPBodyBytes
	}
	limited := io.LimitReader(resp.Body, maxBytes+1)
	payload, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read http response body: %w", err)
	}
	if int64(len(payload)) > maxBytes {
		return nil, fmt.Errorf("http response exceeded max_body_bytes (%d)", maxBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := string(payload)
		if len(snippet) > 512 {
			snippet = snippet[:512]
		}
		return nil, fmt.Errorf("http status %d: %s", resp.StatusCode, snippet)
	}

	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("decode json response: %w", err)
	}

	items, err := extractJSONRecords(decoded, cfg.RecordsPath)
	if err != nil {
		return nil, err
	}

	schema, err := resolveMapSchema(items, req.Spec.Schema)
	if err != nil {
		return nil, err
	}

	return &mapSliceStream{
		schema: schema,
		items:  items,
	}, nil
}

func interpolateTemplate(tmpl string, secrets map[string]string, params map[string]any) string {
	out := tmpl
	for k, v := range secrets {
		out = strings.ReplaceAll(out, "{{secret."+k+"}}", v)
	}
	for k, v := range params {
		out = strings.ReplaceAll(out, "{{param."+k+"}}", fmt.Sprint(v))
	}
	return out
}

func extractJSONRecords(root any, path string) ([]map[string]any, error) {
	cur := root
	if strings.TrimSpace(path) != "" {
		for _, seg := range strings.Split(path, ".") {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("records_path segment %q cannot traverse non-object %T", seg, cur)
			}
			next, exists := m[seg]
			if !exists {
				return nil, fmt.Errorf("records_path segment %q not found in response", seg)
			}
			cur = next
		}
	}

	switch x := cur.(type) {
	case []any:
		out := make([]map[string]any, 0, len(x))
		for i, item := range x {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("record at index %d is %T, expected JSON object", i, item)
			}
			out = append(out, m)
		}
		return out, nil
	case map[string]any:
		return []map[string]any{x}, nil
	default:
		return nil, fmt.Errorf("expected JSON array or object at records_path %q, got %T", path, cur)
	}
}

func resolveMapSchema(items []map[string]any, override []contract.ColumnSpec) (contract.Schema, error) {
	if len(override) > 0 {
		s := contract.Schema{Columns: override}
		return s, s.Validate()
	}
	if len(items) == 0 {
		return contract.Schema{}, fmt.Errorf("cannot infer schema from empty JSON result without explicit spec.schema")
	}
	keys := make([]string, 0, len(items[0]))
	for k := range items[0] {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	cols := make([]contract.ColumnSpec, len(keys))
	for i, k := range keys {
		cols[i] = contract.ColumnSpec{
			Name:     k,
			Type:     inferJSONType(items[0][k]),
			Nullable: true,
		}
	}
	return contract.Schema{Columns: cols}, nil
}

func inferJSONType(v any) contract.ColumnType {
	switch x := v.(type) {
	case bool:
		return contract.TypeBool
	case json.Number:
		if _, err := x.Int64(); err == nil {
			return contract.TypeInt64
		}
		return contract.TypeFloat64
	case float64:
		return contract.TypeFloat64
	case int64:
		return contract.TypeInt64
	default:
		return contract.TypeString
	}
}

type mapSliceStream struct {
	schema contract.Schema
	items  []map[string]any
	idx    int
	curr   contract.Record
}

func (s *mapSliceStream) Schema() contract.Schema { return s.schema }

func (s *mapSliceStream) Next() bool {
	if s.idx >= len(s.items) {
		return false
	}
	item := s.items[s.idx]
	s.idx++

	rec := make(contract.Record, len(s.schema.Columns))
	for i, col := range s.schema.Columns {
		rec[i] = item[col.Name]
	}
	s.curr = rec
	return true
}

func (s *mapSliceStream) Record() contract.Record { return s.curr }
func (s *mapSliceStream) Err() error              { return nil }
func (s *mapSliceStream) Close() error            { return nil }
