package parquetio

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/pandanrain/chartrun/internal/contract"
)

const (
	defaultBatchSize = 1024
	secondsPerDay    = 86400
)

// WriteStats summarizes a completed streaming Parquet write.
type WriteStats struct {
	RowCount  int64
	RowGroups int
	Truncated bool
}

// WriteStreamToFile streams rows from stream into a Parquet file at destPath,
// normalizing values into Chartrun's 6 canonical types and flushing RowGroups every rowGroupSize rows.
func WriteStreamToFile(
	ctx context.Context,
	destPath string,
	stream contract.RecordStream,
	maxRows int,
	rowGroupSize int,
) (WriteStats, error) {
	if stream == nil {
		return WriteStats{}, fmt.Errorf("record stream is nil")
	}
	schema := stream.Schema()
	if err := schema.Validate(); err != nil {
		return WriteStats{}, fmt.Errorf("invalid schema: %w", err)
	}
	if rowGroupSize <= 0 {
		rowGroupSize = contract.DefaultRowGroupSize
	}
	if maxRows <= 0 {
		maxRows = contract.DefaultMaxRows
	}

	pqSchema, colMap, err := buildParquetSchema(schema)
	if err != nil {
		return WriteStats{}, err
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return WriteStats{}, fmt.Errorf("create parquet output dir: %w", err)
	}

	tmpPath := destPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return WriteStats{}, fmt.Errorf("create temp parquet file: %w", err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	writer := parquet.NewWriter(f, pqSchema, parquet.MaxRowsPerRowGroup(int64(rowGroupSize)))

	var stats WriteStats
	batch := make([]parquet.Row, 0, defaultBatchSize)

	flushBatch := func() error {
		if len(batch) == 0 {
			return nil
		}
		if _, err := writer.WriteRows(batch); err != nil {
			return fmt.Errorf("write parquet rows: %w", err)
		}
		batch = batch[:0]
		return nil
	}

	for stream.Next() {
		if err := ctx.Err(); err != nil {
			return WriteStats{}, err
		}
		if stats.RowCount >= int64(maxRows) {
			stats.Truncated = true
			break
		}

		rec := stream.Record()
		if len(rec) != len(schema.Columns) {
			return WriteStats{}, fmt.Errorf("row column count mismatch: got %d, want %d", len(rec), len(schema.Columns))
		}

		row := make(parquet.Row, len(colMap))
		for pqIdx, mapping := range colMap {
			rawVal := rec[mapping.streamIdx]
			pqVal, isNull, err := coerceToParquetValue(rawVal, mapping.colType)
			if err != nil {
				return WriteStats{}, fmt.Errorf("column %q row %d: %w", mapping.name, stats.RowCount, err)
			}
			if isNull {
				row[pqIdx] = parquet.NullValue().Level(0, 0, pqIdx)
			} else {
				row[pqIdx] = pqVal.Level(0, 1, pqIdx)
			}
		}

		batch = append(batch, row)
		stats.RowCount++

		if len(batch) >= defaultBatchSize {
			if err := flushBatch(); err != nil {
				return WriteStats{}, err
			}
		}
	}

	if err := stream.Err(); err != nil {
		return WriteStats{}, fmt.Errorf("stream read error: %w", err)
	}
	if err := flushBatch(); err != nil {
		return WriteStats{}, err
	}
	if err := writer.Close(); err != nil {
		return WriteStats{}, fmt.Errorf("close parquet writer: %w", err)
	}
	if err := f.Close(); err != nil {
		return WriteStats{}, fmt.Errorf("close temp parquet file: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return WriteStats{}, fmt.Errorf("rename temp parquet file: %w", err)
	}
	cleanup = false

	if stats.RowCount > 0 {
		stats.RowGroups = int((stats.RowCount + int64(rowGroupSize) - 1) / int64(rowGroupSize))
	}
	return stats, nil
}

type columnMapping struct {
	name      string
	streamIdx int
	colType   contract.ColumnType
}

func buildParquetSchema(schema contract.Schema) (*parquet.Schema, []columnMapping, error) {
	group := make(parquet.Group, len(schema.Columns))
	byName := make(map[string]columnMapping, len(schema.Columns))

	for idx, col := range schema.Columns {
		node, err := columnNode(col.Type)
		if err != nil {
			return nil, nil, fmt.Errorf("column %q: %w", col.Name, err)
		}
		group[col.Name] = node
		byName[col.Name] = columnMapping{
			name:      col.Name,
			streamIdx: idx,
			colType:   col.Type,
		}
	}

	pqSchema := parquet.NewSchema("record", group)
	pqCols := pqSchema.Columns()
	ordered := make([]columnMapping, len(pqCols))
	for i, path := range pqCols {
		if len(path) != 1 {
			return nil, nil, fmt.Errorf("unexpected nested parquet column path: %v", path)
		}
		m, ok := byName[path[0]]
		if !ok {
			return nil, nil, fmt.Errorf("parquet column %q not found in schema", path[0])
		}
		ordered[i] = m
	}

	return pqSchema, ordered, nil
}

func columnNode(t contract.ColumnType) (parquet.Node, error) {
	switch t {
	case contract.TypeString:
		return parquet.Optional(parquet.String()), nil
	case contract.TypeInt64:
		return parquet.Optional(parquet.Int(64)), nil
	case contract.TypeFloat64:
		return parquet.Optional(parquet.Leaf(parquet.DoubleType)), nil
	case contract.TypeBool:
		return parquet.Optional(parquet.Leaf(parquet.BooleanType)), nil
	case contract.TypeDate:
		return parquet.Optional(parquet.Date()), nil
	case contract.TypeTimestamp:
		return parquet.Optional(parquet.Timestamp(parquet.Microsecond)), nil
	default:
		return nil, fmt.Errorf("unsupported column type %q", t)
	}
}

func coerceToParquetValue(val any, colType contract.ColumnType) (parquet.Value, bool, error) {
	if val == nil {
		return parquet.NullValue(), true, nil
	}

	switch colType {
	case contract.TypeString:
		return parquet.ByteArrayValue([]byte(toString(val))), false, nil

	case contract.TypeInt64:
		v, err := toInt64(val)
		if err != nil {
			return parquet.NullValue(), false, err
		}
		return parquet.Int64Value(v), false, nil

	case contract.TypeFloat64:
		v, err := toFloat64(val)
		if err != nil {
			return parquet.NullValue(), false, err
		}
		return parquet.DoubleValue(v), false, nil

	case contract.TypeBool:
		v, err := toBool(val)
		if err != nil {
			return parquet.NullValue(), false, err
		}
		return parquet.BooleanValue(v), false, nil

	case contract.TypeDate:
		days, err := toDateDays(val)
		if err != nil {
			return parquet.NullValue(), false, err
		}
		return parquet.Int32Value(days), false, nil

	case contract.TypeTimestamp:
		micros, err := toTimestampMicros(val)
		if err != nil {
			return parquet.NullValue(), false, err
		}
		return parquet.Int64Value(micros), false, nil

	default:
		return parquet.NullValue(), false, fmt.Errorf("unsupported column type %q", colType)
	}
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	case uint:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		if x > math.MaxInt64 {
			return 0, fmt.Errorf("uint64 value %d overflows int64", x)
		}
		return int64(x), nil
	case float32:
		return int64(x), nil
	case float64:
		return int64(x), nil
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		f, err := x.Float64()
		if err != nil {
			return 0, err
		}
		return int64(f), nil
	case []byte:
		return strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
	case string:
		s := strings.TrimSpace(x)
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, fmt.Errorf("parse int64 %q: %w", x, err)
		}
		return int64(f), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("cannot convert %T to int64", v)
	}
}

