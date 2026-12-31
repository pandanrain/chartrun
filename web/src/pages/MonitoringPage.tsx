import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertCircle,
  BarChart3,
  Bell,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Clock,
  Copy,
  Download,
  Globe2,
  Grid2x2,
  Loader2,
  Play,
  Radar,
  Send,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-react';
import {
  api,
  buildPreviewURL,
  DefaultScheduleConfig,
  formatPipelineLabel,
  LicenseStatus,
  PipelineSummary,
  PreviewPayload,
  ReportRunLog,
  ReportRunSummary,
  ReportSpecItem,
  RunRecord,
} from '../api';
import { ChartCanvas } from '../components/ChartCanvas';
import { CopyIdButton } from '../components/CopyIdButton';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';
import type { TranslationKey } from '../i18n/locales/en';

interface MonitoringPageProps {
  activeProject: string;
  pipelines: PipelineSummary[];
  reports: ReportSpecItem[];
  licenseStatus?: LicenseStatus;
  onEditReportDelivery?: (reportName: string) => void;
  onRefreshAll: () => Promise<void>;
  onNotify: (msg: string) => void;
}

const RUNS_PAGE_SIZE = 10;

const CRON_PRESETS: { labelKey: TranslationKey; value: string; descKey: TranslationKey }[] = [
  { labelKey: 'schedules.presetDaily9', value: '0 9 * * *', descKey: 'schedules.presetDaily9Desc' },
  { labelKey: 'schedules.presetWeekdays9', value: '0 9 * * 1-5', descKey: 'schedules.presetWeekdays9Desc' },
  { labelKey: 'schedules.presetHourly', value: '0 * * * *', descKey: 'schedules.presetHourlyDesc' },
  { labelKey: 'schedules.preset15m', value: '*/15 * * * *', descKey: 'schedules.preset15mDesc' },
];

const WEEKDAY_ZH = ['日', '一', '二', '三', '四', '五', '六', '日'];
const WEEKDAY_EN = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

function isIntStr(s: string): boolean {
  return /^\d+$/.test(s);
}

// Parse standard 5-field cron (min hour dom mon dow) into plain human-readable text for non-technical users.
function formatCronHuman(expr: string, locale: 'zh-CN' | 'en'): { label: string; valid: boolean } {
  const trimmed = expr.trim();
  const isZh = locale === 'zh-CN';
  if (!trimmed) {
    return { label: isZh ? '未配置' : 'Not set', valid: false };
  }
  const parts = trimmed.split(/\s+/);
  if (parts.length !== 5) {
    return { label: isZh ? 'Cron 格式需为 5 段' : 'Invalid 5-field cron', valid: false };
  }
  const [min, hour, dom, mon, dow] = parts;

  const formatTimeList = (hStr: string, mStr: string): string | null => {
    if (!isIntStr(mStr)) return null;
    const mNum = Number(mStr);
    if (mNum < 0 || mNum > 59) return null;
    const hParts = hStr.split(',');
    if (!hParts.every((h) => isIntStr(h) && Number(h) >= 0 && Number(h) <= 23)) return null;
    return hParts.map((h) => `${pad2(Number(h))}:${pad2(mNum)}`).join('、');
  };

  if (hour === '*' && dom === '*' && mon === '*' && dow === '*') {
    if (min === '*') return { label: isZh ? '每分钟' : 'Every minute', valid: true };
    if (/^\*\/\d+$/.test(min)) {
      const step = Number(min.slice(2));
      if (step > 0) return { label: isZh ? `每 ${step} 分钟` : `Every ${step} min`, valid: true };
    }
    if (isIntStr(min)) {
      const mNum = Number(min);
      return {
        label: mNum === 0 ? (isZh ? '每小时整点' : 'Every hour') : isZh ? `每小时第 ${mNum} 分` : `Hourly at :${pad2(mNum)}`,
        valid: true,
      };
    }
  }

  if (/^\*\/\d+$/.test(hour) && dom === '*' && mon === '*' && dow === '*' && isIntStr(min)) {
    const step = Number(hour.slice(2));
    const mNum = Number(min);
    if (step > 0) {
      return {
        label:
          mNum === 0
            ? isZh
              ? `每 ${step} 小时`
              : `Every ${step} hours`
            : isZh
              ? `每 ${step} 小时（:${pad2(mNum)}）`
              : `Every ${step}h at :${pad2(mNum)}`,
        valid: true,
      };
    }
  }

  const timeStr = formatTimeList(hour, min);

  if (timeStr && dom === '*' && mon === '*' && dow === '*') {
    return { label: isZh ? `每天 ${timeStr}` : `Daily ${timeStr}`, valid: true };
  }

  if (timeStr && dom === '*' && mon === '*' && dow !== '*') {
    if (dow === '1-5') return { label: isZh ? `工作日 ${timeStr}` : `Weekdays ${timeStr}`, valid: true };
    if (dow === '0,6' || dow === '6,0' || dow === '6-7') {
      return { label: isZh ? `周末 ${timeStr}` : `Weekends ${timeStr}`, valid: true };
    }
    const dParts = dow.split(',');
    if (dParts.every((d) => isIntStr(d) && Number(d) >= 0 && Number(d) <= 7)) {
      const names = dParts.map((d) => (isZh ? WEEKDAY_ZH[Number(d)] : WEEKDAY_EN[Number(d)]));
      return {
        label: isZh ? `每周${names.join('、')} ${timeStr}` : `${names.join(', ')} ${timeStr}`,
        valid: true,
      };
    }
  }

  if (timeStr && isIntStr(dom) && mon === '*' && dow === '*') {
    const dNum = Number(dom);
    return { label: isZh ? `每月 ${dNum} 日 ${timeStr}` : `Monthly day ${dNum} ${timeStr}`, valid: true };
  }

  if (timeStr && isIntStr(dom) && isIntStr(mon) && dow === '*') {
    return {
      label: isZh ? `每年 ${Number(mon)} 月 ${Number(dom)} 日 ${timeStr}` : `Yearly ${mon}/${dom} ${timeStr}`,
      valid: true,
    };
  }

  return { label: isZh ? '自定义定时' : 'Custom schedule', valid: true };
}

function ToggleSwitch({
  checked,
  onChange,
  disabled,
  label,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
  label?: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className="inline-flex cursor-pointer items-center gap-2 focus:outline-none disabled:cursor-not-allowed disabled:opacity-50"
    >
      <span
        className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors ${
          checked ? 'bg-emerald-500' : 'bg-slate-200'
        }`}
      >
        <span
          className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white shadow-xs transition-transform ${
            checked ? 'translate-x-[18px]' : 'translate-x-[3px]'
          }`}
        />
      </span>
      {label && (
        <span className={`text-xs font-medium ${checked ? 'text-slate-700' : 'text-slate-500'}`}>
          {label}
        </span>
      )}
    </button>
  );
}

