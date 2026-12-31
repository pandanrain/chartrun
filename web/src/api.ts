import { ChartSpec } from './components/ChartCanvas';

export type NavSection =
  | 'dashboard'
  | 'builder'
  | 'templates'
  | 'dryrun'
  | 'releases'
  | 'monitoring'
  | 'datasources'
  | 'projects'
  | 'governance'
  | 'settings';

export function formatProjectLabel(p: ProjectItem): string {
  const name = (p.name || '').trim();
  const id = (p.id || '').trim();
  if (!name || name.toLowerCase() === id.toLowerCase()) {
    return id || name;
  }
  return `${name} (${id})`;
}

export interface ProjectItem {
  id: string;
  name: string;
  description?: string;
  color?: string;
  created_at?: string;
}

export interface DefaultScheduleConfig {
  enabled: boolean;
  schedule: string;
}

const CJK_RE = /[\u4e00-\u9fff]/;

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function stripProjectPrefix(raw: string, project?: string): string {
  const text = raw.trim();
  if (!text) return text;
  const proj = (project || getActiveProject() || '').trim();
  if (!proj) return text;
  const escaped = escapeRegExp(proj);
  const re = new RegExp(
    `^(?:(?:\\[${escaped}\\]|【${escaped}】)(?:\\s*[-–—:：/·|]\\s*|\\s*)|${escaped}(?:\\s*[-–—:：/·|]\\s*|\\s+))`,
    'i',
  );
  const stripped = text.replace(re, '').trim();
  return stripped || text;
}

export function formatPipelineLabel(
  p: Pick<PipelineSummary, 'id' | 'name' | 'title' | 'title_zh' | 'title_en' | 'project_id'>,
  locale: 'zh-CN' | 'en',
  project?: string,
): string {
  const proj = project || p.project_id;
  const titleZh = (p.title_zh || '').trim();
  const titleEn = (p.title_en || '').trim();
  const title = (p.title || '').trim();
  const fallback = (p.name || p.id || '').trim();
  let chosen: string;
  if (locale === 'zh-CN') {
    chosen = titleZh || title || fallback;
  } else if (titleEn) {
    chosen = titleEn;
  } else if (title && !CJK_RE.test(title)) {
    chosen = title;
  } else {
    chosen = fallback;
  }
  return stripProjectPrefix(chosen, proj);
}

export function resolveChartTitle(
  chart: ChartSpec | null | undefined,
  fallback: string,
  locale: 'zh-CN' | 'en',
  project?: string,
): string {
  const titleZh = (chart?.title_zh || '').trim();
  const titleEn = (chart?.title_en || '').trim();
  const title = (chart?.title || '').trim();
  let chosen: string;
  if (locale === 'zh-CN') {
    chosen = titleZh || title || fallback;
  } else if (titleEn) {
    chosen = titleEn;
  } else if (title && !CJK_RE.test(title)) {
    chosen = title;
  } else {
    chosen = fallback || title;
  }
  return stripProjectPrefix(chosen, project);
}

export interface PipelineSummary {
  id: string;
  project_id?: string;
  name: string;
  title?: string;
  title_zh?: string;
  title_en?: string;
  description: string;
  schedule?: string;
  enabled?: boolean;
  effective_schedule?: string;
  schedule_source?: 'custom' | 'default' | 'disabled' | 'none';
  webhook_url?: string;
  workspace_checksum?: string;
  active_version?: number;
  latest_version?: number;
  has_unreleased_changes?: boolean;
}

export interface PipelineVersion {
  id: string;
  project_id?: string;
  pipeline_id: string;
  version: number;
  status: string;
  checksum: string;
  created_by: string;
  reviewed_by?: string;
  review_comment?: string;
  reviewed_at?: string;
  created_at: string;
}

export interface BatchDeployItemResult {
  pipeline_id: string;
  status: 'deployed' | 'skipped' | 'failed';
  version?: number;
  version_status?: string;
  checksum?: string;
  message?: string;
  error?: string;
  audit?: PipelineAuditReport;
}

export interface BatchDeployResult {
  project_id: string;
  report_name?: string;
  total: number;
  deployed: number;
  skipped: number;
  failed: number;
  items: BatchDeployItemResult[];
}

export interface AssertionResult {
  name: string;
  type: string;
  severity: string;
  passed: boolean;
  message?: string;
}

