import { useEffect, useMemo, useState } from 'react';
import {
  AlertCircle,
  ArrowRight,
  CheckCircle2,
  Columns2,
  Eye,
  FlaskConical,
  Layers,
  ListChecks,
  MinusCircle,
  Rocket,
  RotateCcw,
  Search,
  X,
  XCircle,
} from 'lucide-react';
import {
  api,
  BatchDeployResult,
  buildPreviewURL,
  formatPipelineLabel,
  hasProFeature,
  LicenseStatus,
  PipelineSummary,
  PipelineVersion,
  PreviewPayload,
  ReportSpecItem,
} from '../api';
import { ChartCanvas } from '../components/ChartCanvas';
import { CopyIdButton } from '../components/CopyIdButton';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';

interface ReleasesPageProps {
  activeProject: string;
  initialPipelineId?: string;
  initialCompareVersion?: number;
  pipelines: PipelineSummary[];
  reports?: ReportSpecItem[];
  licenseStatus?: LicenseStatus;
  hideProUI?: boolean;
  onGoToDryRun: () => void;
  onRefreshAll?: () => Promise<void> | void;
  onNotify: (msg: string) => void;
}

// Role scope: Release / Approver (`pipeline:approve`, `pipeline:rollback`) —
// in-page batch & report-scoped deploy, immutable version ledger, Active vs Draft diff, preview, approval, rejection, and rollback.
export function ReleasesPage({
  activeProject,
  initialPipelineId,
  initialCompareVersion,
  pipelines,
  reports = [],
  licenseStatus,
  hideProUI = false,
  onGoToDryRun,
  onRefreshAll,
  onNotify,
}: ReleasesPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';

  // Sidebar view mode: single/multi charts vs composite reports
  const [viewMode, setViewMode] = useState<'pipelines' | 'reports'>('pipelines');
  const [query, setQuery] = useState('');
  const [onlyChanged, setOnlyChanged] = useState(false);

  // Selected pipeline (in 'pipelines' mode) or report (in 'reports' mode)
  const [selectedId, setSelectedId] = useState<string>(initialPipelineId || '');
  const [selectedReportName, setSelectedReportName] = useState<string>('');
  const [versions, setVersions] = useState<PipelineVersion[]>([]);
  const [previewVer, setPreviewVer] = useState<number | null>(null);
  const [versionPreview, setVersionPreview] = useState<PreviewPayload | null>(null);

  // Side-by-side diff state
  const [compareVersion, setCompareVersion] = useState<number | null>(null);
  const [compareActive, setCompareActive] = useState<PreviewPayload | null>(null);
  const [compareDraft, setCompareDraft] = useState<PreviewPayload | null>(null);
  const [busy, setBusy] = useState(false);

  // Draft approval / rejection modal state
  const [reviewModal, setReviewModal] = useState<{ version: number; action: 'approve' | 'reject' } | null>(null);
  const [reviewComment, setReviewComment] = useState('');

  // In-page batch / report deploy state
  const [checkedIds, setCheckedIds] = useState<string[]>([]);
  const [batchDraft, setBatchDraft] = useState(false);
  const [batchBusy, setBatchBusy] = useState(false);
  const [batchResult, setBatchResult] = useState<BatchDeployResult | null>(null);

  const canDraftApproval = hasProFeature(licenseStatus, 'draft_approval');

  const pipelineById = useMemo(() => {
    const map = new Map<string, PipelineSummary>();
    for (const p of pipelines) {
      map.set(p.id, p);
    }
    return map;
  }, [pipelines]);

  const pendingPipelines = useMemo(
    () => pipelines.filter((p) => p.has_unreleased_changes !== false),
    [pipelines],
  );

  // Keep checkedIds strictly limited to currently pending pipelines
  const checkedPendingIds = useMemo(
    () =>
      checkedIds.filter((id) => {
        const p = pipelineById.get(id);
        return Boolean(p && p.has_unreleased_changes !== false);
      }),
    [checkedIds, pipelineById],
  );

  const filteredPipelines = useMemo(() => {
    const q = query.trim().toLowerCase();
    return [...pipelines]
      .filter((p) => {
        if (onlyChanged && p.has_unreleased_changes === false) return false;
        if (!q) return true;
        const label = formatPipelineLabel(p, locale, activeProject).toLowerCase();
        return label.includes(q) || p.id.toLowerCase().includes(q);
      })
      .sort((a, b) => {
        const aPending = a.has_unreleased_changes !== false ? 0 : 1;
        const bPending = b.has_unreleased_changes !== false ? 0 : 1;
        if (aPending !== bPending) return aPending - bPending;
        return formatPipelineLabel(a, locale, activeProject).localeCompare(
          formatPipelineLabel(b, locale, activeProject),
        );
      });
  }, [pipelines, query, onlyChanged, locale, activeProject]);

  const reportSummaries = useMemo(() => {
    return reports.map((rep) => {
      const uniqueIds: string[] = [];
      const seen = new Set<string>();
      for (const panel of rep.panels || []) {
        const pid = (panel.pipeline_id || '').trim();
        if (pid && !seen.has(pid)) {
          seen.add(pid);
          uniqueIds.push(pid);
        }
      }
      const pendingCount = uniqueIds.filter((pid) => {
        const p = pipelineById.get(pid);
        return !p || p.has_unreleased_changes !== false;
      }).length;
      return {
        report: rep,
        pipelineIds: uniqueIds,
        pendingCount,
      };
    });
  }, [reports, pipelineById]);

  const filteredReports = useMemo(() => {
    const q = query.trim().toLowerCase();
    return [...reportSummaries]
      .filter(({ report, pendingCount }) => {
        if (onlyChanged && pendingCount === 0) return false;
        if (!q) return true;
        return (
          (report.title || '').toLowerCase().includes(q) ||
          report.name.toLowerCase().includes(q)
        );
      })
      .sort((a, b) => {
        const aPending = a.pendingCount > 0 ? 0 : 1;
        const bPending = b.pendingCount > 0 ? 0 : 1;
        if (aPending !== bPending) return aPending - bPending;
        return (a.report.title || a.report.name).localeCompare(b.report.title || b.report.name);
      });
  }, [reportSummaries, query, onlyChanged]);

  const pendingReportCount = useMemo(
    () => reportSummaries.filter((r) => r.pendingCount > 0).length,
    [reportSummaries],
  );

  const selectedReportSummary = useMemo(
    () => reportSummaries.find((r) => r.report.name === selectedReportName) || null,
    [reportSummaries, selectedReportName],
  );

  // Apply deep-linked initialPipelineId only when the prop itself changes.
  useEffect(() => {
    if (initialPipelineId && pipelines.some((p) => p.id === initialPipelineId)) {
      setViewMode('pipelines');
      setSelectedId(initialPipelineId);
    }
  }, [initialPipelineId]);

  // Keep selectedId valid when pipelines load or change.
  useEffect(() => {
    if (pipelines.length === 0) {
      setSelectedId('');
      setVersions([]);
    } else if (!selectedId || !pipelines.some((p) => p.id === selectedId)) {
      setSelectedId(
        initialPipelineId && pipelines.some((p) => p.id === initialPipelineId)
          ? initialPipelineId
          : pipelines[0].id,
      );
    }
  }, [pipelines]);

  // Keep selectedReportName valid when reports load or change.
  useEffect(() => {
    if (reportSummaries.length === 0) {
      setSelectedReportName('');
    } else if (!selectedReportName || !reportSummaries.some((r) => r.report.name === selectedReportName)) {
      const firstPending = reportSummaries.find((r) => r.pendingCount > 0) || reportSummaries[0];
      setSelectedReportName(firstPending.report.name);
    }
  }, [reportSummaries]);

  const loadVersions = async (pid: string) => {
    if (!pid) return;
    try {
      const res = await api<{ items: PipelineVersion[] }>(
        `/api/v1/pipelines/${encodeURIComponent(pid)}/versions`,
      );
      setVersions(res.items || []);
    } catch (e) {
      onNotify((e as Error).message);
    }
  };

  useEffect(() => {
    if (selectedId) {
      setPreviewVer(null);
      setVersionPreview(null);
      setCompareVersion(null);
      loadVersions(selectedId);
    }
  }, [selectedId]);

  const handlePreviewVersion = async (ver: number) => {
    if (!selectedId) return;
    setBusy(true);
    try {
      const res = await api<PreviewPayload>(buildPreviewURL(selectedId, { version: ver, rerun: true }));
      setPreviewVer(ver);
      setVersionPreview(res);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleCompareVersion = async (ver: number) => {
    if (!selectedId) return;
    setBusy(true);
    try {
      const [activeRes, draftRes] = await Promise.all([
        api<PreviewPayload>(buildPreviewURL(selectedId, { rerun: true })).catch(() => null),
        api<PreviewPayload>(buildPreviewURL(selectedId, { version: ver, rerun: true })),
      ]);
      setCompareActive(activeRes);
      setCompareDraft(draftRes);
      setCompareVersion(ver);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (!initialCompareVersion || !selectedId || versions.length === 0) return;
    if (versions.some((v) => v.version === initialCompareVersion)) {
      void handleCompareVersion(initialCompareVersion);
    }
  }, [initialCompareVersion, selectedId, versions.length]);

  const handleActivateVersion = async (ver: number, comment?: string) => {
    if (!selectedId) return;
    setBusy(true);
    try {
      await api(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/versions/${ver}/activate`, {
        method: 'POST',
        body: JSON.stringify({ reviewed_by: 'admin', comment: comment || '' }),
      });
      setCompareVersion(null);
      setPreviewVer(null);
      setReviewModal(null);
      setReviewComment('');
      await loadVersions(selectedId);
      await onRefreshAll?.();
      onNotify(t('releases.notifyActivated', { version: ver, id: selectedId }));
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const handleRejectVersion = async (ver: number, comment?: string) => {
    if (!selectedId) return;
    setBusy(true);
    try {
      await api(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/versions/${ver}/reject`, {
        method: 'POST',
        body: JSON.stringify({ reviewed_by: 'admin', comment: comment || '' }),
      });
      setCompareVersion(null);
      setPreviewVer(null);
      setReviewModal(null);
      setReviewComment('');
      await loadVersions(selectedId);
      await onRefreshAll?.();
      onNotify(isZh ? `已驳回 ${selectedId} 的草稿 v${ver}` : `Rejected draft v${ver} of ${selectedId}`);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const toggleCheckedId = (pid: string) => {
    setCheckedIds((prev) =>
      prev.includes(pid) ? prev.filter((id) => id !== pid) : [...prev, pid],
    );
  };

  const runBatchDeploy = async (opts: { reportName?: string; pipelineIds?: string[]; force?: boolean }) => {
    const payload: Record<string, unknown> = {
      draft: batchDraft && canDraftApproval,
      force: Boolean(opts.force),
    };
    if (opts.reportName) {
      payload.report_name = opts.reportName;
    } else if (opts.pipelineIds && opts.pipelineIds.length > 0) {
      payload.pipeline_ids = opts.pipelineIds;
    } else {
      return;
    }

    setBatchBusy(true);
    try {
      const res = await api<BatchDeployResult>('/api/v1/pipelines/deploy-batch', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setBatchResult(res);
      const deployedSet = new Set(
        res.items.filter((it) => it.status === 'deployed').map((it) => it.pipeline_id),
      );
      if (deployedSet.size > 0) {
        setCheckedIds((prev) => prev.filter((id) => !deployedSet.has(id)));
      }
      await onRefreshAll?.();
      if (selectedId) {
        await loadVersions(selectedId);
      }
      if (res.failed > 0) {
        onNotify(
          isZh
            ? `批量发布完成：成功 ${res.deployed} 个，跳过 ${res.skipped} 个，失败 ${res.failed} 个`
            : `Batch deploy finished: ${res.deployed} deployed, ${res.skipped} skipped, ${res.failed} failed`,
        );
      } else if (res.deployed > 0) {
        onNotify(
          isZh
            ? `已发布 ${res.deployed} 个图表${res.skipped > 0 ? `（${res.skipped} 个无变更跳过）` : ''}`
            : `Published ${res.deployed} pipeline(s)${res.skipped > 0 ? ` (${res.skipped} unchanged skipped)` : ''}`,
        );
      } else {
        onNotify(
          isZh
            ? `所选 ${res.skipped} 个图表均无变更，无需重复发布`
            : `All ${res.skipped} selected pipeline(s) are already up to date`,
        );
      }
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBatchBusy(false);
    }
  };

  const statusLabel = (status: string) => {
    if (status === 'active') return t('releases.statusActive');
    if (status === 'draft') return t('releases.statusDraft');
    if (status === 'rejected') return isZh ? '已驳回' : 'Rejected';
    return t('releases.statusArchived');
  };

  const renderPipelineStateBadge = (p?: PipelineSummary) => {
    if (!p) {
      return (
        <span className="shrink-0 rounded-full bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-rose-700 ring-1 ring-rose-200/80">
          {isZh ? '未找到' : 'Missing'}
        </span>
      );
    }
    const pending = p.has_unreleased_changes !== false;
    const ver = p.active_version || p.latest_version || 0;
    if (pending) {
      return (
        <span className="shrink-0 rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800 ring-1 ring-amber-200/80">
          {ver > 0
            ? isZh ? `已改·v${ver}` : `Mod·v${ver}`
            : isZh ? '未发布' : 'Unreleased'}
        </span>
      );
    }
    return (
      <span className="shrink-0 rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
        {`v${ver}`}
      </span>
    );
  };

  const blockedFailedIds = useMemo(() => {
    if (!batchResult) return [];
    return batchResult.items
      .filter((it) => it.status === 'failed' && it.audit?.blocked)
      .map((it) => it.pipeline_id);
  }, [batchResult]);

  const activePipeline = pipelines.find((p) => p.id === selectedId);
  const activePipelinePending = Boolean(activePipeline && activePipeline.has_unreleased_changes !== false);

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('releases.title')}
        scope={{ kind: 'project', name: activeProject }}
        actions={
          <div className="flex items-center gap-2">
            {pendingPipelines.length > 0 && (
              <button
                type="button"
                disabled={batchBusy}
                onClick={() => runBatchDeploy({ pipelineIds: pendingPipelines.map((p) => p.id) })}
                className={
                  checkedPendingIds.length > 0 ||
                  (viewMode === 'reports' && (selectedReportSummary?.pendingCount ?? 0) > 0)
                    ? 'cr-btn-secondary'
                    : 'cr-btn-primary'
                }
              >
                <Rocket className="h-3.5 w-3.5" />
                <span>
                  {batchBusy
                    ? isZh ? '发布中...' : 'Deploying...'
                    : isZh
                      ? `发布全部变更 (${pendingPipelines.length})`
                      : `Deploy All Changed (${pendingPipelines.length})`}
                </span>
              </button>
            )}
            <button type="button" onClick={onGoToDryRun} className="cr-btn-secondary">
              <FlaskConical className="h-3.5 w-3.5 text-slate-500" />
              {t('releases.newViaDryRun')}
            </button>
          </div>
        }
      />

      <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
        {/* Left Sidebar: Native In-Page Switcher (By Chart with multi-select checkboxes / By Report) */}
        {(pipelines.length > 0 || reportSummaries.length > 0) && (
          <aside className="cr-card flex w-full shrink-0 flex-col overflow-hidden lg:sticky lg:top-0 lg:max-h-[calc(100vh-11rem)] lg:w-72">
            <div className="space-y-2 border-b border-slate-100 bg-slate-50/60 p-3">
              {/* By Chart / By Report Switcher */}
              {reportSummaries.length > 0 && (
                <div className="cr-segmented w-full">
                  <button
                    type="button"
                    onClick={() => setViewMode('pipelines')}
                    className={`cr-segmented-item inline-flex flex-1 items-center justify-center gap-1 ${
                      viewMode === 'pipelines' ? 'cr-segmented-item-active' : ''
                    }`}
                  >
                    <ListChecks className="h-3 w-3" />
                    {isZh ? `按图表 (${pipelines.length})` : `Charts (${pipelines.length})`}
                  </button>
                  <button
                    type="button"
                    onClick={() => setViewMode('reports')}
                    className={`cr-segmented-item inline-flex flex-1 items-center justify-center gap-1 ${
                      viewMode === 'reports' ? 'cr-segmented-item-active' : ''
                    }`}
                  >
                    <Layers className="h-3 w-3" />
                    {isZh ? `按报表 (${reportSummaries.length})` : `Reports (${reportSummaries.length})`}
                  </button>
                </div>
              )}

              {/* Search Input */}
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={
                    viewMode === 'reports'
                      ? isZh ? '搜索组合报表...' : 'Filter reports...'
                      : isZh ? '搜索报表名称或 ID...' : 'Filter pipelines...'
                  }
                  className="h-8 w-full rounded-lg border border-slate-200/90 bg-white pl-8 pr-7 text-[12px] text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:outline-none"
                />
                {query && (
                  <button
                    type="button"
                    onClick={() => setQuery('')}
                    className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

              {/* All / Changed Filter */}
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  onClick={() => setOnlyChanged(false)}
                  className={`flex-1 cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors ${
                    !onlyChanged
                      ? 'cr-accent-bg shadow-2xs'
                      : 'bg-white text-slate-600 ring-1 ring-slate-200/80 hover:text-slate-900'
                  }`}
                >
                  {isZh
                    ? `全部 (${viewMode === 'reports' ? reportSummaries.length : pipelines.length})`
                    : `All (${viewMode === 'reports' ? reportSummaries.length : pipelines.length})`}
                </button>
                <button
                  type="button"
                  onClick={() => setOnlyChanged(true)}
                  className={`inline-flex flex-1 cursor-pointer items-center justify-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium transition-colors ${
                    onlyChanged
                      ? 'bg-amber-600 text-white shadow-2xs'
                      : 'bg-white text-slate-600 ring-1 ring-slate-200/80 hover:text-slate-900'
                  }`}
                >
                  {(viewMode === 'reports' ? pendingReportCount : pendingPipelines.length) > 0 && !onlyChanged && (
                    <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
                  )}
                  {isZh
                    ? `有变更 (${viewMode === 'reports' ? pendingReportCount : pendingPipelines.length})`
                    : `Changed (${viewMode === 'reports' ? pendingReportCount : pendingPipelines.length})`}
                </button>
              </div>
            </div>

            {/* List Body */}
            <div className="flex-1 overflow-y-auto p-2.5">
              {viewMode === 'reports' ? (
                filteredReports.length === 0 ? (
                  <div className="px-3 py-8 text-center text-xs text-slate-500">
                    {onlyChanged
                      ? isZh ? '所有组合报表均已同步线上' : 'All reports are synced'
                      : isZh ? '无匹配组合报表' : 'No matching reports'}
                  </div>
                ) : (
                  <div className="space-y-1">
                    {filteredReports.map(({ report, pipelineIds, pendingCount }) => {
                      const isSelected = report.name === selectedReportName;
                      return (
                        <button
                          key={report.name}
                          type="button"
                          onClick={() => {
                            setSelectedReportName(report.name);
                            setBatchResult(null);
                          }}
                          className={`group relative flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition-colors ${
                            isSelected
                              ? 'bg-slate-900/[0.06] text-slate-950'
                              : 'text-slate-700 hover:bg-slate-50 hover:text-slate-950'
                          }`}
                        >
                          {isSelected && (
                            <span className="cr-accent-bar absolute bottom-1.5 left-0 top-1.5 w-0.5 rounded-r" />
                          )}
                          <div className="min-w-0">
                            <div
                              className={`truncate text-[13px] leading-snug ${
                                isSelected ? 'font-semibold text-slate-950' : 'font-medium text-slate-800'
                              }`}
                            >
                              {report.title || report.name}
                            </div>
                            <div className="truncate font-mono text-[11px] text-slate-500">
                              {isZh ? `${pipelineIds.length} 张图表` : `${pipelineIds.length} charts`}
                            </div>
                          </div>
                          <span
                            className={`shrink-0 rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none ${
                              pendingCount > 0
                                ? 'bg-amber-50 text-amber-800 ring-1 ring-amber-200/80'
                                : 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                            }`}
                          >
                            {pendingCount > 0
                              ? isZh ? `${pendingCount} 待发` : `${pendingCount} mod`
                              : isZh ? '已同步' : 'Synced'}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                )
              ) : filteredPipelines.length === 0 ? (
                <div className="px-3 py-8 text-center text-xs text-slate-500">
                  {onlyChanged
                    ? isZh ? '所有报表均已同步线上' : 'All pipelines are synced'
                    : isZh ? '无匹配报表' : 'No matching pipelines'}
                </div>
              ) : (
                <div className="space-y-1">
                  {filteredPipelines.map((p) => {
                    const isSelected = p.id === selectedId;
                    const pending = p.has_unreleased_changes !== false;
                    const checked = pending && checkedPendingIds.includes(p.id);
                    const label = formatPipelineLabel(p, locale, activeProject);

                    return (
                      <div
                        key={p.id}
                        className={`group relative flex w-full items-center gap-2 rounded-lg px-2.5 py-2 transition-colors ${
                          isSelected
                            ? 'bg-slate-900/[0.06] text-slate-950'
                            : 'text-slate-700 hover:bg-slate-50 hover:text-slate-950'
                        }`}
                      >
                        {isSelected && (
                          <span className="cr-accent-bar absolute bottom-1.5 left-0 top-1.5 w-0.5 rounded-r" />
                        )}
                        {pendingPipelines.length > 0 && (
                          <input
                            type="checkbox"
                            checked={checked}
                            disabled={!pending || batchBusy}
                            aria-label={isZh ? `选择发布 ${label}` : `Select ${label}`}
                            title={
                              pending
                                ? isZh ? '勾选参与批量发布' : 'Select for batch deploy'
                                : isZh ? '已与线上同步，无需重复发布' : 'Already synced with production'
                            }
                            onChange={() => toggleCheckedId(p.id)}
                            className="h-3.5 w-3.5 shrink-0 cursor-pointer rounded border-slate-300 text-slate-900 focus:ring-slate-400 disabled:cursor-not-allowed disabled:opacity-30"
                          />
                        )}
                        <button
                          type="button"
                          onClick={() => setSelectedId(p.id)}
                          title={`${label} (${p.id})`}
                          className="flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-2 text-left"
                        >
                          <span
                            className={`min-w-0 truncate text-[13px] leading-snug ${
                              isSelected ? 'font-semibold text-slate-950' : 'font-medium text-slate-800'
                            }`}
                          >
                            {label}
                          </span>
                          {renderPipelineStateBadge(p)}
                        </button>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Bottom In-Page Batch Action Bar (only shown in 'pipelines' mode when pending changes exist) */}
            {viewMode === 'pipelines' && pendingPipelines.length > 0 && (
              <div className="space-y-2 border-t border-slate-100 bg-slate-50/80 p-2.5">
                <div className="flex items-center justify-between text-[11px]">
                  <button
                    type="button"
                    disabled={batchBusy}
                    onClick={() => {
                      if (checkedPendingIds.length === pendingPipelines.length) {
                        setCheckedIds([]);
                      } else {
                        setCheckedIds(pendingPipelines.map((p) => p.id));
                      }
                    }}
                    className="cursor-pointer font-medium text-slate-600 hover:text-slate-900"
                  >
                    {checkedPendingIds.length === pendingPipelines.length
                      ? isZh ? '取消全选' : 'Clear all'
                      : isZh ? `全选待变更 (${pendingPipelines.length})` : `Select changed (${pendingPipelines.length})`}
                  </button>
                  {canDraftApproval && !hideProUI && (
                    <label className="inline-flex cursor-pointer items-center gap-1 text-slate-500">
                      <input
                        type="checkbox"
                        checked={batchDraft}
                        disabled={batchBusy}
                        onChange={(e) => setBatchDraft(e.target.checked)}
                        className="h-3 w-3 rounded border-slate-300 text-slate-900"
                      />
                      <span>{isZh ? '草稿' : 'Draft'}</span>
                    </label>
                  )}
                </div>
                {checkedPendingIds.length > 0 && (
                  <button
                    type="button"
                    disabled={batchBusy}
                    onClick={() => runBatchDeploy({ pipelineIds: checkedPendingIds })}
                    className="cr-btn-primary !h-8 w-full justify-center !text-xs"
                  >
                    <Rocket className="h-3.5 w-3.5" />
                    {batchBusy
                      ? isZh ? '发布中...' : 'Deploying...'
                      : isZh
                        ? `批量发布所选 (${checkedPendingIds.length})`
                        : `Deploy Selected (${checkedPendingIds.length})`}
                  </button>
                )}
              </div>
            )}
          </aside>
        )}

        {/* Right Detail Panel */}
        <div className="min-w-0 flex-1 space-y-5">
          {/* Inline Batch Deploy Result Banner */}
          {batchResult && (
            <section className="cr-card border-slate-200/90 bg-slate-50/50 p-4">
              <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2 text-xs font-semibold text-slate-800">
                  <span>{isZh ? '批量发布结果' : 'Batch Deploy Result'}</span>
                  <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                    {isZh ? `已发布 ${batchResult.deployed}` : `Deployed ${batchResult.deployed}`}
                  </span>
                  {batchResult.skipped > 0 && (
                    <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
                      {isZh ? `无变更跳过 ${batchResult.skipped}` : `Skipped ${batchResult.skipped}`}
                    </span>
                  )}
                  {batchResult.failed > 0 && (
                    <span className="rounded-full bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-rose-700 ring-1 ring-rose-200/80">
                      {isZh ? `失败 ${batchResult.failed}` : `Failed ${batchResult.failed}`}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  {blockedFailedIds.length > 0 && (
                    <button
                      type="button"
                      disabled={batchBusy}
                      onClick={() => runBatchDeploy({ pipelineIds: blockedFailedIds, force: true })}
                      className="cr-btn-sm border-amber-300 bg-amber-50 text-amber-800 hover:bg-amber-100"
                    >
                      {isZh
                        ? `忽略审计强制发布失败项 (${blockedFailedIds.length})`
                        : `Force deploy blocked (${blockedFailedIds.length})`}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setBatchResult(null)}
                    aria-label={t('common.close')}
                    className="cursor-pointer rounded-md p-1 text-slate-400 hover:bg-slate-200/60 hover:text-slate-700"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
              <div className="divide-y divide-slate-200/60 rounded-xl border border-slate-200/70 bg-white px-3">
                {batchResult.items.map((item) => {
                  const p = pipelineById.get(item.pipeline_id);
                  const label = p ? formatPipelineLabel(p, locale, activeProject) : item.pipeline_id;
                  return (
                    <div key={item.pipeline_id} className="flex items-start justify-between gap-3 py-2 text-xs">
                      <div className="flex min-w-0 items-start gap-2">
                        {item.status === 'deployed' ? (
                          <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
                        ) : item.status === 'skipped' ? (
                          <MinusCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-slate-400" />
                        ) : (
                          <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-600" />
                        )}
                        <div className="min-w-0">
                          <div className="truncate font-medium text-slate-800">{label}</div>
                          {item.error && <div className="mt-0.5 text-[11px] text-rose-600">{item.error}</div>}
                        </div>
                      </div>
                      <span className="shrink-0 font-mono text-[11px] text-slate-500">
                        {item.status === 'deployed'
                          ? `v${item.version}${item.version_status === 'draft' ? (isZh ? ' 草稿' : ' draft') : ''}`
                          : item.status === 'skipped'
                            ? isZh ? `无变更 (v${item.version})` : `Unchanged (v${item.version})`
                            : isZh ? '失败' : 'Failed'}
                      </span>
                    </div>
                  );
                })}
              </div>
            </section>
          )}

          {viewMode === 'reports' ? (
            /* Composite Report Release View (In-Page) */
            <section className="cr-card p-6">
              {!selectedReportSummary ? (
                <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 px-6 py-12 text-center text-xs text-slate-500">
                  {isZh ? '当前项目暂无组合报表' : 'No composite reports in this project'}
                </div>
              ) : (
                <>
                  <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <h2 className="truncate text-[15px] font-semibold text-slate-900">
                          {selectedReportSummary.report.title || selectedReportSummary.report.name}
                        </h2>
                        <CopyIdButton id={selectedReportSummary.report.name} onNotify={onNotify} />
                      </div>
                      <p className="mt-0.5 text-xs text-slate-500">
                        {isZh
                          ? `${selectedReportSummary.pipelineIds.length} 张子图`
                          : `${selectedReportSummary.pipelineIds.length} charts`}
                      </p>
                    </div>
                    <div className="flex items-center gap-3">
                      {canDraftApproval && !hideProUI && selectedReportSummary.pendingCount > 0 && (
                        <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-600">
                          <input
                            type="checkbox"
                            checked={batchDraft}
                            disabled={batchBusy}
                            onChange={(e) => setBatchDraft(e.target.checked)}
                            className="h-3.5 w-3.5 rounded border-slate-300 text-slate-900"
                          />
                          <span>{isZh ? '提交为审批草稿' : 'Submit as drafts'}</span>
                        </label>
                      )}
                      <button
                        type="button"
                        disabled={batchBusy || selectedReportSummary.pendingCount === 0}
                        onClick={() => runBatchDeploy({ reportName: selectedReportSummary.report.name })}
                        className="cr-btn-primary !h-8 !text-xs"
                      >
                        <Rocket className="h-3.5 w-3.5" />
                        {batchBusy
                          ? isZh ? '发布中...' : 'Deploying...'
                          : selectedReportSummary.pendingCount === 0
                            ? isZh ? '已同步' : 'Synced'
                            : isZh
                              ? `发布报表 (${selectedReportSummary.pendingCount})`
                              : `Deploy (${selectedReportSummary.pendingCount})`}
                      </button>
                    </div>
                  </div>

                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-100 text-[11px] uppercase tracking-wider text-slate-500">
                        <tr>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{isZh ? '子图名称' : 'Chart'}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{isZh ? '当前线上版本' : 'Active Version'}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{isZh ? '发布状态' : 'Sync Status'}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 text-right font-medium">{t('releases.colActions')}</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100">
                        {selectedReportSummary.pipelineIds.map((pid) => {
                          const p = pipelineById.get(pid);
                          const pending = !p || p.has_unreleased_changes !== false;
                          return (
                            <tr key={pid} className="hover:bg-slate-50/60">
                              <td className="px-3 py-3">
                                <div className="font-medium text-slate-900">
                                  {p ? formatPipelineLabel(p, locale, activeProject) : pid}
                                </div>
                                <div className="font-mono text-[11px] text-slate-500">{pid}</div>
                              </td>
                              <td className="whitespace-nowrap px-3 py-3 font-mono text-slate-600">
                                {p?.active_version ? `v${p.active_version}` : '-'}
                              </td>
                              <td className="whitespace-nowrap px-3 py-3">{renderPipelineStateBadge(p)}</td>
                              <td className="whitespace-nowrap px-3 py-3 text-right">
                                <div className="inline-flex items-center gap-1.5">
                                  {p && pending && (
                                    <button
                                      type="button"
                                      disabled={batchBusy}
                                      onClick={() => runBatchDeploy({ pipelineIds: [pid] })}
                                      className="cr-btn-sm"
                                    >
                                      <Rocket className="h-3 w-3 text-slate-500" />
                                      {isZh ? '发布此图' : 'Deploy'}
                                    </button>
                                  )}
                                  {p && (
                                    <button
                                      type="button"
                                      onClick={() => {
                                        setSelectedId(pid);
                                        setViewMode('pipelines');
                                      }}
                                      className="cr-btn-sm"
                                    >
                                      {isZh ? '版本记录' : 'Versions'}
                                      <ArrowRight className="h-3 w-3" />
                                    </button>
                                  )}
                                </div>
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                  </div>
                </>
              )}
            </section>
          ) : (
            <>
              {/* Side-by-Side Diff Panel */}
              {compareVersion && compareDraft && (
                <section className="rounded-xl border border-amber-200/80 bg-amber-50/40 p-6">
                  <div className="mb-4 flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <Columns2 className="h-4 w-4 text-amber-700" />
                      <h3 className="text-[14px] font-semibold text-slate-900">
                        {t('releases.compareTitle', { version: compareVersion })}
                      </h3>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => handleActivateVersion(compareVersion)}
                        disabled={busy}
                        className="cr-btn-sm-primary"
                      >
                        {t('releases.approveActivate', { version: compareVersion })}
                      </button>
                      <button type="button" onClick={() => setCompareVersion(null)} className="cr-btn-sm">
                        {t('common.close')}
                      </button>
                    </div>
                  </div>
                  <div className="grid gap-4 lg:grid-cols-2">
                    <div className="cr-card p-4">
                      {compareActive ? (
                        <>
                          <div className="mb-2 text-xs font-semibold text-slate-600">
                            {t('releases.currentActive', { count: compareActive.result.row_count })}
                          </div>
                          <ChartCanvas
                            rows={compareActive.result.preview_rows || []}
                            columns={compareActive.result.columns || []}
                            chart={compareActive.chart}
                            height={240}
                          />
                        </>
                      ) : (
                        <div className="flex h-[260px] items-center justify-center text-xs text-slate-500">
                          {isZh ? '暂无当前线上生效版本' : 'No active production version yet'}
                        </div>
                      )}
                    </div>
                    <div className="rounded-xl border border-amber-300 bg-white p-4">
                      <div className="mb-2 text-xs font-semibold text-amber-800">
                        {t('releases.candidate', { version: compareVersion, count: compareDraft.result.row_count })}
                      </div>
                      <ChartCanvas
                        rows={compareDraft.result.preview_rows || []}
                        columns={compareDraft.result.columns || []}
                        chart={compareDraft.chart}
                        height={240}
                      />
                    </div>
                  </div>
                </section>
              )}

              {/* Single Version Preview */}
              {previewVer && versionPreview && (
                <section className="cr-card p-6">
                  <div className="mb-3 flex items-center justify-between">
                    <h3 className="text-[14px] font-semibold text-slate-900">
                      {t('releases.previewTitle', { version: previewVer, count: versionPreview.result.row_count })}
                    </h3>
                    <button type="button" onClick={() => setPreviewVer(null)} className="cr-btn-sm">
                      {t('common.close')}
                    </button>
                  </div>
                  <ChartCanvas
                    rows={versionPreview.result.preview_rows || []}
                    columns={versionPreview.result.columns || []}
                    chart={versionPreview.chart}
                    height={260}
                  />
                </section>
              )}

              {/* Full-Width Immutable Versions Table */}
              <section className="cr-card p-6">
                <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <h2 className="truncate text-[14px] font-semibold text-slate-900">
                      {t('releases.tableTitle')}
                      <span className="text-slate-600">
                        {activePipeline
                          ? formatPipelineLabel(activePipeline, locale, activeProject)
                          : selectedId || '-'}
                      </span>
                    </h2>
                    {selectedId && <CopyIdButton id={selectedId} onNotify={onNotify} />}
                  </div>
                  <div className="flex items-center gap-2.5">
                    {activePipelinePending && selectedId && (
                      <button
                        type="button"
                        disabled={batchBusy}
                        onClick={() => runBatchDeploy({ pipelineIds: [selectedId] })}
                        className="cr-btn-sm"
                      >
                        <Rocket className="h-3 w-3 text-slate-500" />
                        {isZh ? '发布当前变更' : 'Deploy Changes'}
                      </button>
                    )}
                    <span className="shrink-0 text-xs text-slate-500">
                      {t('releases.versionCount', { count: versions.length })}
                    </span>
                  </div>
                </div>

                {versions.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 px-6 py-12 text-center">
                    <p className="text-[13px] text-slate-500">
                      {t('releases.emptyPrefix')}
                      <strong>{t('releases.emptyDryRun')}</strong>
                      {t('releases.emptySuffix')}
                      <code className="rounded bg-white px-1.5 py-0.5 font-mono text-xs text-slate-700 ring-1 ring-slate-200">
                        chartrun deploy
                      </code>
                      .
                    </p>

                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-100 text-[11px] uppercase tracking-wider text-slate-500">
                        <tr>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('releases.colVersion')}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('releases.colStatus')}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('releases.colChecksum')}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('releases.colDeployedBy')}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('releases.colCreated')}</th>
                          <th className="whitespace-nowrap px-3 py-2.5 text-right font-medium">{t('releases.colActions')}</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100">
                        {versions.map((v) => (
                          <tr key={v.id} className="hover:bg-slate-50/60">
                            <td className="whitespace-nowrap px-3 py-3 font-mono font-semibold text-slate-900">v{v.version}</td>
                            <td className="px-3 py-3">
                              <div className="flex flex-col gap-1">
                                <span
                                  className={`inline-flex w-fit rounded-full px-2 py-0.5 text-[11px] font-medium uppercase ${
                                    v.status === 'active'
                                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                                      : v.status === 'draft'
                                        ? 'bg-amber-50 text-amber-800 ring-1 ring-amber-200/70'
                                        : v.status === 'rejected'
                                          ? 'bg-rose-50 text-rose-700 ring-1 ring-rose-200/70'
                                          : 'bg-slate-100 text-slate-600'
                                  }`}
                                >
                                  {statusLabel(v.status)}
                                </span>
                                {(v.reviewed_by || v.review_comment) && (
                                  <span className="max-w-[200px] truncate text-[11px] text-slate-500" title={`${v.reviewed_by || ''}: ${v.review_comment || ''}`}>
                                    {v.reviewed_by ? `${v.reviewed_by}` : ''}
                                    {v.reviewed_by && v.review_comment ? ' · ' : ''}
                                    {v.review_comment || ''}
                                  </span>
                                )}
                              </div>
                            </td>
                            <td className="whitespace-nowrap px-3 py-3 font-mono text-slate-500">{v.checksum}</td>
                            <td className="whitespace-nowrap px-3 py-3 text-slate-600">{v.created_by || '-'}</td>
                            <td className="whitespace-nowrap px-3 py-3 font-mono text-slate-500" title={v.created_at}>
                              {v.created_at.slice(0, 19).replace('T', ' ')}
                            </td>
                            <td className="whitespace-nowrap px-3 py-3 text-right">
                              <div className="inline-flex items-center gap-1.5">
                                <button
                                  type="button"
                                  onClick={() => handlePreviewVersion(v.version)}
                                  disabled={busy}
                                  className="cr-btn-sm"
                                >
                                  <Eye className="h-3 w-3" />
                                  {t('releases.preview')}
                                </button>
                                {v.status !== 'active' && v.status !== 'rejected' && (
                                  <>
                                    <button
                                      type="button"
                                      onClick={() => handleCompareVersion(v.version)}
                                      disabled={busy}
                                      className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-amber-200 bg-amber-50/70 px-2.5 text-[12px] font-medium text-amber-800 hover:bg-amber-100/80 disabled:opacity-45"
                                    >
                                      <Columns2 className="h-3 w-3" />
                                      {t('releases.diff')}
                                    </button>
                                    {v.status === 'draft' ? (
                                      <>
                                        <button
                                          type="button"
                                          onClick={() => {
                                            setReviewComment('');
                                            setReviewModal({ version: v.version, action: 'approve' });
                                          }}
                                          disabled={busy}
                                          className="cr-btn-sm-primary"
                                        >
                                          <CheckCircle2 className="h-3 w-3" />
                                          {t('releases.approve')}
                                        </button>
                                        <button
                                          type="button"
                                          onClick={() => {
                                            setReviewComment('');
                                            setReviewModal({ version: v.version, action: 'reject' });
                                          }}
                                          disabled={busy}
                                          className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-rose-200 bg-rose-50/70 px-2.5 text-[12px] font-medium text-rose-700 hover:bg-rose-100/80 disabled:opacity-45"
                                        >
                                          <XCircle className="h-3 w-3" />
                                          {isZh ? '驳回' : 'Reject'}
                                        </button>
                                      </>
                                    ) : (
                                      <button
                                        type="button"
                                        onClick={() => handleActivateVersion(v.version)}
                                        disabled={busy}
                                        className="cr-btn-sm-primary"
                                      >
                                        <RotateCcw className="h-3 w-3" />
                                        {t('releases.rollback')}
                                      </button>
                                    )}
                                  </>
                                )}
                              </div>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            </>
          )}
        </div>
      </div>

      {reviewModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-[1px]">
          <div className="w-full max-w-md rounded-xl border border-slate-200 bg-white p-5 shadow-2xl">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-[15px] font-semibold text-slate-900">
                {reviewModal.action === 'approve'
                  ? isZh ? `审批通过并激活 v${reviewModal.version}` : `Approve & Activate v${reviewModal.version}`
                  : isZh ? `驳回草稿 v${reviewModal.version}` : `Reject Draft v${reviewModal.version}`}
              </h3>
              <button
                type="button"
                onClick={() => setReviewModal(null)}
                className="cursor-pointer rounded-md p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <p className="mb-3 text-xs text-slate-500">
              {reviewModal.action === 'approve'
                ? isZh
                  ? '审批通过后该版本将立即生效为生产版本，并记入审计日志。'
                  : 'Approving activates this version in production and records an audit log.'
                : isZh
                  ? '驳回后该草稿将标记为已驳回，不会影响当前生效版本。'
                  : 'Rejecting marks this draft as rejected without changing the active version.'}
            </p>
            <div className="mb-4">
              <label className="cr-label">{isZh ? '审批意见（可选）' : 'Review comment (optional)'}</label>
              <textarea
                rows={3}
                value={reviewComment}
                onChange={(e) => setReviewComment(e.target.value)}
                placeholder={isZh ? '例如：指标口径已核对，允许上线 / 缺少日期过滤条件请修改' : 'Optional note for audit trail...'}
                className="w-full rounded-lg border border-slate-200 bg-white p-2.5 text-xs text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:outline-none"
                autoFocus
              />
            </div>
            <div className="flex items-center justify-end gap-2">
              <button type="button" onClick={() => setReviewModal(null)} className="cr-btn-secondary !h-8 !text-xs">
                {isZh ? '取消' : 'Cancel'}
              </button>
              {reviewModal.action === 'approve' ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => handleActivateVersion(reviewModal.version, reviewComment)}
                  className="cr-btn-primary !h-8 !text-xs"
                >
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  {isZh ? '确认通过' : 'Approve'}
                </button>
              ) : (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => handleRejectVersion(reviewModal.version, reviewComment)}
                  className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg bg-rose-600 px-3 text-xs font-medium text-white shadow-xs transition-colors hover:bg-rose-700 disabled:opacity-50"
                >
                  <XCircle className="h-3.5 w-3.5" />
                  {isZh ? '确认驳回' : 'Reject'}
                </button>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
