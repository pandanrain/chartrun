package extractor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/pandanrain/chartrun/internal/contract"
)

const maxScriptStderrBytes = 8192

type scriptManifest struct {
	Name           string                `yaml:"name"`
	Command        []string              `yaml:"command"`
	OutputFormat   string                `yaml:"output_format"`
	TimeoutSeconds int                   `yaml:"timeout_seconds"`
	Schema         []contract.ColumnSpec `yaml:"schema"`
}

// ScriptExtractor executes reusable parameterized script extractors (Python / Shell)
// in an environment-isolated subprocess with credential injection via CHARTRUN_SECRET_*.
type ScriptExtractor struct{}

var _ contract.Extractor = (*ScriptExtractor)(nil)

func NewScriptExtractor() *ScriptExtractor {
	return &ScriptExtractor{}
}

func (e *ScriptExtractor) Type() contract.SourceType {
	return contract.SourceScript
}

func (e *ScriptExtractor) Extract(ctx context.Context, req contract.ExtractRequest) (contract.RecordStream, error) {
	if req.Spec.Script == nil || strings.TrimSpace(req.Spec.Script.Dir) == "" {
		return nil, fmt.Errorf("script extractor requires spec.script.dir")
	}
	dir := req.Spec.Script.Dir

	var manifest scriptManifest
	manifestPath := filepath.Join(dir, "extractor.yaml")
	if data, err := os.ReadFile(manifestPath); err == nil {
		if err := yaml.Unmarshal(data, &manifest); err != nil {
			return nil, fmt.Errorf("parse %s: %w", manifestPath, err)
		}
	}

	command := req.Spec.Script.Command
	if len(command) == 0 {
		command = manifest.Command
	}
	if len(command) == 0 {
		return nil, fmt.Errorf("script extractor %q has no command configured", dir)
	}

	schemaCols := req.Spec.Schema
	if len(schemaCols) == 0 {
		schemaCols = manifest.Schema
	}
	schema := contract.Schema{Columns: schemaCols}
	if err := schema.Validate(); err != nil {
		return nil, fmt.Errorf("script extractor %q invalid schema: %w", dir, err)
	}

	paramsJSON := "{}"
	if len(req.Spec.Params) > 0 {
		b, err := json.Marshal(req.Spec.Params)
		if err != nil {
			return nil, fmt.Errorf("marshal script params: %w", err)
		}
		paramsJSON = string(b)
	}

	args := append([]string{}, command[1:]...)
	args = append(args, "--params-json", paramsJSON)

	timeoutSec := manifest.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)

	cmd := exec.CommandContext(runCtx, command[0], args...)
	cmd.Dir = dir
	cmd.Env = buildIsolatedEnv(req.DecryptedSecrets)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("attach script stdout pipe: %w", err)
	}

	stderrBuf := &limitedBuffer{max: maxScriptStderrBytes}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start script %v: %w", command, err)
	}

	scanner := bufio.NewScanner(stdout)
	// Support JSONL lines up to 4 MiB without breaking streaming memory bounds.
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	return &jsonlProcessStream{
		cmd:     cmd,
		cancel:  cancel,
		scanner: scanner,
		stderr:  stderrBuf,
		schema:  schema,
	}, nil
}

func buildIsolatedEnv(secrets map[string]string) []string {
	allowedBase := []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "PYTHONPATH", "VIRTUAL_ENV"}
	env := make([]string, 0, len(allowedBase)+len(secrets))
	for _, key := range allowedBase {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	for k, v := range secrets {
		cleanKey := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(k), "-", "_"))
		if cleanKey == "" {
			continue
		}
		env = append(env, "CHARTRUN_SECRET_"+cleanKey+"="+v)
	}
	return env
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	return strings.TrimSpace(b.buf.String())
}

type jsonlProcessStream struct {
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	scanner *bufio.Scanner
	stderr  *limitedBuffer
	schema  contract.Schema
	curr    contract.Record
	err     error
	waited  bool
}

func (s *jsonlProcessStream) Schema() contract.Schema { return s.schema }

func (s *jsonlProcessStream) Next() bool {
	for s.scanner.Scan() {
		line := strings.TrimSpace(s.scanner.Text())
		if line == "" {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			s.err = fmt.Errorf("parse script jsonl line: %w", err)
			return false
		}
		rec := make(contract.Record, len(s.schema.Columns))
		for i, col := range s.schema.Columns {
			rec[i] = obj[col.Name]
		}
		s.curr = rec
		return true
	}

	if err := s.scanner.Err(); err != nil && err != io.EOF {
		s.err = fmt.Errorf("read script stdout: %w", err)
	}
	if err := s.waitOnce(); err != nil && s.err == nil {
		s.err = err
	}
	return false
}

func (s *jsonlProcessStream) Record() contract.Record { return s.curr }
func (s *jsonlProcessStream) Err() error              { return s.err }

func (s *jsonlProcessStream) Close() error {
	return s.waitOnce()
}

func (s *jsonlProcessStream) waitOnce() error {
	if s.waited {
		return nil
	}
	s.waited = true
	if s.cancel != nil {
		defer s.cancel()
	}
	if err := s.cmd.Wait(); err != nil {
		if stderr := s.stderr.String(); stderr != "" {
			return fmt.Errorf("script exited with error (%w): %s", err, stderr)
		}
		return fmt.Errorf("script exited with error: %w", err)
	}
	return nil
}
