import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import {
  Activity,
  AlertCircle,
  BarChart3,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ChevronsUpDown,
  Database,
  FlaskConical,
  FolderKanban,
  Info,
  KeyRound,
  Languages,
  LayoutDashboard,
  Lock,
  LogOut,
  Rocket,
  Search,
  Settings,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import {
  api,
  AuthStatus,
  AuthUser,
  DataSourceItem,
  getActiveProject,
  hasProFeature,
  LicenseStatus,
  MCPAgentsResponse,
  MCPAgentStatus,
  MCPConfigInfo,
  MCPTokenItem,
  NavSection,
  PIIRuleConfig,
  PipelineSummary,
  PreviewPayload,
  ProjectItem,
  ReportPreviewPayload,
  ReportSpecItem,
  resolveChartTitle,
  setActiveProject,
  UIPrefs,
} from './api';
import { ChartCanvas } from './components/ChartCanvas';
import { DashboardNavTree, DashboardTarget } from './components/DashboardNavTree';
import { GlobalSearchModal } from './components/GlobalSearchModal';
import { ProjectSwitcher } from './components/ProjectSwitcher';
import { formatEdition, useI18n } from './i18n';
import type { AIBuilderPrefill } from './pages/AIBuilderPage';
import { DashboardPage } from './pages/DashboardPage';
import type { GovernanceTab } from './pages/GovernancePage';
import type { SettingsTab } from './pages/SettingsPage';

const AIBuilderPage = lazy(() => import('./pages/AIBuilderPage').then((m) => ({ default: m.AIBuilderPage })));
const DatasourcesPage = lazy(() => import('./pages/DatasourcesPage').then((m) => ({ default: m.DatasourcesPage })));
const DryRunPage = lazy(() => import('./pages/DryRunPage').then((m) => ({ default: m.DryRunPage })));
const GovernancePage = lazy(() => import('./pages/GovernancePage').then((m) => ({ default: m.GovernancePage })));
const MonitoringPage = lazy(() => import('./pages/MonitoringPage').then((m) => ({ default: m.MonitoringPage })));
const ProjectsPage = lazy(() => import('./pages/ProjectsPage').then((m) => ({ default: m.ProjectsPage })));
const ReleasesPage = lazy(() => import('./pages/ReleasesPage').then((m) => ({ default: m.ReleasesPage })));
const ReportEditorPage = lazy(() => import('./pages/ReportEditorPage').then((m) => ({ default: m.ReportEditorPage })));
const SettingsPage = lazy(() => import('./pages/SettingsPage').then((m) => ({ default: m.SettingsPage })));
const TemplatesPage = lazy(() => import('./pages/TemplatesPage').then((m) => ({ default: m.TemplatesPage })));
import { applyProjectTheme } from './theme';

const SIDEBAR_DEFAULT_WIDTH = 240;
const SIDEBAR_MIN_WIDTH = 200;
const SIDEBAR_MAX_WIDTH = 400;
const SIDEBAR_COLLAPSED_WIDTH = 68;
const SIDEBAR_WIDTH_KEY = 'chartrun.sidebar.width';
const SIDEBAR_COLLAPSED_KEY = 'chartrun.sidebar.collapsed';

function readStoredSidebarWidth(): number {
  try {
    const raw = Number(window.localStorage.getItem(SIDEBAR_WIDTH_KEY));
    if (Number.isFinite(raw) && raw >= SIDEBAR_MIN_WIDTH && raw <= SIDEBAR_MAX_WIDTH) {
      return raw;
    }
  } catch {
    // ignore storage errors
  }
  return SIDEBAR_DEFAULT_WIDTH;
}

function readStoredSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1';
  } catch {
    return false;
  }
}

const SECTION_TO_PATH: Record<NavSection, string> = {
  dashboard: '/dashboard',
  builder: '/builder',
  templates: '/templates',
  dryrun: '/dry-run',
  releases: '/releases',
  monitoring: '/schedules',
  datasources: '/datasources',
  projects: '/projects',
  governance: '/governance',
  settings: '/settings',
};

function pathToSection(pathname: string): NavSection {
  const clean = pathname.replace(/\/+$/, '') || '/';
  switch (clean) {
    case '/builder':
      return 'builder';
    case '/templates':
      return 'templates';
    case '/dry-run':
      return 'dryrun';
    case '/releases':
      return 'releases';
    case '/schedules':
    case '/monitoring':
      return 'monitoring';
    case '/datasources':
      return 'datasources';
    case '/projects':
      return 'projects';
    case '/audit-logs':
    case '/governance':
      return 'governance';
    case '/settings':
      return 'settings';
    case '/dashboard':
    case '/':
    default:
      return 'dashboard';
  }
}

function readPipelineQuery(): string {
  return new URLSearchParams(window.location.search).get('pipeline') || '';
}

function readVersionQuery(): number | undefined {
  const raw = Number(new URLSearchParams(window.location.search).get('version'));
  return Number.isInteger(raw) && raw > 0 ? raw : undefined;
}

function readSettingsTabQuery(): SettingsTab {
  const tab = new URLSearchParams(window.location.search).get('tab');
  if (tab === 'pii' || tab === 'license') return tab;
  return 'mcp';
}

function readGovernanceTabQuery(): GovernanceTab {
  if (window.location.pathname.replace(/\/+$/, '') === '/audit-logs') return 'audit';
  const tab = new URLSearchParams(window.location.search).get('tab');
  if (tab === 'notify' || tab === 'byok' || tab === 'audit') return tab;
  return 'rbac';
}

type ReportEditorRoute =
  | { mode: 'create' }
  | { mode: 'edit'; name: string; tab?: 'layout' | 'delivery' }
  | null;

function readReportEditorRoute(pathname: string, search = window.location.search): ReportEditorRoute {
  const clean = pathname.replace(/\/+$/, '') || '/';
  if (clean === '/reports/new') {
    return { mode: 'create' };
  }
  const match = /^\/reports\/([^/]+)\/edit$/.exec(clean);
  if (match) {
    const rawTab = new URLSearchParams(search).get('tab');
    const tab = rawTab === 'delivery' ? 'delivery' : undefined;
    try {
      return { mode: 'edit', name: decodeURIComponent(match[1]), tab };
    } catch {
      return { mode: 'edit', name: match[1], tab };
    }
  }
  return null;
}

function readDashboardTargetQuery(): DashboardTarget {
  const qs = new URLSearchParams(window.location.search);
  const rep = qs.get('report') || '';
  if (rep) return { kind: 'report', name: rep };
  const pipe = qs.get('pipeline') || '';
  if (pipe) return { kind: 'pipeline', id: pipe };
  return null;
}

