import { useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  Calendar,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Database,
  Download,
  ExternalLink,
  FileImage,
  FileText,
  History,
  LayoutTemplate,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import {
  api,
  buildFrameURL,
  buildPreviewURL,
  buildRenderURL,
  buildReportFrameURL,
  buildReportPreviewURL,
  buildReportRenderURL,
  DataSourceItem,
  formatPipelineLabel,
  hasProFeature,
  LicenseStatus,
  NavSection,
  PipelineSummary,
  PreviewPayload,
  ReportPreviewPayload,
  ReportSpecItem,
  resolveChartTitle,
  RunRecord,
} from '../api';
import { ChartCanvas } from '../components/ChartCanvas';
import { DashboardTarget, findParentReport } from '../components/DashboardNavTree';
import { DataTable } from '../components/DataTable';
import { DatePicker, formatLocalDate } from '../components/DatePicker';
import { PageHeader } from '../components/PageHeader';
import { SelectDropdown } from '../components/SelectDropdown';
import { useI18n } from '../i18n';

interface DashboardPageProps {
  activeProject: string;
  datasources: DataSourceItem[];
  pipelines: PipelineSummary[];
  reports: ReportSpecItem[];
  licenseStatus?: LicenseStatus;
  hideProUI?: boolean;
  target: DashboardTarget;
  onSelectTarget: (next: DashboardTarget) => void;
  onNavigate: (section: NavSection) => void;
  onCreateReport?: () => void;
  onEditReport?: (reportName: string) => void;
  onRefreshAll: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const PAGE_SIZES = [10, 20, 50];

// Role scope: Viewer (`dashboard:read`) — driven by 2-level sidebar menu + horizontal sub-report tabs.
export function DashboardPage({
  activeProject,
  datasources,
  pipelines,
  reports,
  licenseStatus,
  hideProUI = false,
  target,
  onSelectTarget,
  onNavigate,
  onCreateReport,
  onEditReport,
  onRefreshAll,
  onNotify,
}: DashboardPageProps) {
  const { locale, t } = useI18n();
  const canMediaPush = hasProFeature(licenseStatus, 'media_push');
  const notifyProExport = (fmt: 'PNG' | 'PDF') => {
    onNotify(
      locale === 'zh-CN'
        ? `${fmt} 无头渲染导出属于 Chartrun Pro 能力（CSV 导出与 Frame 预览免费），可在「系统设置 → 许可证」激活。`
        : `${fmt} headless export requires Chartrun Pro (CSV & Frame are free). Activate in Settings → License.`,
    );
  };
  const [reportPreview, setReportPreview] = useState<ReportPreviewPayload | null>(null);
  const [reportStartDate, setReportStartDate] = useState('');
  const [reportEndDate, setReportEndDate] = useState('');

  const [preview, setPreview] = useState<PreviewPayload | null>(null);
  const [runs, setRuns] = useState<RunRecord[]>([]);
  const [startDate, setStartDate] = useState('');
  const [endDate, setEndDate] = useState('');
  const [selectedRunId, setSelectedRunId] = useState('');
  const [showTable, setShowTable] = useState(false);
  const [tablePage, setTablePage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [busy, setBusy] = useState(false);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameDraft, setRenameDraft] = useState('');
  const [renamingBusy, setRenamingBusy] = useState(false);
  const [confirmDeletePipelineId, setConfirmDeletePipelineId] = useState<string | null>(null);
  const [deletingPipeline, setDeletingPipeline] = useState(false);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [switcherQuery, setSwitcherQuery] = useState('');
  const switcherRef = useRef<HTMLDivElement | null>(null);

  const publishedPipelineIds = new Set(
    pipelines.filter((p) => (p.active_version || 0) > 0).map((p) => p.id),
  );
  const publishedPipelines = pipelines.filter((p) => (p.active_version || 0) > 0);
  const publishedReports = reports.filter((r) =>
    (r.panels || []).some((panel) => publishedPipelineIds.has(panel.pipeline_id)),
  );

  const selectedReport = target?.kind === 'report' ? target.name : '';
  const selectedId = target?.kind === 'pipeline' ? target.id : '';
  const hasSelectedReport = Boolean(selectedReport && publishedReports.some((r) => r.name === selectedReport));
  const hasSelectedPipeline = Boolean(selectedId && publishedPipelineIds.has(selectedId));

  const loadReportGrid = async (
    reportName: string,
    opts?: { start?: string; end?: string; rerun?: boolean },
  ) => {
    if (!reportName) return;
    setBusy(true);
    try {
      const res = await api<ReportPreviewPayload>(buildReportPreviewURL(reportName, opts));
      setReportPreview(res);
    } catch (e) {
      const msg = (e as Error).message || '';
      if (!msg.toLowerCase().includes('not found')) {
        onNotify(msg);
      }
    } finally {
      setBusy(false);
    }
  };

  const loadPipelineView = async (
    pid: string,
    opts?: { runId?: string; start?: string; end?: string; rerun?: boolean },
  ) => {
    if (!pid) return;
    setBusy(true);
    try {
      const [prev, runRes] = await Promise.all([
        api<PreviewPayload>(buildPreviewURL(pid, opts)),
        api<{ items: RunRecord[] }>(`/api/v1/pipelines/${encodeURIComponent(pid)}/runs`),
      ]);
      setPreview(prev);
      setTablePage(1);
      setRuns(runRes.items || []);
    } catch (e) {
      const msg = (e as Error).message || '';
      if (!msg.toLowerCase().includes('not found')) {
        onNotify(msg);
      }
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    setRenamingId(null);
    if (hasSelectedReport) {
      setReportStartDate('');
      setReportEndDate('');
      loadReportGrid(selectedReport);
    } else {
      setReportPreview(null);
    }
  }, [selectedReport, hasSelectedReport]);

  useEffect(() => {
    setRenamingId(null);
    setConfirmDeletePipelineId(null);
    setSwitcherOpen(false);
    setSwitcherQuery('');
    if (hasSelectedPipeline) {
      setSelectedRunId('');
      setStartDate('');
      setEndDate('');
      setTablePage(1);
      loadPipelineView(selectedId);
    } else {
      setPreview(null);
      setRuns([]);
    }
  }, [selectedId, hasSelectedPipeline]);

  useEffect(() => {
    if (!switcherOpen) return;
    const onMouseDown = (e: MouseEvent) => {
      if (switcherRef.current && !switcherRef.current.contains(e.target as Node)) {
        setSwitcherOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setSwitcherOpen(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [switcherOpen]);

  const startRename = (pid: string, currentTitle: string) => {
    setRenamingId(pid);
    setRenameDraft(currentTitle);
  };

  const cancelRename = () => {
    setRenamingId(null);
    setRenameDraft('');
  };

  const saveRename = async (pid: string) => {
    const trimmed = renameDraft.trim();
    if (!trimmed) return;
    setRenamingBusy(true);
    try {
      const res = await api<{ chart?: PreviewPayload['chart'] }>(
        `/api/v1/pipelines/${encodeURIComponent(pid)}/title`,
        {
          method: 'PATCH',
          body: JSON.stringify({ title: trimmed, locale }),
        },
      );
      if (selectedId === pid && res?.chart) {
        setPreview((prev) => (prev ? { ...prev, chart: res.chart } : prev));
      }
      setRenamingId(null);
      setRenameDraft('');
      await onRefreshAll();
      onNotify(locale === 'zh-CN' ? '报表名称已更新' : 'Chart renamed');
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setRenamingBusy(false);
    }
  };

  const handleDeletePipeline = async (pid: string) => {
    if (!pid || deletingPipeline) return;
    setDeletingPipeline(true);
    try {
      await api(`/api/v1/pipelines/${encodeURIComponent(pid)}`, { method: 'DELETE' });
      setConfirmDeletePipelineId(null);
      await onRefreshAll();
      onSelectTarget(null);
      onNotify(locale === 'zh-CN' ? `已删除单图表「${pid}」` : `Deleted chart "${pid}"`);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setDeletingPipeline(false);
    }
  };

  const activeReportSpec = publishedReports.find((r) => r.name === selectedReport) || null;
  const activeReportPublishedPanels = activeReportSpec
    ? (activeReportSpec.panels || []).filter((panel) => publishedPipelineIds.has(panel.pipeline_id))
    : [];
  const selectedPipeline = publishedPipelines.find((p) => p.id === selectedId);
  const parentReport = selectedId ? findParentReport(publishedReports, selectedId) : null;
  const succeededRuns = runs.filter((r) => r.status === 'succeeded');
  const allTableRows = preview?.result.preview_rows || [];
  const totalTableRows = allTableRows.length;
  const totalPages = Math.max(1, Math.ceil(totalTableRows / pageSize));
  const safePage = Math.min(tablePage, totalPages);
  const pageStart = (safePage - 1) * pageSize;
  const pagedRows = allTableRows.slice(pageStart, pageStart + pageSize);

  const hasAnyContent = publishedReports.length > 0 || publishedPipelines.length > 0;

  const currentChartTitle = resolveChartTitle(
    preview?.chart,
    selectedPipeline ? formatPipelineLabel(selectedPipeline, locale, activeProject) : selectedId,
    locale,
  );

  // Breadcrumb + searchable sibling-chart dropdown when drilled down into a chart inside a multi-chart report
  const renderBreadcrumbSwitcher = (rep: ReportSpecItem) => {
    const panels = (rep.panels || []).filter((panel) => publishedPipelineIds.has(panel.pipeline_id));
    const currentIdx = panels.findIndex((p) => p.pipeline_id === selectedId);
    const q = switcherQuery.trim().toLowerCase();
    const panelItems = panels.map((panel, idx) => {
      const p = pipelines.find((item) => item.id === panel.pipeline_id);
      const label = p
        ? formatPipelineLabel(p, locale, activeProject)
        : panel.title || panel.pipeline_id;
      return { idx, pipelineId: panel.pipeline_id, label };
    });
    const filteredPanels = q
      ? panelItems.filter((item) => item.label.toLowerCase().includes(q) || item.pipelineId.toLowerCase().includes(q))
      : panelItems;

    return (
      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        <button
          type="button"
          onClick={() => onSelectTarget({ kind: 'report', name: rep.name })}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 font-medium text-slate-500 transition-colors hover:bg-slate-200/60 hover:text-slate-900"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          <span>{rep.title || rep.name}</span>
        </button>
        <span className="text-slate-300">/</span>
        <div className="relative" ref={switcherRef}>
          <button
            type="button"
            onClick={() => setSwitcherOpen((v) => !v)}
            className="inline-flex max-w-xs cursor-pointer items-center gap-1.5 rounded-md border border-slate-200/80 bg-white px-2.5 py-1 font-medium text-slate-700 shadow-2xs transition-colors hover:border-slate-300 hover:text-slate-950"
          >
            <span className="truncate">
              {locale === 'zh-CN'
                ? `切换子图 (${currentIdx >= 0 ? currentIdx + 1 : 1}/${panels.length})`
                : `Charts (${currentIdx >= 0 ? currentIdx + 1 : 1}/${panels.length})`}
            </span>
            <ChevronDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          </button>
          {switcherOpen && (
            <div className="absolute left-0 top-full z-30 mt-1.5 w-72 overflow-hidden rounded-xl border border-slate-200/90 bg-white shadow-xl shadow-slate-900/10">
              {panels.length >= 5 && (
                <div className="border-b border-slate-100 p-2">
                  <div className="relative">
                    <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                    <input
                      type="text"
                      value={switcherQuery}
                      onChange={(e) => setSwitcherQuery(e.target.value)}
                      placeholder={locale === 'zh-CN' ? '筛选子图...' : 'Filter charts...'}
                      autoFocus
                      className="h-7 w-full rounded-md border border-slate-200 bg-slate-50/70 pl-7 pr-6 text-xs text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:bg-white focus:outline-none"
                    />
                    {switcherQuery && (
                      <button
                        type="button"
                        onClick={() => setSwitcherQuery('')}
                        className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>
              )}
              <div className="max-h-64 overflow-y-auto p-1.5">
                {filteredPanels.length === 0 ? (
                  <div className="px-3 py-5 text-center text-xs text-slate-500">
                    {locale === 'zh-CN' ? '无匹配子图' : 'No matching charts'}
                  </div>
                ) : (
                  filteredPanels.map((item) => {
                    const isActive = item.pipelineId === selectedId;
                    return (
                      <button
                        key={`${rep.name}-opt-${item.pipelineId}-${item.idx}`}
                        type="button"
                        onClick={() => {
                          setSwitcherOpen(false);
                          onSelectTarget({ kind: 'pipeline', id: item.pipelineId });
                        }}
                        className={`flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                          isActive
                            ? 'bg-slate-900/[0.06] font-semibold text-slate-950'
                            : 'font-medium text-slate-600 hover:bg-slate-50 hover:text-slate-900'
                        }`}
                      >
                        <span className="truncate">{item.label}</span>
                        {isActive && <Check className="cr-accent-text h-3.5 w-3.5 shrink-0" />}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    );
  };

  return (
    <div className="space-y-6">
      {!hasAnyContent ? (
        <>
          <PageHeader
            title={t('dashboard.title')}
            scope={{ kind: 'project', name: activeProject }}
          />
          <div className="cr-card flex flex-col items-center justify-center border-dashed px-6 py-14 text-center">
            <div className="cr-accent-soft mb-4 flex h-12 w-12 items-center justify-center rounded-xl">
              <Sparkles className="h-6 w-6" />
            </div>
            <h2 className="text-[16px] font-semibold text-slate-900">
              {locale === 'zh-CN' ? '当前项目还没有报表' : 'No reports in this project yet'}
            </h2>
            <p className="mt-1.5 max-w-md text-[13px] leading-relaxed text-slate-500">
              {datasources.length === 0
                ? locale === 'zh-CN'
                  ? `项目「${activeProject}」尚未配置数据源。先添加数据库连接，或直接前往报表编排生成第一张报表。`
                  : `Project "${activeProject}" has no datasources yet. Add a connection or head to Report Builder to create your first report.`
                : locale === 'zh-CN'
                  ? '前往报表编排描述你的业务指标，或从报表模版库挑选现成模版，快速生成第一张数据报表。'
                  : 'Describe your metrics in Report Builder or pick a starter from Templates to create your first report.'}
            </p>
            <div className="mt-6 flex flex-wrap items-center justify-center gap-2.5">
              <button
                type="button"
                onClick={() => onNavigate('builder')}
                className="cr-btn-primary"
              >
                <Sparkles className="h-4 w-4" />
                {locale === 'zh-CN' ? '去报表编排' : 'Open Report Builder'}
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
              {datasources.length === 0 ? (
                <button
                  type="button"
                  onClick={() => onNavigate('datasources')}
                  className="cr-btn-secondary"
                >
                  <Database className="h-3.5 w-3.5 text-slate-500" />
                  {locale === 'zh-CN' ? '配置数据源' : 'Add Datasource'}
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => onNavigate('templates')}
                  className="cr-btn-secondary"
                >
                  <LayoutTemplate className="h-3.5 w-3.5 text-slate-500" />
                  {locale === 'zh-CN' ? '浏览报表模版' : 'Browse Templates'}
                </button>
              )}
            </div>
          </div>
        </>
      ) : target?.kind === 'report' && activeReportSpec ? (
        <div className="space-y-5">
          {/* Report Header */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[20px] font-semibold tracking-tight text-slate-900">
                {activeReportSpec.title || activeReportSpec.name}
              </h1>
              <span className="inline-flex items-center gap-1.5 rounded-md border border-slate-200/90 bg-white px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600 shadow-2xs">
                <span className="h-1.5 w-1.5 shrink-0 rounded-full" style={{ backgroundColor: 'var(--cr-accent)' }} />
                {activeProject}
              </span>
              <span className="rounded-full bg-indigo-50 px-2.5 py-0.5 text-[11px] font-medium text-indigo-700">
                {locale === 'zh-CN'
                  ? `组合报表 · ${activeReportPublishedPanels.length} 图`
                  : `Report · ${activeReportPublishedPanels.length} charts`}
              </span>
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              {pipelines.length > 0 && onCreateReport && (
                <button
                  type="button"
                  onClick={onCreateReport}
                  className="cr-btn-sm"
                >
                  <Plus className="h-3.5 w-3.5 text-slate-500" />
                  {t('report.newBtn')}
                </button>
              )}
              {onEditReport && (
                <button
                  type="button"
                  onClick={() => onEditReport(activeReportSpec.name)}
                  className="cr-btn-sm"
                >
                  <Pencil className="h-3.5 w-3.5 text-slate-500" />
                  {t('report.editBtn')}
                </button>
              )}
              <span className="mx-0.5 h-4 w-px bg-slate-200" />
              <button
                type="button"
                onClick={() =>
                  loadReportGrid(selectedReport, {
                    start: reportStartDate,
                    end: reportEndDate,
                    rerun: true,
                  })
                }
                disabled={busy}
                className="cr-btn-sm"
              >
                <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${busy ? 'animate-spin' : ''}`} />
                {t('common.refresh')}
              </button>
              {canMediaPush ? (
                <>
                  <a
                    href={buildReportRenderURL(selectedReport, 'png', {
                      start: reportStartDate,
                      end: reportEndDate,
                      locale,
                    })}
                    target="_blank"
                    rel="noreferrer"
                    className="cr-btn-sm"
                  >
                    <FileImage className="h-3.5 w-3.5 text-slate-500" />
                    PNG
                  </a>
                  <a
                    href={buildReportRenderURL(selectedReport, 'pdf', {
                      start: reportStartDate,
                      end: reportEndDate,
                      locale,
                    })}
                    target="_blank"
                    rel="noreferrer"
                    className="cr-btn-sm"
                  >
                    <FileText className="h-3.5 w-3.5 text-slate-500" />
                    PDF
                  </a>
                </>
              ) : !hideProUI ? (
                <>
                  <button type="button" onClick={() => notifyProExport('PNG')} className="cr-btn-sm">
                    <FileImage className="h-3.5 w-3.5 text-slate-400" />
                    PNG
                    <span className="rounded bg-amber-50 px-1 py-px text-[11px] font-semibold text-amber-700">Pro</span>
                  </button>
                  <button type="button" onClick={() => notifyProExport('PDF')} className="cr-btn-sm">
                    <FileText className="h-3.5 w-3.5 text-slate-400" />
                    PDF
                    <span className="rounded bg-amber-50 px-1 py-px text-[11px] font-semibold text-amber-700">Pro</span>
                  </button>
                </>
              ) : null}
              <a
                href={buildReportFrameURL(selectedReport, {
                  start: reportStartDate,
                  end: reportEndDate,
                  locale,
                })}
                target="_blank"
                rel="noreferrer"
                className="cr-btn-sm"
              >
                <ExternalLink className="h-3.5 w-3.5 text-slate-500" />
                Frame
              </a>
            </div>
          </div>

          {/* Compact Date Range Filter Bar */}
          <div className="cr-card flex flex-wrap items-center justify-between gap-2.5 bg-slate-50/50 px-4 py-2.5 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 font-medium text-slate-500">
                <Calendar className="h-3.5 w-3.5 text-slate-400" />
                {t('dashboard.dateRange')}
              </span>
              <DatePicker
                value={reportStartDate}
                onChange={setReportStartDate}
                placeholder={t('dashboard.start')}
                ariaLabel={t('dashboard.start')}
                maxDate={reportEndDate || undefined}
                rangeStart={reportStartDate || undefined}
                rangeEnd={reportEndDate || undefined}
              />
              <span className="text-slate-500">–</span>
              <DatePicker
                value={reportEndDate}
                onChange={setReportEndDate}
                placeholder={t('dashboard.end')}
                ariaLabel={t('dashboard.end')}
                minDate={reportStartDate || undefined}
                rangeStart={reportStartDate || undefined}
                rangeEnd={reportEndDate || undefined}
              />
              <button
                type="button"
                onClick={() =>
                  loadReportGrid(selectedReport, {
                    start: reportStartDate,
                    end: reportEndDate,
                    rerun: true,
                  })
                }
                disabled={busy}
                className="cr-btn-primary !h-8 !px-3.5 !text-xs"
              >
                {t('dashboard.apply')}
              </button>
              {(reportStartDate || reportEndDate) && (
                <button
                  type="button"
                  onClick={() => {
                    setReportStartDate('');
                    setReportEndDate('');
                    loadReportGrid(selectedReport);
                  }}
                  disabled={busy}
                  className="cr-btn-sm !h-8"
                >
                  {t('dashboard.clear')}
                </button>
              )}
            </div>

            <div className="flex items-center gap-1">
              {([
                { days: 7, key: 'date.preset7d' as const },
                { days: 30, key: 'date.preset30d' as const },
                { days: 90, key: 'date.preset90d' as const },
              ]).map((preset) => (
                <button
                  key={preset.days}
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    const end = new Date();
                    const start = new Date();
                    start.setDate(end.getDate() - (preset.days - 1));
                    const sStr = formatLocalDate(start);
                    const eStr = formatLocalDate(end);
                    setReportStartDate(sStr);
                    setReportEndDate(eStr);
                    loadReportGrid(selectedReport, { start: sStr, end: eStr, rerun: true });
                  }}
                  className="cursor-pointer rounded-md border border-slate-200/80 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900 disabled:opacity-45"
                >
                  {t(preset.key)}
                </button>
              ))}
            </div>
          </div>

          {reportPreview && (
            <div className="grid grid-cols-12 gap-5">
              {reportPreview.panels
                .filter((p) => publishedPipelineIds.has(p.panel.pipeline_id))
                .map((p, idx) => {
                const span = Math.min(12, Math.max(4, p.panel.col_span || 6));
                const colClass =
                  span >= 12
                    ? 'col-span-12'
                    : span >= 8
                      ? 'col-span-12 lg:col-span-8'
                      : 'col-span-12 lg:col-span-6';
                return (
                  <section key={`${p.panel.pipeline_id}-${idx}`} className={`${colClass} cr-card p-5`}>
                    <div className="mb-3 flex items-center justify-between gap-2">
                      <h3 className="text-sm font-semibold text-slate-900">
                        {p.panel.title || resolveChartTitle(p.chart, p.panel.pipeline_id, locale)}
                      </h3>
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => onSelectTarget({ kind: 'pipeline', id: p.panel.pipeline_id })}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-slate-200/80 bg-white px-2 py-0.5 text-[11px] font-medium text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900"
                        >
                          <ArrowUpRight className="h-3 w-3 text-slate-400" />
                          {locale === 'zh-CN' ? '详情 / 数据表' : 'Details'}
                        </button>
                        <a
                          href={buildPreviewURL(p.panel.pipeline_id, {
                            start: reportStartDate,
                            end: reportEndDate,
                            format: 'csv',
                            locale,
                          })}
                          className="inline-flex items-center gap-1 rounded-md border border-slate-200/80 bg-white px-2 py-0.5 text-[11px] font-medium text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900"
                        >
                          <Download className="h-3 w-3 text-slate-400" />
                          CSV
                        </a>
                        <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-500">
                          {p.from_snapshot ? t('dashboard.snapshot') : t('dashboard.live')}
                        </span>
                      </div>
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
          )}
        </div>
      ) : (
        <div className="space-y-5">
          {parentReport && renderBreadcrumbSwitcher(parentReport)}

          {/* Single Independent Chart Header */}
          <div className={`flex flex-wrap justify-between gap-3 ${selectedPipeline?.description?.trim() ? 'items-end' : 'items-center'}`}>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                {renamingId === selectedId ? (
                  <div className="flex items-center gap-1.5">
                    <input
                      type="text"
                      value={renameDraft}
                      onChange={(e) => setRenameDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault();
                          saveRename(selectedId);
                        } else if (e.key === 'Escape') {
                          cancelRename();
                        }
                      }}
                      autoFocus
                      disabled={renamingBusy}
                      className="h-8 w-72 rounded-lg border border-slate-300 bg-white px-2.5 text-[16px] font-semibold text-slate-900 focus:border-slate-500 focus:outline-none"
                    />
                    <button
                      type="button"
                      onClick={() => saveRename(selectedId)}
                      disabled={renamingBusy || !renameDraft.trim()}
                      title={locale === 'zh-CN' ? '保存' : 'Save'}
                      className="cr-accent-bg cr-accent-bg-hover flex h-7 w-7 cursor-pointer items-center justify-center rounded-md transition-colors disabled:opacity-45"
                    >
                      <Check className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={cancelRename}
                      disabled={renamingBusy}
                      title={locale === 'zh-CN' ? '取消' : 'Cancel'}
                      className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </div>
                ) : (
                  <>
                    <h1 className="text-[20px] font-semibold tracking-tight text-slate-900">
                      {currentChartTitle}
                    </h1>
                    {selectedId && (
                      <button
                        type="button"
                        onClick={() => startRename(selectedId, currentChartTitle)}
                        title={locale === 'zh-CN' ? '重命名报表' : 'Rename chart'}
                        aria-label={locale === 'zh-CN' ? '重命名报表' : 'Rename chart'}
                        className="flex h-6 w-6 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-200/70 hover:text-slate-800"
                      >
                        <Pencil className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </>
                )}
                <span className="inline-flex items-center gap-1.5 rounded-md border border-slate-200/90 bg-white px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600 shadow-2xs">
                  <span className="h-1.5 w-1.5 shrink-0 rounded-full" style={{ backgroundColor: 'var(--cr-accent)' }} />
                  {activeProject}
                </span>
                {preview && (
                  <>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[11px] font-medium uppercase ${
                        preview.from_snapshot
                          ? 'bg-emerald-50 text-emerald-700'
                          : 'bg-blue-50 text-blue-700'
                      }`}
                    >
                      {preview.from_snapshot ? t('dashboard.snapshot') : t('dashboard.live')}
                    </span>
                    <span className="font-mono text-[11px] text-slate-500">
                      {locale === 'zh-CN' ? `${preview.result.row_count} 行` : `${preview.result.row_count} rows`}
                    </span>
                  </>
                )}
              </div>
              {selectedPipeline?.description?.trim() && (
                <p className="mt-0.5 text-[13px] text-slate-500">{selectedPipeline.description.trim()}</p>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              {pipelines.length > 0 && onCreateReport && (
                <button
                  type="button"
                  onClick={onCreateReport}
                  className="cr-btn-sm"
                >
                  <Plus className="h-3.5 w-3.5 text-slate-500" />
                  {t('report.newBtn')}
                </button>
              )}
              <SelectDropdown
                value={selectedRunId}
                onChange={(val) => {
                  setSelectedRunId(val);
                  loadPipelineView(selectedId, { runId: val || undefined });
                }}
                size="sm"
                icon={<History className="h-3.5 w-3.5" />}
                className="min-w-[170px]"
                options={[
                  { value: '', label: t('dashboard.latestSnapshot') },
                  ...succeededRuns.map((r) => ({
                    value: r.id,
                    label: t('dashboard.runOption', {
                      time: r.started_at.slice(0, 16).replace('T', ' '),
                      trigger: r.trigger,
                      count: r.row_count,
                    }),
                  })),
                ]}
              />
              <a
                href={buildPreviewURL(selectedId, {
                  runId: selectedRunId || undefined,
                  start: startDate,
                  end: endDate,
                  format: 'csv',
                  locale,
                })}
                className="cr-btn-sm"
              >
                <Download className="h-3.5 w-3.5 text-slate-500" />
                CSV
              </a>
              {canMediaPush ? (
                <>
                  <a
                    href={buildRenderURL(selectedId, 'png', {
                      runId: selectedRunId || undefined,
                      start: startDate,
                      end: endDate,
                      locale,
                    })}
                    target="_blank"
                    rel="noreferrer"
                    className="cr-btn-sm"
                  >
                    <FileImage className="h-3.5 w-3.5 text-slate-500" />
                    PNG
                  </a>
                  <a
                    href={buildRenderURL(selectedId, 'pdf', {
                      runId: selectedRunId || undefined,
                      start: startDate,
                      end: endDate,
                      locale,
                    })}
                    target="_blank"
                    rel="noreferrer"
                    className="cr-btn-sm"
                  >
                    <FileText className="h-3.5 w-3.5 text-slate-500" />
                    PDF
                  </a>
                </>
              ) : !hideProUI ? (
                <>
                  <button type="button" onClick={() => notifyProExport('PNG')} className="cr-btn-sm">
                    <FileImage className="h-3.5 w-3.5 text-slate-400" />
                    PNG
                    <span className="rounded bg-amber-50 px-1 py-px text-[11px] font-semibold text-amber-700">Pro</span>
                  </button>
                  <button type="button" onClick={() => notifyProExport('PDF')} className="cr-btn-sm">
                    <FileText className="h-3.5 w-3.5 text-slate-400" />
                    PDF
                    <span className="rounded bg-amber-50 px-1 py-px text-[11px] font-semibold text-amber-700">Pro</span>
                  </button>
                </>
              ) : null}
              <a
                href={buildFrameURL(selectedId, {
                  runId: selectedRunId || undefined,
                  start: startDate,
                  end: endDate,
                  locale,
                })}
                target="_blank"
                rel="noreferrer"
                className="cr-btn-sm"
              >
                <ExternalLink className="h-3.5 w-3.5 text-slate-500" />
                Frame
              </a>
              {onCreateReport && selectedId && (
                confirmDeletePipelineId === selectedId ? (
                  <div className="inline-flex items-center gap-1 rounded-lg border border-rose-200 bg-rose-50 px-1.5 py-0.5">
                    <button
                      type="button"
                      disabled={deletingPipeline}
                      onClick={() => handleDeletePipeline(selectedId)}
                      className="cursor-pointer rounded bg-rose-600 px-2 py-0.5 text-[11px] font-medium text-white transition-colors hover:bg-rose-700 disabled:opacity-60"
                    >
                      {deletingPipeline
                        ? locale === 'zh-CN' ? '删除中...' : 'Deleting...'
                        : locale === 'zh-CN' ? '确认删除' : 'Confirm'}
                    </button>
                    <button
                      type="button"
                      disabled={deletingPipeline}
                      onClick={() => setConfirmDeletePipelineId(null)}
                      className="cursor-pointer rounded px-1.5 py-0.5 text-[11px] font-medium text-slate-600 hover:bg-white"
                    >
                      {locale === 'zh-CN' ? '取消' : 'Cancel'}
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    onClick={() => setConfirmDeletePipelineId(selectedId)}
                    title={locale === 'zh-CN' ? '删除单图表' : 'Delete chart'}
                    className="cr-btn-sm !text-rose-600 hover:!border-rose-200 hover:!bg-rose-50"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    {locale === 'zh-CN' ? '删除' : 'Delete'}
                  </button>
                )
              )}
            </div>
          </div>

          {/* Compact Date Range Filter Bar */}
          <div className="cr-card flex flex-wrap items-center justify-between gap-2.5 bg-slate-50/50 px-4 py-2.5 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 font-medium text-slate-500">
                <Calendar className="h-3.5 w-3.5 text-slate-400" />
                {t('dashboard.dateRange')}
              </span>
              <DatePicker
                value={startDate}
                onChange={setStartDate}
                placeholder={t('dashboard.start')}
                ariaLabel={t('dashboard.start')}
                maxDate={endDate || undefined}
                rangeStart={startDate || undefined}
                rangeEnd={endDate || undefined}
              />
              <span className="text-slate-500">–</span>
              <DatePicker
                value={endDate}
                onChange={setEndDate}
                placeholder={t('dashboard.end')}
                ariaLabel={t('dashboard.end')}
                minDate={startDate || undefined}
                rangeStart={startDate || undefined}
                rangeEnd={endDate || undefined}
              />
              <button
                type="button"
                onClick={() => {
                  setSelectedRunId('');
                  loadPipelineView(selectedId, { start: startDate, end: endDate, rerun: true });
                }}
                disabled={busy}
                className="cr-btn-primary !h-8 !px-3.5 !text-xs"
              >
                {t('dashboard.apply')}
              </button>
              {(startDate || endDate) && (
                <button
                  type="button"
                  onClick={() => {
                    setStartDate('');
                    setEndDate('');
                    setSelectedRunId('');
                    loadPipelineView(selectedId);
                  }}
                  disabled={busy}
                  className="cr-btn-sm !h-8"
                >
                  {t('dashboard.clear')}
                </button>
              )}
            </div>

            <div className="flex items-center gap-1">
              {([
                { days: 7, key: 'date.preset7d' as const },
                { days: 30, key: 'date.preset30d' as const },
                { days: 90, key: 'date.preset90d' as const },
              ]).map((preset) => (
                <button
                  key={preset.days}
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    const end = new Date();
                    const start = new Date();
                    start.setDate(end.getDate() - (preset.days - 1));
                    const sStr = formatLocalDate(start);
                    const eStr = formatLocalDate(end);
                    setStartDate(sStr);
                    setEndDate(eStr);
                    setSelectedRunId('');
                    loadPipelineView(selectedId, { start: sStr, end: eStr, rerun: true });
                  }}
                  className="cursor-pointer rounded-md border border-slate-200/80 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900 disabled:opacity-45"
                >
                  {t(preset.key)}
                </button>
              ))}
            </div>
          </div>

          <section className="cr-card p-6">
            <div className="mb-4 flex items-center justify-end">
              <button
                type="button"
                onClick={() => setShowTable((s) => !s)}
                className="cursor-pointer text-xs font-medium text-blue-600 hover:underline"
              >
                {showTable ? t('dashboard.hideTable') : t('dashboard.showTable')}
              </button>
            </div>

            <ChartCanvas
              rows={preview?.result.preview_rows || []}
              columns={preview?.result.columns || []}
              chart={preview?.chart}
            />

            {showTable && preview && (
              <div className="mt-6 border-t border-slate-100 pt-4">
                <DataTable
                  columns={preview.result.columns}
                  rows={pagedRows}
                  chart={preview.chart}
                  pipelineId={selectedId}
                  onChartUpdated={(nextChart) =>
                    setPreview((prev) => (prev ? { ...prev, chart: nextChart } : prev))
                  }
                  onNotify={onNotify}
                  stickyHeader
                  maxHeightClass="max-h-[380px]"
                  rowKeyOffset={pageStart}
                />

                {totalTableRows > 0 && (
                  <div className="mt-3 flex flex-wrap items-center justify-between gap-3 text-xs text-slate-500">
                    <div className="flex items-center gap-3">
                      <span>
                        {t('dashboard.tableRange', {
                          from: pageStart + 1,
                          to: Math.min(pageStart + pageSize, totalTableRows),
                          total: totalTableRows,
                        })}
                      </span>
                      <SelectDropdown
                        value={String(pageSize)}
                        onChange={(v) => {
                          setPageSize(Number(v));
                          setTablePage(1);
                        }}
                        size="sm"
                        className="min-w-[96px]"
                        options={PAGE_SIZES.map((sz) => ({
                          value: String(sz),
                          label: t('dashboard.perPage', { size: sz }),
                        }))}
                      />
                    </div>

                    <div className="inline-flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setTablePage((p) => Math.max(1, p - 1))}
                        disabled={safePage <= 1}
                        className="cr-btn-sm"
                      >
                        <ChevronLeft className="h-3.5 w-3.5" />
                        {t('dashboard.prevPage')}
                      </button>
                      <span className="px-2 font-mono text-slate-600">
                        {safePage} / {totalPages}
                      </span>
                      <button
                        type="button"
                        onClick={() => setTablePage((p) => Math.min(totalPages, p + 1))}
                        disabled={safePage >= totalPages}
                        className="cr-btn-sm"
                      >
                        {t('dashboard.nextPage')}
                        <ChevronRight className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}
          </section>
        </div>
      )}

    </div>
  );
}
