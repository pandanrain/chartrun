package extractor

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
)

// CSVExtractor streams rows from local CSV files.
type CSVExtractor struct{}

var _ contract.Extractor = (*CSVExtractor)(nil)

func NewCSVExtractor() *CSVExtractor {
	return &CSVExtractor{}
}

func (e *CSVExtractor) Type() contract.SourceType {
	return contract.SourceCSV
}

func (e *CSVExtractor) Extract(_ context.Context, req contract.ExtractRequest) (contract.RecordStream, error) {
	path := ""
	delimiter := ','
	hasHeader := true

	if req.Spec.CSV != nil {
		path = req.Spec.CSV.Path
		if len(req.Spec.CSV.Delimiter) > 0 {
			delimiter = rune(req.Spec.CSV.Delimiter[0])
		}
		if req.Spec.CSV.HasHeader != nil {
			hasHeader = *req.Spec.CSV.HasHeader
		}
	}
	if path == "" {
		if p, ok := req.DataSource.Config["path"].(string); ok {
			path = p
		}
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("csv extractor requires a file path")
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open csv file %q: %w", path, err)
	}

	reader := csv.NewReader(f)
	reader.Comma = delimiter
	reader.FieldsPerRecord = -1

	var headers []string
	var firstRow []string

	if hasHeader {
		headers, err = reader.Read()
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("read csv header: %w", err)
		}
		if len(headers) > 0 {
			headers[0] = strings.TrimPrefix(headers[0], "\uFEFF")
		}
		firstRow, err = reader.Read()
		if err != nil && err != io.EOF {
			_ = f.Close()
			return nil, fmt.Errorf("read first csv row: %w", err)
		}
		if err == io.EOF {
			firstRow = nil
		}
	} else {
		firstRow, err = reader.Read()
		if err != nil && err != io.EOF {
			_ = f.Close()
			return nil, fmt.Errorf("read first csv row: %w", err)
		}
		if err == io.EOF {
			firstRow = nil
		}
		headers = make([]string, len(firstRow))
		for i := range firstRow {
			headers[i] = fmt.Sprintf("col_%d", i+1)
		}
	}

	schema := resolveCSVSchema(headers, firstRow, req.Spec.Schema)
	return &csvRecordStream{
		file:     f,
		reader:   reader,
		schema:   schema,
		pending:  firstRow,
		hasFirst: firstRow != nil,
	}, nil
}

func resolveCSVSchema(headers, sample []string, override []contract.ColumnSpec) contract.Schema {
	if len(override) > 0 {
		return contract.Schema{Columns: override}
	}
	cols := make([]contract.ColumnSpec, len(headers))
	for i, h := range headers {
		name := strings.TrimSpace(h)
		if name == "" {
			name = fmt.Sprintf("col_%d", i+1)
		}
		colType := contract.TypeString
		if i < len(sample) {
			colType = inferCSVType(sample[i])
		}
		cols[i] = contract.ColumnSpec{Name: name, Type: colType, Nullable: true}
	}
	return contract.Schema{Columns: cols}
}

func inferCSVType(val string) contract.ColumnType {
	s := strings.TrimSpace(val)
	if s == "" {
		return contract.TypeString
	}
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return contract.TypeInt64
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return contract.TypeFloat64
	}
	low := strings.ToLower(s)
	if low == "true" || low == "false" {
		return contract.TypeBool
	}
	return contract.TypeString
}

type csvRecordStream struct {
	file     *os.File
	reader   *csv.Reader
	schema   contract.Schema
	pending  []string
	hasFirst bool
	curr     contract.Record
	err      error
}

func (s *csvRecordStream) Schema() contract.Schema { return s.schema }

func (s *csvRecordStream) Next() bool {
	var raw []string
	if s.hasFirst {
		raw = s.pending
		s.hasFirst = false
		s.pending = nil
	} else {
		row, err := s.reader.Read()
		if err == io.EOF {
			return false
		}
		if err != nil {
			s.err = err
			return false
		}
		raw = row
	}

	rec := make(contract.Record, len(s.schema.Columns))
	for i := range s.schema.Columns {
		if i < len(raw) && raw[i] != "" {
			rec[i] = raw[i]
		} else {
			rec[i] = nil
		}
	}
	s.curr = rec
	return true
}

func (s *csvRecordStream) Record() contract.Record { return s.curr }
func (s *csvRecordStream) Err() error              { return s.err }
func (s *csvRecordStream) Close() error            { return s.file.Close() }