export interface AuditFinding {
  category: 'security' | 'performance';
  severity: 'block' | 'warn' | 'info';
  rule: string;
  extract?: string;
  table?: string;
  message: string;
  hint?: string;
}

export interface ExplainResult {
  extract: string;
  dialect: string;
  max_estimated_rows: number;
  full_table_scans?: string[];
  error?: string;
}

export interface PipelineAuditReport {
  passed: boolean;
  blocked: boolean;
  block_count: number;
  warn_count: number;
  findings: AuditFinding[];
  explain_plans?: ExplainResult[];
}

export interface PreviewPayload {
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
  audit?: PipelineAuditReport;
}

export interface ReportPanelSpec {
  pipeline_id: string;
  title?: string;
  col_span?: number;
}

export interface ReportNotifyTarget {
  type: string;
  target?: string;
  url?: string;
  channel?: string;
  format?: string;
  attach_png?: boolean;
  attach_pdf?: boolean;
  on_warn_only?: boolean;
  on_failure_only?: boolean;
}

export interface ReportSensorSpec {
  source_ref: string;
  sql: string;
  expected_min: number;
  max_retries?: number;
  initial_backoff_sec?: number;
}

export interface ReportSpecItem {
  name: string;
  title: string;
  schedule: string;
  enabled: boolean;
  panels: ReportPanelSpec[];
  notify?: ReportNotifyTarget[];
  readiness_sensor?: ReportSensorSpec | null;
}

export interface ReportPreviewPayload {
  report: ReportSpecItem;
  panels: {
    panel: ReportPanelSpec;
    result?: PreviewPayload['result'];
    chart?: ChartSpec | null;
    from_snapshot?: boolean;
    error?: string;
  }[];
}

export interface RunRecord {
  id: string;
  project_id?: string;
  pipeline_id: string;
  version: number;
  trigger: string;
  status: string;
  row_count: number;
  duration_ms: number;
  error_message?: string;
  attribution_note?: string;
  started_at: string;
}

export interface DataSourceItem {
  id: string;
  project_id?: string;
  name: string;
  type: string;
  config?: Record<string, unknown>;
  max_concurrency: number;
  qps_limit: number;
  secret_keys?: string[];
  enabled: boolean;
}

export interface MCPTokenItem {
  id: string;
  project_id?: string;
  name: string;
  scope: string;
  expires_at: string;
  revoked_at?: string;
}

export interface PIIRuleConfig {
  mode: 'mask' | 'hash';
  column_hints: string[];
}

export interface MCPConfigInfo {
  project?: string;
  binary_path: string;
  db_path: string;
  workspace_dir: string;
  project_workspace_dir?: string;
  public_url: string;
}

export interface MCPAgentStatus {
  id: string;
  display_name: string;
  format: 'json' | 'toml' | 'opencode';
  config_path: string;
  detected: boolean;
  status: 'installed' | 'outdated' | 'not_installed' | 'not_detected';
  current_command?: string;
  current_args?: string[];
  reason?: string;
}

export interface MCPAgentsResponse {
  available: boolean;
  binary_path?: string;
  workspace_dir?: string;
  db_path?: string;
  updated?: string[];
  errors?: string[];
  removed?: boolean;
  error?: string;
  items: MCPAgentStatus[];
}

export interface LicenseStatus {
  edition: string;
  pro?: boolean;
  licensed?: boolean;
  customer?: string;
  tier?: string;
  features?: string[];
  updates_end?: string;
  builtin_pubkey?: boolean;
  build_date?: string;
}

export function hasProFeature(lic: LicenseStatus | null | undefined, feature: string): boolean {
  if (!lic) return false;
  if (!lic.pro && !lic.licensed) return false;
  const feats = lic.features || [];
  if (feats.length === 0) return Boolean(lic.licensed);
  if (feats.includes('*') || feats.includes(feature)) return true;
  if (feature === 'media_push') {
    return feats.includes('chromium_push') || feats.includes('im_push');
  }
  return false;
}

export type UserRole = 'admin' | 'editor' | 'viewer';

export const DEFAULT_CHARTS_SCOPE = '__default__';

export interface AuthUser {
  id?: string;
  username: string;
  display_name?: string;
  role: UserRole;
  project_ids: string[];
  report_scopes?: string[];
}

export interface UserItem {
  id: string;
  username: string;
  display_name?: string;
  role: UserRole;
  project_ids: string[];
  report_scopes?: string[];
  disabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  user?: AuthUser;
}