// Frameless pure chart canvas shared by `/share` (mobile-friendly read-only share links),
// `chartrun preview`, and Headless Chromium PNG/PDF push (`/_internal/render-frame`).
function RenderFrame() {
  const { locale, t } = useI18n();
  const isShareView = (window.location.pathname.replace(/\/+$/, '') || '/') === '/share';
  const params = new URLSearchParams(window.location.search);
  const reportName = params.get('report') || '';
  const pipelineId = params.get('pipeline') || 'daily_channel_roi';
  const projectId = params.get('project') || 'default';
  const version = params.get('version') || '';
  const runId = params.get('run_id') || '';
  const startDate = params.get('start_date') || '';
  const endDate = params.get('end_date') || '';
  const renderToken = params.get('render_token') || '';
  const shareToken = params.get('share_token') || '';
  const expandTabs = params.get('expand_tabs') === '1' || params.get('expand_tabs') === 'true';
  const [data, setData] = useState<PreviewPayload | null>(null);
  const [reportData, setReportData] = useState<ReportPreviewPayload | null>(null);
  const [err, setErr] = useState('');

  useEffect(() => {
    delete document.documentElement.dataset.chartrunReady;
    const qs = new URLSearchParams({ project: projectId });
    if (version) qs.set('version', version);
    if (runId) qs.set('run_id', runId);
    if (startDate) qs.set('start_date', startDate);
    if (endDate) qs.set('end_date', endDate);
    if (renderToken) qs.set('render_token', renderToken);
    if (shareToken) qs.set('share_token', shareToken);
    if (reportName) {
      api<ReportPreviewPayload>(`/api/v1/reports/${encodeURIComponent(reportName)}/preview?${qs.toString()}`)
        .then(setReportData)
        .catch((e) => setErr(e.message));
    } else {
      api<PreviewPayload>(`/api/v1/pipelines/${encodeURIComponent(pipelineId)}/preview?${qs.toString()}`)
        .then(setData)
        .catch((e) => setErr(e.message));
    }
  }, [reportName, pipelineId, projectId, version, runId, startDate, endDate, renderToken, shareToken]);

  const renderReady = Boolean(err || (reportName ? reportData : data));
  useEffect(() => {
    if (!renderReady) return;
    let cancelled = false;
    let timer: number | undefined;
    const startedAt = Date.now();

    const checkPainted = () => {
      if (cancelled) return;
      const containers = Array.from(document.querySelectorAll('.recharts-responsive-container'));
      const allPainted = containers.every((el) => {
        const svg = el.querySelector('svg.recharts-surface');
        if (!svg) return false;
        const rect = svg.getBoundingClientRect();
        return rect.width > 0 && rect.height > 0 && svg.querySelector('.recharts-layer') !== null;
      });
      if (allPainted || Date.now() - startedAt > 8000) {
        window.requestAnimationFrame(() => {
          window.requestAnimationFrame(() => {
            if (!cancelled) {
              document.documentElement.dataset.chartrunReady = '1';
            }
          });
        });
        return;
      }
      timer = window.setTimeout(checkPainted, 80);
    };

    timer = window.setTimeout(checkPainted, 80);
    return () => {
      cancelled = true;
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [renderReady]);

  if (err) {
    const isAuthErr = err.toLowerCase().includes('authentication') || err.includes('401');
    return (
      <div className={`flex min-h-screen items-center justify-center px-4 py-8 ${isShareView ? 'bg-[#f8f9fb]' : 'bg-white'}`}>
        <div className="w-full max-w-md rounded-xl border border-rose-200/80 bg-white p-6 text-center shadow-xs">
          <AlertCircle className="mx-auto mb-2.5 h-7 w-7 text-rose-500" />
          <div className="text-[15px] font-semibold text-slate-900">
            {isShareView && isAuthErr
              ? locale === 'zh-CN'
                ? '分享链接已失效或无权限查看'
                : 'Share link expired or invalid'
              : t('frame.renderError', { error: err })}
          </div>
          {isShareView && isAuthErr && (
            <p className="mt-1.5 text-[13px] leading-relaxed text-slate-500">
              {locale === 'zh-CN'
                ? '该只读分享链接可能已过期，或服务端已轮换密钥，请从最新推送消息重新打开。'
                : 'This read-only link may have expired or been revoked. Please open the latest notification link.'}
            </p>
          )}
        </div>
      </div>
    );
  }

  const shellClass = isShareView ? 'min-h-screen bg-[#f8f9fb] px-3 py-4 sm:p-6' : 'min-h-screen bg-white p-6';
  const containerClass = isShareView ? 'mx-auto max-w-6xl' : '';

  if (reportName) {
    if (!reportData) {
      return (
        <div className={`flex min-h-screen items-center justify-center p-6 text-sm text-slate-500 ${isShareView ? 'bg-[#f8f9fb]' : 'bg-white'}`}>
          {t('frame.rendering', { pipeline: reportName })}
        </div>
      );
    }
    return (
      <div className={shellClass}>
        <div className={containerClass}>
          <header className="mb-4 flex flex-wrap items-center justify-between gap-2 sm:mb-5">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="text-[17px] font-semibold tracking-tight text-slate-900 sm:text-lg">
                  {reportData.report.title || reportData.report.name}
                </h1>
                {isShareView && (
                  <span className="inline-flex items-center rounded-md border border-slate-200/80 bg-white px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600">
                    {projectId}
                  </span>
                )}
              </div>
              {isShareView && (
                <p className="mt-1 text-[12px] text-slate-500">
                  {locale === 'zh-CN'
                    ? `只读看板 · 共 ${reportData.panels.length} 张图表`
                    : `Read-only dashboard · ${reportData.panels.length} panels`}
                </p>
              )}
            </div>
            {(startDate || endDate) && (
              <span className="rounded-md bg-slate-100 px-2 py-1 font-mono text-[11px] text-slate-500">
                {startDate || '...'} ~ {endDate || '...'}
              </span>
            )}
          </header>
          <div className="grid grid-cols-1 gap-4 md:grid-cols-12 md:gap-5">
            {reportData.panels.map((p, idx) => {
              const hasExpandedTabs = Boolean(
                expandTabs && p.chart?.groupBy && (p.chart?.series?.length || 0) > 1,
              );
              const span = hasExpandedTabs ? 12 : Math.min(12, Math.max(4, p.panel.col_span || 12));
              const colClass = span >= 12 ? 'md:col-span-12' : span >= 8 ? 'md:col-span-8' : 'md:col-span-6';
              return (
                <section
                  key={`${p.panel.pipeline_id}-${idx}`}
                  className={`${colClass} min-w-0 break-inside-avoid rounded-xl border border-slate-200/80 bg-white p-3.5 shadow-2xs sm:p-4`}
                >
                  <h2 className="mb-2 text-[13.5px] font-semibold text-slate-900 sm:text-sm">
                    {p.panel.title || resolveChartTitle(p.chart, p.panel.pipeline_id, locale)}
                  </h2>
                  {p.error ? (
                    <div className="rounded bg-rose-50 p-3 text-xs text-rose-600">{p.error}</div>
                  ) : (
                    <ChartCanvas
                      rows={p.result?.preview_rows || []}
                      columns={p.result?.columns || []}
                      chart={p.chart}
                      height={isShareView ? 280 : 300}
                      animate={false}
                      expandAllMetrics={expandTabs}
                    />
                  )}
                </section>
              );
            })}
          </div>
          {isShareView && (
            <footer className="mt-6 text-center text-[12px] text-slate-500">
              Powered by Chartrun · {locale === 'zh-CN' ? '免登录只读分享视图' : 'Read-only shared view'}
            </footer>
          )}
        </div>
      </div>
    );
  }

  if (!data) {
    return (
      <div className={`flex min-h-screen items-center justify-center p-6 text-sm text-slate-500 ${isShareView ? 'bg-[#f8f9fb]' : 'bg-white'}`}>
        {t('frame.rendering', { pipeline: pipelineId })}
      </div>
    );
  }

  return (
    <div className={shellClass}>
      <div className={containerClass}>
        <div className={isShareView ? 'rounded-xl border border-slate-200/80 bg-white p-4 shadow-2xs sm:p-5' : ''}>
          <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[17px] font-semibold tracking-tight text-slate-900 sm:text-lg">
                {resolveChartTitle(data.chart, data.result.pipeline_name, locale)}
              </h1>
              {isShareView && (
                <span className="inline-flex items-center rounded-md border border-slate-200/80 bg-slate-50 px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600">
                  {projectId}
                </span>
              )}
            </div>
            <span className="text-xs text-slate-500">{t('frame.meta', { count: data.result.row_count })}</span>
          </div>
          <ChartCanvas
            rows={data.result.preview_rows || []}
            columns={data.result.columns || []}
            chart={data.chart}
            height={isShareView ? 380 : 460}
            animate={false}
            expandAllMetrics={expandTabs}
          />
        </div>
        {isShareView && (
          <footer className="mt-5 text-center text-[12px] text-slate-500">
            Powered by Chartrun · {locale === 'zh-CN' ? '免登录只读分享视图' : 'Read-only shared view'}
          </footer>
        )}
      </div>
    </div>
  );
}

export function App() {
  const normalizedPath = window.location.pathname.replace(/\/+$/, '') || '/';
  if (normalizedPath === '/_internal/render-frame' || normalizedPath === '/share') {
    return <RenderFrame />;
  }

  const { locale, setLocale, t } = useI18n();
  const [section, setSection] = useState<NavSection>(() => pathToSection(window.location.pathname));
  const [settingsTab, setSettingsTab] = useState<SettingsTab>(() => readSettingsTabQuery());
  const [governanceTab, setGovernanceTab] = useState<GovernanceTab>(() => readGovernanceTabQuery());
  const [releasesPreselectId, setReleasesPreselectId] = useState<string>(() => readPipelineQuery());
  const [releasesCompareVersion, setReleasesCompareVersion] = useState<number | undefined>(() => readVersionQuery());
  const [dryRunPreselectId, setDryRunPreselectId] = useState<string>('');
  const [reportEditorRoute, setReportEditorRoute] = useState<ReportEditorRoute>(() =>
    readReportEditorRoute(window.location.pathname),
  );
  const [dashboardTarget, setDashboardTarget] = useState<DashboardTarget>(() =>
    pathToSection(window.location.pathname) === 'dashboard' ? readDashboardTargetQuery() : null,
  );
  const [builderPrefill, setBuilderPrefill] = useState<AIBuilderPrefill | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [projects, setProjects] = useState<ProjectItem[]>([{ id: 'default', name: 'Default' }]);
  const [activeProj, setActiveProj] = useState<string>(getActiveProject());
  const [licenseStatus, setLicenseStatus] = useState<LicenseStatus>({ edition: 'community' });
  const [uiPrefs, setUiPrefs] = useState<UIPrefs>({ hide_pro_ui: false, locked_by_env: false });
  const [pipelines, setPipelines] = useState<PipelineSummary[]>([]);
  const [reports, setReports] = useState<ReportSpecItem[]>([]);
  const [datasources, setDatasources] = useState<DataSourceItem[]>([]);
  const [tokens, setTokens] = useState<MCPTokenItem[]>([]);
  const [piiConfig, setPiiConfig] = useState<PIIRuleConfig>({ mode: 'mask', column_hints: [] });
  const [mcpConfigInfo, setMcpConfigInfo] = useState<MCPConfigInfo | null>(null);
  const [mcpAgents, setMcpAgents] = useState<MCPAgentStatus[]>([]);
  const [mcpAgentsAvailable, setMcpAgentsAvailable] = useState<boolean>(true);
  const [dataLoaded, setDataLoaded] = useState(false);
  const [banner, setBanner] = useState('');
  const [authChecked, setAuthChecked] = useState(false);
  const [authInitialized, setAuthInitialized] = useState(true);
  const [authenticated, setAuthenticated] = useState(false);
  const [currentUser, setCurrentUser] = useState<AuthUser | null>(null);
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [loginErr, setLoginErr] = useState('');
  const [loginBusy, setLoginBusy] = useState(false);
  const [sidebarWidth, setSidebarWidth] = useState<number>(readStoredSidebarWidth);
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(readStoredSidebarCollapsed);
  const [resizingSidebar, setResizingSidebar] = useState(false);
  const [accountMenuOpen, setAccountMenuOpen] = useState(false);
  const accountMenuRef = useRef<HTMLDivElement | null>(null);
  const [pwdModalOpen, setPwdModalOpen] = useState(false);
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmNewPassword, setConfirmNewPassword] = useState('');
  const [savingPassword, setSavingPassword] = useState(false);
  const [passwordError, setPasswordError] = useState('');

  const openPasswordModal = useCallback(() => {
    setAccountMenuOpen(false);
    setCurrentPassword('');
    setNewPassword('');
    setConfirmNewPassword('');
    setPasswordError('');
    setPwdModalOpen(true);
  }, []);

  useEffect(() => {
    if (!pwdModalOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !savingPassword) setPwdModalOpen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [pwdModalOpen, savingPassword]);

  useEffect(() => {
    if (!accountMenuOpen) return;
    const onMouseDown = (e: MouseEvent) => {
      if (accountMenuRef.current && !accountMenuRef.current.contains(e.target as Node)) {
        setAccountMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setAccountMenuOpen(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [accountMenuOpen]);

  const toggleSidebar = useCallback(() => {
    setAccountMenuOpen(false);
    setSidebarCollapsed((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, next ? '1' : '0');
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  // Drag-to-resize sidebar width
  useEffect(() => {
    if (!resizingSidebar) return;
    const prevCursor = document.body.style.cursor;
    const prevSelect = document.body.style.userSelect;
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';

    const onMouseMove = (e: MouseEvent) => {
      const next = Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_MIN_WIDTH, e.clientX));
      setSidebarWidth(next);
    };
    const onMouseUp = (e: MouseEvent) => {
      const finalWidth = Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_MIN_WIDTH, e.clientX));
      setSidebarWidth(finalWidth);
      setResizingSidebar(false);
      try {
        window.localStorage.setItem(SIDEBAR_WIDTH_KEY, String(finalWidth));
      } catch {
        // ignore
      }
    };
    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
    return () => {
      document.body.style.cursor = prevCursor;
      document.body.style.userSelect = prevSelect;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
    };
  }, [resizingSidebar]);

  // Keyboard shortcuts: Cmd/Ctrl + B toggles sidebar, Cmd/Ctrl + K opens global search
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey)) return;
      const key = e.key.toLowerCase();
      if (key === 'k') {
        e.preventDefault();
        setSearchOpen((prev) => !prev);
        return;
      }
      if (key === 'b') {
        const tag = (e.target as HTMLElement | null)?.tagName?.toLowerCase();
        if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
        e.preventDefault();
        toggleSidebar();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [toggleSidebar]);

  useEffect(() => {
    if (!banner) return;
    const hasAction = banner.includes('系统设置 → 许可证') || banner.includes('Settings → License');
    const timer = window.setTimeout(() => setBanner(''), hasAction ? 8000 : 5000);
    return () => window.clearTimeout(timer);
  }, [banner]);

  const navigate = useCallback(
    (next: NavSection, opts?: { pipeline?: string; report?: string; tab?: SettingsTab | GovernanceTab; replace?: boolean }) => {
      setReportEditorRoute(null);
      setSection(next);
      if (next === 'releases') {
        if (opts?.pipeline !== undefined) setReleasesPreselectId(opts.pipeline);
        setReleasesCompareVersion(undefined);
      }
      if (next === 'settings' && opts?.tab) {
        setSettingsTab(opts.tab as SettingsTab);
      }
      if (next === 'governance' && opts?.tab) {
        setGovernanceTab(opts.tab as GovernanceTab);
      }
      const basePath = SECTION_TO_PATH[next];
      let url = basePath;
      if (opts?.report) {
        url = `${basePath}?report=${encodeURIComponent(opts.report)}`;
      } else if (opts?.pipeline) {
        url = `${basePath}?pipeline=${encodeURIComponent(opts.pipeline)}`;
      } else if ((next === 'settings' || next === 'governance') && opts?.tab) {
        url = `${basePath}?tab=${encodeURIComponent(opts.tab)}`;
      }
      if (window.location.pathname + window.location.search !== url) {
        if (opts?.replace) {
          window.history.replaceState(null, '', url);
        } else {
          window.history.pushState(null, '', url);
        }
      }
    },
    [],
  );

  const openCreateReport = useCallback(() => {
    setSection('dashboard');
    setReportEditorRoute({ mode: 'create' });
    const url = '/reports/new';
    if (window.location.pathname + window.location.search !== url) {
      window.history.pushState(null, '', url);
    }
  }, []);

  const openEditReport = useCallback((reportName: string, tab?: 'layout' | 'delivery') => {
    setSection('dashboard');
    setReportEditorRoute({ mode: 'edit', name: reportName, tab });
    const qs = tab === 'delivery' ? '?tab=delivery' : '';
    const url = `/reports/${encodeURIComponent(reportName)}/edit${qs}`;
    if (window.location.pathname + window.location.search !== url) {
      window.history.pushState(null, '', url);
    }
  }, []);

  const handleSelectDashboardTarget = useCallback(
    (next: DashboardTarget) => {
      setDashboardTarget(next);
      if (next?.kind === 'report') {
        navigate('dashboard', { report: next.name });
      } else if (next?.kind === 'pipeline') {
        navigate('dashboard', { pipeline: next.id });
      } else {
        navigate('dashboard');
      }
    },
    [navigate],
  );

  useEffect(() => {
    // Normalize bare "/" to "/dashboard" and legacy "/audit-logs" to "/governance?tab=audit".
    if (window.location.pathname === '/' || window.location.pathname === '') {
      window.history.replaceState(null, '', '/dashboard');
    } else if (window.location.pathname.replace(/\/+$/, '') === '/audit-logs') {
      window.history.replaceState(null, '', '/governance?tab=audit');
    }
    const onPopState = () => {
      const nextSec = pathToSection(window.location.pathname);
      const nextEditor = readReportEditorRoute(window.location.pathname);
      setSection(nextSec);
      setReportEditorRoute(nextEditor);
      setReleasesPreselectId(readPipelineQuery());
      setReleasesCompareVersion(nextSec === 'releases' ? readVersionQuery() : undefined);
      if (nextSec === 'dashboard' && !nextEditor) {
        setDashboardTarget(readDashboardTargetQuery());
      } else if (nextSec === 'settings') {
        setSettingsTab(readSettingsTabQuery());
      } else if (nextSec === 'governance') {
        setGovernanceTab(readGovernanceTabQuery());
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  // Keep dashboardTarget valid once project reports/pipelines have loaded.
  // Only auto-select published (active_version > 0) reports/pipelines, matching DashboardNavTree.
  // Wait for dataLoaded so an initial URL query (?report=... or ?pipeline=...) is not wiped before fetch finishes.
  useEffect(() => {
    if (!dataLoaded) return;
    const publishedPipelineIds = new Set(
      pipelines.filter((p) => (p.active_version || 0) > 0).map((p) => p.id),
    );
    const publishedReports = reports.filter((r) =>
      (r.panels || []).some((panel) => publishedPipelineIds.has(panel.pipeline_id)),
    );
    const publishedPipelines = pipelines.filter((p) => (p.active_version || 0) > 0);

    if (
      dashboardTarget?.kind === 'report' &&
      publishedReports.some((r) => r.name === dashboardTarget.name)
    ) {
      return;
    }
    if (
      dashboardTarget?.kind === 'pipeline' &&
      publishedPipelineIds.has(dashboardTarget.id)
    ) {
      return;
    }
    if (publishedReports.length > 0) {
      setDashboardTarget({ kind: 'report', name: publishedReports[0].name });
    } else if (publishedPipelines.length > 0) {
      setDashboardTarget({ kind: 'pipeline', id: publishedPipelines[0].id });
    } else {
      setDashboardTarget(null);
    }
  }, [dataLoaded, reports, pipelines, dashboardTarget]);

  const loadMcpAgents = useCallback(async () => {
    try {
      const res = await api<MCPAgentsResponse>('/api/v1/mcp/agents');
      setMcpAgentsAvailable(Boolean(res.available));
      setMcpAgents(res.items || []);
    } catch {
      setMcpAgentsAvailable(false);
      setMcpAgents([]);
    }
  }, []);

  const loadAll = async (overrideProject?: string, userOverride?: AuthUser | null) => {
    if (overrideProject) {
      setActiveProject(overrideProject);
      setActiveProj(overrideProject);
    }
    const role = (userOverride ?? currentUser)?.role || 'admin';
    const canEdit = role === 'admin' || role === 'editor';
    const isAdminUser = role === 'admin';
    try {
      const projRes = await api<{ items: ProjectItem[] }>('/api/v1/projects').catch(() => ({
        items: [{ id: 'default', name: 'Default' }],
      }));
      const projList = projRes.items?.length ? projRes.items : [{ id: 'default', name: 'Default' }];
      setProjects(projList);

      let currentProj = overrideProject || getActiveProject();
      if (!projList.some((p) => p.id === currentProj)) {
        currentProj = projList[0].id;
        setActiveProject(currentProj);
        setActiveProj(currentProj);
      }

      const [lic, uiRes, pipes, dsRes, tokRes, repRes, piiRes, mcpRes, agentsRes] = await Promise.all([
        api<LicenseStatus>('/api/v1/license'),
        api<UIPrefs>('/api/v1/settings/ui').catch(() => ({ hide_pro_ui: false, locked_by_env: false })),
        api<{ items: PipelineSummary[] }>('/api/v1/pipelines'),
        canEdit
          ? api<{ items: DataSourceItem[] }>('/api/v1/datasources').catch(() => ({ items: [] }))
          : Promise.resolve({ items: [] as DataSourceItem[] }),
        canEdit
          ? api<{ items: MCPTokenItem[] }>('/api/v1/tokens').catch(() => ({ items: [] }))
          : Promise.resolve({ items: [] as MCPTokenItem[] }),
        api<{ items: ReportSpecItem[] }>('/api/v1/reports').catch(() => ({ items: [] })),
        isAdminUser
          ? api<PIIRuleConfig>('/api/v1/security/pii').catch(() => ({ mode: 'mask' as const, column_hints: [] }))
          : Promise.resolve({ mode: 'mask' as const, column_hints: [] as string[] }),
        canEdit ? api<MCPConfigInfo>('/api/v1/mcp/config').catch(() => null) : Promise.resolve(null),
        canEdit ? api<MCPAgentsResponse>('/api/v1/mcp/agents').catch(() => null) : Promise.resolve(null),
      ]);
      setLicenseStatus(lic);
      setUiPrefs(uiRes);
      setPipelines(pipes.items || []);
      setDatasources(dsRes.items || []);
      setTokens(tokRes.items || []);
      setReports(repRes.items || []);
      setPiiConfig(piiRes);
      if (mcpRes) setMcpConfigInfo(mcpRes);
      if (agentsRes) {
        setMcpAgentsAvailable(Boolean(agentsRes.available));
        setMcpAgents(agentsRes.items || []);
      }
      setDataLoaded(true);
    } catch (e) {
      if ((e as { status?: number })?.status === 401) {
        setAuthenticated(false);
        return;
      }
      setBanner((e as Error).message);
    }
  };

  useEffect(() => {
    api<AuthStatus>('/api/v1/auth/status')
      .then((st) => {
        setAuthInitialized(Boolean(st.initialized));
        setAuthenticated(Boolean(st.authenticated));
        setCurrentUser(st.user || null);
        setAuthChecked(true);
        if (st.authenticated) {
          loadAll(undefined, st.user || null);
        }
      })
      .catch(() => {
        setAuthChecked(true);
      });
  }, []);

  const handleSetup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (password.length < 8) {
      setLoginErr(locale === 'zh-CN' ? '管理员密码长度至少为 8 位' : 'Password must be at least 8 characters');
      return;
    }
    if (password !== confirmPassword) {
      setLoginErr(locale === 'zh-CN' ? '两次输入的密码不一致' : 'Passwords do not match');
      return;
    }
    setLoginBusy(true);
    setLoginErr('');
    try {
      const st = await api<AuthStatus>('/api/v1/auth/setup', {
        method: 'POST',
        body: JSON.stringify({ password }),
      });
      const usr: AuthUser = st.user || { username: 'admin', display_name: 'Admin', role: 'admin', project_ids: [] };
      setAuthInitialized(true);
      setAuthenticated(true);
      setCurrentUser(usr);
      setPassword('');
      setConfirmPassword('');
      await loadAll(undefined, usr);
    } catch (err) {
      setLoginErr((err as Error).message || (locale === 'zh-CN' ? '初始化密码失败' : 'Setup failed'));
    } finally {
      setLoginBusy(false);
    }
  };

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!password) {
      setLoginErr(locale === 'zh-CN' ? '请输入登录密码' : 'Please enter password');
      return;
    }
    setLoginBusy(true);
    setLoginErr('');
    try {
      const st = await api<AuthStatus>('/api/v1/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username: username.trim() || 'admin', password }),
      });
      setAuthenticated(true);
      setCurrentUser(st.user || null);
      setPassword('');
      await loadAll(undefined, st.user || null);
    } catch (err) {
      setLoginErr((err as Error).message || (locale === 'zh-CN' ? '密码错误' : 'Invalid password'));
    } finally {
      setLoginBusy(false);
    }
  };

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!currentPassword) {
      setPasswordError(locale === 'zh-CN' ? '请输入当前密码' : 'Please enter current password');
      return;
    }
    if (newPassword.length < 8) {
      setPasswordError(locale === 'zh-CN' ? '新密码长度至少为 8 位' : 'New password must be at least 8 characters');
      return;
    }
    if (newPassword !== confirmNewPassword) {
      setPasswordError(locale === 'zh-CN' ? '两次输入的新密码不一致' : 'New passwords do not match');
      return;
    }
    setPasswordError('');
    setSavingPassword(true);
    try {
      await api('/api/v1/auth/password', {
        method: 'PUT',
        body: JSON.stringify({
          current_password: currentPassword,
          new_password: newPassword,
        }),
      });
      setPwdModalOpen(false);
      setCurrentPassword('');
      setNewPassword('');
      setConfirmNewPassword('');
      setBanner(locale === 'zh-CN' ? '登录密码已更新' : 'Password updated');
    } catch (err) {
      setPasswordError((err as Error).message);
    } finally {
      setSavingPassword(false);
    }
  };

  const handleLogout = async () => {
    setAccountMenuOpen(false);
    try {
      await api('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore
    }
    setAuthenticated(false);
    setCurrentUser(null);
    setDataLoaded(false);
    setPassword('');
    setConfirmPassword('');
  };

  const handleSwitchProject = async (nextId: string) => {
    setDataLoaded(false);
    setBanner('');
    setReleasesPreselectId('');
    setDryRunPreselectId('');
    setReportEditorRoute(null);
    setDashboardTarget(null);
    setBuilderPrefill(null);
    if (section === 'dashboard' && (window.location.search || window.location.pathname !== '/dashboard')) {
      window.history.replaceState(null, '', '/dashboard');
    }
    await loadAll(nextId);
  };

  const userRole = currentUser?.role || 'admin';
  const isAdmin = userRole === 'admin';
  const isEditor = userRole === 'admin' || userRole === 'editor';

  const projectNavItems: { id: NavSection; label: string; shortLabel: string; icon: typeof LayoutDashboard; badge?: number; proBadge?: boolean }[] = isEditor
    ? [
        { id: 'builder', label: t('nav.builder'), shortLabel: locale === 'zh-CN' ? '编排' : 'Build', icon: Sparkles },
        { id: 'dryrun', label: t('nav.dryrun'), shortLabel: locale === 'zh-CN' ? '试跑' : 'Run', icon: FlaskConical },
        { id: 'releases', label: t('nav.releases'), shortLabel: locale === 'zh-CN' ? '发布' : 'Rel', icon: Rocket },
        { id: 'monitoring', label: t('nav.monitoring'), shortLabel: locale === 'zh-CN' ? '定时' : 'Cron', icon: Activity },
        { id: 'datasources', label: t('nav.datasources'), shortLabel: locale === 'zh-CN' ? '数据源' : 'Data', icon: Database, badge: datasources.length },
      ]
    : [];


  const hasAnyGovernancePro =
    hasProFeature(licenseStatus, 'byok_attribution') ||
    hasProFeature(licenseStatus, 'draft_approval') ||
    hasProFeature(licenseStatus, 'media_push') ||
    hasProFeature(licenseStatus, 'team_governance');
  const hideGovernanceNav = Boolean(!isAdmin || (uiPrefs.hide_pro_ui && !hasAnyGovernancePro));

  useEffect(() => {
    if (hideGovernanceNav && section === 'governance') {
      navigate('dashboard', { replace: true });
      return;
    }
    if (!isAdmin && (section === 'projects' || section === 'settings')) {
      navigate('dashboard', { replace: true });
      return;
    }
    if (!isEditor && (section !== 'dashboard' || reportEditorRoute !== null)) {
      navigate('dashboard', { replace: true });
    }
  }, [hideGovernanceNav, isAdmin, isEditor, section, reportEditorRoute, navigate]);

  const systemNavItems: { id: NavSection; label: string; shortLabel: string; icon: typeof Settings; badge?: number; proBadge?: boolean }[] = [
    ...(isAdmin
      ? [
          { id: 'projects' as NavSection, label: t('nav.projects'), shortLabel: locale === 'zh-CN' ? '项目' : 'Proj', icon: FolderKanban, badge: projects.length },
          { id: 'settings' as NavSection, label: t('nav.settings'), shortLabel: locale === 'zh-CN' ? '设置' : 'Set', icon: Settings },
        ]
      : []),
    ...(!hideGovernanceNav
      ? [
          {
            id: 'governance' as NavSection,
            label: locale === 'zh-CN' ? '治理中心' : 'Governance',
            shortLabel: locale === 'zh-CN' ? '治理' : 'Gov',
            icon: ShieldCheck,
            proBadge: !hasAnyGovernancePro,
          },
        ]
      : []),
  ];

  const accountDisplayName =
    currentUser?.display_name ||
    (currentUser?.username && currentUser.username !== 'admin'
      ? currentUser.username
      : locale === 'zh-CN'
        ? '管理员'
        : 'Admin');
  const accountUsername = currentUser?.username || 'admin';
  const accountInitial = (accountDisplayName.trim()[0] || accountUsername[0] || 'A').toUpperCase();
  const accountRoleLabel =
    userRole === 'admin'
      ? locale === 'zh-CN' ? '管理员' : 'Admin'
      : userRole === 'editor'
        ? locale === 'zh-CN' ? '编辑者' : 'Editor'
        : locale === 'zh-CN' ? '只读成员' : 'Viewer';

  const activeProjObj = projects.find((p) => p.id === activeProj);
  const activeProjName = activeProjObj?.name || activeProj;
  const activeProjInitial = (activeProjName.trim()[0] || 'P').toUpperCase();

  // Sync CSS accent theme variables whenever active project or its saved color changes.
  useEffect(() => {
    applyProjectTheme(activeProj, activeProjObj?.color);
  }, [activeProj, activeProjObj?.color]);

  const renderCollapsedNavButton = (item: {
    id: NavSection;
    label: string;
    shortLabel: string;
    icon: typeof LayoutDashboard;
    badge?: number;
    proBadge?: boolean;
  }) => {
    const Icon = item.icon;
    const active = section === item.id || (item.id === 'builder' && section === 'templates');
    return (
      <button
        key={item.id}
        type="button"
        onClick={() => navigate(item.id)}
        title={item.label}
        aria-label={item.label}
        className={`group relative flex w-full cursor-pointer flex-col items-center justify-center gap-1 rounded-xl px-1 py-2 transition-all ${
          active
            ? 'bg-white font-semibold text-slate-950 shadow-xs ring-1 ring-slate-200/80'
            : 'font-medium text-slate-500 hover:bg-slate-900/[0.04] hover:text-slate-900'
        }`}
      >
        <span className="relative flex items-center justify-center">
          <Icon
            className={`h-[18px] w-[18px] transition-colors ${
              active ? 'text-slate-900' : 'text-slate-400 group-hover:text-slate-700'
            }`}
          />
          {item.badge !== undefined && item.badge > 0 && (
            <span
              className={`absolute -right-2.5 -top-1.5 rounded-full px-1 py-px font-mono text-[11px] leading-none ${
                active
                  ? 'cr-accent-bg'
                  : 'bg-slate-200/90 text-slate-600'
              }`}
            >
              {item.badge}
            </span>
          )}
        </span>
        <span className="max-w-full truncate text-[11px] leading-none">{item.shortLabel}</span>
      </button>
    );
  };

  const renderNavButton = (item: { id: NavSection; label: string; shortLabel: string; icon: typeof LayoutDashboard; badge?: number; proBadge?: boolean }) => {
    const Icon = item.icon;
    const active = section === item.id || (item.id === 'builder' && section === 'templates');
    return (
      <button
        key={item.id}
        type="button"
        onClick={() => navigate(item.id)}
        className={`group flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-[13px] transition-colors ${
          active
            ? 'bg-slate-900/[0.07] font-semibold text-slate-950'
            : 'font-medium text-slate-600 hover:bg-slate-900/[0.04] hover:text-slate-900'
        }`}
      >
        <span className="inline-flex items-center gap-2.5">
          <Icon
            className={`h-4 w-4 transition-colors ${
              active ? 'text-slate-900' : 'text-slate-400 group-hover:text-slate-600'
            }`}
          />
          {item.label}
        </span>
        {item.proBadge ? (
          <span className="rounded bg-amber-50 px-1.5 py-0.5 text-[11px] font-semibold uppercase text-amber-700 ring-1 ring-amber-200/70">
            Pro
          </span>
        ) : item.badge !== undefined ? (
          <span
            className={`rounded-full px-1.5 py-0.5 font-mono text-[11px] ${
              active ? 'bg-white text-slate-700 shadow-2xs' : 'bg-slate-200/70 text-slate-500'
            }`}
          >
            {item.badge}
          </span>
        ) : null}
      </button>
    );
  };

  if (!authChecked) {
    return (
      <div className="flex h-screen items-center justify-center bg-[#f8f9fb] text-xs text-slate-500">
        {t('common.loading')}
      </div>
    );
  }

  if (!authenticated) {
    const isSetup = !authInitialized;
    return (
      <div className="flex min-h-screen items-center justify-center bg-[#f8f9fb] px-4">
        <div className="w-full max-w-sm rounded-xl border border-slate-200/90 bg-white p-7 shadow-xl shadow-slate-900/5">
          <div className="mb-5 flex items-center gap-2.5">
            <span className="cr-accent-bg flex h-8 w-8 items-center justify-center rounded-lg shadow-2xs">
              <BarChart3 className="h-4 w-4" />
            </span>
            <div>
              <h1 className="text-[16px] font-bold tracking-tight text-slate-900">Chartrun</h1>
              <p className="text-[12px] text-slate-500">
                {isSetup
                  ? locale === 'zh-CN'
                    ? '首次使用 · 设置管理员密码'
                    : 'First-Time Setup · Create Admin Password'
                  : locale === 'zh-CN'
                    ? '控制台登录'
                    : 'Console Sign In'}
              </p>
            </div>
          </div>
          <form onSubmit={isSetup ? handleSetup : handleLogin} className="space-y-4">
            {!isSetup && (
              <div>
                <label className="cr-label">
                  {locale === 'zh-CN' ? '用户名' : 'Username'}
                </label>
                <input
                  type="text"
                  autoComplete="username"
                  value={username}
                  onChange={(e) => {
                    setUsername(e.target.value);
                    if (loginErr) setLoginErr('');
                  }}
                  placeholder="admin"
                  className="cr-input font-mono"
                />
              </div>
            )}
            <div>
              <label className="cr-label flex items-center gap-1.5">
                <KeyRound className="h-3.5 w-3.5 text-slate-500" />
                {isSetup
                  ? locale === 'zh-CN'
                    ? '管理员密码（至少 8 位）'
                    : 'Admin Password (min 8 chars)'
                  : locale === 'zh-CN'
                    ? '密码'
                    : 'Password'}
              </label>
              <input
                type="password"
                autoComplete={isSetup ? 'new-password' : 'current-password'}
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (loginErr) setLoginErr('');
                }}
                placeholder={locale === 'zh-CN' ? '输入登录密码...' : 'Enter password...'}
                autoFocus
                className="cr-input"
              />
            </div>
            {isSetup && (
              <div>
                <label className="cr-label">
                  {locale === 'zh-CN' ? '确认密码' : 'Confirm Password'}
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => {
                    setConfirmPassword(e.target.value);
                    if (loginErr) setLoginErr('');
                  }}
                  placeholder={locale === 'zh-CN' ? '再次输入密码...' : 'Re-enter password...'}
                  className="cr-input"
                />
              </div>
            )}
            {loginErr && (
              <p className="cr-field-error">
                <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                {loginErr}
              </p>
            )}
            <button type="submit" disabled={loginBusy} className="cr-btn-primary w-full justify-center">
              <Lock className="h-3.5 w-3.5" />
              {loginBusy
                ? isSetup
                  ? locale === 'zh-CN' ? '初始化中...' : 'Setting up...'
                  : locale === 'zh-CN' ? '登录中...' : 'Signing in...'
                : isSetup
                  ? locale === 'zh-CN' ? '设置密码并进入控制台' : 'Create Password & Sign In'
                  : locale === 'zh-CN' ? '进入控制台' : 'Sign In'}
            </button>
          </form>
          {!isSetup && (
            <p className="mt-4 text-center text-[12px] text-slate-500">
              {locale === 'zh-CN' ? '忘记密码？在服务端执行 ' : 'Forgot password? Run '}
              <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[12px] text-slate-600">
                chartrun reset-password
              </code>
            </p>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="relative flex h-screen overflow-hidden bg-[#f8f9fb]">
      <div
        className="relative flex h-full shrink-0"
        style={{ width: sidebarCollapsed ? SIDEBAR_COLLAPSED_WIDTH : sidebarWidth }}
      >
        {sidebarCollapsed ? (
          <aside className="flex h-full w-full flex-col items-center border-r border-slate-200/80 bg-[#f4f5f8]">
            {/* Top Fixed */}
            <div className="flex shrink-0 flex-col items-center px-1.5 pt-3.5">
              {/* Brand Logo */}
              <button
                type="button"
                onClick={() => navigate('dashboard')}
                title="Chartrun"
                className="cr-accent-bg mb-3 flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg shadow-2xs transition-all hover:scale-[1.03]"
              >
                <BarChart3 className="h-4 w-4" />
              </button>

              {/* Active Project Avatar (click to expand sidebar & switch project) */}
              <button
                type="button"
                onClick={toggleSidebar}
                title={`${activeProjName} (${locale === 'zh-CN' ? '点击展开切换项目' : 'Expand to switch project'})`}
                className="cr-accent-bg mb-2.5 flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-xl text-[13px] font-bold shadow-xs transition-all hover:scale-[1.03]"
              >
                {activeProjInitial}
              </button>

              {/* Global Search Icon (Cmd+K) */}
              <button
                type="button"
                onClick={() => setSearchOpen(true)}
                title={locale === 'zh-CN' ? '全局搜索 (⌘K)' : 'Search (⌘K)'}
                aria-label={locale === 'zh-CN' ? '全局搜索' : 'Search'}
                className="mb-2.5 flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg border border-slate-200/90 bg-white text-slate-500 shadow-2xs transition-colors hover:border-slate-300 hover:text-slate-900"
              >
                <Search className="h-3.5 w-3.5" />
              </button>
            </div>

            {/* Middle Scrollable Nav Rail */}
            <div className="flex min-h-0 w-full flex-1 flex-col items-center overflow-y-auto px-1.5 pb-2">
              <nav className="w-full space-y-1">
                {renderCollapsedNavButton({
                  id: 'dashboard',
                  label: t('nav.dashboard'),
                  shortLabel: locale === 'zh-CN' ? '报表' : 'Reports',
                  icon: LayoutDashboard,
                })}
                {projectNavItems.map(renderCollapsedNavButton)}
              </nav>

              {systemNavItems.length > 0 && (
                <>
                  <div className="my-2.5 w-8 shrink-0 border-t border-slate-200/90" />
                  <nav className="w-full space-y-1">{systemNavItems.map(renderCollapsedNavButton)}</nav>
                </>
              )}
            </div>

            {/* Bottom Fixed Account Menu Trigger */}
            <div
              ref={accountMenuRef}
              className="relative flex w-full shrink-0 flex-col items-center border-t border-slate-200/80 px-1.5 py-2.5"
            >
              {accountMenuOpen && (
                <div
                  role="menu"
                  className="fixed bottom-3 left-[76px] z-50 w-56 rounded-xl border border-slate-200/90 bg-white p-1.5 shadow-xl shadow-slate-900/12"
                >
                  <div className="flex items-center justify-between px-2.5 py-2">
                    <div className="flex items-center gap-2">
                      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-slate-900 text-[11px] font-semibold text-white">
                        {accountInitial}
                      </span>
                      <div className="min-w-0">
                        <div className="truncate text-[13px] font-semibold text-slate-900">
                          {accountDisplayName}
                        </div>
                        <div className="truncate font-mono text-[11px] text-slate-500">
                          {accountUsername} · {accountRoleLabel}
                        </div>
                      </div>
                    </div>
                    <span className="rounded border border-slate-200/80 bg-slate-50 px-1.5 py-0.5 text-[11px] font-semibold uppercase text-slate-500">
                      {formatEdition(licenseStatus.edition, t)}
                    </span>
                  </div>
                  <div className="my-1 border-t border-slate-100" />
                  <button
                    type="button"
                    role="menuitem"
                    onClick={openPasswordModal}
                    className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-slate-700 transition-colors hover:bg-slate-100 hover:text-slate-950"
                  >
                    <KeyRound className="h-3.5 w-3.5 text-slate-400" />
                    {locale === 'zh-CN' ? '修改密码' : 'Change Password'}
                  </button>
                  <div className="flex items-center justify-between rounded-lg px-2.5 py-1.5">
                    <span className="inline-flex items-center gap-2 text-[13px] font-medium text-slate-700">
                      <Languages className="h-3.5 w-3.5 text-slate-400" />
                      {t('nav.language')}
                    </span>
                    <div className="cr-segmented !p-0.5">
                      <button
                        type="button"
                        onClick={() => setLocale('zh-CN')}
                        className={`cr-segmented-item !h-6 !px-2 !text-[11px] ${
                          locale === 'zh-CN' ? 'cr-segmented-item-active' : ''
                        }`}
                      >
                        中文
                      </button>
                      <button
                        type="button"
                        onClick={() => setLocale('en')}
                        className={`cr-segmented-item !h-6 !px-2 !text-[11px] ${
                          locale === 'en' ? 'cr-segmented-item-active' : ''
                        }`}
                      >
                        EN
                      </button>
                    </div>
                  </div>
                  <div className="my-1 border-t border-slate-100" />
                  <button
                    type="button"
                    role="menuitem"
                    onClick={handleLogout}
                    className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-slate-600 transition-colors hover:bg-rose-50 hover:text-rose-600"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                    {locale === 'zh-CN' ? '退出登录' : 'Sign out'}
                  </button>
                </div>
              )}
              <button
                type="button"
                onClick={() => setAccountMenuOpen((prev) => !prev)}
                title={locale === 'zh-CN' ? '账号与偏好' : 'Account & preferences'}
                aria-label={locale === 'zh-CN' ? '账号与偏好' : 'Account & preferences'}
                aria-expanded={accountMenuOpen}
                className={`flex h-9 w-9 cursor-pointer items-center justify-center rounded-full bg-slate-900 text-[12px] font-semibold text-white shadow-xs transition-all hover:bg-slate-800 ${
                  accountMenuOpen ? 'ring-2 ring-slate-300 ring-offset-1' : ''
                }`}
              >
                {accountInitial}
              </button>
            </div>
          </aside>
        ) : (
          <aside className="flex h-full w-full flex-col border-r border-slate-200/80 bg-[#fbfbfc]">
            {/* Top Fixed */}
            <div className="shrink-0 px-3.5 pt-4">
              {/* Brand Header */}
              <div className="mb-4 flex shrink-0 items-center justify-between px-1.5">
                <div className="flex items-center gap-2">
                  <span className="cr-accent-bg flex h-6 w-6 items-center justify-center rounded-md shadow-2xs transition-colors">
                    <BarChart3 className="h-3.5 w-3.5" />
                  </span>
                  <span className="text-[15px] font-bold tracking-tight text-slate-900">Chartrun</span>
                </div>
                <span className="rounded-md border border-slate-200/80 bg-white px-1.5 py-0.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                  {formatEdition(licenseStatus.edition, t)}
                </span>
              </div>

              {/* Business Project Switcher */}
              <div className="shrink-0">
                <ProjectSwitcher
                  projects={projects}
                  activeProjectId={activeProj}
                  onSelect={handleSwitchProject}
                  onManageProjects={() => navigate('projects')}
                />
              </div>

              {/* Global Search Trigger (Cmd+K) */}
              <button
                type="button"
                onClick={() => setSearchOpen(true)}
                className="mb-3 flex h-9 min-h-9 w-full shrink-0 cursor-pointer items-center justify-between gap-2 rounded-lg border border-slate-200/80 bg-white px-2.5 text-[12px] text-slate-500 shadow-2xs transition-colors hover:border-slate-300 hover:text-slate-700"
              >
                <span className="inline-flex min-w-0 items-center gap-2">
                  <Search className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                  <span className="truncate">
                    {locale === 'zh-CN' ? '搜索报表或页面...' : 'Search...'}
                  </span>
                </span>
                <kbd className="shrink-0 rounded border border-slate-200/90 bg-slate-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-slate-500">
                  ⌘K
                </kbd>
              </button>
            </div>

            {/* Middle Scrollable Nav */}
            <div className="min-h-0 flex-1 overflow-y-auto px-3.5 pb-4 pt-1">
              {/* Project-Scoped Navigation */}
              <div className="mb-1.5 px-2.5 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                {t('nav.projectScope', { project: activeProj })}
              </div>
              <nav className="space-y-0.5">
                <DashboardNavTree
                  activeSection={section === 'dashboard'}
                  activeProject={activeProj}
                  reports={reports}
                  pipelines={pipelines}
                  target={dashboardTarget}
                  onSelectTarget={handleSelectDashboardTarget}
                />
                {projectNavItems.map(renderNavButton)}
              </nav>


              {/* System-Scoped Global Navigation */}
              {systemNavItems.length > 0 && (
                <>
                  <div className="mt-5 mb-1.5 border-t border-slate-200/70 px-2.5 pt-4 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                    {t('nav.systemScope')}
                  </div>
                  <nav className="space-y-0.5">{systemNavItems.map(renderNavButton)}</nav>
                </>
              )}
            </div>

            {/* Bottom Fixed Account & Preferences Trigger */}
            <div ref={accountMenuRef} className="relative shrink-0 border-t border-slate-200/80 bg-[#fbfbfc] p-2.5">
              {accountMenuOpen && (
                <div
                  role="menu"
                  className="absolute bottom-full left-2.5 right-2.5 z-40 mb-2 rounded-xl border border-slate-200/90 bg-white p-1.5 shadow-xl shadow-slate-900/10"
                >
                  <button
                    type="button"
                    role="menuitem"
                    onClick={openPasswordModal}
                    className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-[13px] font-medium text-slate-700 transition-colors hover:bg-slate-100 hover:text-slate-950"
                  >
                    <KeyRound className="h-3.5 w-3.5 text-slate-400" />
                    {locale === 'zh-CN' ? '修改密码' : 'Change Password'}
                  </button>
                  <div className="flex items-center justify-between rounded-lg px-2.5 py-1.5">
                    <span className="inline-flex items-center gap-2 text-[13px] font-medium text-slate-700">
                      <Languages className="h-3.5 w-3.5 text-slate-400" />
                      {t('nav.language')}
                    </span>
                    <div className="cr-segmented !p-0.5">
                      <button
                        type="button"
                        onClick={() => setLocale('zh-CN')}
                        className={`cr-segmented-item !h-6 !px-2 !text-[11px] ${
                          locale === 'zh-CN' ? 'cr-segmented-item-active' : ''
                        }`}
                      >
                        中文
                      </button>
                      <button
                        type="button"
                        onClick={() => setLocale('en')}
                        className={`cr-segmented-item !h-6 !px-2 !text-[11px] ${
                          locale === 'en' ? 'cr-segmented-item-active' : ''
                        }`}
                      >
                        EN
                      </button>
                    </div>
                  </div>
                  <div className="my-1 border-t border-slate-100" />
                  <button
                    type="button"
                    role="menuitem"
                    onClick={handleLogout}
                    className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-[13px] font-medium text-slate-600 transition-colors hover:bg-rose-50 hover:text-rose-600"
                  >
                    <LogOut className="h-3.5 w-3.5" />
                    {locale === 'zh-CN' ? '退出登录' : 'Sign out'}
                  </button>
                </div>
              )}

              <button
                type="button"
                onClick={() => setAccountMenuOpen((prev) => !prev)}
                aria-expanded={accountMenuOpen}
                aria-haspopup="menu"
                className={`flex w-full cursor-pointer items-center justify-between gap-2.5 rounded-lg px-2 py-2 text-left transition-colors ${
                  accountMenuOpen ? 'bg-slate-900/[0.06]' : 'hover:bg-slate-900/[0.04]'
                }`}
              >
                <div className="flex min-w-0 items-center gap-2.5">
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-slate-900 text-[12px] font-semibold text-white shadow-2xs">
                    {accountInitial}
                  </span>
                  <div className="min-w-0">
                    <div className="truncate text-[13px] font-semibold leading-tight text-slate-900">
                      {accountDisplayName}
                    </div>
                    <div className="mt-0.5 truncate font-mono text-[11px] leading-tight text-slate-500">
                      {accountUsername} · {isAdmin ? formatEdition(licenseStatus.edition, t) : accountRoleLabel}
                    </div>
                  </div>
                </div>
                <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
              </button>
            </div>
          </aside>
        )}

        {/* Right-edge drag-to-resize handle when expanded (double-click to reset to 240px) */}
        {!sidebarCollapsed && (
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label={locale === 'zh-CN' ? '拖拽调整侧边栏宽度' : 'Resize sidebar'}
            title={locale === 'zh-CN' ? '拖拽调整宽度（双击重置）' : 'Drag to resize (double-click to reset)'}
            onMouseDown={(e) => {
              e.preventDefault();
              setResizingSidebar(true);
            }}
            onDoubleClick={() => {
              setSidebarWidth(SIDEBAR_DEFAULT_WIDTH);
              try {
                window.localStorage.setItem(SIDEBAR_WIDTH_KEY, String(SIDEBAR_DEFAULT_WIDTH));
              } catch {
                // ignore
              }
            }}
            className={`absolute right-0 top-0 z-10 h-full w-1.5 cursor-col-resize transition-colors ${
              resizingSidebar ? 'bg-slate-400/70' : 'hover:bg-slate-300/80'
            }`}
          />
        )}

        {/* Collapse / Expand toggle button pinned on top-right border seam */}
        <button
          type="button"
          onClick={toggleSidebar}
          title={
            sidebarCollapsed
              ? locale === 'zh-CN'
                ? '展开侧边栏 (⌘B)'
                : 'Expand sidebar (⌘B)'
              : locale === 'zh-CN'
                ? '收起侧边栏 (⌘B)'
                : 'Collapse sidebar (⌘B)'
          }
          aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          className="absolute -right-3 top-4 z-20 flex h-6 w-6 cursor-pointer items-center justify-center rounded-full border border-slate-200/90 bg-white text-slate-400 shadow-xs transition-colors hover:border-slate-300 hover:text-slate-800"
        >
          {sidebarCollapsed ? (
            <ChevronRight className="h-3.5 w-3.5" />
          ) : (
            <ChevronLeft className="h-3.5 w-3.5" />
          )}
        </button>
      </div>

      {banner && (() => {
        const lower = banner.toLowerCase();
        const isError =
          lower.includes('error') ||
          lower.includes('failed') ||
          lower.includes('blocked') ||
          lower.includes('http ') ||
          lower.includes('invalid') ||
          lower.includes('not found') ||
          banner.includes('失败') ||
          banner.includes('错误') ||
          banner.includes('拦截') ||
          banner.includes('未通过');
        const isSuccess =
          !isError &&
          (lower.includes('passed') ||
            lower.includes('saved') ||
            lower.includes('activated') ||
            lower.includes('created') ||
            lower.includes('deleted') ||
            lower.includes('updated') ||
            lower.includes('published') ||
            lower.includes('executed') ||
            banner.includes('通过') ||
            banner.includes('已保存') ||
            banner.includes('已激活') ||
            banner.includes('已创建') ||
            banner.includes('已删除') ||
            banner.includes('已更新') ||
            banner.includes('已发布') ||
            banner.includes('完成'));
        const isLicensePrompt =
          banner.includes('系统设置 → 许可证') || banner.includes('Settings → License');
        return (
          <div
            role="status"
            className={`fixed right-6 top-5 z-50 flex max-w-md items-start gap-2.5 rounded-xl border bg-white/95 px-4 py-3 text-[13px] shadow-xl shadow-slate-900/10 backdrop-blur-xs ${
              isError
                ? 'border-rose-200/90 text-rose-800'
                : isSuccess
                  ? 'border-emerald-200/90 text-slate-800'
                  : 'border-slate-200/90 text-slate-700'
            }`}
          >
            {isError ? (
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-500" />
            ) : isSuccess ? (
              <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-500" />
            ) : (
              <Info className="mt-0.5 h-4 w-4 shrink-0 text-blue-500" />
            )}
            <div className="min-w-0 flex-1 leading-snug">
              <span>{banner}</span>
              {isLicensePrompt && (
                <button
                  type="button"
                  onClick={() => {
                    setBanner('');
                    navigate('settings', { tab: 'license' });
                  }}
                  className="cr-accent-text ml-2 inline-flex cursor-pointer items-center gap-0.5 font-semibold underline-offset-2 hover:underline"
                >
                  {locale === 'zh-CN' ? '前往激活 →' : 'Activate →'}
                </button>
              )}
            </div>
            <button
              type="button"
              onClick={() => setBanner('')}
              className="ml-1 shrink-0 cursor-pointer rounded-md p-0.5 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
              aria-label={t('common.dismiss')}
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      })()}

      <main className="h-full min-w-0 flex-1 overflow-y-auto overflow-x-hidden px-5 py-6">
        <div
          className={`w-full min-w-0 ${
            sidebarCollapsed ? 'max-w-[1600px]' : 'max-w-[1440px]'
          }`}
        >
          <Suspense
            fallback={
              <div className="flex min-h-[320px] items-center justify-center text-[13px] text-slate-500">
                {t('common.loading')}
              </div>
            }
          >
          {section === 'dashboard' && reportEditorRoute ? (
            <ReportEditorPage
              key={`${activeProj}-${reportEditorRoute.mode}-${reportEditorRoute.mode === 'edit' ? reportEditorRoute.name : 'new'}`}
              activeProject={activeProj}
              mode={reportEditorRoute.mode}
              initialTab={reportEditorRoute.mode === 'edit' ? reportEditorRoute.tab : undefined}
              editingReport={
                reportEditorRoute.mode === 'edit'
                  ? reports.find((r) => r.name === reportEditorRoute.name) || null
                  : null
              }
              editingReportName={reportEditorRoute.mode === 'edit' ? reportEditorRoute.name : undefined}
              dataLoaded={dataLoaded}
              pipelines={pipelines}
              datasources={datasources}
              licenseStatus={licenseStatus}
              onBack={() => {
                if (reportEditorRoute.mode === 'edit') {
                  handleSelectDashboardTarget({ kind: 'report', name: reportEditorRoute.name });
                } else {
                  handleSelectDashboardTarget(dashboardTarget);
                }
              }}
              onSaved={async (reportName) => {
                await loadAll();
                handleSelectDashboardTarget({ kind: 'report', name: reportName });
              }}
              onDeleted={async () => {
                await loadAll();
                handleSelectDashboardTarget(null);
              }}
              onNotify={setBanner}
            />
          ) : section === 'dashboard' ? (
            <DashboardPage
              key={activeProj}
              activeProject={activeProj}
              datasources={datasources}
              pipelines={pipelines}
              reports={reports}
              licenseStatus={licenseStatus}
              hideProUI={uiPrefs.hide_pro_ui}
              target={dashboardTarget}
              onSelectTarget={handleSelectDashboardTarget}
              onNavigate={(next) => navigate(next)}
              onCreateReport={isEditor ? openCreateReport : undefined}
              onEditReport={isEditor ? openEditReport : undefined}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          ) : null}
          {section === 'builder' && (
            <AIBuilderPage
              key={activeProj}
              activeProject={activeProj}
              datasources={datasources}
              pipelines={pipelines}
              reports={reports}
              mcpConfigInfo={mcpConfigInfo}
              mcpAgents={mcpAgents}
              mcpAgentsAvailable={mcpAgentsAvailable}
              prefill={builderPrefill}
              onClearPrefill={() => setBuilderPrefill(null)}
              onNavigate={(next) => navigate(next)}
              onOpenDryRun={(pid) => {
                setDryRunPreselectId(pid || '');
                navigate('dryrun');
              }}
              onOpenReleases={(pid) => navigate('releases', { pipeline: pid })}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          )}
          {section === 'templates' && (
            <TemplatesPage
              onBack={() => navigate('builder')}
              onUseTemplate={(tpl) => {
                setBuilderPrefill({ ...tpl, token: Date.now() });
                navigate('builder');
              }}
            />
          )}
          {section === 'dryrun' && (
            <DryRunPage
              key={`${activeProj}-${dryRunPreselectId}`}
              activeProject={activeProj}
              isPro={Boolean(licenseStatus.pro || licenseStatus.licensed)}
              hideProUI={uiPrefs.hide_pro_ui}
              initialPipelineId={dryRunPreselectId}
              pipelines={pipelines}
              onGoToBuilder={(prefill) => {
                if (prefill) {
                  setBuilderPrefill({ ...prefill, token: Date.now() });
                }
                navigate('builder');
              }}
              onDeployed={async (pid) => {
                await loadAll();
                navigate('releases', { pipeline: pid });
              }}
              onNotify={setBanner}
            />
          )}
          {section === 'releases' && (
            <ReleasesPage
              key={`${activeProj}-${releasesPreselectId}-${releasesCompareVersion ?? ''}`}
              activeProject={activeProj}
              initialPipelineId={releasesPreselectId}
              initialCompareVersion={releasesCompareVersion}
              pipelines={pipelines}
              reports={reports}
              licenseStatus={licenseStatus}
              hideProUI={uiPrefs.hide_pro_ui}
              onGoToDryRun={() => navigate('dryrun')}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          )}
          {section === 'monitoring' && (
            <MonitoringPage
              key={activeProj}
              activeProject={activeProj}
              pipelines={pipelines}
              reports={reports}
              licenseStatus={licenseStatus}
              onEditReportDelivery={isEditor ? (reportName) => openEditReport(reportName, 'delivery') : undefined}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          )}
          {section === 'datasources' && (
            <DatasourcesPage
              key={activeProj}
              activeProject={activeProj}
              datasources={datasources}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          )}
          {section === 'projects' && (
            <ProjectsPage
              projects={projects}
              activeProject={activeProj}
              mcpConfigInfo={mcpConfigInfo}
              onSwitchProject={handleSwitchProject}
              onRefreshAll={() => loadAll()}
              onNotify={setBanner}
            />
          )}
          {section === 'governance' && !hideGovernanceNav && (
            <GovernancePage
              activeProject={activeProj}
              activeTab={governanceTab}
              onTabChange={(nextTab) => navigate('governance', { tab: nextTab, replace: true })}
              licenseStatus={licenseStatus}
              projects={projects}
              onGoToLicense={() => navigate('settings', { tab: 'license' })}
              onNotify={setBanner}
            />
          )}
          {section === 'settings' && (
            <SettingsPage
              activeProject={activeProj}
              activeTab={settingsTab}
              onTabChange={(nextTab) => navigate('settings', { tab: nextTab, replace: true })}
              tokens={tokens}
              piiConfig={piiConfig}
              mcpConfigInfo={mcpConfigInfo}
              mcpAgents={mcpAgents}
              mcpAgentsAvailable={mcpAgentsAvailable}
              licenseStatus={licenseStatus}
              uiPrefs={uiPrefs}
              onRefreshAll={() => loadAll()}
              onRefreshMcpAgents={loadMcpAgents}
              onMcpAgentsUpdated={setMcpAgents}
              onPiiUpdated={setPiiConfig}
              onLicenseUpdated={setLicenseStatus}
              onUIPrefsUpdated={setUiPrefs}
              onNotify={setBanner}
            />
          )}
          </Suspense>
        </div>
      </main>

      <GlobalSearchModal
        open={searchOpen}
        activeProject={activeProj}
        reports={reports}
        pipelines={pipelines}
        hideGovernance={hideGovernanceNav}
        onClose={() => setSearchOpen(false)}
        onSelectDashboardTarget={handleSelectDashboardTarget}
        onNavigate={(next) => navigate(next)}
        onCreateReport={openCreateReport}
      />

      {pwdModalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-[2px]"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget && !savingPassword) setPwdModalOpen(false);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="pwd-modal-title"
            className="w-full max-w-md rounded-xl border border-slate-200/90 bg-white shadow-2xl shadow-slate-900/15"
          >
            <div className="flex items-start justify-between gap-3 border-b border-slate-100 px-6 py-4">
              <div className="flex items-center gap-2.5">
                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-600">
                  <Lock className="h-4 w-4" />
                </span>
                <div>
                  <h2 id="pwd-modal-title" className="text-[15px] font-semibold text-slate-900">
                    {locale === 'zh-CN' ? '修改登录密码' : 'Change Password'}
                  </h2>
                  <p className="mt-0.5 text-[12px] text-slate-500">
                    {locale === 'zh-CN'
                      ? '当前会话自动续期，其他设备会话将立即失效。'
                      : 'Your current session stays active; other sessions sign out.'}
                  </p>
                </div>
              </div>
              <button
                type="button"
                disabled={savingPassword}
                onClick={() => setPwdModalOpen(false)}
                aria-label={locale === 'zh-CN' ? '关闭' : 'Close'}
                className="cursor-pointer rounded-lg p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700 disabled:opacity-50"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form onSubmit={handleChangePassword} noValidate className="space-y-4 px-6 py-5">
              <div>
                <label className="cr-label">{locale === 'zh-CN' ? '当前密码' : 'Current Password'}</label>
                <input
                  type="password"
                  autoComplete="current-password"
                  autoFocus
                  value={currentPassword}
                  onChange={(e) => {
                    setCurrentPassword(e.target.value);
                    if (passwordError) setPasswordError('');
                  }}
                  placeholder={locale === 'zh-CN' ? '输入当前密码' : 'Enter current password'}
                  className="cr-input"
                />
              </div>
              <div>
                <label className="cr-label">
                  {locale === 'zh-CN' ? '新密码（至少 8 位）' : 'New Password (min 8 chars)'}
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={newPassword}
                  onChange={(e) => {
                    setNewPassword(e.target.value);
                    if (passwordError) setPasswordError('');
                  }}
                  placeholder={locale === 'zh-CN' ? '输入新密码' : 'Enter new password'}
                  className="cr-input"
                />
              </div>
              <div>
                <label className="cr-label">
                  {locale === 'zh-CN' ? '确认新密码' : 'Confirm New Password'}
                </label>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={confirmNewPassword}
                  onChange={(e) => {
                    setConfirmNewPassword(e.target.value);
                    if (passwordError) setPasswordError('');
                  }}
                  placeholder={locale === 'zh-CN' ? '再次输入新密码' : 'Re-enter new password'}
                  className="cr-input"
                />
              </div>
              {passwordError && (
                <p className="cr-field-error">
                  <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                  {passwordError}
                </p>
              )}
              <div className="flex items-center justify-end gap-2 border-t border-slate-100 pt-4">
                <button
                  type="button"
                  disabled={savingPassword}
                  onClick={() => setPwdModalOpen(false)}
                  className="cr-btn-secondary"
                >
                  {locale === 'zh-CN' ? '取消' : 'Cancel'}
                </button>
                <button type="submit" disabled={savingPassword} className="cr-btn-primary">
                  {savingPassword
                    ? locale === 'zh-CN'
                      ? '更新中...'
                      : 'Updating...'
                    : locale === 'zh-CN'
                      ? '更新密码'
                      : 'Update Password'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
