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

// --- ProjectRepository ---

type projectRepo struct {
	db *sql.DB
}

func (r *projectRepo) Create(ctx context.Context, p contract.Project) error {
	p.ID = contract.NormalizeProjectID(p.ID)
	if strings.TrimSpace(p.Name) == "" {
		p.Name = p.ID
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO projects (id, name, description, color, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Description, strings.TrimSpace(p.Color), formatTime(p.CreatedAt), formatTime(p.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *projectRepo) Update(ctx context.Context, p contract.Project) error {
	pid := contract.NormalizeProjectID(p.ID)
	if strings.TrimSpace(p.Name) == "" {
		p.Name = pid
	}
	p.UpdatedAt = time.Now().UTC()
	res, err := r.db.ExecContext(ctx, `
		UPDATE projects
		SET name = ?, description = ?, color = ?, updated_at = ?
		WHERE id = ?`,
		p.Name, p.Description, strings.TrimSpace(p.Color), formatTime(p.UpdatedAt), pid,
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

func (r *projectRepo) GetByID(ctx context.Context, id string) (contract.Project, error) {
	pid := contract.NormalizeProjectID(id)
	row := r.db.QueryRowContext(ctx, `
		SELECT id, name, description, color, created_at, updated_at
		FROM projects WHERE id = ?`, pid)
	return scanProject(row)
}

func (r *projectRepo) List(ctx context.Context) ([]contract.Project, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, description, color, created_at, updated_at
		FROM projects ORDER BY CASE WHEN id = 'default' THEN 0 ELSE 1 END, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (r *projectRepo) Delete(ctx context.Context, id string) error {
	pid := contract.NormalizeProjectID(id)
	if pid == contract.DefaultProjectID {
		return fmt.Errorf("cannot delete default project")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Cascade-delete all project-scoped metadata rows in SQLite so recreating the same slug starts clean.
	for _, table := range []string{"data_sources", "pipeline_versions", "runs", "mcp_tokens"} {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s WHERE project_id = ?", table), pid); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, pid)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return tx.Commit()
}

func scanProject(s rowScanner) (contract.Project, error) {
	var (
		p          contract.Project
		createdStr string
		updatedStr string
	)
	if err := s.Scan(&p.ID, &p.Name, &p.Description, &p.Color, &createdStr, &updatedStr); err != nil {
		return contract.Project{}, mapSQLiteErr(err)
	}
	p.CreatedAt, _ = parseTime(createdStr)
	p.UpdatedAt, _ = parseTime(updatedStr)
	return p, nil
}

// --- DataSourceRepository ---

type dataSourceRepo struct {
	db *sql.DB
}

func (r *dataSourceRepo) Create(ctx context.Context, ds contract.DataSource) error {
	ds.ProjectID = contract.NormalizeProjectID(ds.ProjectID)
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
			id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
			labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ds.ID, ds.ProjectID, ds.Name, string(ds.Type), cfgJSON, ds.EncryptedSecrets, keysJSON,
		labelsJSON, ds.MaxConcurrency, ds.QPSLimit, boolToInt(ds.Enabled),
		formatTime(ds.CreatedAt), formatTime(ds.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *dataSourceRepo) Update(ctx context.Context, ds contract.DataSource) error {
	ds.ProjectID = contract.NormalizeProjectID(ds.ProjectID)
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
		SET project_id = ?, name = ?, type = ?, config_json = ?, encrypted_secrets = ?,
		    secret_keys_json = ?, labels_json = ?, max_concurrency = ?,
		    qps_limit = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		ds.ProjectID, ds.Name, string(ds.Type), cfgJSON, ds.EncryptedSecrets,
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
		SELECT id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources WHERE id = ?`, id)
	return scanDataSource(row)
}

func (r *dataSourceRepo) GetByName(ctx context.Context, projectID, name string) (contract.DataSource, error) {
	pid := contract.NormalizeProjectID(projectID)
	row := r.db.QueryRowContext(ctx, `
		SELECT id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources WHERE project_id = ? AND name = ?`, pid, name)
	return scanDataSource(row)
}

func (r *dataSourceRepo) List(ctx context.Context, projectID string) ([]contract.DataSource, error) {
	pid := contract.NormalizeProjectID(projectID)
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
		       labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources WHERE project_id = ? ORDER BY name ASC`, pid)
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
		&ds.ID, &ds.ProjectID, &ds.Name, &srcType, &cfgJSON, &ds.EncryptedSecrets, &keysJSON,
		&labelsJSON, &ds.MaxConcurrency, &ds.QPSLimit, &enabled, &createdStr, &updatedStr,
	); err != nil {
		return contract.DataSource{}, mapSQLiteErr(err)
	}
	ds.ProjectID = contract.NormalizeProjectID(ds.ProjectID)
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
	v.ProjectID = contract.NormalizeProjectID(v.ProjectID)
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	if v.Status == "" {
		v.Status = "active"
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO pipeline_versions (
			id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.ProjectID, v.PipelineID, v.Version, v.Status, v.ManifestYAML, v.Checksum, v.CreatedBy, formatTime(v.CreatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *pipelineRepo) GetActiveVersion(ctx context.Context, projectID, pipelineID string) (contract.PipelineVersion, error) {
	pid := contract.NormalizeProjectID(projectID)
	row := r.db.QueryRowContext(ctx, `
		SELECT id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at,
		       reviewed_by, review_comment, reviewed_at
		FROM pipeline_versions
		WHERE project_id = ? AND pipeline_id = ? AND status = 'active'
		ORDER BY version DESC LIMIT 1`, pid, pipelineID)
	return scanPipelineVersion(row)
}

func (r *pipelineRepo) GetVersion(ctx context.Context, projectID, pipelineID string, version int) (contract.PipelineVersion, error) {
	pid := contract.NormalizeProjectID(projectID)
	row := r.db.QueryRowContext(ctx, `
		SELECT id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at,
		       reviewed_by, review_comment, reviewed_at
		FROM pipeline_versions
		WHERE project_id = ? AND pipeline_id = ? AND version = ?`, pid, pipelineID, version)
	return scanPipelineVersion(row)
}

func (r *pipelineRepo) ListVersions(ctx context.Context, projectID, pipelineID string) ([]contract.PipelineVersion, error) {
	pid := contract.NormalizeProjectID(projectID)
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at,
		       reviewed_by, review_comment, reviewed_at
		FROM pipeline_versions
		WHERE project_id = ? AND pipeline_id = ?
		ORDER BY version DESC`, pid, pipelineID)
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

func (r *pipelineRepo) SetActiveVersion(ctx context.Context, projectID, pipelineID string, version int) error {
	return r.SetActiveVersionWithReview(ctx, projectID, pipelineID, version, "", "")
}

func (r *pipelineRepo) SetActiveVersionWithReview(ctx context.Context, projectID, pipelineID string, version int, reviewedBy, comment string) error {
	pid := contract.NormalizeProjectID(projectID)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		UPDATE pipeline_versions SET status = 'archived'
		WHERE project_id = ? AND pipeline_id = ? AND status = 'active'`, pid, pipelineID); err != nil {
		return err
	}
	var res sql.Result
	if strings.TrimSpace(reviewedBy) != "" || strings.TrimSpace(comment) != "" {
		res, err = tx.ExecContext(ctx, `
			UPDATE pipeline_versions SET status = 'active', reviewed_by = ?, review_comment = ?, reviewed_at = ?
			WHERE project_id = ? AND pipeline_id = ? AND version = ?`,
			strings.TrimSpace(reviewedBy), strings.TrimSpace(comment), formatTime(time.Now().UTC()), pid, pipelineID, version)
	} else {
		res, err = tx.ExecContext(ctx, `
			UPDATE pipeline_versions SET status = 'active'
			WHERE project_id = ? AND pipeline_id = ? AND version = ?`, pid, pipelineID, version)
	}
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return tx.Commit()
}

func (r *pipelineRepo) RejectVersion(ctx context.Context, projectID, pipelineID string, version int, reviewedBy, comment string) error {
	pid := contract.NormalizeProjectID(projectID)
	if strings.TrimSpace(reviewedBy) == "" {
		reviewedBy = "admin"
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE pipeline_versions
		SET status = 'rejected', reviewed_by = ?, review_comment = ?, reviewed_at = ?
		WHERE project_id = ? AND pipeline_id = ? AND version = ? AND status = 'draft'`,
		strings.TrimSpace(reviewedBy), strings.TrimSpace(comment), formatTime(time.Now().UTC()), pid, pipelineID, version)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func scanPipelineVersion(s rowScanner) (contract.PipelineVersion, error) {
	var (
		v           contract.PipelineVersion
		createdStr  string
		reviewedStr sql.NullString
	)
	if err := s.Scan(
		&v.ID, &v.ProjectID, &v.PipelineID, &v.Version, &v.Status, &v.ManifestYAML, &v.Checksum, &v.CreatedBy, &createdStr,
		&v.ReviewedBy, &v.ReviewComment, &reviewedStr,
	); err != nil {
		return contract.PipelineVersion{}, mapSQLiteErr(err)
	}
	v.ProjectID = contract.NormalizeProjectID(v.ProjectID)
	v.CreatedAt, _ = parseTime(createdStr)
	if reviewedStr.Valid && reviewedStr.String != "" {
		if t, err := parseTime(reviewedStr.String); err == nil {
			v.ReviewedAt = &t
		}
	}
	return v, nil
}

// --- RunRepository ---

type runRepo struct {
	db *sql.DB
}

func (r *runRepo) Create(ctx context.Context, run contract.RunRecord) error {
	run.ProjectID = contract.NormalizeProjectID(run.ProjectID)
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	var finished any
	if run.FinishedAt != nil {
		finished = formatTime(*run.FinishedAt)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO runs (
			id, project_id, pipeline_id, version, trigger, status, params_json,
			snapshot_path, row_count, duration_ms, error_message, attribution_note, started_at, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ProjectID, run.PipelineID, run.Version, run.Trigger, string(run.Status), run.ParamsJSON,
		run.SnapshotPath, run.RowCount, run.DurationMs, run.ErrorMessage, run.AttributionNote, formatTime(run.StartedAt), finished,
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
		SET status = ?, snapshot_path = ?, row_count = ?, duration_ms = ?, error_message = ?, attribution_note = ?, finished_at = ?
		WHERE id = ?`,
		string(run.Status), run.SnapshotPath, run.RowCount, run.DurationMs, run.ErrorMessage, run.AttributionNote, finished, run.ID,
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
		SELECT id, project_id, pipeline_id, version, trigger, status, params_json,
		       snapshot_path, row_count, duration_ms, error_message, attribution_note, started_at, finished_at
		FROM runs WHERE id = ?`, id)
	return scanRunRecord(row)
}

func (r *runRepo) ListByPipeline(ctx context.Context, projectID, pipelineID string, limit int) ([]contract.RunRecord, error) {
	pid := contract.NormalizeProjectID(projectID)
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, project_id, pipeline_id, version, trigger, status, params_json,
		       snapshot_path, row_count, duration_ms, error_message, attribution_note, started_at, finished_at
		FROM runs WHERE project_id = ? AND pipeline_id = ? ORDER BY started_at DESC LIMIT ?`, pid, pipelineID, limit)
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
		&rec.ID, &rec.ProjectID, &rec.PipelineID, &rec.Version, &rec.Trigger, &status, &rec.ParamsJSON,
		&rec.SnapshotPath, &rec.RowCount, &rec.DurationMs, &rec.ErrorMessage, &rec.AttributionNote, &startedStr, &finishedStr,
	); err != nil {
		return contract.RunRecord{}, mapSQLiteErr(err)
	}
	rec.ProjectID = contract.NormalizeProjectID(rec.ProjectID)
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
	if strings.TrimSpace(token.ProjectID) != "*" {
		token.ProjectID = contract.NormalizeProjectID(token.ProjectID)
	}
	if token.CreatedAt.IsZero() {
		token.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO mcp_tokens (id, project_id, name, token_hash, scope, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		token.ID, token.ProjectID, token.Name, token.TokenHash, token.Scope, formatTime(token.ExpiresAt), formatTime(token.CreatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *mcpTokenRepo) GetByHash(ctx context.Context, tokenHash string) (contract.MCPToken, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, project_id, name, token_hash, scope, expires_at, revoked_at, created_at, last_used_at
		FROM mcp_tokens WHERE token_hash = ?`, tokenHash)
	return scanMCPToken(row)
}

func (r *mcpTokenRepo) List(ctx context.Context, projectID string) ([]contract.MCPToken, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(projectID) == "" {
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, project_id, name, token_hash, scope, expires_at, revoked_at, created_at, last_used_at
			FROM mcp_tokens ORDER BY created_at DESC`)
	} else {
		pid := contract.NormalizeProjectID(projectID)
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, project_id, name, token_hash, scope, expires_at, revoked_at, created_at, last_used_at
			FROM mcp_tokens WHERE project_id = ? OR project_id = '*' ORDER BY created_at DESC`, pid)
	}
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
		&tok.ID, &tok.ProjectID, &tok.Name, &tok.TokenHash, &tok.Scope, &expiresStr, &revokedStr, &createdStr, &lastUsedStr,
	); err != nil {
		return contract.MCPToken{}, mapSQLiteErr(err)
	}
	if strings.TrimSpace(tok.ProjectID) != "*" {
		tok.ProjectID = contract.NormalizeProjectID(tok.ProjectID)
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

// --- AuditLogRepository ---

type auditLogRepo struct {
	db *sql.DB
}

func (r *auditLogRepo) Append(ctx context.Context, entry contract.AuditLog) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if strings.TrimSpace(entry.Actor) == "" {
		entry.Actor = "admin"
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO audit_logs (id, project_id, actor, action, resource_type, resource_id, summary, client_ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, strings.TrimSpace(entry.ProjectID), strings.TrimSpace(entry.Actor),
		strings.TrimSpace(entry.Action), strings.TrimSpace(entry.ResourceType),
		strings.TrimSpace(entry.ResourceID), strings.TrimSpace(entry.Summary),
		strings.TrimSpace(entry.ClientIP), formatTime(entry.CreatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *auditLogRepo) List(ctx context.Context, projectID, action string, limit int) ([]contract.AuditLog, error) {
	items, _, err := r.ListPage(ctx, projectID, action, limit, 0)
	return items, err
}

func (r *auditLogRepo) ListPage(ctx context.Context, projectID, action string, limit, offset int) ([]contract.AuditLog, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	var conds []string
	var args []any
	if p := strings.TrimSpace(projectID); p != "" {
		conds = append(conds, "(project_id = ? OR project_id = '')")
		args = append(args, contract.NormalizeProjectID(p))
	}
	if a := strings.TrimSpace(action); a != "" {
		conds = append(conds, "action = ?")
		args = append(args, a)
	}
	whereClause := ""
	if len(conds) > 0 {
		whereClause = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := `SELECT id, project_id, actor, action, resource_type, resource_id, summary, client_ip, created_at FROM audit_logs` +
		whereClause + ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	queryArgs := append(append([]any{}, args...), limit, offset)

	rows, err := r.db.QueryContext(ctx, q, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var list []contract.AuditLog
	for rows.Next() {
		var (
			e          contract.AuditLog
			createdStr string
		)
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.Actor, &e.Action, &e.ResourceType, &e.ResourceID, &e.Summary, &e.ClientIP, &createdStr); err != nil {
			return nil, 0, err
		}
		e.CreatedAt, _ = parseTime(createdStr)
		list = append(list, e)
	}
	return list, total, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// --- UserRepository ---

type userRepo struct {
	db *sql.DB
}

func (r *userRepo) Create(ctx context.Context, u contract.User) error {
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))
	if u.Username == "" {
		return fmt.Errorf("username is required")
	}
	if !u.Role.IsValid() {
		u.Role = contract.RoleViewer
	}
	if len(u.ProjectIDs) == 0 {
		u.ProjectIDs = []string{"*"}
	}
	if len(u.ReportScopes) == 0 {
		u.ReportScopes = []string{"*"}
	}
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	if u.UpdatedAt.IsZero() {
		u.UpdatedAt = now
	}
	projJSON, err := marshalJSON(u.ProjectIDs, `["*"]`)
	if err != nil {
		return err
	}
	reportJSON, err := marshalJSON(u.ReportScopes, `["*"]`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, role, project_ids_json, report_scopes_json, password_hash, disabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, strings.TrimSpace(u.DisplayName), string(u.Role), projJSON, reportJSON,
		u.PasswordHash, boolToInt(u.Disabled), formatTime(u.CreatedAt), formatTime(u.UpdatedAt),
	)
	return mapSQLiteErr(err)
}

func (r *userRepo) Update(ctx context.Context, u contract.User) error {
	if !u.Role.IsValid() {
		return fmt.Errorf("invalid role %q", u.Role)
	}
	if len(u.ProjectIDs) == 0 {
		u.ProjectIDs = []string{"*"}
	}
	if len(u.ReportScopes) == 0 {
		u.ReportScopes = []string{"*"}
	}
	u.UpdatedAt = time.Now().UTC()
	projJSON, err := marshalJSON(u.ProjectIDs, `["*"]`)
	if err != nil {
		return err
	}
	reportJSON, err := marshalJSON(u.ReportScopes, `["*"]`)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE users
		SET display_name = ?, role = ?, project_ids_json = ?, report_scopes_json = ?, password_hash = ?, disabled = ?, updated_at = ?
		WHERE id = ?`,
		strings.TrimSpace(u.DisplayName), string(u.Role), projJSON, reportJSON, u.PasswordHash,
		boolToInt(u.Disabled), formatTime(u.UpdatedAt), u.ID,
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

func (r *userRepo) GetByID(ctx context.Context, id string) (contract.User, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, username, display_name, role, project_ids_json, report_scopes_json, password_hash, disabled, created_at, updated_at
		FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (r *userRepo) GetByUsername(ctx context.Context, username string) (contract.User, error) {
	u := strings.ToLower(strings.TrimSpace(username))
	row := r.db.QueryRowContext(ctx, `
		SELECT id, username, display_name, role, project_ids_json, report_scopes_json, password_hash, disabled, created_at, updated_at
		FROM users WHERE username = ?`, u)
	return scanUser(row)
}

func (r *userRepo) List(ctx context.Context) ([]contract.User, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, username, display_name, role, project_ids_json, report_scopes_json, password_hash, disabled, created_at, updated_at
		FROM users ORDER BY CASE WHEN role = 'admin' THEN 0 WHEN role = 'editor' THEN 1 ELSE 2 END, username ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []contract.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

func (r *userRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

func scanUser(s rowScanner) (contract.User, error) {
	var (
		u          contract.User
		role       string
		projJSON   string
		reportJSON string
		disabled   int
		createdStr string
		updatedStr string
	)
	if err := s.Scan(
		&u.ID, &u.Username, &u.DisplayName, &role, &projJSON, &reportJSON, &u.PasswordHash, &disabled, &createdStr, &updatedStr,
	); err != nil {
		return contract.User{}, mapSQLiteErr(err)
	}
	u.Role = contract.UserRole(role)
	u.Disabled = disabled != 0
	_ = json.Unmarshal([]byte(projJSON), &u.ProjectIDs)
	if len(u.ProjectIDs) == 0 {
		u.ProjectIDs = []string{"*"}
	}
	_ = json.Unmarshal([]byte(reportJSON), &u.ReportScopes)
	if len(u.ReportScopes) == 0 {
		u.ReportScopes = []string{"*"}
	}
	u.CreatedAt, _ = parseTime(createdStr)
	u.UpdatedAt, _ = parseTime(updatedStr)
	return u, nil
}