export interface AuditLogItem {
  id: string;
  project_id?: string;
  actor: string;
  action: string;
  resource_type: string;
  resource_id: string;
  summary: string;
  client_ip?: string;
  created_at: string;
}

export interface BYOKConfig {
  mode?: 'api' | 'cli';
  base_url: string;
  model: string;
  has_api_key: boolean;
  cli_engine?: string;
  cli_model?: string;
  local_agent_enabled?: boolean;
  enabled: boolean;
  pro_unlocked: boolean;
}

export interface BuilderPolicyConfig {
  daily_quota: number;
  allowed_models: string[];
  local_agent_enabled?: boolean;
}

export interface ReportDeliveryTargetLog {
  type: string;
  target?: string;
  status: 'sent' | 'failed' | 'skipped' | string;
  error?: string;
}

export interface ReportRunLog {
  id: string;
  project_id: string;
  report_name: string;
  report_title?: string;
  trigger: string;
  status: 'succeeded' | 'partial' | 'failed' | string;
  panel_count: number;
  total_rows: number;
  warnings?: string[];
  attribution_note?: string;
  notified_targets: number;
  notify_errors?: string[];
  deliveries?: ReportDeliveryTargetLog[];
  duration_ms: number;
  created_at: string;
}

export interface DraftNotifyConfig {
  url: string;
  kind: string;
  pro_unlocked: boolean;
}

export interface MediaPushConfig {
  smtp_host: string;
  smtp_port: string;
  smtp_user: string;
  smtp_from: string;
  has_smtp_pass: boolean;
  feishu_app_id: string;
  has_feishu_app_secret: boolean;
  has_slack_bot_token: boolean;
  chromium_available: boolean;
  pro_unlocked: boolean;
}

export interface SensorTestResult {
  ok: boolean;
  ready: boolean;
  value?: number;
  expected_min?: number;
  latency_ms?: number;
  error?: string;
}

export interface ReportRunSummary {
  report: string;
  project_id: string;
  panel_count: number;
  total_rows: number;
  warnings?: string[];
  attribution_note?: string;
  notified_targets?: number;
  notify_errors?: string[];
  duration_ms: number;
}

export interface UIPrefs {
  hide_pro_ui: boolean;
  locked_by_env?: boolean;
}

export interface TestConnResult {
  ok: boolean;
  latency_ms?: number;
  message?: string;
  error?: string;
}

export interface BuilderModelOption {
  label: string;
  value: string;
  description?: string;
  efforts?: string[];
  defaultEffort?: string;
  effortMode?: string;
}

export interface BuilderEngineInfo {
  engine: string;
  name: string;
  available: boolean;
  binary_path?: string;
  version?: string;
  default_model?: string;
  models?: BuilderModelOption[];
  efforts?: string[];
  default_effort?: string;
  mcp_status: 'installed' | 'outdated' | 'not_installed' | 'not_detected' | string;
  ready: boolean;
  reason?: string;
}

export interface BuilderQuotaInfo {
  daily_limit: number;
  used_today: number;
  remaining: number;
  exempt: boolean;
}

export interface BuilderRunSummary {
  run_id: string;
  engine: string;
  model?: string;
  effort?: string;
  started_by?: string;
  status: 'running' | 'succeeded' | 'failed' | 'canceled' | string;
  session_id?: string;
  started_at: string;
  finished_at?: string;
  duration_ms?: number;
  error?: string;
  diff?: BuilderWorkspaceDiff;
}

export interface BuilderEnginesResponse {
  enabled: boolean;
  disabled_reason?: string;
  default_engine: string;
  engines: BuilderEngineInfo[];
  latest_run?: BuilderRunSummary | null;
  quota?: BuilderQuotaInfo | null;
}

export interface BuilderRunStartResponse {
  run_id: string;
  engine: string;
  status: string;
  started_at: string;
}

export interface BuilderPipelineDiff {
  id: string;
  title?: string;
  action: 'created' | 'modified' | string;
}

export interface BuilderWorkspaceDiff {
  changed_pipelines: BuilderPipelineDiff[];
  changed_reports: string[];
}

export interface BuilderToolEvent {
  id?: string;
  name: string;
  input?: string;
  output?: string;
  status?: 'running' | 'completed' | 'failed' | string;
}

export interface BuilderUsage {
  input_tokens?: number;
  output_tokens?: number;
  cost_usd?: number;
}

