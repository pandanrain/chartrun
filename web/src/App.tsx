import { useEffect, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Columns2,
  Database,
  Download,
  ExternalLink,
  Eye,
  FileImage,
  FileText,
  Grid2x2,
  History,
  KeyRound,
  LayoutDashboard,
  Play,
  RotateCcw,
  Shield,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { ChartCanvas, ChartSpec } from './components/ChartCanvas';

type NavTab = 'reports' | 'monitoring' | 'datasources';
type ReportViewMode = 'pipeline' | 'grid';

interface PipelineSummary {
  id: string;
  name: string;
  description: string;
}

interface PipelineVersion {
  id: string;
  pipeline_id: string;
  version: number;
  status: string;
  checksum: string;
  created_by: string;
  created_at: string;
}

interface AssertionResult {
  name: string;
  type: string;
  severity: string;
  passed: boolean;
  message?: string;
}

interface PreviewPayload {
  result: {
    pipeline_name: string;
    columns: string[];
    row_count: number;
    preview_rows: Record<string, unknown>[];
    assertions?: AssertionResult[];
    has_warnings: boolean;
    duration: number;
  };
  chart?: ChartSpec | null;
  from_snapshot?: boolean;
}

interface ReportPanelSpec {
  pipeline_id: string;
  title?: string;
  col_span?: number;
}

interface ReportSpecItem {
  name: string;
  title: string;
  schedule: string;
  enabled: boolean;
  panels: ReportPanelSpec[];
}

interface ReportPreviewPayload {
  report: ReportSpecItem;
  panels: {
    panel: ReportPanelSpec;
    result?: PreviewPayload['result'];
    chart?: ChartSpec | null;
    from_snapshot?: boolean;
    error?: string;
  }[];
}

interface RunRecord {
  id: string;
  pipeline_id: string;
  version: number;
  trigger: string;
  status: string;
  row_count: number;
  duration_ms: number;
  error_message?: string;
  started_at: string;
}

interface DataSourceItem {
  id: string;
  name: string;
  type: string;
  max_concurrency: number;
  qps_limit: number;
  secret_keys?: string[];
  enabled: boolean;
}

interface MCPTokenItem {
  id: string;
  name: string;
  scope: string;
  expires_at: string;
  revoked_at?: string;
}

interface PIIRuleConfig {
  mode: 'mask' | 'hash';
  column_hints: string[];
}

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  if (!res.ok) {
    const errBody = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(errBody.error || `HTTP ${res.status}`);
  }
  if (res.status === 204) return undefined as T;
  return res.json();
}

// Module 4: Frameless pure chart canvas shared by `chartrun preview` and Headless Chromium PNG/PDF push.
function RenderFrame() {
  const params = new URLSearchParams(window.location.search);
  const pipelineId = params.get('pipeline') || 'daily_channel_roi';
  const [data, setData] = useState<PreviewPayload | null>(null);
  const [err, setErr] = useState('');

  useEffect(() => {
    api<PreviewPayload>(`/api/v1/pipelines/${encodeURIComponent(pipelineId)}/preview`)
      .then(setData)
      .catch((e) => setErr(e.message));
  }, [pipelineId]);

  if (err) {
    return <div className="p-6 text-sm text-rose-600">Render error: {err}</div>;
  }
  if (!data) {
    return <div className="p-6 text-sm text-slate-400">Rendering {pipelineId}...</div>;
  }

  return (
    <div className="min-h-screen bg-white p-6">
      <div className="mb-3 flex items-baseline justify-between">
        <h1 className="text-lg font-semibold text-slate-900">
          {data.chart?.title || data.result.pipeline_name}
        </h1>
        <span className="text-xs text-slate-400">{data.result.row_count} rows · 0 tokens</span>
      </div>
      <ChartCanvas
        rows={data.result.preview_rows || []}
        columns={data.result.columns || []}
        chart={data.chart}
        height={460}
      />
    </div>
  );
}