// Role scope: Operator (`runs:read`, `runs:trigger`, `schedule:manage`) —
// Compact collapsible global default bar, pipeline schedule table with instant toggles & popover cadence editor,
// and a slide-over execution logs drawer with pagination and inline historical snapshot chart preview.
export function MonitoringPage({
  activeProject,
  pipelines,
  reports,
  onEditReportDelivery,
  onRefreshAll,
  onNotify,
}: MonitoringPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const [searchQuery, setSearchQuery] = useState('');
  const [refreshing, setRefreshing] = useState(false);

  // Global default schedule (collapsed into a compact status bar by default)
  const [globalSched, setGlobalSched] = useState<DefaultScheduleConfig>({ enabled: true, schedule: '0 9 * * *' });
  const [savedGlobal, setSavedGlobal] = useState<DefaultScheduleConfig>({ enabled: true, schedule: '0 9 * * *' });
  const [editingGlobal, setEditingGlobal] = useState(false);
  const [savingGlobal, setSavingGlobal] = useState(false);

  // Row-level schedule popover editor
  const [editingPipeId, setEditingPipeId] = useState<string>('');
  const [popoverCron, setPopoverCron] = useState('');
  const [popoverWebhook, setPopoverWebhook] = useState('');
  const [savingPipeId, setSavingPipeId] = useState<string>('');
  const [runningPipeId, setRunningPipeId] = useState<string>('');
  const popoverRef = useRef<HTMLDivElement | null>(null);

  // Multi-chart report schedule & push state
  const [editingReportName, setEditingReportName] = useState<string>('');
  const [reportPopoverCron, setReportPopoverCron] = useState('');
  const [savingReportName, setSavingReportName] = useState<string>('');
  const [runningReportName, setRunningReportName] = useState<string>('');
  const [expandedReports, setExpandedReports] = useState<Record<string, boolean>>({});
  const reportPopoverRef = useRef<HTMLDivElement | null>(null);

  const toggleReportExpand = (name: string) => {
    setExpandedReports((prev) => ({ ...prev, [name]: !prev[name] }));
  };

  // Slide-over execution logs drawer (paginated + clickable historical snapshot chart preview)
  const [drawerPipeId, setDrawerPipeId] = useState<string>('');
  const [runs, setRuns] = useState<RunRecord[]>([]);
  const [runsPage, setRunsPage] = useState(1);
  const [loadingRuns, setLoadingRuns] = useState(false);
  const [copiedRunId, setCopiedRunId] = useState<string>('');
  const [expandedRunId, setExpandedRunId] = useState<string>('');
  const [runPreviews, setRunPreviews] = useState<Record<string, PreviewPayload>>({});
  const [loadingPreviewRunId, setLoadingPreviewRunId] = useState<string>('');
  const [previewErrors, setPreviewErrors] = useState<Record<string, string>>({});

  // Slide-over combined report push & execution logs drawer
  const [drawerReportName, setDrawerReportName] = useState<string>('');
  const [reportRuns, setReportRuns] = useState<ReportRunLog[]>([]);
  const [reportRunsPage, setReportRunsPage] = useState(1);
  const [loadingReportRuns, setLoadingReportRuns] = useState(false);

  const describeCronShort = (expr: string): string => formatCronHuman(expr, locale).label;

  const describeCronLong = (expr: string): string => {
    const trimmed = expr.trim();
    if (!trimmed) return t('schedules.cronNoSet');
    const parsed = formatCronHuman(trimmed, locale);
    if (!parsed.valid) return parsed.label;
    return isZh ? `${parsed.label}自动执行（${trimmed}）` : `Runs ${parsed.label} (${trimmed})`;
  };

  const runStatusLabel = (status: string) => {
    if (status === 'succeeded') return t('schedules.statusSucceeded');
    if (status === 'failed') return t('schedules.statusFailed');
    return t('schedules.statusRunning');
  };

  useEffect(() => {
    api<DefaultScheduleConfig>('/api/v1/schedules/default')
      .then((cfg) => {
        setGlobalSched(cfg);
        setSavedGlobal(cfg);
      })
      .catch(() => {});
  }, []);

  // Close popover on outside click or Escape
  useEffect(() => {
    if (!editingPipeId) return;
    const onMouseDown = (e: MouseEvent) => {
      if (popoverRef.current && !popoverRef.current.contains(e.target as Node)) {
        setEditingPipeId('');
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setEditingPipeId('');
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [editingPipeId]);

  useEffect(() => {
    if (!editingReportName) return;
    const onMouseDown = (e: MouseEvent) => {
      if (reportPopoverRef.current && !reportPopoverRef.current.contains(e.target as Node)) {
        setEditingReportName('');
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setEditingReportName('');
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [editingReportName]);

  // Close drawer on Escape (when popover is not open)
  useEffect(() => {
    if (!drawerPipeId && !drawerReportName) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !editingPipeId && !editingReportName) {
        setDrawerPipeId('');
        setDrawerReportName('');
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [drawerPipeId, drawerReportName, editingPipeId, editingReportName]);

  const loadRuns = async (pid: string, resetPage = false) => {
    if (!pid) return;
    setLoadingRuns(true);
    try {
      const res = await api<{ items: RunRecord[] }>(`/api/v1/pipelines/${encodeURIComponent(pid)}/runs`);
      setRuns(res.items || []);
      if (resetPage) setRunsPage(1);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setLoadingRuns(false);
    }
  };

  const loadReportRuns = async (name: string, resetPage = false) => {
    if (!name) return;
    setLoadingReportRuns(true);
    try {
      const res = await api<{ items: ReportRunLog[] }>(`/api/v1/reports/${encodeURIComponent(name)}/runs`);
      setReportRuns(res.items || []);
      if (resetPage) setReportRunsPage(1);
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setLoadingReportRuns(false);
    }
  };

  useEffect(() => {
    setReportRunsPage(1);
    if (drawerReportName) {
      void loadReportRuns(drawerReportName, true);
    } else {
      setReportRuns([]);
    }
  }, [drawerReportName]);

  useEffect(() => {
    setExpandedRunId('');
    setRunPreviews({});
    setPreviewErrors({});
    setRunsPage(1);
    if (drawerPipeId) {
      loadRuns(drawerPipeId, true);
    } else {
      setRuns([]);
    }
  }, [drawerPipeId]);

  const handleToggleRunChart = async (run: RunRecord) => {
    if (run.status !== 'succeeded' || !drawerPipeId) return;
    if (expandedRunId === run.id) {
      setExpandedRunId('');
      return;
    }
    setExpandedRunId(run.id);
    if (runPreviews[run.id]) return;

    setLoadingPreviewRunId(run.id);
    setPreviewErrors((prev) => {
      const next = { ...prev };
      delete next[run.id];
      return next;
    });
    try {
      const payload = await api<PreviewPayload>(buildPreviewURL(drawerPipeId, { runId: run.id }));
      setRunPreviews((prev) => ({ ...prev, [run.id]: payload }));
    } catch (e) {
      setPreviewErrors((prev) => ({ ...prev, [run.id]: (e as Error).message }));
    } finally {
      setLoadingPreviewRunId((prev) => (prev === run.id ? '' : prev));
    }
  };

  const saveGlobalConfig = async (next: DefaultScheduleConfig, closePanel = false) => {
    setSavingGlobal(true);
    try {
      const saved = await api<DefaultScheduleConfig>('/api/v1/schedules/default', {
        method: 'PUT',
        body: JSON.stringify(next),
      });
      setGlobalSched(saved);
      setSavedGlobal(saved);
      if (closePanel) setEditingGlobal(false);
      await onRefreshAll();
      onNotify(
        saved.enabled
          ? t('schedules.notifyGlobalEnabled', { expr: saved.schedule })
          : t('schedules.notifyGlobalPaused'),
      );
    } catch (e) {
      setGlobalSched(savedGlobal);
      onNotify((e as Error).message);
    } finally {
      setSavingGlobal(false);
    }
  };

  const savePipelineSchedule = async (
    pid: string,
    next: { enabled: boolean; schedule: string; webhook_url?: string },
  ) => {
    setSavingPipeId(pid);
    try {
      const body: Record<string, unknown> = { enabled: next.enabled, schedule: next.schedule.trim() };
      if (next.webhook_url !== undefined) {
        body.webhook_url = next.webhook_url.trim();
      }
      await api(`/api/v1/pipelines/${encodeURIComponent(pid)}/schedule`, {
        method: 'PATCH',
        body: JSON.stringify(body),
      });
      setEditingPipeId('');
      await onRefreshAll();
      onNotify(
        !next.enabled
          ? t('schedules.notifyPipeDisabled', { id: pid })
          : next.schedule.trim()
            ? t('schedules.notifyPipeCustom', { expr: next.schedule.trim(), id: pid })
            : t('schedules.notifyPipeInherited', { id: pid }),
      );
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setSavingPipeId('');
    }
  };

  const handleRunNow = async (pid: string) => {
    if (!pid) return;
    setRunningPipeId(pid);
    try {
      await api(`/api/v1/pipelines/${encodeURIComponent(pid)}/run`, {
        method: 'POST',
        body: JSON.stringify({}),
      });
      onNotify(t('schedules.notifyRunDone', { id: pid }));
      if (drawerPipeId === pid) {
        await loadRuns(pid, true);
      }
    } catch (e) {
      onNotify((e as Error).message);
      if (drawerPipeId === pid) {
        await loadRuns(pid, true);
      }
    } finally {
      setRunningPipeId('');
    }
  };

  const saveReportSchedule = async (
    rep: ReportSpecItem,
    next: { enabled: boolean; schedule: string },
  ) => {
    setSavingReportName(rep.name);
    try {
      await api<ReportSpecItem>(`/api/v1/reports/${encodeURIComponent(rep.name)}`, {
        method: 'PUT',
        body: JSON.stringify({
          name: rep.name,
          title: rep.title || rep.name,
          schedule: next.schedule.trim(),
          enabled: next.enabled,
          panels: rep.panels || [],
          notify: rep.notify || [],
          readiness_sensor: rep.readiness_sensor || undefined,
          clear_readiness_sensor: !rep.readiness_sensor,
        }),
      });
      setEditingReportName('');
      await onRefreshAll();
      onNotify(
        !next.enabled
          ? isZh
            ? `已暂停报表「${rep.title || rep.name}」的定时任务`
            : `Paused schedule for report "${rep.title || rep.name}"`
          : next.schedule.trim()
            ? isZh
              ? `已更新报表「${rep.title || rep.name}」定时策略：${describeCronShort(next.schedule.trim())}`
              : `Updated schedule for "${rep.title || rep.name}": ${describeCronShort(next.schedule.trim())}`
            : savedGlobal.enabled && savedGlobal.schedule
              ? isZh
                ? `已恢复报表「${rep.title || rep.name}」继承全局默认定时策略`
                : `Report "${rep.title || rep.name}" now inherits global default schedule`
              : isZh
                ? `已清除报表「${rep.title || rep.name}」的定时计划`
                : `Cleared schedule for "${rep.title || rep.name}"`,
      );
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setSavingReportName('');
    }
  };

  const handleRunReportNow = async (rep: ReportSpecItem) => {
    setRunningReportName(rep.name);
    try {
      const summary = await api<ReportRunSummary>(`/api/v1/reports/${encodeURIComponent(rep.name)}/run`, {
        method: 'POST',
        body: JSON.stringify({}),
      });
      const errCount = summary.notify_errors?.length || 0;
      const pushed = summary.notified_targets || 0;
      if (errCount > 0) {
        onNotify(
          isZh
            ? `报表「${rep.title || rep.name}」已执行（${summary.panel_count} 图），${errCount} 个推送通道失败：${summary.notify_errors![0]}`
            : `Report "${rep.title || rep.name}" ran (${summary.panel_count} panels), ${errCount} push error(s): ${summary.notify_errors![0]}`,
        );
      } else if (pushed > 0) {
        onNotify(
          isZh
            ? `报表「${rep.title || rep.name}」执行完成（${summary.panel_count} 图 / ${summary.total_rows} 行），已推送至 ${pushed} 个通道`
            : `Report "${rep.title || rep.name}" finished (${summary.panel_count} panels), pushed to ${pushed} target(s)`,
        );
      } else {
        onNotify(
          isZh
            ? `已刷新「${rep.title || rep.name}」的 ${summary.panel_count} 张图表快照（${summary.total_rows} 行），因未配置推送通道，本次未发送通知`
            : `Refreshed ${summary.panel_count} panel snapshot(s) for "${rep.title || rep.name}" (${summary.total_rows} rows); no push channels configured, no notification sent`,
        );
      }
      if (drawerReportName === rep.name) {
        await loadReportRuns(rep.name, true);
      }
    } catch (e) {
      onNotify((e as Error).message);
      if (drawerReportName === rep.name) {
        await loadReportRuns(rep.name, true);
      }
    } finally {
      setRunningReportName('');
    }
  };

  const copyErrorText = async (runId: string, text: string) => {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      setCopiedRunId(runId);
      onNotify(isZh ? '已复制报错信息' : 'Error copied');
      window.setTimeout(() => setCopiedRunId((prev) => (prev === runId ? '' : prev)), 2000);
    } catch {
      onNotify(isZh ? '复制失败' : 'Copy failed');
    }
  };

  const pipelineById = useMemo(() => {
    const m = new Map<string, PipelineSummary>();
    for (const p of pipelines) m.set(p.id, p);
    return m;
  }, [pipelines]);

  const assignedPipelineIds = useMemo(() => {
    const s = new Set<string>();
    for (const rep of reports) {
      for (const panel of rep.panels || []) {
        if (panel.pipeline_id) s.add(panel.pipeline_id);
      }
    }
    return s;
  }, [reports]);

  const filteredReports = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return reports;
    return reports.filter((rep) => {
      if ((rep.title || '').toLowerCase().includes(q) || rep.name.toLowerCase().includes(q)) {
        return true;
      }
      return (rep.panels || []).some((panel) => {
        const pipe = pipelineById.get(panel.pipeline_id);
        const pipeLabel = pipe ? formatPipelineLabel(pipe, locale).toLowerCase() : '';
        return (
          (panel.title || '').toLowerCase().includes(q) ||
          panel.pipeline_id.toLowerCase().includes(q) ||
          pipeLabel.includes(q)
        );
      });
    });
  }, [reports, searchQuery, pipelineById, locale]);

  const standalonePipelines = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return pipelines.filter((p) => {
      if (assignedPipelineIds.has(p.id)) return false;
      if (!q) return true;
      const label = formatPipelineLabel(p, locale).toLowerCase();
      return label.includes(q) || p.id.toLowerCase().includes(q);
    });
  }, [pipelines, assignedPipelineIds, searchQuery, locale]);

  const totalStandaloneCount = useMemo(
    () => pipelines.filter((p) => !assignedPipelineIds.has(p.id)).length,
    [pipelines, assignedPipelineIds],
  );

  const drawerPipeline = pipelines.find((p) => p.id === drawerPipeId);
  const drawerLabel = drawerPipeline ? formatPipelineLabel(drawerPipeline, locale) : drawerPipeId;
  const drawerReport = reports.find((r) => r.name === drawerReportName);
  const drawerReportLabel = drawerReport ? drawerReport.title || drawerReport.name : drawerReportName;

  const totalRunPages = Math.max(1, Math.ceil(runs.length / RUNS_PAGE_SIZE));
  const safeRunPage = Math.min(runsPage, totalRunPages);
  const runPageStart = (safeRunPage - 1) * RUNS_PAGE_SIZE;
  const pagedRuns = runs.slice(runPageStart, runPageStart + RUNS_PAGE_SIZE);

  const totalReportRunPages = Math.max(1, Math.ceil(reportRuns.length / RUNS_PAGE_SIZE));
  const safeReportRunPage = Math.min(reportRunsPage, totalReportRunPages);
  const reportRunPageStart = (safeReportRunPage - 1) * RUNS_PAGE_SIZE;
  const pagedReportRuns = reportRuns.slice(reportRunPageStart, reportRunPageStart + RUNS_PAGE_SIZE);

  const globalDirty =
    globalSched.enabled !== savedGlobal.enabled ||
    globalSched.schedule.trim() !== savedGlobal.schedule.trim();

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <PageHeader
        title={t('schedules.title')}
        scope={{ kind: 'project', name: activeProject }}
        actions={
          <button
            type="button"
            onClick={async () => {
              setRefreshing(true);
              try {
                await onRefreshAll();
                if (drawerPipeId) await loadRuns(drawerPipeId);
                if (drawerReportName) await loadReportRuns(drawerReportName);
              } finally {
                setRefreshing(false);
              }
            }}
            disabled={refreshing}
            className="cr-btn-secondary"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${refreshing ? 'animate-spin' : ''}`} />
            {t('common.refresh')}
          </button>
        }
      />

      {/* 1. Compact Collapsible Global Default Schedule Bar */}
      <section className="cr-card overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-slate-100 text-slate-600">
              <Globe2 className="h-3.5 w-3.5" />
            </span>
            <span className="text-[13px] font-semibold text-slate-900">{t('schedules.globalTitle')}</span>
            <span
              title={savedGlobal.enabled && savedGlobal.schedule ? `Cron: ${savedGlobal.schedule}` : undefined}
              className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                savedGlobal.enabled
                  ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                  : 'bg-slate-100 text-slate-500'
              }`}
            >
              {savedGlobal.enabled ? describeCronShort(savedGlobal.schedule) : t('common.paused')}
            </span>
          </div>

          <div className="flex items-center gap-3">
            <ToggleSwitch
              checked={savedGlobal.enabled}
              disabled={savingGlobal}
              onChange={(next) => saveGlobalConfig({ ...savedGlobal, enabled: next })}
              label={savedGlobal.enabled ? t('common.active') : t('common.paused')}
            />
            <button
              type="button"
              onClick={() => {
                if (editingGlobal) {
                  setGlobalSched(savedGlobal);
                  setEditingGlobal(false);
                } else {
                  setGlobalSched(savedGlobal);
                  setEditingGlobal(true);
                }
              }}
              className="cr-btn-sm"
            >
              <SlidersHorizontal className="h-3 w-3 text-slate-500" />
              {editingGlobal
                ? isZh
                  ? '收起'
                  : 'Collapse'
                : isZh
                  ? '修改默认策略'
                  : 'Edit default'}
              {editingGlobal ? (
                <ChevronUp className="h-3 w-3 text-slate-400" />
              ) : (
                <ChevronDown className="h-3 w-3 text-slate-400" />
              )}
            </button>
          </div>
        </div>

        {editingGlobal && (
          <div className="space-y-3 border-t border-slate-100 bg-slate-50/50 px-4 py-3.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <span className="text-xs font-medium text-slate-500">{t('schedules.quickCadence')}</span>
              <div className="cr-segmented flex-wrap">
                {CRON_PRESETS.map((preset) => {
                  const isSelected = globalSched.schedule.trim() === preset.value;
                  return (
                    <button
                      key={preset.value}
                      type="button"
                      onClick={() => setGlobalSched((prev) => ({ ...prev, schedule: preset.value, enabled: true }))}
                      className={`cr-segmented-item ${isSelected ? 'cr-segmented-item-active' : ''}`}
                    >
                      {t(preset.labelKey)}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-3">
                <div className="flex items-center gap-2">
                  <span className="text-xs font-medium text-slate-500">Cron</span>
                  <input
                    value={globalSched.schedule}
                    onChange={(e) => setGlobalSched((prev) => ({ ...prev, schedule: e.target.value }))}
                    placeholder="0 9 * * *"
                    className="cr-input !h-8 !w-40 bg-white font-mono !text-xs"
                  />
                </div>
                <span className="text-xs text-slate-500">
                  {globalSched.enabled ? describeCronLong(globalSched.schedule) : t('schedules.pausedDesc')}
                </span>
              </div>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setGlobalSched(savedGlobal);
                    setEditingGlobal(false);
                  }}
                  className="cr-btn-sm"
                >
                  {isZh ? '取消' : 'Cancel'}
                </button>
                <button
                  type="button"
                  onClick={() => saveGlobalConfig(globalSched, true)}
                  disabled={savingGlobal || !globalDirty}
                  className="cr-btn-primary !h-7 !px-3 !text-xs"
                >
                  {savingGlobal ? t('common.saving') : t('common.saveChanges')}
                </button>
              </div>
            </div>
          </div>
        )}
      </section>

      {/* 2. Primary: Report-Dimension Scheduled Tasks */}
      {reports.length > 0 && (
        <section className="cr-card overflow-visible">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-3.5">
            <div className="flex flex-wrap items-center gap-2">
              <Grid2x2 className="h-4 w-4 text-indigo-500" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isZh ? `报表定时任务 (${reports.length})` : `Report Schedules (${reports.length})`}
              </h2>
            </div>

            <div className="relative w-full sm:w-56">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder={isZh ? '搜索报表或子图名称...' : 'Filter reports or panels...'}
                className="h-8 w-full rounded-lg border border-slate-200/90 bg-white pl-8 pr-7 text-xs text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:outline-none"
              />
              {searchQuery && (
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
          </div>

          {filteredReports.length === 0 ? (
            <div className="px-6 py-10 text-center text-[13px] text-slate-500">
              {isZh ? '无匹配的报表任务' : 'No matching reports'}
            </div>
          ) : (
            <div className="overflow-x-visible">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-slate-100 bg-slate-50/40 text-[11px] uppercase tracking-wider text-slate-500">
                  <tr>
                    <th className="whitespace-nowrap px-5 py-2.5 font-medium">
                      {isZh ? '报表' : 'Report'}
                    </th>
                    <th className="whitespace-nowrap px-4 py-2.5 font-medium">
                      {isZh ? '调度频率' : 'Schedule'}
                    </th>
                    <th className="whitespace-nowrap px-4 py-2.5 font-medium">
                      {isZh ? '通道与探针' : 'Channels & Sensor'}
                    </th>
                    <th className="whitespace-nowrap px-4 py-2.5 font-medium">
                      {isZh ? '启用' : 'Enabled'}
                    </th>
                    <th className="whitespace-nowrap px-5 py-2.5 text-right font-medium">
                      {t('schedules.colActions')}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {filteredReports.map((rep) => {
                    const isEditingThis = editingReportName === rep.name;
                    const isSaving = savingReportName === rep.name;
                    const isRunning = runningReportName === rep.name;
                    const isReportDrawerOpen = drawerReportName === rep.name;
                    const isExpanded = Boolean(expandedReports[rep.name]);
                    const targets = rep.notify || [];
                    const panels = rep.panels || [];
                    const hasSensor = Boolean(rep.readiness_sensor && rep.readiness_sensor.sql);

                    const isDisabled = !rep.enabled;
                    const hasCustomSchedule = Boolean(rep.schedule && rep.schedule.trim());
                    const isInherited =
                      rep.enabled && !hasCustomSchedule && savedGlobal.enabled && Boolean(savedGlobal.schedule?.trim());
                    const effCron = isDisabled
                      ? ''
                      : hasCustomSchedule
                        ? rep.schedule!.trim()
                        : isInherited
                          ? savedGlobal.schedule.trim()
                          : '';

                    return (
                      <Fragment key={rep.name}>
                        <tr
                          className={`transition-colors ${
                            isReportDrawerOpen ? 'bg-indigo-50/40' : 'hover:bg-slate-50/60'
                          }`}
                        >
                          <td className="px-5 py-3">
                            <div className="flex items-start gap-2">
                              <button
                                type="button"
                                onClick={() => toggleReportExpand(rep.name)}
                                title={
                                  isExpanded
                                    ? isZh
                                      ? '收起子图列表'
                                      : 'Collapse panels'
                                    : isZh
                                      ? '展开查看包含的子图与单图日志'
                                      : 'Expand child panels & logs'
                                }
                                className="mt-0.5 flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-slate-700"
                              >
                                {isExpanded ? (
                                  <ChevronDown className="h-3.5 w-3.5" />
                                ) : (
                                  <ChevronRight className="h-3.5 w-3.5" />
                                )}
                              </button>
                              <div className="min-w-0">
                                <button
                                  type="button"
                                  onClick={() => toggleReportExpand(rep.name)}
                                  title={rep.name}
                                  className="cursor-pointer text-left font-medium text-slate-900 hover:text-indigo-700"
                                >
                                  {rep.title || rep.name}
                                </button>
                                <div className="mt-0.5 text-[11px] text-slate-500">
                                  {isZh ? `${panels.length} 张子图` : `${panels.length} panels`}
                                </div>
                              </div>
                            </div>
                          </td>

                          <td className="relative px-4 py-3">
                            <button
                              type="button"
                              onClick={() => {
                                if (isEditingThis) {
                                  setEditingReportName('');
                                } else {
                                  setReportPopoverCron(rep.schedule || '');
                                  setEditingReportName(rep.name);
                                }
                              }}
                              title={
                                effCron
                                  ? isZh
                                    ? `点击修改调度频率（Cron: ${effCron}）`
                                    : `Click to edit schedule (Cron: ${effCron})`
                                  : isZh
                                    ? '点击设置定时调度'
                                    : 'Click to configure schedule'
                              }
                              className={`inline-flex cursor-pointer items-center gap-2 whitespace-nowrap rounded-lg border px-2.5 py-1.5 text-left transition-colors ${
                                isEditingThis
                                  ? 'border-slate-400 bg-white ring-2 ring-slate-900/5'
                                  : 'border-slate-200/80 bg-white hover:border-slate-300 hover:bg-slate-50/60'
                              }`}
                            >
                              <span
                                className={`font-medium ${
                                  isDisabled
                                    ? 'text-slate-500'
                                    : effCron
                                      ? 'text-slate-700'
                                      : 'text-slate-500'
                                }`}
                              >
                                {isDisabled
                                  ? t('schedules.badgeDisabled')
                                  : effCron
                                    ? describeCronShort(effCron)
                                    : isZh
                                      ? '仅手动'
                                      : 'Manual'}
                              </span>
                              <ChevronDown className="h-3 w-3 text-slate-400" />
                            </button>

                            {isEditingThis && (
                              <div
                                ref={reportPopoverRef}
                                className="absolute left-4 top-full z-30 mt-1.5 w-80 rounded-xl border border-slate-200/90 bg-white p-3.5 shadow-xl shadow-slate-900/10"
                              >
                                <div className="mb-2 flex items-center justify-between">
                                  <span className="text-[12px] font-semibold text-slate-900">
                                    {isZh ? '设置报表调度频率' : 'Report Schedule'}
                                  </span>
                                  {(hasCustomSchedule || isDisabled) && (
                                    <button
                                      type="button"
                                      disabled={isSaving}
                                      onClick={() => saveReportSchedule(rep, { enabled: true, schedule: '' })}
                                      className="inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium text-indigo-600 hover:text-indigo-800"
                                    >
                                      <RotateCcw className="h-3 w-3" />
                                      {isZh ? '恢复继承全局' : 'Inherit global'}
                                    </button>
                                  )}
                                </div>

                                <div className="mb-2.5 flex flex-wrap gap-1.5">
                                  {CRON_PRESETS.map((preset) => {
                                    const active = reportPopoverCron.trim() === preset.value;
                                    return (
                                      <button
                                        key={preset.value}
                                        type="button"
                                        onClick={() => setReportPopoverCron(preset.value)}
                                        className={`cursor-pointer rounded-md border px-2 py-1 text-[11px] font-medium transition-colors ${
                                          active
                                            ? 'cr-accent-pill-active'
                                            : 'border-slate-200 bg-slate-50/70 text-slate-600 hover:border-slate-300 hover:bg-white hover:text-slate-900'
                                        }`}
                                      >
                                        {t(preset.labelKey)}
                                      </button>
                                    );
                                  })}
                                </div>

                                <div className="space-y-1.5">
                                  <input
                                    value={reportPopoverCron}
                                    onChange={(e) => setReportPopoverCron(e.target.value)}
                                    placeholder={
                                      savedGlobal.enabled && savedGlobal.schedule
                                        ? isZh
                                          ? `留空则继承全局 (${describeCronShort(savedGlobal.schedule)})`
                                          : `Empty inherits global (${describeCronShort(savedGlobal.schedule)})`
                                        : '0 9 * * *'
                                    }
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') {
                                        e.preventDefault();
                                        saveReportSchedule(rep, { enabled: true, schedule: reportPopoverCron });
                                      }
                                    }}
                                    autoFocus
                                    className="cr-input !h-8 !w-full font-mono !text-xs"
                                  />
                                  <p className="text-[12px] text-slate-500">
                                    {reportPopoverCron.trim()
                                      ? describeCronLong(reportPopoverCron)
                                      : savedGlobal.enabled && savedGlobal.schedule
                                        ? isZh
                                          ? `当前留空：继承全局默认（${describeCronShort(savedGlobal.schedule)}）`
                                          : `Empty: inherits global default (${describeCronShort(savedGlobal.schedule)})`
                                        : isZh
                                          ? '当前留空且全局策略已暂停：仅手动运行'
                                          : 'Empty & global paused: manual trigger only'}
                                  </p>
                                </div>

                                <div className="mt-3 flex items-center justify-end gap-1.5 border-t border-slate-100 pt-2.5">
                                  <button
                                    type="button"
                                    onClick={() => setEditingReportName('')}
                                    className="cr-btn-sm"
                                  >
                                    {isZh ? '取消' : 'Cancel'}
                                  </button>
                                  <button
                                    type="button"
                                    disabled={isSaving}
                                    onClick={() =>
                                      saveReportSchedule(rep, { enabled: true, schedule: reportPopoverCron })
                                    }
                                    className="cr-btn-sm-primary"
                                  >
                                    {isSaving ? t('common.saving') : t('common.save')}
                                  </button>
                                </div>
                              </div>
                            )}
                          </td>

                          <td className="px-4 py-3">
                            <div className="flex flex-wrap items-center gap-1.5">
                              {targets.length === 0 ? (
                                onEditReportDelivery ? (
                                  <button
                                    type="button"
                                    onClick={() => onEditReportDelivery(rep.name)}
                                    title={isZh ? '前往配置推送通道与探针' : 'Configure delivery channels & sensor'}
                                    className="inline-flex cursor-pointer items-center gap-1 whitespace-nowrap rounded-md border border-dashed border-slate-300/90 bg-white px-2 py-1 text-[11px] font-medium text-slate-500 transition-colors hover:border-[var(--cr-accent)] hover:bg-amber-50/40 hover:text-slate-900"
                                  >
                                    <Bell className="h-3 w-3 text-slate-400" />
                                    <span>{isZh ? '未配置通道 · 去配置' : 'Configure channels'}</span>
                                    <ChevronRight className="h-3 w-3 text-slate-400" />
                                  </button>
                                ) : (
                                  <span className="text-[11px] text-slate-500">
                                    {isZh ? '未配置通道' : 'No targets'}
                                  </span>
                                )
                              ) : (
                                <>
                                  {targets.map((nt, i) => {
                                    const mediaSuffix = [
                                      nt.attach_png ? 'PNG' : '',
                                      nt.attach_pdf ? 'PDF' : '',
                                    ]
                                      .filter(Boolean)
                                      .join('+');
                                    return (
                                      <button
                                        key={i}
                                        type="button"
                                        disabled={!onEditReportDelivery}
                                        onClick={() => onEditReportDelivery?.(rep.name)}
                                        title={nt.url || nt.channel || nt.target || ''}
                                        className="inline-flex cursor-pointer items-center gap-1 rounded-full bg-sky-50 px-2 py-0.5 text-[11px] font-medium text-sky-700 ring-1 ring-sky-200/70 transition-colors hover:bg-sky-100/80 disabled:cursor-default"
                                      >
                                        <Bell className="h-2.5 w-2.5" />
                                        {nt.type}
                                        {mediaSuffix ? ` (${mediaSuffix})` : ''}
                                      </button>
                                    );
                                  })}
                                </>
                              )}
                              {hasSensor && (
                                <button
                                  type="button"
                                  disabled={!onEditReportDelivery}
                                  onClick={() => onEditReportDelivery?.(rep.name)}
                                  title={rep.readiness_sensor?.sql || ''}
                                  className="inline-flex cursor-pointer items-center gap-1 rounded-full bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-700 ring-1 ring-indigo-200/70 transition-colors hover:bg-indigo-100/80 disabled:cursor-default"
                                >
                                  <Radar className="h-2.5 w-2.5" />
                                  {isZh ? '就绪探针' : 'Sensor'}
                                </button>
                              )}
                            </div>
                          </td>

                          <td className="whitespace-nowrap px-4 py-3">
                            <ToggleSwitch
                              checked={rep.enabled}
                              disabled={isSaving}
                              onChange={(next) =>
                                saveReportSchedule(rep, { enabled: next, schedule: rep.schedule || '' })
                              }
                            />
                          </td>

                          <td className="whitespace-nowrap px-5 py-3 text-right">
                            <div className="inline-flex items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() => handleRunReportNow(rep)}
                                disabled={isRunning}
                                title={
                                  targets.length > 0
                                    ? isZh
                                      ? '立即刷新子图数据并推送到已配置通道'
                                      : 'Refresh panels and push to configured channels'
                                    : isZh
                                      ? '未配置推送通道，点击仅刷新子图数据快照，不发送通知'
                                      : 'No push channels configured; refreshes panel snapshots only'
                                }
                                className="cr-btn-sm"
                              >
                                {isRunning ? (
                                  <Loader2 className="h-3 w-3 animate-spin text-slate-500" />
                                ) : targets.length > 0 ? (
                                  <Send className="h-3 w-3 text-indigo-600" />
                                ) : (
                                  <Play className="h-3 w-3 text-slate-500" />
                                )}
                                {isRunning
                                  ? isZh
                                    ? '运行中...'
                                    : 'Running...'
                                  : targets.length > 0
                                    ? isZh
                                      ? '立即运行并推送'
                                      : 'Run & Push'
                                    : isZh
                                      ? '仅刷新快照'
                                      : 'Refresh only'}
                              </button>
                              <button
                                type="button"
                                onClick={() => {
                                  setDrawerPipeId('');
                                  setDrawerReportName(rep.name);
                                }}
                                className={`inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2.5 text-[12px] font-medium transition-colors ${
                                  isReportDrawerOpen
                                    ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                                    : 'border-slate-200/80 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900'
                                }`}
                              >
                                <Activity className="h-3 w-3" />
                                {isZh ? '推送日志' : 'Push Logs'}
                              </button>
                            </div>
                          </td>
                        </tr>

                        {isExpanded && (
                          <tr className="bg-slate-50/50">
                            <td colSpan={5} className="px-5 py-3">
                              <div className="ml-5 space-y-1.5 border-l-2 border-slate-200 pl-4">
                                {panels.map((panel) => {
                                  const pipe = pipelineById.get(panel.pipeline_id);
                                  const panelTitle =
                                    panel.title ||
                                    (pipe ? formatPipelineLabel(pipe, locale) : panel.pipeline_id);
                                  const isPanelRunning = runningPipeId === panel.pipeline_id;
                                  const isPanelDrawerOpen = drawerPipeId === panel.pipeline_id;

                                  return (
                                    <div
                                      key={panel.pipeline_id}
                                      className={`flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 transition-colors ${
                                        isPanelDrawerOpen
                                          ? 'border-indigo-200 bg-indigo-50/40'
                                          : 'border-slate-200/70 bg-white'
                                      }`}
                                    >
                                      <div className="flex min-w-0 items-center gap-2">
                                        <BarChart3 className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                                        <span className="truncate font-medium text-slate-800" title={panel.pipeline_id}>
                                          {panelTitle}
                                        </span>
                                      </div>

                                      <div className="inline-flex shrink-0 items-center gap-1.5">
                                        <button
                                          type="button"
                                          onClick={() => handleRunNow(panel.pipeline_id)}
                                          disabled={isPanelRunning}
                                          className="cr-btn-sm !h-6 !px-2 !text-[11px]"
                                        >
                                          {isPanelRunning ? (
                                            <Loader2 className="h-3 w-3 animate-spin text-slate-500" />
                                          ) : (
                                            <Play className="h-2.5 w-2.5 text-slate-500" />
                                          )}
                                          {isPanelRunning
                                            ? isZh
                                              ? '运行中'
                                              : 'Running'
                                            : isZh
                                              ? '单跑调试'
                                              : 'Run'}
                                        </button>
                                        <button
                                          type="button"
                                          onClick={() => {
                                            setDrawerReportName('');
                                            setDrawerPipeId(panel.pipeline_id);
                                          }}
                                          className={`inline-flex h-6 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition-colors ${
                                            isPanelDrawerOpen
                                              ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                                              : 'border-slate-200/80 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900'
                                          }`}
                                        >
                                          <Activity className="h-2.5 w-2.5" />
                                          {isZh ? '执行日志' : 'Logs'}
                                        </button>
                                      </div>
                                    </div>
                                  );
                                })}
                              </div>
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {/* 3. Secondary: Standalone Chart Pipelines (only shown if unassigned pipelines exist, or when no reports exist) */}
      {(totalStandaloneCount > 0 || reports.length === 0) && (
        <section className="cr-card overflow-visible">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-3.5">
            <div className="flex items-center gap-2">
              <Clock className="h-4 w-4 text-slate-500" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {reports.length === 0
                  ? isZh
                    ? `图表定时任务 (${totalStandaloneCount})`
                    : `Scheduled Charts (${totalStandaloneCount})`
                  : isZh
                    ? `独立图表定时任务 (${totalStandaloneCount})`
                    : `Standalone Chart Schedules (${totalStandaloneCount})`}
              </h2>
            </div>

            {reports.length === 0 && (
              <div className="relative w-full sm:w-56">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  type="text"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder={isZh ? '搜索图表名称或 ID...' : 'Filter tasks...'}
                  className="h-8 w-full rounded-lg border border-slate-200/90 bg-white pl-8 pr-7 text-xs text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:outline-none"
                />
                {searchQuery && (
                  <button
                    type="button"
                    onClick={() => setSearchQuery('')}
                    className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            )}
          </div>

          {standalonePipelines.length === 0 ? (
            <div className="px-6 py-12 text-center text-[13px] text-slate-500">
              {pipelines.length === 0 ? (
                <>
                  {t('schedules.emptyPrefix')}
                  {savedGlobal.enabled && savedGlobal.schedule ? (
                    <span className="rounded bg-slate-100 px-1.5 py-0.5 text-xs font-medium text-slate-700">
                      {describeCronShort(savedGlobal.schedule)}
                    </span>
                  ) : (
                    t('schedules.emptyManual')
                  )}
                  {t('schedules.emptySuffix')}
                </>
              ) : isZh ? (
                '无匹配的独立图表任务'
              ) : (
                'No matching standalone charts'
              )}
            </div>
          ) : (
            <div className="overflow-x-visible">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-slate-100 bg-slate-50/40 text-[11px] uppercase tracking-wider text-slate-500">
                  <tr>
                    <th className="whitespace-nowrap px-5 py-2.5 font-medium">{t('schedules.colPipeline')}</th>
                    <th className="whitespace-nowrap px-4 py-2.5 font-medium">
                      {isZh ? '调度频率' : 'Schedule'}
                    </th>
                    <th className="whitespace-nowrap px-4 py-2.5 font-medium">
                      {isZh ? '启用' : 'Enabled'}
                    </th>
                    <th className="whitespace-nowrap px-5 py-2.5 text-right font-medium">{t('schedules.colActions')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {standalonePipelines.map((p) => {
                    const isEnabled = p.enabled !== false;
                    const isDisabled = p.schedule_source === 'disabled' || !isEnabled;
                    const isEditingThis = editingPipeId === p.id;
                    const isSaving = savingPipeId === p.id;
                    const isRunning = runningPipeId === p.id;
                    const isDrawerOpen = drawerPipeId === p.id;

                    return (
                      <tr
                        key={p.id}
                        className={`transition-colors ${
                          isDrawerOpen ? 'bg-indigo-50/40' : 'hover:bg-slate-50/60'
                        }`}
                      >
                        <td className="px-5 py-3">
                          <div
                            className="font-medium text-slate-900"
                            title={`${formatPipelineLabel(p, locale)} (${p.id})`}
                          >
                            {formatPipelineLabel(p, locale)}
                          </div>
                        </td>

                        <td className="relative px-4 py-3">
                          <div className="flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              onClick={() => {
                                if (isEditingThis) {
                                  setEditingPipeId('');
                                } else {
                                  setPopoverCron(p.schedule || '');
                                  setPopoverWebhook(p.webhook_url || '');
                                  setEditingPipeId(p.id);
                                }
                              }}
                              title={
                                p.effective_schedule
                                  ? isZh
                                    ? `点击修改定时策略与 Webhook 推送（Cron: ${p.effective_schedule}）`
                                    : `Click to edit schedule & webhook (Cron: ${p.effective_schedule})`
                                  : isZh
                                    ? '点击修改定时策略与 Webhook 推送'
                                    : 'Click to edit schedule & webhook'
                              }
                              className={`inline-flex cursor-pointer items-center gap-2 whitespace-nowrap rounded-lg border px-2.5 py-1.5 text-left transition-colors ${
                                isEditingThis
                                  ? 'border-slate-400 bg-white ring-2 ring-slate-900/5'
                                  : 'border-slate-200/80 bg-white hover:border-slate-300 hover:bg-slate-50/60'
                              }`}
                            >
                              <span
                                className={`font-medium ${
                                  isDisabled
                                    ? 'text-slate-500'
                                    : p.effective_schedule
                                      ? 'text-slate-700'
                                      : 'text-slate-500'
                                }`}
                              >
                                {isDisabled
                                  ? t('schedules.badgeDisabled')
                                  : p.effective_schedule
                                    ? describeCronShort(p.effective_schedule)
                                    : isZh
                                      ? '仅手动'
                                      : 'Manual'}
                              </span>
                              <ChevronDown className="h-3 w-3 text-slate-400" />
                            </button>
                            {p.webhook_url && (
                              <span
                                title={p.webhook_url}
                                className="inline-flex items-center gap-1 rounded-full bg-sky-50 px-2 py-0.5 text-[11px] font-medium text-sky-700 ring-1 ring-sky-200/70"
                              >
                                <Bell className="h-2.5 w-2.5" />
                                Webhook
                              </span>
                            )}
                          </div>

                          {isEditingThis && (
                            <div
                              ref={popoverRef}
                              className="absolute left-4 top-full z-30 mt-1.5 w-80 rounded-xl border border-slate-200/90 bg-white p-3.5 shadow-xl shadow-slate-900/10"
                            >
                              <div className="mb-2 flex items-center justify-between">
                                <span className="text-[12px] font-semibold text-slate-900">
                                  {isZh ? '设置调度频率' : 'Configure Schedule'}
                                </span>
                                {(p.schedule || !isEnabled) && (
                                  <button
                                    type="button"
                                    disabled={isSaving}
                                    onClick={() => savePipelineSchedule(p.id, { enabled: true, schedule: '' })}
                                    className="inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium text-indigo-600 hover:text-indigo-800"
                                  >
                                    <RotateCcw className="h-3 w-3" />
                                    {isZh ? '恢复继承全局' : 'Inherit global'}
                                  </button>
                                )}
                              </div>

                              <div className="mb-2.5 flex flex-wrap gap-1.5">
                                {CRON_PRESETS.map((preset) => {
                                  const active = popoverCron.trim() === preset.value;
                                  return (
                                    <button
                                      key={preset.value}
                                      type="button"
                                      onClick={() => setPopoverCron(preset.value)}
                                      className={`cursor-pointer rounded-md border px-2 py-1 text-[11px] font-medium transition-colors ${
                                        active
                                          ? 'cr-accent-pill-active'
                                          : 'border-slate-200 bg-slate-50/70 text-slate-600 hover:border-slate-300 hover:bg-white hover:text-slate-900'
                                      }`}
                                    >
                                      {t(preset.labelKey)}
                                    </button>
                                  );
                                })}
                              </div>

                              <div className="space-y-1.5">
                                <input
                                  value={popoverCron}
                                  onChange={(e) => setPopoverCron(e.target.value)}
                                  placeholder={
                                    savedGlobal.enabled && savedGlobal.schedule
                                      ? isZh
                                        ? `留空则继承全局 (${describeCronShort(savedGlobal.schedule)})`
                                        : `Empty inherits global (${describeCronShort(savedGlobal.schedule)})`
                                      : '0 9 * * *'
                                  }
                                  onKeyDown={(e) => {
                                    if (e.key === 'Enter') {
                                      e.preventDefault();
                                      savePipelineSchedule(p.id, {
                                        enabled: true,
                                        schedule: popoverCron,
                                        webhook_url: popoverWebhook,
                                      });
                                    }
                                  }}
                                  autoFocus
                                  className="cr-input !h-8 !w-full font-mono !text-xs"
                                />
                                <p className="text-[12px] text-slate-500">
                                  {popoverCron.trim()
                                    ? describeCronLong(popoverCron)
                                    : isZh
                                      ? `当前留空：继承全局默认（${describeCronShort(savedGlobal.schedule)}）`
                                      : `Empty: inherits global default (${describeCronShort(savedGlobal.schedule)})`}
                                </p>
                              </div>

                              <div className="mt-3 space-y-1.5 border-t border-slate-100 pt-2.5">
                                <label className="flex items-center gap-1 text-[11px] font-medium text-slate-600">
                                  <Bell className="h-3 w-3 text-slate-400" />
                                  {isZh ? 'Webhook 推送地址（可选）' : 'Webhook URL (Optional)'}
                                </label>
                                <input
                                  type="url"
                                  value={popoverWebhook}
                                  onChange={(e) => setPopoverWebhook(e.target.value)}
                                  onKeyDown={(e) => {
                                    if (e.key === 'Enter') {
                                      e.preventDefault();
                                      savePipelineSchedule(p.id, {
                                        enabled: true,
                                        schedule: popoverCron,
                                        webhook_url: popoverWebhook,
                                      });
                                    }
                                  }}
                                  placeholder={isZh ? '留空不推送，执行完成后 POST 摘要' : 'Leave blank to disable webhook push'}
                                  className="cr-input !h-8 !w-full font-mono !text-xs"
                                />
                              </div>

                              <div className="mt-3 flex items-center justify-end gap-1.5 border-t border-slate-100 pt-2.5">
                                <button
                                  type="button"
                                  onClick={() => setEditingPipeId('')}
                                  className="cr-btn-sm"
                                >
                                  {isZh ? '取消' : 'Cancel'}
                                </button>
                                <button
                                  type="button"
                                  disabled={isSaving}
                                  onClick={() =>
                                    savePipelineSchedule(p.id, {
                                      enabled: true,
                                      schedule: popoverCron,
                                      webhook_url: popoverWebhook,
                                    })
                                  }
                                  className="cr-btn-sm-primary"
                                >
                                  {isSaving ? t('common.saving') : t('common.save')}
                                </button>
                              </div>
                            </div>
                          )}
                        </td>

                        <td className="whitespace-nowrap px-4 py-3">
                          <ToggleSwitch
                            checked={isEnabled}
                            disabled={isSaving}
                            onChange={(next) =>
                              savePipelineSchedule(p.id, { enabled: next, schedule: p.schedule || '' })
                            }
                          />
                        </td>

                        <td className="whitespace-nowrap px-5 py-3 text-right">
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => handleRunNow(p.id)}
                              disabled={isRunning}
                              className="cr-btn-sm"
                            >
                              {isRunning ? (
                                <Loader2 className="h-3 w-3 animate-spin text-slate-500" />
                              ) : (
                                <Play className="h-3 w-3 text-slate-600" />
                              )}
                              {isRunning
                                ? isZh
                                  ? '运行中'
                                  : 'Running'
                                : isZh
                                  ? '立即运行'
                                  : 'Run now'}
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                setDrawerReportName('');
                                setDrawerPipeId(p.id);
                              }}
                              className={`inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2.5 text-[12px] font-medium transition-colors ${
                                isDrawerOpen
                                  ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                                  : 'border-slate-200/80 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900'
                              }`}
                            >
                              <Activity className="h-3 w-3" />
                              {isZh ? '日志' : 'Logs'}
                            </button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {/* 3. Right Slide-Over Execution Logs Drawer (Paginated + Historical Snapshot Chart) */}
      {drawerPipeId && (
        <div className="fixed inset-0 z-40 flex justify-end">
          <div
            className="fixed inset-0 bg-slate-900/20 backdrop-blur-[1px]"
            onClick={() => setDrawerPipeId('')}
          />
          <aside className="relative z-50 flex h-full w-full max-w-2xl flex-col border-l border-slate-200 bg-white shadow-2xl">
            {/* Drawer Header */}
            <div className="flex items-start justify-between gap-3 border-b border-slate-100 px-5 py-4">
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <Activity className="h-4 w-4 shrink-0 text-slate-500" />
                  <h2 className="truncate text-[15px] font-semibold text-slate-900">{drawerLabel}</h2>
                  <CopyIdButton id={drawerPipeId} onNotify={onNotify} />
                </div>
                {runs.length > 0 && (
                  <p className="mt-0.5 truncate text-[12px] text-slate-500">
                    {isZh
                      ? `共 ${runs.length} 条记录，点击成功记录可查看历史快照图表`
                      : `${runs.length} runs · click a succeeded run to view its chart`}
                  </p>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => handleRunNow(drawerPipeId)}
                  disabled={runningPipeId === drawerPipeId}
                  className="cr-btn-sm-primary"
                >
                  {runningPipeId === drawerPipeId ? (
                    <Loader2 className="h-3 w-3 animate-spin" />
                  ) : (
                    <Play className="h-3 w-3" />
                  )}
                  {isZh ? '立即运行' : 'Run now'}
                </button>
                <button
                  type="button"
                  onClick={() => loadRuns(drawerPipeId)}
                  disabled={loadingRuns}
                  title={t('common.refresh')}
                  className="cr-btn-sm !px-2"
                >
                  <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${loadingRuns ? 'animate-spin' : ''}`} />
                </button>
                <button
                  type="button"
                  onClick={() => setDrawerPipeId('')}
                  aria-label={t('common.close')}
                  className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>

            {/* Drawer Body */}
            <div className="flex-1 overflow-y-auto p-5">
              {loadingRuns && runs.length === 0 ? (
                <div className="flex items-center justify-center gap-2 py-16 text-xs text-slate-500">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  {t('common.loading')}
                </div>
              ) : runs.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 px-6 py-14 text-center">
                  <Activity className="mx-auto mb-2.5 h-6 w-6 text-slate-300" />
                  <p className="text-[13px] text-slate-500">{t('schedules.noRuns')}</p>
                  <button
                    type="button"
                    onClick={() => handleRunNow(drawerPipeId)}
                    disabled={runningPipeId === drawerPipeId}
                    className="cr-btn-primary mt-4 !h-8 !text-xs"
                  >
                    <Play className="h-3.5 w-3.5" />
                    {isZh ? '立即运行一次' : 'Run once now'}
                  </button>
                </div>
              ) : (
                <div className="space-y-3">
                  {pagedRuns.map((r) => {
                    const isFailed = r.status === 'failed';
                    const isSucceeded = r.status === 'succeeded';
                    const isExpanded = expandedRunId === r.id;
                    const previewData = runPreviews[r.id];
                    const previewErr = previewErrors[r.id];
                    const isLoadingPreview = loadingPreviewRunId === r.id;

                    return (
                      <div
                        key={r.id}
                        className={`rounded-xl border text-xs transition-colors ${
                          isFailed
                            ? 'border-rose-200/90 bg-rose-50/40'
                            : isExpanded
                              ? 'border-indigo-200 bg-indigo-50/20'
                              : 'border-slate-200/80 bg-white hover:border-slate-300'
                        }`}
                      >
                        <div
                          onClick={() => isSucceeded && handleToggleRunChart(r)}
                          className={`p-3.5 ${isSucceeded ? 'cursor-pointer' : ''}`}
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex flex-wrap items-center gap-2">
                              <span
                                className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
                                  isSucceeded
                                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                                    : isFailed
                                      ? 'bg-rose-100 text-rose-700'
                                      : 'bg-blue-50 text-blue-700'
                                }`}
                              >
                                {isSucceeded ? (
                                  <CheckCircle2 className="h-3 w-3" />
                                ) : isFailed ? (
                                  <AlertCircle className="h-3 w-3" />
                                ) : (
                                  <Loader2 className="h-3 w-3 animate-spin" />
                                )}
                                {runStatusLabel(r.status)}
                              </span>
                              <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                                {r.trigger}
                              </span>
                              <span className="font-mono text-[11px] text-slate-500">
                                {r.version > 0 ? `v${r.version}` : 'workspace'}
                              </span>
                            </div>
                            <span className="font-mono text-[11px] text-slate-500" title={r.started_at}>
                              {r.started_at.slice(0, 19).replace('T', ' ')}
                            </span>
                          </div>

                          <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 text-[12px] text-slate-600">
                            <div className="flex flex-wrap items-center gap-4">
                              <span>
                                {t('schedules.colRows')}:{' '}
                                <strong className="font-mono text-slate-900">{r.row_count}</strong>
                              </span>
                              <span>
                                {t('schedules.colDuration')}:{' '}
                                <strong className="font-mono text-slate-900">{r.duration_ms} ms</strong>
                              </span>
                            </div>

                            {isSucceeded && (
                              <span className="inline-flex items-center gap-1 text-[11px] font-medium text-indigo-600">
                                <BarChart3 className="h-3 w-3" />
                                {isExpanded
                                  ? isZh
                                    ? '收起图表'
                                    : 'Hide chart'
                                  : isZh
                                    ? '查看结果图表'
                                    : 'View chart'}
                                {isExpanded ? (
                                  <ChevronUp className="h-3 w-3" />
                                ) : (
                                  <ChevronDown className="h-3 w-3" />
                                )}
                              </span>
                            )}
                          </div>
                        </div>

                        {/* Expanded Historical Snapshot Chart */}
                        {isExpanded && (
                          <div className="border-t border-slate-100 bg-white px-4 py-3.5">
                            {isLoadingPreview ? (
                              <div className="flex items-center justify-center gap-2 py-10 text-xs text-slate-500">
                                <Loader2 className="h-4 w-4 animate-spin" />
                                {isZh ? '加载历史快照图表中...' : 'Loading snapshot chart...'}
                              </div>
                            ) : previewErr ? (
                              <div className="rounded-lg border border-rose-200 bg-rose-50/70 p-3 text-xs text-rose-700">
                                {previewErr}
                              </div>
                            ) : previewData ? (
                              <div className="space-y-3">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                  <div className="flex items-center gap-2">
                                    <span
                                      className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                                        previewData.from_snapshot
                                          ? 'bg-emerald-50 text-emerald-700'
                                          : 'bg-blue-50 text-blue-700'
                                      }`}
                                    >
                                      {previewData.from_snapshot ? t('dashboard.snapshot') : t('dashboard.live')}
                                    </span>
                                    <span className="text-[11px] text-slate-500">
                                      {isZh
                                        ? `共 ${previewData.result.row_count} 行数据`
                                        : `${previewData.result.row_count} rows`}
                                    </span>
                                  </div>
                                  <a
                                    href={buildPreviewURL(drawerPipeId, {
                                      runId: r.id,
                                      format: 'csv',
                                      locale,
                                    })}
                                    className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-0.5 text-[11px] font-medium text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900"
                                  >
                                    <Download className="h-3 w-3 text-slate-400" />
                                    CSV
                                  </a>
                                </div>
                                <ChartCanvas
                                  rows={previewData.result.preview_rows || []}
                                  columns={previewData.result.columns || []}
                                  chart={previewData.chart}
                                  height={240}
                                />
                              </div>
                            ) : null}
                          </div>
                        )}

                        {r.error_message && (
                          <div className="mx-3.5 mb-3.5 rounded-lg border border-rose-200/80 bg-white/95 p-2.5">
                            <div className="mb-1 flex items-center justify-between gap-2">
                              <span className="text-[11px] font-semibold text-rose-700">
                                {t('schedules.colError')}
                              </span>
                              <button
                                type="button"
                                onClick={() => copyErrorText(r.id, r.error_message || '')}
                                className={`inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded border transition-colors ${
                                  copiedRunId === r.id
                                    ? 'border-emerald-200 bg-emerald-50 text-emerald-600'
                                    : 'border-slate-200 bg-white text-slate-500 hover:border-slate-300 hover:text-slate-900'
                                }`}
                                title={
                                  copiedRunId === r.id
                                    ? isZh
                                      ? '已复制'
                                      : 'Copied'
                                    : isZh
                                      ? '复制报错信息'
                                      : 'Copy error'
                                }
                                aria-label={isZh ? '复制报错信息' : 'Copy error'}
                              >
                                {copiedRunId === r.id ? (
                                  <Check className="h-3 w-3 text-emerald-600" />
                                ) : (
                                  <Copy className="h-3 w-3" />
                                )}
                              </button>
                            </div>
                            <pre className="overflow-x-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed text-rose-800 select-text">
                              {r.error_message}
                            </pre>
                          </div>
                        )}

                        {r.attribution_note && (
                          <div className="mx-3.5 mb-3.5 rounded-lg border border-indigo-200/80 bg-indigo-50/45 p-3">
                            <div className="mb-1 flex items-center gap-1.5 text-[11px] font-semibold text-indigo-800">
                              <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
                              <span>{isZh ? 'AI 异常归因分析 (BYOK)' : 'AI Anomaly Attribution (BYOK)'}</span>
                            </div>
                            <div className="whitespace-pre-wrap text-[12px] leading-relaxed text-slate-700 select-text">
                              {r.attribution_note}
                            </div>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Pagination Footer */}
            {runs.length > RUNS_PAGE_SIZE && (
              <div className="flex items-center justify-between gap-3 border-t border-slate-100 bg-slate-50/60 px-5 py-3 text-xs text-slate-500">
                <span>
                  {isZh
                    ? `第 ${runPageStart + 1}–${Math.min(runPageStart + RUNS_PAGE_SIZE, runs.length)} 条，共 ${runs.length} 条`
                    : `${runPageStart + 1}–${Math.min(runPageStart + RUNS_PAGE_SIZE, runs.length)} of ${runs.length}`}
                </span>
                <div className="inline-flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => {
                      setRunsPage((p) => Math.max(1, p - 1));
                      setExpandedRunId('');
                    }}
                    disabled={safeRunPage <= 1}
                    className="cr-btn-sm"
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                    {t('dashboard.prevPage')}
                  </button>
                  <span className="px-2 font-mono text-slate-600">
                    {safeRunPage} / {totalRunPages}
                  </span>
                  <button
                    type="button"
                    onClick={() => {
                      setRunsPage((p) => Math.min(totalRunPages, p + 1));
                      setExpandedRunId('');
                    }}
                    disabled={safeRunPage >= totalRunPages}
                    className="cr-btn-sm"
                  >
                    {t('dashboard.nextPage')}
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            )}
          </aside>
        </div>
      )}

      {/* 4. Right Slide-Over Combined Report Push & Execution Logs Drawer */}
      {drawerReportName && (
        <div className="fixed inset-0 z-40 flex justify-end">
          <div
            className="fixed inset-0 bg-slate-900/20 backdrop-blur-[1px]"
            onClick={() => setDrawerReportName('')}
          />
          <aside className="relative z-50 flex h-full w-full max-w-2xl flex-col border-l border-slate-200 bg-white shadow-2xl">
            <div className="flex items-start justify-between gap-3 border-b border-slate-100 px-5 py-4">
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <Grid2x2 className="h-4 w-4 shrink-0 text-indigo-500" />
                  <h2 className="truncate text-[15px] font-semibold text-slate-900">{drawerReportLabel}</h2>
                  <CopyIdButton id={drawerReportName} onNotify={onNotify} />
                </div>
                <p className="mt-0.5 truncate text-[12px] text-slate-500">
                  {reportRuns.length > 0
                    ? isZh
                      ? `共 ${reportRuns.length} 条推送与执行记录`
                      : `${reportRuns.length} push & execution records`
                    : isZh
                      ? '记录每次定时或手动触发的子图执行与各通道推送结果'
                      : 'Tracks scheduled and manual runs with per-channel delivery status'}
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                {drawerReport && (
                  <button
                    type="button"
                    onClick={() => handleRunReportNow(drawerReport)}
                    disabled={runningReportName === drawerReport.name}
                    className="cr-btn-sm-primary"
                  >
                    {runningReportName === drawerReport.name ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : (drawerReport.notify?.length || 0) > 0 ? (
                      <Send className="h-3 w-3" />
                    ) : (
                      <Play className="h-3 w-3" />
                    )}
                    {(drawerReport.notify?.length || 0) > 0
                      ? isZh
                        ? '立即运行并推送'
                        : 'Run & Push'
                      : isZh
                        ? '仅刷新快照'
                        : 'Refresh only'}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => loadReportRuns(drawerReportName)}
                  disabled={loadingReportRuns}
                  title={t('common.refresh')}
                  className="cr-btn-sm !px-2"
                >
                  <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${loadingReportRuns ? 'animate-spin' : ''}`} />
                </button>
                <button
                  type="button"
                  onClick={() => setDrawerReportName('')}
                  aria-label={t('common.close')}
                  className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>

            <div className="flex-1 overflow-y-auto p-5">
              {loadingReportRuns && reportRuns.length === 0 ? (
                <div className="flex items-center justify-center gap-2 py-16 text-xs text-slate-500">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  {t('common.loading')}
                </div>
              ) : reportRuns.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 px-6 py-14 text-center">
                  <Send className="mx-auto mb-2.5 h-6 w-6 text-slate-300" />
                  <p className="text-[13px] text-slate-500">
                    {isZh ? '暂无推送或执行日志' : 'No push or execution logs yet'}
                  </p>
                  {drawerReport && (
                    <button
                      type="button"
                      onClick={() => handleRunReportNow(drawerReport)}
                      disabled={runningReportName === drawerReport.name}
                      className="cr-btn-primary mt-4 !h-8 !text-xs"
                    >
                      <Send className="h-3.5 w-3.5" />
                      {isZh ? '立即运行一次' : 'Run once now'}
                    </button>
                  )}
                </div>
              ) : (
                <div className="space-y-3">
                  {pagedReportRuns.map((r) => {
                    const isFailed = r.status === 'failed';
                    const isPartial = r.status === 'partial';
                    const isSucceeded = !isFailed && !isPartial;
                    const deliveries = r.deliveries || [];

                    return (
                      <div
                        key={r.id}
                        className={`rounded-xl border p-3.5 text-xs ${
                          isFailed
                            ? 'border-rose-200/90 bg-rose-50/40'
                            : isPartial
                              ? 'border-amber-200/90 bg-amber-50/35'
                              : 'border-slate-200/80 bg-white'
                        }`}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <span
                              className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
                                isSucceeded
                                  ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                                  : isPartial
                                    ? 'bg-amber-100 text-amber-800'
                                    : 'bg-rose-100 text-rose-700'
                              }`}
                            >
                              {isSucceeded ? (
                                <CheckCircle2 className="h-3 w-3" />
                              ) : (
                                <AlertCircle className="h-3 w-3" />
                              )}
                              {isSucceeded
                                ? isZh
                                  ? '成功'
                                  : 'Succeeded'
                                : isPartial
                                  ? isZh
                                    ? '部分失败'
                                    : 'Partial'
                                  : isZh
                                    ? '推送失败'
                                    : 'Failed'}
                            </span>
                            <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                              {r.trigger === 'schedule'
                                ? isZh
                                  ? '定时触发'
                                  : 'schedule'
                                : isZh
                                  ? '手动触发'
                                  : 'manual'}
                            </span>
                          </div>
                          <span className="font-mono text-[11px] text-slate-500" title={r.created_at}>
                            {r.created_at.slice(0, 19).replace('T', ' ')}
                          </span>
                        </div>

                        <div className="mt-2.5 flex flex-wrap items-center gap-4 text-[12px] text-slate-600">
                          <span>
                            {isZh ? '子图' : 'Panels'}:{' '}
                            <strong className="font-mono text-slate-900">{r.panel_count}</strong>
                          </span>
                          <span>
                            {isZh ? '总行数' : 'Rows'}:{' '}
                            <strong className="font-mono text-slate-900">{r.total_rows}</strong>
                          </span>
                          <span>
                            {isZh ? '已推送通道' : 'Delivered'}:{' '}
                            <strong className="font-mono text-slate-900">{r.notified_targets}</strong>
                          </span>
                          <span>
                            {t('schedules.colDuration')}:{' '}
                            <strong className="font-mono text-slate-900">{r.duration_ms} ms</strong>
                          </span>
                        </div>

                        {deliveries.length > 0 ? (
                          <div className="mt-3 space-y-1.5 border-t border-slate-100 pt-2.5">
                            {deliveries.map((d, idx) => (
                              <div
                                key={idx}
                                className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-100 bg-slate-50/60 px-2.5 py-1.5"
                              >
                                <div className="flex min-w-0 items-center gap-2">
                                  <span className="rounded bg-white px-1.5 py-0.5 font-mono text-[11px] font-medium text-slate-700 ring-1 ring-slate-200/80">
                                    {d.type}
                                  </span>
                                  {d.target && (
                                    <span className="truncate font-mono text-[11px] text-slate-500" title={d.target}>
                                      {d.target}
                                    </span>
                                  )}
                                </div>
                                <span
                                  className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                                    d.status === 'sent'
                                      ? 'bg-emerald-50 text-emerald-700'
                                      : d.status === 'failed'
                                        ? 'bg-rose-100 text-rose-700'
                                        : 'bg-slate-200/80 text-slate-600'
                                  }`}
                                >
                                  {d.status === 'sent'
                                    ? isZh
                                      ? '已发送'
                                      : 'Sent'
                                    : d.status === 'failed'
                                      ? isZh
                                        ? '发送失败'
                                        : 'Failed'
                                      : isZh
                                        ? '已跳过'
                                        : 'Skipped'}
                                </span>
                                {d.error && (
                                  <p className="w-full break-words font-mono text-[12px] text-rose-700">
                                    {d.error}
                                  </p>
                                )}
                              </div>
                            ))}
                          </div>
                        ) : (
                          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-dashed border-slate-200 bg-slate-50/50 px-3 py-2 text-[11px] text-slate-500">
                            <span>
                              {isZh
                                ? '本次运行未配置推送通道，仅刷新了数据快照。'
                                : 'No push channels configured for this run — snapshot refreshed only.'}
                            </span>
                            {onEditReportDelivery && (
                              <button
                                type="button"
                                onClick={() => {
                                  const name = drawerReportName;
                                  setDrawerReportName('');
                                  onEditReportDelivery(name);
                                }}
                                className="cursor-pointer font-medium text-indigo-600 hover:text-indigo-800 hover:underline"
                              >
                                {isZh ? '去配置通道 →' : 'Configure channels →'}
                              </button>
                            )}
                          </div>
                        )}

                        {r.warnings && r.warnings.length > 0 && (
                          <div className="mt-2.5 rounded-lg border border-amber-200/80 bg-amber-50/60 p-2.5 text-[11px] text-amber-800">
                            <div className="font-semibold">{isZh ? '执行告警' : 'Warnings'}</div>
                            <ul className="mt-1 list-disc space-y-0.5 pl-4">
                              {r.warnings.map((w, i) => (
                                <li key={i}>{w}</li>
                              ))}
                            </ul>
                          </div>
                        )}

                        {r.attribution_note && (
                          <div className="mt-2.5 rounded-lg border border-indigo-200/80 bg-indigo-50/45 p-2.5">
                            <div className="mb-1 flex items-center gap-1.5 text-[11px] font-semibold text-indigo-800">
                              <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
                              <span>{isZh ? 'AI 异常归因分析' : 'AI Anomaly Attribution'}</span>
                            </div>
                            <div className="whitespace-pre-wrap text-[12px] leading-relaxed text-slate-700 select-text">
                              {r.attribution_note}
                            </div>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {reportRuns.length > RUNS_PAGE_SIZE && (
              <div className="flex items-center justify-between gap-3 border-t border-slate-100 bg-slate-50/60 px-5 py-3 text-xs text-slate-500">
                <span>
                  {isZh
                    ? `第 ${reportRunPageStart + 1}–${Math.min(reportRunPageStart + RUNS_PAGE_SIZE, reportRuns.length)} 条，共 ${reportRuns.length} 条`
                    : `${reportRunPageStart + 1}–${Math.min(reportRunPageStart + RUNS_PAGE_SIZE, reportRuns.length)} of ${reportRuns.length}`}
                </span>
                <div className="inline-flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => setReportRunsPage((p) => Math.max(1, p - 1))}
                    disabled={safeReportRunPage <= 1}
                    className="cr-btn-sm"
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                    {t('dashboard.prevPage')}
                  </button>
                  <span className="px-2 font-mono text-slate-600">
                    {safeReportRunPage} / {totalReportRunPages}
                  </span>
                  <button
                    type="button"
                    onClick={() => setReportRunsPage((p) => Math.min(totalReportRunPages, p + 1))}
                    disabled={safeReportRunPage >= totalReportRunPages}
                    className="cr-btn-sm"
                  >
                    {t('dashboard.nextPage')}
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            )}
          </aside>
        </div>
      )}
    </div>
  );
}