export interface BuilderSSEEvent {
  type:
    | 'session'
    | 'session_init'
    | 'text_delta'
    | 'text'
    | 'result'
    | 'thinking'
    | 'tool_start'
    | 'tool_update'
    | 'tool_end'
    | 'log'
    | 'usage'
    | 'error'
    | 'workspace_diff'
    | 'done'
    | string;
  engine?: string;
  timestamp: string;
  text?: string;
  session_id?: string;
  tool?: BuilderToolEvent;
  usage?: BuilderUsage;
  status?: 'running' | 'succeeded' | 'failed' | 'canceled' | string;
  exit_code?: number;
  duration_ms?: number;
  error?: string;
  diff?: BuilderWorkspaceDiff;
}

export function buildBuilderRunEventsURL(runId: string) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  return `/api/v1/builder/runs/${encodeURIComponent(runId)}/events?${qs.toString()}`;
}

const PROJECT_STORAGE_KEY = 'chartrun_active_project';
let activeProjectID =
  (typeof window !== 'undefined' && window.localStorage.getItem(PROJECT_STORAGE_KEY)) || 'default';

export function getActiveProject(): string {
  return activeProjectID || 'default';
}

export function setActiveProject(id: string): void {
  activeProjectID = id.trim() || 'default';
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(PROJECT_STORAGE_KEY, activeProjectID);
  }
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      'X-Chartrun-Project': getActiveProject(),
      ...(init?.headers || {}),
    },
    ...init,
  });
  if (!res.ok) {
    const errBody = await res.json().catch(() => ({ error: res.statusText }));
    const err = new Error(errBody.error || `HTTP ${res.status}`) as Error & {
      status?: number;
      code?: string;
      feature?: string;
    };
    err.status = res.status;
    err.code = errBody.code;
    err.feature = errBody.feature;
    throw err;
  }
  if (res.status === 204) return undefined as T;
  return res.json();
}

export function buildPreviewURL(
  pid: string,
  opts?: {
    runId?: string;
    version?: number | null;
    start?: string;
    end?: string;
    rerun?: boolean;
    format?: string;
    locale?: string;
  },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  if (opts?.format) qs.set('format', opts.format);
  if (opts?.locale) qs.set('locale', opts.locale);
  if (opts?.runId) qs.set('run_id', opts.runId);
  if (opts?.version && opts.version > 0) qs.set('version', String(opts.version));
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  if (opts?.rerun) qs.set('rerun', 'true');
  const q = qs.toString();
  return `/api/v1/pipelines/${encodeURIComponent(pid)}/preview${q ? `?${q}` : ''}`;
}

export function buildRenderURL(
  pid: string,
  format: 'png' | 'pdf',
  opts?: { runId?: string; start?: string; end?: string; locale?: string },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  qs.set('format', format);
  if (opts?.locale) qs.set('locale', opts.locale);
  if (opts?.runId) qs.set('run_id', opts.runId);
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  return `/api/v1/pipelines/${encodeURIComponent(pid)}/render?${qs.toString()}`;
}

export function buildFrameURL(
  pid: string,
  opts?: { runId?: string; start?: string; end?: string; locale?: string },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  qs.set('pipeline', pid);
  if (opts?.locale) qs.set('locale', opts.locale);
  if (opts?.runId) qs.set('run_id', opts.runId);
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  return `/_internal/render-frame?${qs.toString()}`;
}

export function buildReportPreviewURL(
  name: string,
  opts?: { start?: string; end?: string; rerun?: boolean },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  if (opts?.rerun) qs.set('rerun', 'true');
  return `/api/v1/reports/${encodeURIComponent(name)}/preview?${qs.toString()}`;
}

export function buildReportRenderURL(
  name: string,
  format: 'png' | 'pdf',
  opts?: { start?: string; end?: string; locale?: string },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  qs.set('format', format);
  if (opts?.locale) qs.set('locale', opts.locale);
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  return `/api/v1/reports/${encodeURIComponent(name)}/render?${qs.toString()}`;
}

export function buildReportFrameURL(
  name: string,
  opts?: { start?: string; end?: string; locale?: string },
) {
  const qs = new URLSearchParams();
  qs.set('project', getActiveProject());
  qs.set('report', name);
  if (opts?.locale) qs.set('locale', opts.locale);
  if (opts?.start) qs.set('start_date', opts.start);
  if (opts?.end) qs.set('end_date', opts.end);
  return `/_internal/render-frame?${qs.toString()}`;
}
