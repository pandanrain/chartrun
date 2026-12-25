package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
)

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}

func mapSQLiteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return contract.ErrNotFound
	}
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return fmt.Errorf("%w: %v", contract.ErrConflict, err)
	}
	return err
}

// --- DataSourceRepository ---

type dataSourceRepo struct {
	db *sql.DB
}

func (r *dataSourceRepo) Create(ctx context.Context, ds contract.DataSource) error {
	now := time.Now().UTC()
	if ds.CreatedAt.IsZero() {
		ds.CreatedAt = now
	}
	if ds.UpdatedAt.IsZero() {
		ds.UpdatedAt = now
	}
	if ds.MaxConcurrency <= 0 {
		ds.MaxConcurrency = 4
	}
	if ds.QPSLimit <= 0 {
		ds.QPSLimit = 10
	}

	cfgJSON, err := marshalJSON(ds.Config, "{}")
	if err != nil {
		return err
	}
	keysJSON, err := marshalJSON(ds.SecretKeys, "[]")
	if err != nil {
		return err
	}
	labelsJSON, err := marshalJSON(ds.Labels, "{}")
	if err != nil {
		return err
	}

	_, err = r.db.ExecContext(ctx, `
		INSERT INTO data_sources (
			id, name, type, config_json, encrypted_secrets, secret_keys_json,
			labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ds.ID, ds.Name, string(ds.Type), cfgJSON, ds.EncryptedSecrets, keysJSON,
		labelsJSON, ds.MaxConcurrency, ds.QPSLimit, boolToInt(ds.Enabled),
		formatTime(ds.CreatedAt), formatTime(ds.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *dataSourceRepo) Update(ctx context.Context, ds contract.DataSource) error {
	ds.UpdatedAt = time.Now().UTC()
	cfgJSON, err := marshalJSON(ds.Config, "{}")
	if err != nil {
		return err
	}
	keysJSON, err := marshalJSON(ds.SecretKeys, "[]")
	if err != nil {
		return err
	}
	labelsJSON, err := marshalJSON(ds.Labels, "{}")
	if err != nil {
		return err
	}

	res, err := r.db.ExecContext(ctx, `
		UPDATE data_sources
		SET name = ?, type = ?, config_json = ?, encrypted_secrets = ?,
		    secret_keys_json = ?, labels_json = ?, max_concurrency = ?,
		    qps_limit = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		ds.Name, string(ds.Type), cfgJSON, ds.EncryptedSecrets,
		keysJSON, labelsJSON, ds.MaxConcurrency,
		ds.QPSLimit, boolToInt(ds.Enabled), formatTime(ds.UpdatedAt), ds.ID,
	)
	if err != nil {
		return mapSQLiteErr(err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *dataSourceRepo) GetByID(ctx context.Context, id string) (contract.DataSource, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources WHERE id = ?`, id)
	return scanDataSource(row)
}

func (r *dataSourceRepo) GetByName(ctx context.Context, name string) (contract.DataSource, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources WHERE name = ?`, name)
	return scanDataSource(row)
}

func (r *dataSourceRepo) List(ctx context.Context) ([]contract.DataSource, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.DataSource
	for rows.Next() {
		ds, err := scanDataSource(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, ds)
	}
	return list, rows.Err()
}

func (r *dataSourceRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM data_sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDataSource(s rowScanner) (contract.DataSource, error) {
	var (
		ds         contract.DataSource
		srcType    string
		cfgJSON    string
		keysJSON   string
		labelsJSON string
		enabled    int
		createdStr string
		updatedStr string
	)
	if err := s.Scan(
		&ds.ID, &ds.Name, &srcType, &cfgJSON, &ds.EncryptedSecrets, &keysJSON,
		&labelsJSON, &ds.MaxConcurrency, &ds.QPSLimit, &enabled, &createdStr, &updatedStr,
	); err != nil {
		return contract.DataSource{}, mapSQLiteErr(err)
	}
	ds.Type = contract.SourceType(srcType)
	ds.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(cfgJSON), &ds.Config)
	_ = json.Unmarshal([]byte(keysJSON), &ds.SecretKeys)
	_ = json.Unmarshal([]byte(labelsJSON), &ds.Labels)
	ds.CreatedAt, _ = parseTime(createdStr)
	ds.UpdatedAt, _ = parseTime(updatedStr)
	return ds, nil
}

// --- PipelineRepository ---

type pipelineRepo struct {
	db *sql.DB
}

func (r *pipelineRepo) SaveVersion(ctx context.Context, v contract.PipelineVersion) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	if v.Status == "" {
		v.Status = "active"
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO pipeline_versions (
			id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.PipelineID, v.Version, v.Status, v.ManifestYAML, v.Checksum, v.CreatedBy, formatTime(v.CreatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *pipelineRepo) GetActiveVersion(ctx context.Context, pipelineID string) (contract.PipelineVersion, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		FROM pipeline_versions
		WHERE pipeline_id = ? AND status = 'active'
		ORDER BY version DESC LIMIT 1`, pipelineID)
	return scanPipelineVersion(row)
}

func (r *pipelineRepo) GetVersion(ctx context.Context, pipelineID string, version int) (contract.PipelineVersion, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		FROM pipeline_versions
		WHERE pipeline_id = ? AND version = ?`, pipelineID, version)
	return scanPipelineVersion(row)
}

func (r *pipelineRepo) ListVersions(ctx context.Context, pipelineID string) ([]contract.PipelineVersion, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		FROM pipeline_versions
		WHERE pipeline_id = ?
		ORDER BY version DESC`, pipelineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.PipelineVersion
	for rows.Next() {
		v, err := scanPipelineVersion(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func (r *pipelineRepo) SetActiveVersion(ctx context.Context, pipelineID string, version int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE pipeline_versions SET status = 'archived'
		WHERE pipeline_id = ? AND status = 'active'`, pipelineID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE pipeline_versions SET status = 'active'
		WHERE pipeline_id = ? AND version = ?`, pipelineID, version)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return tx.Commit()
}

func scanPipelineVersion(s rowScanner) (contract.PipelineVersion, error) {
	var (
		v          contract.PipelineVersion
		createdStr string
	)
	if err := s.Scan(
		&v.ID, &v.PipelineID, &v.Version, &v.Status, &v.ManifestYAML, &v.Checksum, &v.CreatedBy, &createdStr,
	); err != nil {
		return contract.PipelineVersion{}, mapSQLiteErr(err)
	}
	v.CreatedAt, _ = parseTime(createdStr)
	return v, nil
}

// --- RunRepository ---

type runRepo struct {
	db *sql.DB
}

func (r *runRepo) Create(ctx context.Context, run contract.RunRecord) error {
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	var finished any
	if run.FinishedAt != nil {
		finished = formatTime(*run.FinishedAt)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO runs (
			id, pipeline_id, version, trigger, status, params_json,
			snapshot_path, row_count, duration_ms, error_message, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.PipelineID, run.Version, run.Trigger, string(run.Status), run.ParamsJSON,
		run.SnapshotPath, run.RowCount, run.DurationMs, run.ErrorMessage, formatTime(run.StartedAt), finished,
	)
	return mapSQLiteErr(err)
}

func (r *runRepo) Update(ctx context.Context, run contract.RunRecord) error {
	var finished any
	if run.FinishedAt != nil {
		finished = formatTime(*run.FinishedAt)
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE runs
		SET status = ?, snapshot_path = ?, row_count = ?, duration_ms = ?, error_message = ?, finished_at = ?
		WHERE id = ?`,
		string(run.Status), run.SnapshotPath, run.RowCount, run.DurationMs, run.ErrorMessage, finished, run.ID,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *runRepo) GetByID(ctx context.Context, id string) (contract.RunRecord, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, pipeline_id, version, trigger, status, params_json,
		       snapshot_path, row_count, duration_ms, error_message, started_at, finished_at
		FROM runs WHERE id = ?`, id)
	return scanRunRecord(row)
}

func (r *runRepo) ListByPipeline(ctx context.Context, pipelineID string, limit int) ([]contract.RunRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, pipeline_id, version, trigger, status, params_json,
		       snapshot_path, row_count, duration_ms, error_message, started_at, finished_at
		FROM runs WHERE pipeline_id = ? ORDER BY started_at DESC LIMIT ?`, pipelineID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.RunRecord
	for rows.Next() {
		rec, err := scanRunRecord(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

func scanRunRecord(s rowScanner) (contract.RunRecord, error) {
	var (
		rec         contract.RunRecord
		status      string
		startedStr  string
		finishedStr sql.NullString
	)
	if err := s.Scan(
		&rec.ID, &rec.PipelineID, &rec.Version, &rec.Trigger, &status, &rec.ParamsJSON,
		&rec.SnapshotPath, &rec.RowCount, &rec.DurationMs, &rec.ErrorMessage, &startedStr, &finishedStr,
	); err != nil {
		return contract.RunRecord{}, mapSQLiteErr(err)
	}
	rec.Status = contract.RunStatus(status)
	rec.StartedAt, _ = parseTime(startedStr)
	if finishedStr.Valid && finishedStr.String != "" {
		t, err := parseTime(finishedStr.String)
		if err == nil {
			rec.FinishedAt = &t
		}
	}
	return rec, nil
}

// --- MCPTokenRepository ---

type mcpTokenRepo struct {
	db *sql.DB
}

func (r *mcpTokenRepo) Create(ctx context.Context, token contract.MCPToken) error {
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO mcp_tokens (id, name, token_hash, scope, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		token.ID, token.Name, token.TokenHash, token.Scope, formatTime(token.ExpiresAt), formatTime(token.CreatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *mcpTokenRepo) GetByHash(ctx context.Context, tokenHash string) (contract.MCPToken, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, name, token_hash, scope, expires_at, revoked_at, created_at, last_used_at
		FROM mcp_tokens WHERE token_hash = ?`, tokenHash)
	return scanMCPToken(row)
}

func (r *mcpTokenRepo) List(ctx context.Context) ([]contract.MCPToken, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, token_hash, scope, expires_at, revoked_at, created_at, last_used_at
		FROM mcp_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.MCPToken
	for rows.Next() {
		tok, err := scanMCPToken(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, tok)
	}
	return list, rows.Err()
}

func (r *mcpTokenRepo) Revoke(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE mcp_tokens SET revoked_at = ? WHERE id = ?`, formatTime(time.Now().UTC()), id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func (r *mcpTokenRepo) TouchLastUsed(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE mcp_tokens SET last_used_at = ? WHERE id = ?`, formatTime(time.Now().UTC()), id)
	return err
}

func scanMCPToken(s rowScanner) (contract.MCPToken, error) {
	var (
		tok         contract.MCPToken
		expiresStr  string
		revokedStr  sql.NullString
		createdStr  string
		lastUsedStr sql.NullString
	)
	if err := s.Scan(
		&tok.ID, &tok.Name, &tok.TokenHash, &tok.Scope, &expiresStr, &revokedStr, &createdStr, &lastUsedStr,
	); err != nil {
		return contract.MCPToken{}, mapSQLiteErr(err)
	}
	tok.ExpiresAt, _ = parseTime(expiresStr)
	tok.CreatedAt, _ = parseTime(createdStr)
	if revokedStr.Valid && revokedStr.String != "" {
		if t, err := parseTime(revokedStr.String); err == nil {
			tok.RevokedAt = &t
		}
	}
	if lastUsedStr.Valid && lastUsedStr.String != "" {
		if t, err := parseTime(lastUsedStr.String); err == nil {
			tok.LastUsedAt = &t
		}
	}
	return tok, nil
}

func marshalJSON(v any, emptyDefault string) (string, error) {
	if v == nil {
		return emptyDefault, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if string(b) == "null" {
		return emptyDefault, nil
	}
	return string(b), nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