export function App() {
  if (window.location.pathname === '/_internal/render-frame') {
    return <RenderFrame />;
  }

  const [tab, setTab] = useState<NavTab>('reports');
  const [viewMode, setViewMode] = useState<ReportViewMode>('pipeline');
  const [edition, setEdition] = useState<string>('community');
  const [pipelines, setPipelines] = useState<PipelineSummary[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [preview, setPreview] = useState<PreviewPayload | null>(null);
  const [versions, setVersions] = useState<PipelineVersion[]>([]);
  const [runs, setRuns] = useState<RunRecord[]>([]);
  const [datasources, setDatasources] = useState<DataSourceItem[]>([]);
  const [tokens, setTokens] = useState<MCPTokenItem[]>([]);
  const [showTable, setShowTable] = useState(false);
  const [busy, setBusy] = useState(false);
  const [banner, setBanner] = useState<string>('');
  const [newRawToken, setNewRawToken] = useState<string>('');

  // Multi-chart Reports Grid state
  const [reports, setReports] = useState<ReportSpecItem[]>([]);
  const [selectedReport, setSelectedReport] = useState<string>('');
  const [reportPreview, setReportPreview] = useState<ReportPreviewPayload | null>(null);
  const [reportScheduleDraft, setReportScheduleDraft] = useState<string>('');

  // Parameter, snapshot & schedule micro-controls
  const [startDate, setStartDate] = useState<string>('');
  const [endDate, setEndDate] = useState<string>('');
  const [selectedRunId, setSelectedRunId] = useState<string>('');
  const [previewVersion, setPreviewVersion] = useState<number | null>(null);
  const [pipeSchedule, setPipeSchedule] = useState<string>('');
  const [pipeEnabled, setPipeEnabled] = useState<boolean>(true);

  // Draft vs Active side-by-side comparison state
  const [compareVersion, setCompareVersion] = useState<number | null>(null);
  const [compareDraftPreview, setCompareDraftPreview] = useState<PreviewPayload | null>(null);
  const [compareActivePreview, setCompareActivePreview] = useState<PreviewPayload | null>(null);

  // PII Redaction Rules state
  const [piiConfig, setPiiConfig] = useState<PIIRuleConfig>({ mode: 'mask', column_hints: [] });
  const [newPiiHint, setNewPiiHint] = useState<string>('');

  // Datasource creation form state
  const [dsName, setDsName] = useState('');
  const [dsType, setDsType] = useState('sqlite');
  const [dsDSN, setDsDSN] = useState('');
  const [dsSecret, setDsSecret] = useState('');
  const [dsMaxConc, setDsMaxConc] = useState(4);
  const [dsQPS, setDsQPS] = useState(10);

  const loadInitial = async () => {
    try {
      const [lic, pipes, dsRes, tokRes, repRes, piiRes] = await Promise.all([
        api<{ edition: string }>('/api/v1/license'),
        api<{ items: PipelineSummary[] }>('/api/v1/pipelines'),
        api<{ items: DataSourceItem[] }>('/api/v1/datasources'),
        api<{ items: MCPTokenItem[] }>('/api/v1/tokens'),
        api<{ items: ReportSpecItem[] }>('/api/v1/reports').catch(() => ({ items: [] })),
        api<PIIRuleConfig>('/api/v1/security/pii').catch(() => ({ mode: 'mask' as const, column_hints: [] })),
      ]);
      setEdition(lic.edition);
      setPipelines(pipes.items || []);
      setDatasources(dsRes.items || []);
      setTokens(tokRes.items || []);
      setReports(repRes.items || []);
      setPiiConfig(piiRes);
      if (pipes.items?.length && !selectedId) {
        setSelectedId(pipes.items[0].id);
      }
      if (repRes.items?.length && !selectedReport) {
        setSelectedReport(repRes.items[0].name);
      }
    } catch (e) {
      setBanner((e as Error).message);
    }
  };

  useEffect(() => {
    loadInitial();
  }, []);

  const buildPreviewURL = (
    pid: string,
    opts?: { runId?: string; version?: number | null; start?: string; end?: string; rerun?: boolean; format?: string },
  ) => {
    const qs = new URLSearchParams();
    if (opts?.format) qs.set('format', opts.format);
    if (opts?.runId) qs.set('run_id', opts.runId);
    if (opts?.version && opts.version > 0) qs.set('version', String(opts.version));
    if (opts?.start) qs.set('start_date', opts.start);
    if (opts?.end) qs.set('end_date', opts.end);
    if (opts?.rerun) qs.set('rerun', 'true');
    const q = qs.toString();
    return `/api/v1/pipelines/${encodeURIComponent(pid)}/preview${q ? `?${q}` : ''}`;
  };

  const loadPipelineDetails = async (
    pid: string,
    opts?: { runId?: string; version?: number | null; start?: string; end?: string; rerun?: boolean },
  ) => {
    if (!pid) return;
    setBusy(true);
    setBanner('');
    try {
      const [prev, vers, runRes] = await Promise.all([
        api<PreviewPayload>(buildPreviewURL(pid, opts)),
        api<{ items: PipelineVersion[] }>(`/api/v1/pipelines/${encodeURIComponent(pid)}/versions`),
        api<{ items: RunRecord[] }>(`/api/v1/pipelines/${encodeURIComponent(pid)}/runs`),
      ]);
      setPreview(prev);
      setVersions(vers.items || []);
      setRuns(runRes.items || []);
    } catch (e) {
      setBanner((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const loadReportGrid = async (reportName: string) => {
    if (!reportName) return;
    setBusy(true);
    setBanner('');
    try {
      const res = await api<ReportPreviewPayload>(`/api/v1/reports/${encodeURIComponent(reportName)}/preview`);
      setReportPreview(res);
      setReportScheduleDraft(res.report.schedule || '');
    } catch (e) {
      setBanner((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (selectedId) {
      setSelectedRunId('');
      setPreviewVersion(null);
      setCompareVersion(null);
      setStartDate('');
      setEndDate('');
      loadPipelineDetails(selectedId);
    }
  }, [selectedId]);

  useEffect(() => {
    if (viewMode === 'grid' && selectedReport) {
      loadReportGrid(selectedReport);
    }
  }, [viewMode, selectedReport]);

  const handleRunNow = async () => {
    if (!selectedId) return;
    setBusy(true);
    try {
      const params: Record<string, string> = {};
      if (startDate) params.start_date = startDate;
      if (endDate) params.end_date = endDate;
      await api(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/run`, {
        method: 'POST',
        body: JSON.stringify({ params, version: previewVersion || undefined }),
      });
      setSelectedRunId('');
      await loadPipelineDetails(selectedId, { version: previewVersion });
      setBanner(`Pipeline "${selectedId}" executed deterministically (0 tokens).`);
    } catch (e) {
      setBanner((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleSavePipelineSchedule = async () => {
    if (!selectedId) return;
    try {
      await api(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/schedule`, {
        method: 'PATCH',
        body: JSON.stringify({ enabled: pipeEnabled, schedule: pipeSchedule }),
      });
      setBanner(`Updated schedule for "${selectedId}" (${pipeEnabled ? 'enabled' : 'paused'}).`);
    } catch (e) {
      setBanner((e as Error).message);
    }
  };

  const handleToggleReport = async (enabled: boolean) => {
    if (!selectedReport) return;
    try {
      await api(`/api/v1/reports/${encodeURIComponent(selectedReport)}/config`, {
        method: 'PATCH',
        body: JSON.stringify({ enabled, schedule: reportScheduleDraft }),
      });
      await loadInitial();
      await loadReportGrid(selectedReport);
      setBanner(`Report "${selectedReport}" saved (${enabled ? 'enabled' : 'paused'}).`);
    } catch (e) {
      setBanner((e as Error).message);
    }
  };

  const handleApplyParams = async () => {
    if (!selectedId) return;
    setSelectedRunId('');
    await loadPipelineDetails(selectedId, {
      version: previewVersion,
      start: startDate,
      end: endDate,
      rerun: true,
    });
  };

  const handleSelectSnapshot = async (runId: string) => {
    setSelectedRunId(runId);
    setPreviewVersion(null);
    await loadPipelineDetails(selectedId, { runId: runId || undefined });
  };

  const handlePreviewVersion = async (ver: number) => {
    setPreviewVersion(ver);
    setSelectedRunId('');
    await loadPipelineDetails(selectedId, { version: ver, start: startDate, end: endDate });
  };

  const handleCompareVersion = async (ver: number) => {
    if (!selectedId) return;
    setBusy(true);
    try {
      const [activeRes, draftRes] = await Promise.all([
        api<PreviewPayload>(buildPreviewURL(selectedId, { rerun: true })),
        api<PreviewPayload>(buildPreviewURL(selectedId, { version: ver, rerun: true })),
      ]);
      setCompareActivePreview(activeRes);
      setCompareDraftPreview(draftRes);
      setCompareVersion(ver);
    } catch (e) {
      setBanner((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleActivateVersion = async (ver: number) => {
    if (!selectedId) return;
    await api(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/versions/${ver}/activate`, {
      method: 'POST',
    });
    setPreviewVersion(null);
    setCompareVersion(null);
    await loadPipelineDetails(selectedId);
    setBanner(`Activated version v${ver} for "${selectedId}".`);
  };

  const handleCreateDataSource = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!dsName.trim()) return;
    const config: Record<string, unknown> =
      dsType === 'sqlite' ? { path: dsDSN } : dsType === 'http' ? { base_url: dsDSN } : { dsn: dsDSN };
    const secrets = dsSecret.trim() ? { token: dsSecret.trim() } : {};
    await api('/api/v1/datasources', {
      method: 'POST',
      body: JSON.stringify({
        name: dsName.trim(),
        type: dsType,
        config,
        secrets,
        max_concurrency: dsMaxConc,
        qps_limit: dsQPS,
      }),
    });
    setDsName('');
    setDsDSN('');
    setDsSecret('');
    await loadInitial();
    setBanner('Datasource saved with AES-256-GCM encrypted credentials.');
  };

  const handleDeleteDataSource = async (id: string) => {
    await api(`/api/v1/datasources/${encodeURIComponent(id)}`, { method: 'DELETE' });
    await loadInitial();
  };

  const handleIssueToken = async () => {
    const res = await api<{ raw_token: string }>('/api/v1/tokens', {
      method: 'POST',
      body: JSON.stringify({ name: 'coding-agent-mcp', ttl_hours: 168 }),
    });
    setNewRawToken(res.raw_token);
    await loadInitial();
  };

  const handleRevokeToken = async (id: string) => {
    await api(`/api/v1/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' });
    await loadInitial();
  };

  const handleSavePIIRules = async (updated: PIIRuleConfig) => {
    try {
      const saved = await api<PIIRuleConfig>('/api/v1/security/pii', {
        method: 'PUT',
        body: JSON.stringify(updated),
      });
      setPiiConfig(saved);
      setBanner('PII redaction rules updated and persisted.');
    } catch (e) {
      setBanner((e as Error).message);
    }
  };

  const succeededRuns = runs.filter((r) => r.status === 'succeeded');

  return (
    <div className="flex min-h-screen">
      {/* Minimal Sidebar */}
      <aside className="flex w-60 flex-col border-r border-slate-200 bg-white p-4">
        <div className="mb-6 flex items-center justify-between px-2">
          <span className="text-lg font-bold tracking-tight text-slate-900">Chartrun</span>
          <span className="rounded bg-slate-100 px-2 py-0.5 text-[11px] font-medium uppercase text-slate-600">
            {edition}
          </span>
        </div>

        <nav className="space-y-1 text-sm">
          <button
            onClick={() => setTab('reports')}
            className={`flex w-full items-center gap-2.5 rounded-lg px-3 py-2 font-medium ${
              tab === 'reports' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'
            }`}
          >
            <LayoutDashboard className="h-4 w-4" />
            Reports & Preview
          </button>
          <button
            onClick={() => setTab('monitoring')}
            className={`flex w-full items-center gap-2.5 rounded-lg px-3 py-2 font-medium ${
              tab === 'monitoring' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'
            }`}
          >
            <Activity className="h-4 w-4" />
            Runs & Alerts
          </button>
          <button
            onClick={() => setTab('datasources')}
            className={`flex w-full items-center gap-2.5 rounded-lg px-3 py-2 font-medium ${
              tab === 'datasources' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'
            }`}
          >
            <Database className="h-4 w-4" />
            Datasources & Security
          </button>
        </nav>

        <div className="mt-auto rounded-lg bg-slate-50 p-3 text-xs text-slate-500">
          Read-only console. Author pipelines via Coding Agent + <code className="font-mono">chartrun deploy</code>.
        </div>
      </aside>

      {/* Main Content */}
      <main className="flex-1 p-8">
        {banner && (
          <div className="mb-5 flex items-center justify-between rounded-lg border border-blue-200 bg-blue-50 px-4 py-2.5 text-sm text-blue-800">
            <span>{banner}</span>
            <button onClick={() => setBanner('')} className="text-xs underline">
              Dismiss
            </button>
          </div>
        )}

        {tab === 'reports' && (
          <div className="space-y-6">
            {/* Mode Switcher: Single Pipeline vs 12-Col Multi-Chart Report Grid */}
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="inline-flex rounded-lg border border-slate-200 bg-white p-0.5 text-xs">
                <button
                  onClick={() => setViewMode('pipeline')}
                  className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium ${
                    viewMode === 'pipeline' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-50'
                  }`}
                >
                  <LayoutDashboard className="h-3.5 w-3.5" />
                  Pipelines
                </button>
                <button
                  onClick={() => setViewMode('grid')}
                  className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium ${
                    viewMode === 'grid' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-50'
                  }`}
                >
                  <Grid2x2 className="h-3.5 w-3.5" />
                  Multi-Chart Reports ({reports.length})
                </button>
              </div>
            </div>

            {viewMode === 'grid' ? (
              <div className="space-y-5">
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white p-4 text-xs">
                  <div className="flex flex-wrap items-center gap-3">
                    <select
                      value={selectedReport}
                      onChange={(e) => setSelectedReport(e.target.value)}
                      className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm font-medium"
                    >
                      {reports.map((r) => (
                        <option key={r.name} value={r.name}>
                          {r.title || r.name}
                        </option>
                      ))}
                    </select>
                    <input
                      value={reportScheduleDraft}
                      onChange={(e) => setReportScheduleDraft(e.target.value)}
                      placeholder="Cron (e.g. 0 9 * * *)"
                      className="w-40 rounded-lg border border-slate-300 px-2.5 py-1.5 font-mono"
                    />
                    <button
                      onClick={() => handleToggleReport(reportPreview?.report.enabled ?? true)}
                      className="rounded-lg bg-slate-900 px-3 py-1.5 font-medium text-white hover:bg-slate-800"
                    >
                      Save Cron
                    </button>
                    {reportPreview && (
                      <button
                        onClick={() => handleToggleReport(!reportPreview.report.enabled)}
                        className={`rounded-lg px-3 py-1.5 font-medium ${
                          reportPreview.report.enabled
                            ? 'bg-emerald-50 text-emerald-700 hover:bg-emerald-100'
                            : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
                        }`}
                      >
                        {reportPreview.report.enabled ? 'Enabled (Click to Pause)' : 'Paused (Click to Enable)'}
                      </button>
                    )}
                  </div>
                </div>

                {reportPreview ? (
                  <div className="grid grid-cols-12 gap-5">
                    {reportPreview.panels.map((p, idx) => {
                      const span = Math.min(12, Math.max(4, p.panel.col_span || 6));
                      const colClass =
                        span >= 12 ? 'col-span-12' : span >= 8 ? 'col-span-12 lg:col-span-8' : 'col-span-12 lg:col-span-6';
                      return (
                        <section
                          key={`${p.panel.pipeline_id}-${idx}`}
                          className={`${colClass} rounded-xl border border-slate-200 bg-white p-5 shadow-xs`}
                        >
                          <div className="mb-3 flex items-center justify-between">
                            <h3 className="text-sm font-semibold text-slate-900">
                              {p.panel.title || p.chart?.title || p.panel.pipeline_id}
                            </h3>
                            <span className="text-[11px] text-slate-400">
                              {p.from_snapshot ? 'Snapshot' : 'Live'}
                            </span>
                          </div>
                          {p.error ? (
                            <div className="rounded bg-rose-50 p-3 text-xs text-rose-600">{p.error}</div>
                          ) : (
                            <ChartCanvas
                              rows={p.result?.preview_rows || []}
                              columns={p.result?.columns || []}
                              chart={p.chart}
                              height={280}
                            />
                          )}
                        </section>
                      );
                    })}
                  </div>
                ) : (
                  <div className="rounded-xl border border-dashed border-slate-200 bg-white p-10 text-center text-sm text-slate-400">
                    No multi-chart reports found in <code className="font-mono">reports/*.yaml</code>.
                  </div>
                )}
              </div>
            ) : (
              <>
                {/* Primary Pipeline Toolbar */}
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-3">
                    <select
                      value={selectedId}
                      onChange={(e) => setSelectedId(e.target.value)}
                      className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm font-medium"
                    >
                      {pipelines.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name}
                        </option>
                      ))}
                    </select>
                    <button
                      onClick={handleRunNow}
                      disabled={busy || !selectedId}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-50"
                    >
                      <Play className="h-3.5 w-3.5" />
                      Run Now
                    </button>
                  </div>

                  {selectedId && (
                    <div className="flex flex-wrap items-center gap-2">
                      <a
                        href={buildPreviewURL(selectedId, {
                          runId: selectedRunId || undefined,
                          version: previewVersion,
                          start: startDate,
                          end: endDate,
                          format: 'csv',
                        })}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        <Download className="h-3.5 w-3.5" />
                        CSV
                      </a>
                      <a
                        href={`/api/v1/pipelines/${encodeURIComponent(selectedId)}/render?format=png`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        <FileImage className="h-3.5 w-3.5" />
                        Push PNG
                      </a>
                      <a
                        href={`/api/v1/pipelines/${encodeURIComponent(selectedId)}/render?format=pdf`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        <FileText className="h-3.5 w-3.5" />
                        PDF
                      </a>
                      <a
                        href={`/_internal/render-frame?pipeline=${encodeURIComponent(selectedId)}`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        <ExternalLink className="h-3.5 w-3.5" />
                        Frame
                      </a>
                    </div>
                  )}
                </div>

                {/* Parameter, Snapshot & Schedule Bar */}
                {selectedId && (
                  <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white px-4 py-3 text-xs">
                    <div className="flex items-center gap-1.5">
                      <label className="text-slate-500">Start</label>
                      <input
                        type="date"
                        value={startDate}
                        onChange={(e) => setStartDate(e.target.value)}
                        className="rounded-md border border-slate-300 px-2 py-1 text-slate-700"
                      />
                    </div>
                    <div className="flex items-center gap-1.5">
                      <label className="text-slate-500">End</label>
                      <input
                        type="date"
                        value={endDate}
                        onChange={(e) => setEndDate(e.target.value)}
                        className="rounded-md border border-slate-300 px-2 py-1 text-slate-700"
                      />
                    </div>
                    <button
                      onClick={handleApplyParams}
                      disabled={busy}
                      className="rounded-md bg-slate-100 px-3 py-1.5 font-medium text-slate-700 hover:bg-slate-200 disabled:opacity-50"
                    >
                      Apply & Rerun
                    </button>

                    <div className="flex items-center gap-1.5 border-l border-slate-200 pl-3">
                      <input
                        value={pipeSchedule}
                        onChange={(e) => setPipeSchedule(e.target.value)}
                        placeholder="Cron (0 9 * * *)"
                        className="w-32 rounded-md border border-slate-300 px-2 py-1 font-mono"
                      />
                      <label className="inline-flex items-center gap-1 text-slate-600">
                        <input
                          type="checkbox"
                          checked={pipeEnabled}
                          onChange={(e) => setPipeEnabled(e.target.checked)}
                        />
                        On
                      </label>
                      <button
                        onClick={handleSavePipelineSchedule}
                        className="rounded-md bg-slate-100 px-2.5 py-1 font-medium text-slate-700 hover:bg-slate-200"
                      >
                        Save Cron
                      </button>
                    </div>

                    <div className="ml-auto flex items-center gap-2">
                      <History className="h-3.5 w-3.5 text-slate-400" />
                      <select
                        value={selectedRunId}
                        onChange={(e) => handleSelectSnapshot(e.target.value)}
                        className="rounded-md border border-slate-300 bg-white px-2.5 py-1 text-slate-700"
                      >
                        <option value="">Latest Snapshot / Live</option>
                        {succeededRuns.map((r) => (
                          <option key={r.id} value={r.id}>
                            {r.started_at.slice(0, 16).replace('T', ' ')} · {r.trigger} ({r.row_count} rows)
                          </option>
                        ))}
                      </select>
                    </div>
                  </div>
                )}

                {/* Draft vs Active Side-by-Side Comparison Panel */}
                {compareVersion && compareActivePreview && compareDraftPreview && (
                  <section className="rounded-xl border border-amber-200 bg-amber-50/40 p-5">
                    <div className="mb-4 flex items-center justify-between">
                      <div className="flex items-center gap-2">
                        <Columns2 className="h-4 w-4 text-amber-700" />
                        <h3 className="text-sm font-semibold text-slate-900">
                          Side-by-Side Comparison: Active vs v{compareVersion}
                        </h3>
                      </div>
                      <div className="flex items-center gap-2 text-xs">
                        <button
                          onClick={() => handleActivateVersion(compareVersion)}
                          className="rounded-lg bg-slate-900 px-3 py-1.5 font-medium text-white hover:bg-slate-800"
                        >
                          Approve & Activate v{compareVersion}
                        </button>
                        <button
                          onClick={() => setCompareVersion(null)}
                          className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-slate-600"
                        >
                          Close
                        </button>
                      </div>
                    </div>
                    <div className="grid gap-4 lg:grid-cols-2">
                      <div className="rounded-lg border border-slate-200 bg-white p-4">
                        <div className="mb-2 text-xs font-semibold text-slate-600">
                          Current Active ({compareActivePreview.result.row_count} rows)
                        </div>
                        <ChartCanvas
                          rows={compareActivePreview.result.preview_rows || []}
                          columns={compareActivePreview.result.columns || []}
                          chart={compareActivePreview.chart}
                          height={240}
                        />
                      </div>
                      <div className="rounded-lg border border-amber-300 bg-white p-4">
                        <div className="mb-2 text-xs font-semibold text-amber-800">
                          Candidate v{compareVersion} ({compareDraftPreview.result.row_count} rows)
                        </div>
                        <ChartCanvas
                          rows={compareDraftPreview.result.preview_rows || []}
                          columns={compareDraftPreview.result.columns || []}
                          chart={compareDraftPreview.chart}
                          height={240}
                        />
                      </div>
                    </div>
                  </section>
                )}

                {/* Chart Card */}
                <section className="rounded-xl border border-slate-200 bg-white p-6 shadow-xs">
                  <div className="mb-4 flex items-center justify-between">
                    <div>
                      <div className="flex items-center gap-2">
                        <h2 className="text-base font-semibold text-slate-900">
                          {preview?.chart?.title || selectedId || 'Select a pipeline'}
                        </h2>
                        {preview && (
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-medium uppercase ${
                              preview.from_snapshot
                                ? 'bg-emerald-50 text-emerald-700'
                                : 'bg-blue-50 text-blue-700'
                            }`}
                          >
                            {preview.from_snapshot ? 'Snapshot' : 'Live'}
                          </span>
                        )}
                        {previewVersion && (
                          <span className="inline-flex items-center gap-1 rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-700">
                            Previewing v{previewVersion}
                            <button
                              onClick={() => {
                                setPreviewVersion(null);
                                loadPipelineDetails(selectedId);
                              }}
                              className="ml-1 underline"
                            >
                              Back to Active
                            </button>
                          </span>
                        )}
                      </div>
                      <p className="text-xs text-slate-500">
                        {preview ? `${preview.result.row_count} rows · deterministic DuckDB execution` : 'Loading...'}
                      </p>
                    </div>
                    <button
                      onClick={() => setShowTable((s) => !s)}
                      className="text-xs font-medium text-blue-600 hover:underline"
                    >
                      {showTable ? 'Hide Data Table' : 'Show Data Table'}
                    </button>
                  </div>

                  <ChartCanvas
                    rows={preview?.result.preview_rows || []}
                    columns={preview?.result.columns || []}
                    chart={preview?.chart}
                  />

                  {showTable && preview && (
                    <div className="mt-6 overflow-x-auto border-t border-slate-100 pt-4">
                      <table className="w-full text-left text-xs">
                        <thead className="bg-slate-50 text-slate-500">
                          <tr>
                            {preview.result.columns.map((c) => (
                              <th key={c} className="px-3 py-2 font-medium">
                                {c}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-100">
                          {preview.result.preview_rows.slice(0, 50).map((row, i) => (
                            <tr key={i}>
                              {preview.result.columns.map((c) => (
                                <td key={c} className="px-3 py-1.5 font-mono text-slate-700">
                                  {String(row[c] ?? '')}
                                </td>
                              ))}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </section>

                {/* Assertions & Immutable Versions */}
                <div className="grid gap-6 md:grid-cols-2">
                  <section className="rounded-xl border border-slate-200 bg-white p-5">
                    <h3 className="mb-3 text-sm font-semibold text-slate-900">Assertions</h3>
                    <div className="space-y-2 text-xs">
                      {(preview?.result.assertions || []).map((a) => (
                        <div
                          key={a.name}
                          className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2"
                        >
                          <span className="font-medium text-slate-700">{a.name}</span>
                          {a.passed ? (
                            <span className="inline-flex items-center gap-1 text-emerald-600">
                              <CheckCircle2 className="h-3.5 w-3.5" /> PASS
                            </span>
                          ) : (
                            <span className="inline-flex items-center gap-1 text-amber-600">
                              <AlertTriangle className="h-3.5 w-3.5" /> {a.message || 'FAILED'}
                            </span>
                          )}
                        </div>
                      ))}
                      {(!preview?.result.assertions || preview.result.assertions.length === 0) && (
                        <p className="text-slate-400">No assertions configured.</p>
                      )}
                    </div>
                  </section>

                  <section className="rounded-xl border border-slate-200 bg-white p-5">
                    <h3 className="mb-3 text-sm font-semibold text-slate-900">Deployed Versions & Rollback</h3>
                    <div className="space-y-2 text-xs">
                      {versions.map((v) => (
                        <div
                          key={v.id}
                          className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2"
                        >
                          <div>
                            <span className="font-mono font-semibold">v{v.version}</span>{' '}
                            <span className="rounded bg-slate-200 px-1.5 py-0.5 text-[10px] uppercase">
                              {v.status}
                            </span>
                            <span className="ml-2 text-slate-400">{v.checksum}</span>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <button
                              onClick={() => handlePreviewVersion(v.version)}
                              className="inline-flex items-center gap-1 rounded bg-white px-2 py-1 text-slate-600 shadow-2xs hover:bg-slate-100"
                            >
                              <Eye className="h-3 w-3" />
                              Preview
                            </button>
                            {v.status !== 'active' && (
                              <>
                                <button
                                  onClick={() => handleCompareVersion(v.version)}
                                  className="inline-flex items-center gap-1 rounded bg-white px-2 py-1 text-amber-700 shadow-2xs hover:bg-amber-50"
                                >
                                  <Columns2 className="h-3 w-3" />
                                  Diff
                                </button>
                                <button
                                  onClick={() => handleActivateVersion(v.version)}
                                  className="inline-flex items-center gap-1 rounded bg-white px-2 py-1 text-slate-700 shadow-2xs hover:bg-slate-100"
                                >
                                  <RotateCcw className="h-3 w-3" />
                                  {v.status === 'draft' ? 'Approve' : 'Rollback'}
                                </button>
                              </>
                            )}
                          </div>
                        </div>
                      ))}
                      {versions.length === 0 && (
                        <p className="text-slate-400">No deployed snapshots yet. Run `chartrun deploy`.</p>
                      )}
                    </div>
                  </section>
                </div>
              </>
            )}
          </div>
        )}

        {tab === 'monitoring' && (
          <section className="rounded-xl border border-slate-200 bg-white p-6">
            <h2 className="mb-4 text-base font-semibold text-slate-900">Execution History ({selectedId})</h2>
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-50 text-slate-500">
                <tr>
                  <th className="px-3 py-2">Trigger</th>
                  <th className="px-3 py-2">Status</th>
                  <th className="px-3 py-2">Rows</th>
                  <th className="px-3 py-2">Duration</th>
                  <th className="px-3 py-2">Started</th>
                  <th className="px-3 py-2">Error</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {runs.map((r) => (
                  <tr key={r.id}>
                    <td className="px-3 py-2 font-mono">{r.trigger}</td>
                    <td className="px-3 py-2">{r.status}</td>
                    <td className="px-3 py-2">{r.row_count}</td>
                    <td className="px-3 py-2">{r.duration_ms} ms</td>
                    <td className="px-3 py-2 text-slate-500">{r.started_at}</td>
                    <td className="px-3 py-2 text-rose-600">{r.error_message || '-'}</td>
                  </tr>
                ))}
                {runs.length === 0 && (
                  <tr>
                    <td colSpan={6} className="px-3 py-6 text-center text-slate-400">
                      No runs recorded yet.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </section>
        )}

        {tab === 'datasources' && (
          <div className="space-y-6">
            <div className="grid gap-6 lg:grid-cols-2">
              <section className="rounded-xl border border-slate-200 bg-white p-6">
                <div className="mb-4 flex items-center gap-2">
                  <ShieldCheck className="h-4 w-4 text-emerald-600" />
                  <h2 className="text-base font-semibold text-slate-900">Datasources (AES-256-GCM)</h2>
                </div>

                <form onSubmit={handleCreateDataSource} className="mb-6 space-y-3 text-xs">
                  <div className="grid grid-cols-2 gap-2">
                    <input
                      value={dsName}
                      onChange={(e) => setDsName(e.target.value)}
                      placeholder="Name (e.g. prod_orders)"
                      className="rounded-lg border border-slate-300 px-3 py-2"
                      required
                    />
                    <select
                      value={dsType}
                      onChange={(e) => setDsType(e.target.value)}
                      className="rounded-lg border border-slate-300 px-3 py-2"
                    >
                      <option value="sqlite">sqlite</option>
                      <option value="postgres">postgres</option>
                      <option value="mysql">mysql</option>
                      <option value="clickhouse">clickhouse</option>
                      <option value="http">http</option>
                      <option value="script">script</option>
                    </select>
                  </div>
                  <input
                    value={dsDSN}
                    onChange={(e) => setDsDSN(e.target.value)}
                    placeholder="Path / DSN / Base URL"
                    className="w-full rounded-lg border border-slate-300 px-3 py-2"
                  />
                  <input
                    type="password"
                    value={dsSecret}
                    onChange={(e) => setDsSecret(e.target.value)}
                    placeholder="Optional Secret / API Token (encrypted at rest)"
                    className="w-full rounded-lg border border-slate-300 px-3 py-2"
                  />
                  <div className="grid grid-cols-2 gap-2">
                    <input
                      type="number"
                      value={dsMaxConc}
                      onChange={(e) => setDsMaxConc(Number(e.target.value))}
                      placeholder="Max Concurrency"
                      className="rounded-lg border border-slate-300 px-3 py-2"
                    />
                    <input
                      type="number"
                      value={dsQPS}
                      onChange={(e) => setDsQPS(Number(e.target.value))}
                      placeholder="QPS Limit"
                      className="rounded-lg border border-slate-300 px-3 py-2"
                    />
                  </div>
                  <button
                    type="submit"
                    className="rounded-lg bg-slate-900 px-4 py-2 font-medium text-white hover:bg-slate-800"
                  >
                    Add Datasource
                  </button>
                </form>

                <div className="space-y-2 text-xs">
                  {datasources.map((d) => (
                    <div key={d.id} className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2">
                      <div>
                        <span className="font-semibold text-slate-800">{d.name}</span>
                        <span className="ml-2 rounded bg-slate-200 px-1.5 py-0.5 font-mono text-[10px]">
                          {d.type}
                        </span>
                        <span className="ml-2 text-slate-400">
                          conc={d.max_concurrency} qps={d.qps_limit}
                        </span>
                      </div>
                      <button onClick={() => handleDeleteDataSource(d.id)} className="text-rose-500 hover:text-rose-700">
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              </section>

              <section className="rounded-xl border border-slate-200 bg-white p-6">
                <div className="mb-4 flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <KeyRound className="h-4 w-4 text-blue-600" />
                    <h2 className="text-base font-semibold text-slate-900">Read-only MCP Tokens (stdio / SSE)</h2>
                  </div>
                  <button
                    onClick={handleIssueToken}
                    className="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
                  >
                    Issue Token
                  </button>
                </div>

                {newRawToken && (
                  <div className="mb-4 rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs">
                    <div className="font-semibold text-amber-900">Copy once (never shown again):</div>
                    <code className="mt-1 block break-all font-mono text-amber-800">{newRawToken}</code>
                  </div>
                )}

                <div className="space-y-2 text-xs">
                  {tokens.map((t) => (
                    <div key={t.id} className="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-2">
                      <div>
                        <span className="font-medium text-slate-800">{t.name}</span>
                        <span className="ml-2 text-slate-400">
                          {t.revoked_at ? 'revoked' : `expires ${t.expires_at.slice(0, 10)}`}
                        </span>
                      </div>
                      {!t.revoked_at && (
                        <button
                          onClick={() => handleRevokeToken(t.id)}
                          className="text-rose-600 hover:underline"
                        >
                          Revoke
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </section>
            </div>

            {/* PII Redaction Rules Configuration */}
            <section className="rounded-xl border border-slate-200 bg-white p-6">
              <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <Shield className="h-4 w-4 text-indigo-600" />
                  <h2 className="text-base font-semibold text-slate-900">PII Redaction Rules (MCP Egress)</h2>
                </div>
                <div className="flex items-center gap-2 text-xs">
                  <span className="text-slate-500">Mode:</span>
                  <select
                    value={piiConfig.mode}
                    onChange={(e) =>
                      handleSavePIIRules({ ...piiConfig, mode: e.target.value as 'mask' | 'hash' })
                    }
                    className="rounded-md border border-slate-300 px-2.5 py-1 font-medium"
                  >
                    <option value="mask">mask (a***z)</option>
                    <option value="hash">hash (sha256)</option>
                  </select>
                </div>
              </div>

              <div className="mb-3 flex gap-2 text-xs">
                <input
                  value={newPiiHint}
                  onChange={(e) => setNewPiiHint(e.target.value)}
                  placeholder="Add sensitive column keyword (e.g. wechat_id, tax_no)"
                  className="w-80 rounded-lg border border-slate-300 px-3 py-1.5"
                />
                <button
                  onClick={() => {
                    const kw = newPiiHint.trim().toLowerCase();
                    if (!kw) return;
                    setNewPiiHint('');
                    handleSavePIIRules({
                      ...piiConfig,
                      column_hints: Array.from(new Set([...piiConfig.column_hints, kw])),
                    });
                  }}
                  className="rounded-lg bg-slate-900 px-3 py-1.5 font-medium text-white hover:bg-slate-800"
                >
                  Add Rule
                </button>
              </div>

              <div className="flex flex-wrap gap-1.5 text-xs">
                {piiConfig.column_hints.map((h) => (
                  <span
                    key={h}
                    className="inline-flex items-center gap-1 rounded-full bg-slate-100 px-2.5 py-1 font-mono text-slate-700"
                  >
                    {h}
                    <button
                      onClick={() =>
                        handleSavePIIRules({
                          ...piiConfig,
                          column_hints: piiConfig.column_hints.filter((x) => x !== h),
                        })
                      }
                      className="text-slate-400 hover:text-rose-600"
                    >
                      ×
                    </button>
                  </span>
                ))}
              </div>
            </section>
          </div>
        )}
      </main>
    </div>
  );
}
