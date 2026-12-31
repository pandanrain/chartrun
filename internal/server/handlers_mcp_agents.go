package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/mcp"
)

func (s *Server) resolveLocalMCPTarget() (home, bin, absWS, absDB string, args []string, err error) {
	home, err = os.UserHomeDir()
	if err != nil {
		return "", "", "", "", nil, err
	}
	bin = mcp.ResolveSelfBinary()
	absWS = s.workspaceDir
	if absWS != "" {
		if a, aErr := filepath.Abs(absWS); aErr == nil {
			absWS = a
		}
	}
	absDB = s.dbPath
	if absDB != "" {
		if a, aErr := filepath.Abs(absDB); aErr == nil {
			absDB = a
		}
	}
	args = []string{"mcp", "--workspace", absWS, "--db", absDB}
	return home, bin, absWS, absDB, args, nil
}

func (s *Server) handleListMCPAgents(w http.ResponseWriter, _ *http.Request) {
	home, bin, absWS, absDB, args, err := s.resolveLocalMCPTarget()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"error":     err.Error(),
			"items":     []mcp.AgentStatus{},
		})
		return
	}
	items := mcp.InspectAgents(home, bin, args)
	writeJSON(w, http.StatusOK, map[string]any{
		"available":     true,
		"binary_path":   bin,
		"workspace_dir": absWS,
		"db_path":       absDB,
		"items":         items,
	})
}

func (s *Server) handleInstallMCPAgent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	home, bin, absWS, absDB, args, err := s.resolveLocalMCPTarget()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "resolve home dir failed: "+err.Error())
		return
	}
	target := strings.ToLower(strings.TrimSpace(body.ID))
	if target == "" {
		writeErr(w, http.StatusBadRequest, "id is required")
		return
	}
	var updated []string
	var errs []string
	if target == "all" {
		for _, spec := range mcp.AgentSpecs(home) {
			st := spec.Inspect(bin, args)
			if !st.Detected && st.Status != "outdated" && st.Status != "installed" {
				continue
			}
			if st.Status == "installed" {
				continue
			}
			if iErr := spec.Install(bin, args); iErr != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", spec.DisplayName, iErr))
			} else {
				updated = append(updated, spec.DisplayName)
			}
		}
	} else {
		spec, ok := mcp.FindAgentSpec(home, target)
		if !ok {
			writeErr(w, http.StatusNotFound, "unknown mcp agent: "+target)
			return
		}
		if iErr := spec.Install(bin, args); iErr != nil {
			writeErr(w, http.StatusInternalServerError, iErr.Error())
			return
		}
		updated = append(updated, spec.DisplayName)
	}
	items := mcp.InspectAgents(home, bin, args)
	writeJSON(w, http.StatusOK, map[string]any{
		"available":     true,
		"binary_path":   bin,
		"workspace_dir": absWS,
		"db_path":       absDB,
		"updated":       updated,
		"errors":        errs,
		"items":         items,
	})
}

func (s *Server) handleUninstallMCPAgent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	home, bin, absWS, absDB, args, err := s.resolveLocalMCPTarget()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "resolve home dir failed: "+err.Error())
		return
	}
	spec, ok := mcp.FindAgentSpec(home, body.ID)
	if !ok {
		writeErr(w, http.StatusNotFound, "unknown mcp agent: "+body.ID)
		return
	}
	removed, uErr := spec.Uninstall()
	if uErr != nil {
		writeErr(w, http.StatusInternalServerError, uErr.Error())
		return
	}
	items := mcp.InspectAgents(home, bin, args)
	writeJSON(w, http.StatusOK, map[string]any{
		"available":     true,
		"binary_path":   bin,
		"workspace_dir": absWS,
		"db_path":       absDB,
		"removed":       removed,
		"items":         items,
	})
}