func toFloat64(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case int:
		return float64(x), nil
	case int8:
		return float64(x), nil
	case int16:
		return float64(x), nil
	case int32:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint:
		return float64(x), nil
	case uint32:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	case []byte:
		return strconv.ParseFloat(strings.TrimSpace(string(x)), 64)
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to float64", v)
	}
}

func toBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case int:
		return x != 0, nil
	case int64:
		return x != 0, nil
	case float64:
		return x != 0, nil
	case []byte:
		return parseBoolString(string(x))
	case string:
		return parseBoolString(x)
	default:
		return false, fmt.Errorf("cannot convert %T to bool", v)
	}
}

func parseBoolString(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "t", "1", "yes", "y":
		return true, nil
	case "false", "f", "0", "no", "n":
		return false, nil
	default:
		return false, fmt.Errorf("cannot parse %q as bool", s)
	}
}

func toDateDays(v any) (int32, error) {
	t, err := parseTimeUTC(v)
	if err != nil {
		return 0, err
	}
	dayStart := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return int32(dayStart.Unix() / secondsPerDay), nil
}

func toTimestampMicros(v any) (int64, error) {
	t, err := parseTimeUTC(v)
	if err != nil {
		return 0, err
	}
	return t.UTC().UnixMicro(), nil
}

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

func parseTimeUTC(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x.UTC(), nil
	case []byte:
		return parseTimeString(string(x))
	case string:
		return parseTimeString(x)
	case int64:
		return time.Unix(x, 0).UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("cannot convert %T to time", v)
	}
}

func parseTimeString(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date/timestamp %q", raw)
}