func (s *Server) handleGetDataSourceSecrets(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	id := chi.URLParam(r, "id")
	if s.store == nil {
		writeErr(w, http.StatusInternalServerError, "store not configured")
		return
	}
	ds, err := s.store.DataSources().GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "datasource not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if contract.NormalizeProjectID(ds.ProjectID) != proj {
		writeErr(w, http.StatusNotFound, "datasource not found in project "+proj)
		return
	}
	secrets := map[string]string{}
	if ds.EncryptedSecrets != "" && s.cipher != nil {
		dec, dErr := s.cipher.DecryptMap(ds.EncryptedSecrets)
		if dErr != nil {
			writeErr(w, http.StatusInternalServerError, "decrypt secrets failed: "+dErr.Error())
			return
		}
		secrets = dec
	}
	s.recordAudit(r, proj, "datasource.reveal_secret", "datasource", ds.Name, "Viewed plaintext credentials for datasource "+ds.Name)
	writeJSON(w, http.StatusOK, map[string]any{"secrets": secrets})
}

func (s *Server) handleProbeDataSourceDatabases(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	var body struct {
		ID      string              `json:"id"`
		Name    string              `json:"name"`
		Type    contract.SourceType `json:"type"`
		Config  map[string]any      `json:"config"`
		Secrets map[string]string   `json:"secrets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	secrets := map[string]string{}
	for k, v := range body.Secrets {
		if strings.TrimSpace(v) != "" {
			secrets[k] = v
		}
	}
	if strings.TrimSpace(body.ID) != "" && s.store != nil && s.cipher != nil {
		if existing, err := s.store.DataSources().GetByID(r.Context(), strings.TrimSpace(body.ID)); err == nil &&
			contract.NormalizeProjectID(existing.ProjectID) == proj &&
			existing.EncryptedSecrets != "" {
			if dec, dErr := s.cipher.DecryptMap(existing.EncryptedSecrets); dErr == nil {
				for k, v := range dec {
					if _, overridden := secrets[k]; !overridden {
						secrets[k] = v
					}
				}
			}
		}
	}

	var probeSQL string
	var skipSet map[string]bool
	switch body.Type {
	case contract.SourceMySQL:
		probeSQL = "SELECT schema_name AS db_name FROM information_schema.schemata ORDER BY schema_name"
		skipSet = map[string]bool{"information_schema": true, "mysql": true, "performance_schema": true, "sys": true}
	case contract.SourcePostgres:
		probeSQL = "SELECT datname AS db_name FROM pg_database WHERE datistemplate = false ORDER BY datname"
		skipSet = map[string]bool{}
	case contract.SourceClickHouse:
		probeSQL = "SELECT name AS db_name FROM system.databases ORDER BY name"
		skipSet = map[string]bool{"information_schema": true, "INFORMATION_SCHEMA": true, "system": true}
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "database discovery is only supported for MySQL, PostgreSQL, and ClickHouse"})
		return
	}

	if s.registry == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "extractor registry not configured"})
		return
	}
	ext, err := s.registry.Get(body.Type)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ds := contract.DataSource{
		ProjectID: proj,
		Name:      strings.TrimSpace(body.Name),
		Type:      body.Type,
		Config:    body.Config,
		Enabled:   true,
	}
	if ds.Name == "" {
		ds.Name = "probe_databases"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	stream, err := ext.Extract(ctx, contract.ExtractRequest{
		DataSource:       ds,
		DecryptedSecrets: secrets,
		SandboxMode:      true,
		MaxRows:          500,
		Spec: contract.ExtractSpec{
			Name:      "probe_databases",
			SourceRef: ds.Name,
			SQL:       probeSQL,
		},
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	defer stream.Close()

	dbs := make([]string, 0)
	for stream.Next() {
		rec := stream.Record()
		if len(rec) == 0 || rec[0] == nil {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(rec[0]))
		if name == "" || skipSet[name] {
			continue
		}
		dbs = append(dbs, name)
	}
	if err := stream.Err(); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	sort.Strings(dbs)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "databases": dbs})
}
