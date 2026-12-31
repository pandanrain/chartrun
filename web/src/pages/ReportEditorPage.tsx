import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  Bell,
  Check,
  CheckCircle2,
  Clock,
  GripVertical,
  LayoutGrid,
  Loader2,
  Plus,
  Radar,
  Search,
  Trash2,
  X,
} from 'lucide-react';
import {
  api,
  buildPreviewURL,
  DataSourceItem,
  formatPipelineLabel,
  hasProFeature,
  LicenseStatus,
  PipelineSummary,
  PreviewPayload,
  ReportNotifyTarget,
  ReportPanelSpec,
  ReportSpecItem,
  SensorTestResult,
} from '../api';
import { ChartCanvas } from '../components/ChartCanvas';
import { useI18n } from '../i18n';

type EditorTab = 'layout' | 'delivery';
type PickerFilter = 'all' | 'unselected' | 'selected';

interface ReportEditorPageProps {
  activeProject: string;
  mode: 'create' | 'edit';
  initialTab?: EditorTab;
  editingReport: ReportSpecItem | null;
  editingReportName?: string;
  dataLoaded: boolean;
  pipelines: PipelineSummary[];
  datasources: DataSourceItem[];
  licenseStatus?: LicenseStatus;
  onBack: () => void;
  onSaved: (reportName: string) => Promise<void> | void;
  onDeleted: (reportName: string) => Promise<void> | void;
  onNotify: (msg: string) => void;
}

function slugifyTitle(input: string): string {
  return input
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 48);
}

function serializeDraft(state: {
  title: string;
  name: string;
  schedule: string;
  panels: ReportPanelSpec[];
  notifyTargets: ReportNotifyTarget[];
  sensorEnabled: boolean;
  sensorSource: string;
  sensorSQL: string;
  sensorExpectedMin: string;
  sensorMaxRetries: string;
  sensorBackoffSec: string;
}): string {
  return JSON.stringify(state);
}

const REPORT_SCHEDULE_PRESETS = [
  { value: '', labelZh: '仅手动', labelEn: 'Manual only' },
  { value: '0 9 * * *', labelZh: '每天 09:00', labelEn: 'Daily 09:00' },
  { value: '0 9 * * 1-5', labelZh: '工作日 09:00', labelEn: 'Weekdays 09:00' },
  { value: '0 9 * * 1', labelZh: '每周一 09:00', labelEn: 'Mon 09:00' },
  { value: '0 * * * *', labelZh: '每小时', labelEn: 'Hourly' },
];

export function ReportEditorPage({
  activeProject,
  mode,
  initialTab,
  editingReport,
  editingReportName,
  dataLoaded,
  pipelines,
  datasources,
  licenseStatus,
  onBack,
  onSaved,
  onDeleted,
  onNotify,
}: ReportEditorPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const isEdit = mode === 'edit';
  const canMediaPush = hasProFeature(licenseStatus, 'media_push');
  const canSensor = hasProFeature(licenseStatus, 'readiness_sensor');

  const [activeTab, setActiveTab] = useState<EditorTab>(initialTab || 'layout');

  useEffect(() => {
    if (initialTab) setActiveTab(initialTab);
  }, [initialTab]);
  const [title, setTitle] = useState('');
  const [name, setName] = useState('');
  const [schedule, setSchedule] = useState('');
  const [nameTouched, setNameTouched] = useState(false);
  const [panels, setPanels] = useState<ReportPanelSpec[]>([]);
  const [notifyTargets, setNotifyTargets] = useState<ReportNotifyTarget[]>([]);

  // Upstream readiness sensor state
  const [sensorEnabled, setSensorEnabled] = useState(false);
  const [sensorSource, setSensorSource] = useState('');
  const [sensorSQL, setSensorSQL] = useState('');
  const [sensorExpectedMin, setSensorExpectedMin] = useState('1');
  const [sensorMaxRetries, setSensorMaxRetries] = useState('3');
  const [sensorBackoffSec, setSensorBackoffSec] = useState('30');
  const [testingSensor, setTestingSensor] = useState(false);
  const [sensorResult, setSensorResult] = useState<SensorTestResult | null>(null);

  // Chart library search & filters
  const [searchQuery, setSearchQuery] = useState('');
  const [pickerFilter, setPickerFilter] = useState<PickerFilter>('all');
  const [publishedOnly, setPublishedOnly] = useState(false);

  // Drag-and-drop state
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [dragOverIndex, setDragOverIndex] = useState<number | null>(null);

  // Live chart preview cache keyed by pipeline_id (snapshot-backed, no refetch on reorder/resize)
  const [previewCache, setPreviewCache] = useState<
    Record<string, { loading: boolean; data?: PreviewPayload; error?: string }>
  >({});
  const requestedPreviewIdsRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    requestedPreviewIdsRef.current.clear();
    setPreviewCache({});
  }, [activeProject]);

  useEffect(() => {
    const missingIds = Array.from(new Set(panels.map((p) => p.pipeline_id))).filter(
      (pid) => pid && !requestedPreviewIdsRef.current.has(pid),
    );
    if (missingIds.length === 0) return;

    missingIds.forEach((pid) => requestedPreviewIdsRef.current.add(pid));
    setPreviewCache((prev) => {
      const next = { ...prev };
      missingIds.forEach((pid) => {
        if (!next[pid]) next[pid] = { loading: true };
      });
      return next;
    });

    let cancelled = false;
    missingIds.forEach((pid) => {
      api<PreviewPayload>(buildPreviewURL(pid))
        .then((data) => {
          if (cancelled) return;
          setPreviewCache((prev) => ({ ...prev, [pid]: { loading: false, data } }));
        })
        .catch((err) => {
          if (cancelled) return;
          setPreviewCache((prev) => ({
            ...prev,
            [pid]: { loading: false, error: (err as Error).message || 'Preview unavailable' },
          }));
        });
    });

    return () => {
      cancelled = true;
    };
  }, [panels]);

  // Form lifecycle state
  const [initialSnapshot, setInitialSnapshot] = useState('');
  const [saving, setSaving] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [discardPromptOpen, setDiscardPromptOpen] = useState(false);

  // Sync form state whenever target report or mode changes
  useEffect(() => {
    setConfirmDelete(false);
    setDiscardPromptOpen(false);
    setSensorResult(null);
    setDragIndex(null);
    setDragOverIndex(null);

    const defaultSource = datasources[0]?.name || '';
    if (isEdit && editingReport) {
      const nextTitle = editingReport.title || editingReport.name;
      const nextName = editingReport.name;
      const nextSchedule = editingReport.schedule || '';
      const nextPanels: ReportPanelSpec[] = (editingReport.panels || []).map((p) => ({
        pipeline_id: p.pipeline_id,
        title: p.title || '',
        col_span: p.col_span && p.col_span <= 6 ? 6 : 12,
      }));
      const nextNotify: ReportNotifyTarget[] = (editingReport.notify || []).map((n) => ({
        type: n.type || 'webhook',
        target: n.url || n.channel || n.target || '',
        attach_png: Boolean(n.attach_png),
        attach_pdf: Boolean(n.attach_pdf),
        on_warn_only: Boolean(n.on_warn_only),
      }));
      const hasSensor = Boolean(editingReport.readiness_sensor && editingReport.readiness_sensor.sql);
      const nextSensorSource = hasSensor
        ? editingReport.readiness_sensor?.source_ref || defaultSource
        : defaultSource;
      const nextSensorSQL = hasSensor ? editingReport.readiness_sensor?.sql || '' : '';
      const nextSensorMin = hasSensor ? String(editingReport.readiness_sensor?.expected_min ?? 1) : '1';
      const nextSensorRetries = hasSensor ? String(editingReport.readiness_sensor?.max_retries || 3) : '3';
      const nextSensorBackoff = hasSensor
        ? String(editingReport.readiness_sensor?.initial_backoff_sec || 30)
        : '30';

      setTitle(nextTitle);
      setName(nextName);
      setSchedule(nextSchedule);
      setNameTouched(true);
      setPanels(nextPanels);
      setNotifyTargets(nextNotify);
      setSensorEnabled(hasSensor);
      setSensorSource(nextSensorSource);
      setSensorSQL(nextSensorSQL);
      setSensorExpectedMin(nextSensorMin);
      setSensorMaxRetries(nextSensorRetries);
      setSensorBackoffSec(nextSensorBackoff);
      setInitialSnapshot(
        serializeDraft({
          title: nextTitle,
          name: nextName,
          schedule: nextSchedule,
          panels: nextPanels,
          notifyTargets: nextNotify,
          sensorEnabled: hasSensor,
          sensorSource: nextSensorSource,
          sensorSQL: nextSensorSQL,
          sensorExpectedMin: nextSensorMin,
          sensorMaxRetries: nextSensorRetries,
          sensorBackoffSec: nextSensorBackoff,
        }),
      );
    } else if (!isEdit) {
      setTitle('');
      setName('');
      setSchedule('');
      setNameTouched(false);
      setPanels([]);
      setNotifyTargets([]);
      setSensorEnabled(false);
      setSensorSource(defaultSource);
      setSensorSQL('');
      setSensorExpectedMin('1');
      setSensorMaxRetries('3');
      setSensorBackoffSec('30');
      setInitialSnapshot(
        serializeDraft({
          title: '',
          name: '',
          schedule: '',
          panels: [],
          notifyTargets: [],
          sensorEnabled: false,
          sensorSource: defaultSource,
          sensorSQL: '',
          sensorExpectedMin: '1',
          sensorMaxRetries: '3',
          sensorBackoffSec: '30',
        }),
      );
    }
  }, [isEdit, editingReport?.name, editingReport, datasources]);

  const currentSnapshot = useMemo(
    () =>
      serializeDraft({
        title,
        name,
        schedule,
        panels,
        notifyTargets,
        sensorEnabled,
        sensorSource,
        sensorSQL,
        sensorExpectedMin,
        sensorMaxRetries,
        sensorBackoffSec,
      }),
    [
      title,
      name,
      schedule,
      panels,
      notifyTargets,
      sensorEnabled,
      sensorSource,
      sensorSQL,
      sensorExpectedMin,
      sensorMaxRetries,
      sensorBackoffSec,
    ],
  );
  const isDirty = Boolean(initialSnapshot) && currentSnapshot !== initialSnapshot;

  useEffect(() => {
    if (!isDirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [isDirty]);

  const selectedIds = useMemo(() => new Set(panels.map((p) => p.pipeline_id)), [panels]);
  const pipelineMap = useMemo(() => new Map(pipelines.map((p) => [p.id, p])), [pipelines]);
  const hasUnpublishedDrafts = useMemo(
    () => pipelines.some((p) => !p.active_version || p.active_version <= 0),
    [pipelines],
  );

  const filteredPipelines = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return pipelines.filter((p) => {
      const isSelected = selectedIds.has(p.id);
      if (pickerFilter === 'selected' && !isSelected) return false;
      if (pickerFilter === 'unselected' && isSelected) return false;
      if (publishedOnly && (!p.active_version || p.active_version <= 0)) return false;
      if (!q) return true;
      const label = formatPipelineLabel(p, locale, activeProject).toLowerCase();
      return (
        label.includes(q) ||
        p.id.toLowerCase().includes(q) ||
        (p.title_zh || '').toLowerCase().includes(q) ||
        (p.title_en || '').toLowerCase().includes(q) ||
        (p.description || '').toLowerCase().includes(q)
      );
    });
  }, [pipelines, selectedIds, pickerFilter, publishedOnly, searchQuery, locale, activeProject]);

  const togglePipeline = (pipe: PipelineSummary) => {
    if (selectedIds.has(pipe.id)) {
      setPanels((prev) => prev.filter((p) => p.pipeline_id !== pipe.id));
    } else {
      setPanels((prev) => [
        ...prev,
        {
          pipeline_id: pipe.id,
          title: formatPipelineLabel(pipe, locale, activeProject),
          col_span: 12,
        },
      ]);
    }
  };

  const addAllFiltered = () => {
    const toAdd = filteredPipelines.filter((p) => !selectedIds.has(p.id));
    if (toAdd.length === 0) return;
    setPanels((prev) => [
      ...prev,
      ...toAdd.map((p) => ({
        pipeline_id: p.id,
        title: formatPipelineLabel(p, locale, activeProject),
        col_span: 12,
      })),
    ]);
  };

  const movePanel = (idx: number, dir: -1 | 1) => {
    const nextIdx = idx + dir;
    if (nextIdx < 0 || nextIdx >= panels.length) return;
    setPanels((prev) => {
      const copy = [...prev];
      const [item] = copy.splice(idx, 1);
      copy.splice(nextIdx, 0, item);
      return copy;
    });
  };

  const reorderPanels = (fromIdx: number, toIdx: number) => {
    if (fromIdx === toIdx || fromIdx < 0 || toIdx < 0 || fromIdx >= panels.length || toIdx >= panels.length) {
      return;
    }
    setPanels((prev) => {
      const copy = [...prev];
      const [moved] = copy.splice(fromIdx, 1);
      copy.splice(toIdx, 0, moved);
      return copy;
    });
  };

  const updatePanel = (idx: number, patch: Partial<ReportPanelSpec>) => {
    setPanels((prev) => prev.map((p, i) => (i === idx ? { ...p, ...patch } : p)));
  };

  const addNotifyTarget = () => {
    setNotifyTargets((prev) => [
      ...prev,
      { type: 'webhook', target: '', attach_png: false, attach_pdf: false, on_warn_only: false },
    ]);
  };

  const updateNotifyTarget = (idx: number, patch: Partial<ReportNotifyTarget>) => {
    setNotifyTargets((prev) => prev.map((item, i) => (i === idx ? { ...item, ...patch } : item)));
  };

  const removeNotifyTarget = (idx: number) => {
    setNotifyTargets((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleTestSensor = async () => {
    if (!sensorSource.trim() || !sensorSQL.trim()) {
      setSensorResult({
        ok: false,
        ready: false,
        error: isZh ? '请先选择数据源并填写探针 SQL' : 'Select a datasource and enter sensor SQL first',
      });
      return;
    }
    setTestingSensor(true);
    setSensorResult(null);
    try {
      const res = await api<SensorTestResult>('/api/v1/reports/test-sensor', {
        method: 'POST',
        body: JSON.stringify({
          source_ref: sensorSource.trim(),
          sql: sensorSQL.trim(),
          expected_min: Number(sensorExpectedMin) || 0,
        }),
      });
      setSensorResult(res);
    } catch (err) {
      setSensorResult({ ok: false, ready: false, error: (err as Error).message });
    } finally {
      setTestingSensor(false);
    }
  };

  const handleTitleChange = (val: string) => {
    setTitle(val);
    if (!isEdit && !nameTouched) {
      const slug = slugifyTitle(val);
      if (slug) setName(slug);
    }
  };

  const requestLeave = () => {
    if (isDirty && !saving) {
      setDiscardPromptOpen(true);
      return;
    }
    onBack();
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanName = name.trim().toLowerCase();
    const cleanTitle = title.trim() || cleanName;
    if (!cleanName || panels.length === 0 || saving) return;

    const cleanNotify = notifyTargets
      .map((n) => {
        const type = (n.type || 'webhook').trim().toLowerCase();
        const raw = (n.target || '').trim();
        const isUrl = raw.startsWith('http://') || raw.startsWith('https://');
        let urlVal = '';
        let channelVal = '';
        if (type === 'email') {
          channelVal = raw;
        } else if (type === 'slack') {
          if (isUrl) {
            urlVal = raw;
          } else {
            channelVal = raw;
          }
        } else {
          urlVal = raw;
        }
        return {
          type,
          url: urlVal,
          channel: channelVal,
          attach_png: Boolean(n.attach_png),
          attach_pdf: Boolean(n.attach_pdf),
          on_warn_only: Boolean(n.on_warn_only),
        };
      })
      .filter((n) => n.url !== '' || n.channel !== '');

    const payload: Record<string, unknown> = {
      name: cleanName,
      title: cleanTitle,
      schedule: schedule.trim(),
      enabled: editingReport ? editingReport.enabled : true,
      notify: cleanNotify,
      panels: panels.map((p) => ({
        pipeline_id: p.pipeline_id,
        title: (p.title || '').trim(),
        col_span: p.col_span || 12,
      })),
    };

    if (sensorEnabled && sensorSQL.trim()) {
      payload.readiness_sensor = {
        source_ref: sensorSource.trim(),
        sql: sensorSQL.trim(),
        expected_min: Number(sensorExpectedMin) || 0,
        max_retries: Math.max(1, Number(sensorMaxRetries) || 3),
        initial_backoff_sec: Math.max(1, Number(sensorBackoffSec) || 30),
      };
    } else {
      payload.clear_readiness_sensor = true;
    }

    setSaving(true);
    try {
      const url = isEdit
        ? `/api/v1/reports/${encodeURIComponent(editingReport!.name)}`
        : '/api/v1/reports';
      await api<ReportSpecItem>(url, {
        method: isEdit ? 'PUT' : 'POST',
        body: JSON.stringify(payload),
      });
      onNotify(
        isEdit
          ? t('report.updateSuccess', { title: cleanTitle })
          : t('report.createSuccess', { title: cleanTitle }),
      );
      await onSaved(cleanName);
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!editingReport || saving) return;
    if (!confirmDelete) {
      setConfirmDelete(true);
      return;
    }
    setSaving(true);
    try {
      await api(`/api/v1/reports/${encodeURIComponent(editingReport.name)}`, {
        method: 'DELETE',
      });
      onNotify(t('report.deleteSuccess', { name: editingReport.title || editingReport.name }));
      await onDeleted(editingReport.name);
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const targetPlaceholder = (type: string) => {
    switch (type) {
      case 'feishu':
        return isZh ? '飞书自定义机器人 Webhook 地址' : 'Feishu bot webhook URL';
      case 'dingtalk':
        return isZh ? '钉钉自定义机器人 Webhook 地址' : 'DingTalk bot webhook URL';
      case 'wecom':
        return isZh ? '企业微信群机器人 Webhook 地址' : 'WeCom bot webhook URL';
      case 'slack':
        return isZh ? 'Slack Channel ID（如 C01234567）' : 'Slack Channel ID (e.g. C01234567)';
      case 'email':
        return isZh ? '收件人邮箱，多个用逗号分隔' : 'Recipients separated by commas';
      default:
        return isZh ? 'Webhook 回调地址' : 'Webhook callback URL';
    }
  };

  if (isEdit && !editingReport) {
    if (!dataLoaded) {
      return (
        <div className="flex h-64 items-center justify-center text-xs text-slate-500">
          {t('common.loading')}
        </div>
      );
    }
    return (
      <div className="space-y-4">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2 py-1 text-xs font-medium text-slate-500 transition-colors hover:bg-slate-200/60 hover:text-slate-900"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          {isZh ? '返回数据报表' : 'Back to Reports'}
        </button>
        <div className="cr-card flex flex-col items-center justify-center px-6 py-14 text-center">
          <AlertCircle className="mb-3 h-7 w-7 text-slate-400" />
          <h2 className="text-sm font-semibold text-slate-900">
            {isZh
              ? `未找到组合报表「${editingReportName || ''}」`
              : `Report "${editingReportName || ''}" not found`}
          </h2>
          <p className="mt-1 text-xs text-slate-500">
            {isZh ? '可能已被删除或位于其他项目下。' : 'It may have been deleted or belongs to another project.'}
          </p>
        </div>
      </div>
    );
  }

  const validSlug = /^[a-z0-9][a-z0-9_-]*$/.test(name.trim().toLowerCase());
  const canSubmit = validSlug && panels.length > 0 && !saving;
  const deliveryBadgeCount = notifyTargets.length + (sensorEnabled ? 1 : 0);

  return (
    <form
      id="report-editor-form"
      onSubmit={handleSubmit}
      className="flex w-full min-w-0 flex-col gap-3 lg:h-[calc(100vh-48px)]"
    >
      {/* Top Breadcrumb Bar */}
      <nav
        aria-label="Breadcrumb"
        className="flex shrink-0 items-center gap-1.5 text-xs"
      >
        <button
          type="button"
          onClick={requestLeave}
          className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-md px-1.5 py-1 font-medium text-slate-500 transition-colors hover:bg-slate-200/60 hover:text-slate-900"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          <span>{t('nav.dashboard')}</span>
        </button>
        <span className="text-slate-300">/</span>
        <span className="truncate font-medium text-slate-800">
          {isEdit
            ? title.trim() || editingReport?.title || editingReport?.name || t('report.editTitle')
            : t('report.createTitle')}
        </span>
        {isEdit && (
          <>
            <span className="text-slate-300">/</span>
            <span className="shrink-0 text-slate-500">{isZh ? '编辑' : 'Edit'}</span>
          </>
        )}
      </nav>

      {/* Main Left-Right Split Workspace */}
      <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 lg:grid-cols-[320px_minmax(0,1fr)] xl:grid-cols-[340px_minmax(0,1fr)]">
      {/* Left Pane: Full-Height Chart Library */}
      <aside className="cr-card flex min-h-[420px] min-w-0 flex-col overflow-hidden lg:h-full lg:min-h-0">
        {/* Left Top Bar: Library Title + Selected Count */}
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-slate-100 px-3.5 py-2.5">
          <div className="flex items-center gap-2">
            <h2 className="text-[13px] font-semibold text-slate-900">
              {isZh ? '可选单图表' : 'Charts'}
            </h2>
            <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600">
              {isZh ? `已选 ${panels.length}/${pipelines.length}` : `${panels.length}/${pipelines.length}`}
            </span>
          </div>
          {hasUnpublishedDrafts && (
            <label className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-slate-500">
              <input
                type="checkbox"
                checked={publishedOnly}
                onChange={(e) => setPublishedOnly(e.target.checked)}
                className="h-3 w-3 rounded border-slate-300"
              />
              {isZh ? '仅已发布' : 'Published'}
            </label>
          )}
        </div>

        {/* Search, Filter & Bulk Actions */}
        <div className="shrink-0 border-b border-slate-100 bg-slate-50/50 px-3 py-2.5">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={isZh ? '搜索标题、ID 或说明...' : 'Search title, ID...'}
              className="cr-input !h-8 !bg-white !pl-8 !pr-7 !text-xs"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                aria-label={t('dashboard.clear')}
                className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          <div className="mt-2 flex items-center justify-between gap-2">
            <div className="cr-segmented !p-0.5">
              {([
                { id: 'all' as PickerFilter, label: isZh ? '全部' : 'All' },
                { id: 'unselected' as PickerFilter, label: isZh ? '未选' : 'Unselected' },
                { id: 'selected' as PickerFilter, label: isZh ? '已选' : 'Selected' },
              ]).map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setPickerFilter(item.id)}
                  className={`cr-segmented-item !h-6 !px-2.5 !text-[11px] ${
                    pickerFilter === item.id ? 'cr-segmented-item-active' : ''
                  }`}
                >
                  {item.label}
                </button>
              ))}
            </div>

            {pipelines.length > 0 && (
              <div className="flex shrink-0 items-center gap-2.5 text-[11px]">
                {filteredPipelines.some((p) => !selectedIds.has(p.id)) && (
                  <button
                    type="button"
                    onClick={addAllFiltered}
                    className="cr-accent-text cursor-pointer font-medium hover:underline"
                  >
                    {isZh ? '全选当前' : 'Select all'}
                  </button>
                )}
                {panels.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setPanels([])}
                    className="cursor-pointer text-slate-400 hover:text-rose-600"
                  >
                    {isZh ? '清空' : 'Clear'}
                  </button>
                )}
              </div>
            )}
          </div>
        </div>

        {/* Full-Height Scrollable Chart List */}
        <div className="min-h-0 flex-1 overflow-y-auto">
          {pipelines.length === 0 ? (
            <div className="flex h-48 items-center justify-center px-4 text-center text-xs text-slate-500">
              {t('report.noPipelinesHint')}
            </div>
          ) : filteredPipelines.length === 0 ? (
            <div className="flex h-40 flex-col items-center justify-center px-4 text-center text-xs text-slate-500">
              <span>{isZh ? '没有匹配的单图表' : 'No matching charts'}</span>
              {(searchQuery || pickerFilter !== 'all' || publishedOnly) && (
                <button
                  type="button"
                  onClick={() => {
                    setSearchQuery('');
                    setPickerFilter('all');
                    setPublishedOnly(false);
                  }}
                  className="cr-accent-text mt-2 cursor-pointer text-[12px] font-medium hover:underline"
                >
                  {isZh ? '重置筛选条件' : 'Reset filters'}
                </button>
              )}
            </div>
          ) : (
            <div className="divide-y divide-slate-100">
              {filteredPipelines.map((p) => {
                const checked = selectedIds.has(p.id);
                const isPublished = Boolean(p.active_version && p.active_version > 0);
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => togglePipeline(p)}
                    className={`flex w-full cursor-pointer items-center gap-2.5 border-l-2 px-3 py-2 text-left transition-colors ${
                      checked
                        ? 'border-l-[var(--cr-accent)] bg-amber-50/45'
                        : 'border-l-transparent bg-white hover:bg-slate-50/80'
                    }`}
                  >
                    <span
                      className={`flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border transition-colors ${
                        checked ? 'cr-accent-pill-active' : 'border-slate-300 bg-white'
                      }`}
                    >
                      {checked && <Check className="h-2.5 w-2.5" />}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center justify-between gap-1.5">
                        <span className="truncate text-[13px] font-medium leading-tight text-slate-900">
                          {formatPipelineLabel(p, locale, activeProject)}
                        </span>
                        <span
                          className={`shrink-0 rounded px-1 py-px font-mono text-[11px] font-medium ${
                            isPublished
                              ? 'bg-emerald-50 text-emerald-700'
                              : 'bg-slate-100 text-slate-500'
                          }`}
                        >
                          {isPublished ? `v${p.active_version}` : isZh ? '草稿' : 'Draft'}
                        </span>
                      </span>
                      <span className="mt-0.5 block truncate font-mono text-[11px] leading-tight text-slate-500">
                        {p.id}
                      </span>
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </aside>

      {/* Right Pane: Header + Title/ID Metadata + Tabs + Canvas / Delivery */}
      <div className="cr-card flex min-h-[520px] min-w-0 flex-col overflow-hidden lg:h-full lg:min-h-0">
        {/* Right Top Action Bar */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-slate-100 px-5 py-2.5">
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <h1 className="min-w-0 truncate text-[15px] font-semibold tracking-tight text-slate-900">
              {isEdit
                ? title.trim() || editingReport?.title || editingReport?.name || t('report.editTitle')
                : t('report.createTitle')}
            </h1>
            <span className="inline-flex shrink-0 items-center gap-1.5 rounded-md border border-slate-200/90 bg-slate-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-slate-600">
              <span
                className="h-1.5 w-1.5 shrink-0 rounded-full"
                style={{ backgroundColor: 'var(--cr-accent)' }}
              />
              {activeProject}
            </span>
            {isDirty && (
              <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 ring-1 ring-amber-200/70">
                <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
                {isZh ? '未保存' : 'Unsaved'}
              </span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-2">
            {isEdit && (
              <button
                type="button"
                onClick={handleDelete}
                disabled={saving}
                className={`inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-lg border px-2.5 text-xs font-medium transition-colors ${
                  confirmDelete
                    ? 'border-rose-300 bg-rose-600 text-white hover:bg-rose-700'
                    : 'border-rose-200 bg-white text-rose-600 hover:bg-rose-50'
                }`}
              >
                <Trash2 className="h-3.5 w-3.5" />
                {confirmDelete ? t('report.deleteConfirm') : isZh ? '删除' : 'Delete'}
              </button>
            )}
            <button
              type="button"
              onClick={requestLeave}
              disabled={saving}
              className="cr-btn-secondary !h-7 shrink-0 !px-3 !text-xs"
            >
              {t('table.cancel')}
            </button>
            <button
              type="submit"
              disabled={!canSubmit}
              className="cr-btn-primary !h-7 shrink-0 !px-3.5 !text-xs"
            >
              {saving ? t('common.saving') : t('common.save')}
            </button>
          </div>
        </div>

        {/* Inline Unsaved Changes Prompt */}
        {discardPromptOpen && (
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-amber-200 bg-amber-50/90 px-5 py-2.5 text-xs text-amber-900">
            <div className="flex items-center gap-2">
              <AlertCircle className="h-4 w-4 shrink-0 text-amber-600" />
              <span>
                {isZh
                  ? '当前有尚未保存的更改，确定放弃并返回数据报表吗？'
                  : 'You have unsaved changes. Discard them and return to Reports?'}
              </span>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setDiscardPromptOpen(false)}
                className="cr-btn-sm !h-7"
              >
                {isZh ? '继续编辑' : 'Keep Editing'}
              </button>
              <button
                type="button"
                onClick={onBack}
                className="inline-flex h-7 cursor-pointer items-center rounded-lg bg-amber-600 px-3 text-xs font-medium text-white transition-colors hover:bg-amber-700"
              >
                {isZh ? '放弃更改' : 'Discard'}
              </button>
            </div>
          </div>
        )}

        {/* Right Metadata Strip: Title + Report ID */}
        <div className="shrink-0 border-b border-slate-100 bg-slate-50/40 px-5 py-3">
          <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
            <div className="min-w-0">
              <label className="mb-1 block text-[12px] font-medium text-slate-600">
                {t('report.titleLabel')}
              </label>
              <input
                type="text"
                value={title}
                onChange={(e) => handleTitleChange(e.target.value)}
                placeholder={t('report.titlePlaceholder')}
                className="cr-input !h-8 !bg-white !text-xs"
                autoFocus={!isEdit}
              />
            </div>
            <div className="min-w-0">
              <div className="mb-1 flex items-baseline justify-between gap-2">
                <label className="shrink-0 text-[12px] font-medium text-slate-600">
                  {t('report.nameLabel')}
                </label>
                <span
                  className="truncate font-mono text-[11px] text-slate-500"
                  title={`reports/${name.trim().toLowerCase() || 'my_report'}.yaml`}
                >
                  reports/{name.trim().toLowerCase() || 'my_report'}.yaml
                </span>
              </div>
              <input
                type="text"
                value={name}
                disabled={isEdit}
                onChange={(e) => {
                  setNameTouched(true);
                  setName(e.target.value);
                }}
                placeholder={t('report.namePlaceholder')}
                className="cr-input !h-8 !bg-white font-mono !text-xs disabled:!bg-slate-100/70 disabled:text-slate-500"
              />
            </div>
          </div>
        </div>

        {/* Right Underline Tabs + Context Hint */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-slate-200/80 px-5">
          <nav className="-mb-px flex items-center gap-1">
            <button
              type="button"
              onClick={() => setActiveTab('layout')}
              className={`inline-flex shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2 text-[13px] transition-colors ${
                activeTab === 'layout'
                  ? 'border-[var(--cr-accent)] font-semibold text-slate-950'
                  : 'border-transparent font-medium text-slate-500 hover:border-slate-300 hover:text-slate-800'
              }`}
            >
              <LayoutGrid className="h-3.5 w-3.5" />
              {isZh ? '画布布局' : 'Layout'}
              <span
                className={`rounded-full px-1.5 py-px font-mono text-[11px] ${
                  activeTab === 'layout'
                    ? 'bg-slate-900/[0.08] text-slate-800'
                    : 'bg-slate-100 text-slate-500'
                }`}
              >
                {panels.length}
              </span>
            </button>
            <button
              type="button"
              onClick={() => setActiveTab('delivery')}
              className={`inline-flex shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2 text-[13px] transition-colors ${
                activeTab === 'delivery'
                  ? 'border-[var(--cr-accent)] font-semibold text-slate-950'
                  : 'border-transparent font-medium text-slate-500 hover:border-slate-300 hover:text-slate-800'
              }`}
            >
              <Bell className="h-3.5 w-3.5" />
              {isZh ? '推送与探针' : 'Delivery & Sensor'}
              {deliveryBadgeCount > 0 && (
                <span
                  className={`rounded-full px-1.5 py-px font-mono text-[11px] ${
                    activeTab === 'delivery'
                      ? 'bg-slate-900/[0.08] text-slate-800'
                      : 'bg-slate-100 text-slate-500'
                  }`}
                >
                  {deliveryBadgeCount}
                </span>
              )}
            </button>
          </nav>


        </div>

        {/* Right Scrollable Workspace Body */}
        <div className="min-h-0 flex-1 overflow-y-auto p-4">
          {activeTab === 'layout' && (
            <>
              {panels.length === 0 ? (
                <div className="flex h-full min-h-[300px] flex-col items-center justify-center rounded-xl border border-dashed border-slate-200 bg-slate-50/40 px-6 text-center">
                  <LayoutGrid className="mb-2.5 h-6 w-6 text-slate-300" />
                  <p className="text-xs font-medium text-slate-600">
                    {isZh ? '点击左侧图表加入排版' : 'Pick charts from the left library.'}
                  </p>
                </div>
              ) : (
                <div className="grid grid-cols-12 gap-3.5">
                  {panels.map((panel, idx) => {
                    const isHalf = (panel.col_span || 12) <= 6;
                    const pipe = pipelineMap.get(panel.pipeline_id);
                    const isDragging = dragIndex === idx;
                    const isDragOver = dragOverIndex === idx && dragIndex !== null && dragIndex !== idx;
                    const previewEntry = previewCache[panel.pipeline_id];
                    return (
                      <div
                        key={`${panel.pipeline_id}-${idx}`}
                        draggable
                        onDragStart={(e) => {
                          setDragIndex(idx);
                          e.dataTransfer.effectAllowed = 'move';
                          e.dataTransfer.setData('text/plain', String(idx));
                        }}
                        onDragOver={(e) => {
                          e.preventDefault();
                          e.dataTransfer.dropEffect = 'move';
                          if (dragOverIndex !== idx) setDragOverIndex(idx);
                        }}
                        onDragLeave={() => {
                          if (dragOverIndex === idx) setDragOverIndex(null);
                        }}
                        onDrop={(e) => {
                          e.preventDefault();
                          const from = dragIndex ?? Number(e.dataTransfer.getData('text/plain'));
                          if (Number.isInteger(from)) {
                            reorderPanels(from, idx);
                          }
                          setDragIndex(null);
                          setDragOverIndex(null);
                        }}
                        onDragEnd={() => {
                          setDragIndex(null);
                          setDragOverIndex(null);
                        }}
                        className={`${
                          isHalf ? 'col-span-12 md:col-span-6' : 'col-span-12'
                        } group flex flex-col overflow-hidden rounded-xl border bg-white transition-all ${
                          isDragOver
                            ? 'border-[var(--cr-accent)] ring-2 ring-[var(--cr-accent-ring)]'
                            : 'border-slate-200/90 hover:border-slate-300'
                        } ${isDragging ? 'opacity-50' : ''}`}
                      >
                        {/* Compact Single-Row Card Header: Drag + Index + Inline Title + Actions */}
                        <div className="flex items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/40 px-2.5 py-1.5">
                          <div className="flex min-w-0 flex-1 items-center gap-1.5">
                            <span
                              title={isZh ? '拖拽排序' : 'Drag to reorder'}
                              className="shrink-0 cursor-grab rounded p-0.5 text-slate-300 transition-colors hover:bg-slate-200/60 hover:text-slate-600 active:cursor-grabbing"
                            >
                              <GripVertical className="h-3.5 w-3.5" />
                            </span>
                            <span className="shrink-0 rounded bg-slate-200/70 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-slate-600">
                              #{idx + 1}
                            </span>
                            <input
                              type="text"
                              value={panel.title || ''}
                              onChange={(e) => updatePanel(idx, { title: e.target.value })}
                              onMouseDown={(e) => e.stopPropagation()}
                              placeholder={
                                pipe
                                  ? formatPipelineLabel(pipe, locale, activeProject)
                                  : t('report.panelTitlePlaceholder')
                              }
                              title={`${panel.pipeline_id} (${isZh ? '点击可自定义卡片标题' : 'Click to edit title'})`}
                              className="h-7 min-w-0 flex-1 truncate rounded-md border border-transparent bg-transparent px-1.5 text-[13px] font-semibold text-slate-900 placeholder:text-slate-500 hover:border-slate-200 hover:bg-white/80 focus:border-slate-300 focus:bg-white focus:outline-none"
                            />
                          </div>

                          <div className="flex shrink-0 items-center gap-1">
                            <div className="flex items-center">
                              <button
                                type="button"
                                disabled={idx === 0}
                                onClick={() => movePanel(idx, -1)}
                                title={isZh ? '前移' : 'Move up'}
                                className="cursor-pointer rounded p-1 text-slate-400 hover:bg-slate-200/60 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-30"
                              >
                                <ArrowUp className="h-3 w-3" />
                              </button>
                              <button
                                type="button"
                                disabled={idx === panels.length - 1}
                                onClick={() => movePanel(idx, 1)}
                                title={isZh ? '后移' : 'Move down'}
                                className="cursor-pointer rounded p-1 text-slate-400 hover:bg-slate-200/60 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-30"
                              >
                                <ArrowDown className="h-3 w-3" />
                              </button>
                            </div>
                            <div className="cr-segmented !p-0.5">
                              <button
                                type="button"
                                onClick={() => updatePanel(idx, { col_span: 12 })}
                                className={`cr-segmented-item !h-5 !px-2 !text-[11px] ${
                                  !isHalf ? 'cr-segmented-item-active' : ''
                                }`}
                              >
                                {isZh ? '全宽' : 'Full'}
                              </button>
                              <button
                                type="button"
                                onClick={() => updatePanel(idx, { col_span: 6 })}
                                className={`cr-segmented-item !h-5 !px-2 !text-[11px] ${
                                  isHalf ? 'cr-segmented-item-active' : ''
                                }`}
                              >
                                {isZh ? '半宽' : 'Half'}
                              </button>
                            </div>
                            <button
                              type="button"
                              onClick={() => setPanels((prev) => prev.filter((_, i) => i !== idx))}
                              title={isZh ? '移出画布' : 'Remove'}
                              className="cursor-pointer rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                            >
                              <X className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        </div>

                        {/* Real Chart Canvas Preview */}
                        <div className="px-3 py-2.5">
                          {!previewEntry || previewEntry.loading ? (
                            <div className="flex h-[200px] items-center justify-center gap-2 text-xs text-slate-500">
                              <Loader2 className="h-3.5 w-3.5 animate-spin" />
                              <span>{isZh ? '加载图表预览...' : 'Loading preview...'}</span>
                            </div>
                          ) : previewEntry.error ? (
                            <div className="flex h-[160px] flex-col items-center justify-center rounded-lg border border-dashed border-slate-200 bg-slate-50/60 px-4 text-center">
                              <span className="font-mono text-[11px] text-slate-500">{panel.pipeline_id}</span>
                              <span className="mt-1 text-[11px] text-slate-500">
                                {isZh ? '暂无快照预览（保存后可在数据报表运行出图）' : previewEntry.error}
                              </span>
                            </div>
                          ) : (
                            <ChartCanvas
                              rows={previewEntry.data?.result?.preview_rows || []}
                              columns={previewEntry.data?.result?.columns || []}
                              chart={previewEntry.data?.chart}
                              height={210}
                              animate={false}
                            />
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </>
          )}

          {/* Tab 2: Delivery Channels & Upstream Readiness Sensor */}
          {activeTab === 'delivery' && (
            <div className="space-y-4">
          {/* Cron Schedule */}
          <section className="cr-card p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Clock className="h-4 w-4 text-slate-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">
                  {isZh ? '定时推送调度（Cron）' : 'Push Schedule (Cron)'}
                </h2>
              </div>
              <span className="font-mono text-[11px] text-slate-500">
                {schedule.trim() || (isZh ? '仅手动运行' : 'Manual only')}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                {REPORT_SCHEDULE_PRESETS.map((preset) => {
                  const active = schedule.trim() === preset.value;
                  return (
                    <button
                      key={preset.value || 'manual'}
                      type="button"
                      onClick={() => setSchedule(preset.value)}
                      className={`cursor-pointer rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors ${
                        active
                          ? 'border-slate-900 bg-slate-900 text-white'
                          : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900'
                      }`}
                    >
                      {isZh ? preset.labelZh : preset.labelEn}
                    </button>
                  );
                })}
              </div>
              <input
                type="text"
                value={schedule}
                onChange={(e) => setSchedule(e.target.value)}
                placeholder={isZh ? '自定义 Cron（如 0 9 * * *，留空仅手动）' : 'Custom cron (e.g. 0 9 * * *)'}
                className="cr-input !h-8 min-w-[210px] flex-1 font-mono !text-xs"
              />
            </div>
          </section>

          {/* Multi-Channel Notification Targets */}
          <section className="cr-card p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Bell className="h-4 w-4 text-slate-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">
                  {isZh ? '推送通道（定时运行后自动发送）' : 'Notification Channels'}
                </h2>
                {!canMediaPush && (
                  <span className="rounded bg-amber-50 px-1.5 py-0.5 text-[11px] font-semibold text-amber-700 ring-1 ring-amber-200/70">
                    {isZh ? '富媒体需 Pro' : 'Rich Media: Pro'}
                  </span>
                )}
              </div>
              <button type="button" onClick={addNotifyTarget} className="cr-btn-sm">
                <Plus className="h-3.5 w-3.5" />
                {isZh ? '添加通道' : 'Add Target'}
              </button>
            </div>

            {notifyTargets.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/50 px-4 py-6 text-center text-xs text-slate-500">
                {isZh ? '尚未配置推送通道' : 'No notification channels configured'}
              </div>
            ) : (
              <div className="space-y-3">
                {notifyTargets.map((nt, idx) => {
                  const isRich = nt.type !== 'webhook';
                  return (
                    <div
                      key={idx}
                      className="space-y-2.5 rounded-xl border border-slate-200/80 bg-slate-50/40 p-3.5"
                    >
                      <div className="flex flex-wrap items-center gap-2.5">
                        <select
                          value={nt.type}
                          onChange={(e) =>
                            updateNotifyTarget(idx, {
                              type: e.target.value,
                              attach_png: e.target.value !== 'webhook' ? Boolean(nt.attach_png) : false,
                              attach_pdf: e.target.value === 'email' ? Boolean(nt.attach_pdf) : false,
                            })
                          }
                          className="cr-input !h-8 !w-40 !text-xs"
                        >
                          <option value="webhook">Webhook</option>
                          <option value="feishu" disabled={!canMediaPush}>
                            {isZh ? '飞书 (Pro)' : 'Feishu (Pro)'}
                          </option>
                          <option value="dingtalk" disabled={!canMediaPush}>
                            {isZh ? '钉钉机器人 (Pro)' : 'DingTalk (Pro)'}
                          </option>
                          <option value="wecom" disabled={!canMediaPush}>
                            {isZh ? '企业微信机器人 (Pro)' : 'WeCom (Pro)'}
                          </option>
                          <option value="slack" disabled={!canMediaPush}>
                            Slack (Pro)
                          </option>
                          <option value="email" disabled={!canMediaPush}>
                            {isZh ? '邮件 SMTP (Pro)' : 'Email SMTP (Pro)'}
                          </option>
                        </select>
                        <input
                          type="text"
                          value={nt.target || ''}
                          onChange={(e) => updateNotifyTarget(idx, { target: e.target.value })}
                          placeholder={targetPlaceholder(nt.type)}
                          className="cr-input !h-8 min-w-[240px] flex-1 font-mono !text-xs"
                        />
                        <button
                          type="button"
                          onClick={() => removeNotifyTarget(idx)}
                          className="cursor-pointer rounded p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                          aria-label={t('common.close')}
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      </div>
                      <div className="flex flex-wrap items-center gap-4 text-[12px] text-slate-600">
                        {isRich && (
                          <label className="inline-flex cursor-pointer items-center gap-1.5">
                            <input
                              type="checkbox"
                              disabled={!canMediaPush}
                              checked={Boolean(nt.attach_png)}
                              onChange={(e) => updateNotifyTarget(idx, { attach_png: e.target.checked })}
                              className="h-3.5 w-3.5 rounded border-slate-300 disabled:opacity-50"
                            />
                            {isZh ? '附带高清 PNG 图表' : 'Attach PNG'}
                          </label>
                        )}
                        {(nt.type === 'email' || nt.type === 'slack') && (
                          <label className="inline-flex cursor-pointer items-center gap-1.5">
                            <input
                              type="checkbox"
                              disabled={!canMediaPush}
                              checked={Boolean(nt.attach_pdf)}
                              onChange={(e) => updateNotifyTarget(idx, { attach_pdf: e.target.checked })}
                              className="h-3.5 w-3.5 rounded border-slate-300 disabled:opacity-50"
                            />
                            {isZh ? '附带 PDF 报表' : 'Attach PDF'}
                          </label>
                        )}
                        <label className="inline-flex cursor-pointer items-center gap-1.5">
                          <input
                            type="checkbox"
                            checked={Boolean(nt.on_warn_only)}
                            onChange={(e) => updateNotifyTarget(idx, { on_warn_only: e.target.checked })}
                            className="h-3.5 w-3.5 rounded border-slate-300"
                          />
                          {isZh ? '仅断言告警时推送' : 'Only on warnings'}
                        </label>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          {/* Upstream Readiness Sensor (Pro) */}
          <section className="cr-card p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Radar className="h-4 w-4 text-indigo-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">
                  {isZh ? '上游数仓就绪探针（Readiness Sensor）' : 'Upstream Readiness Sensor'}
                </h2>
                <span
                  className={`rounded-full px-1.5 py-0.5 text-[11px] font-semibold ${
                    canSensor
                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                      : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/70'
                  }`}
                >
                  {canSensor ? 'Pro' : isZh ? '需 Pro 许可证' : 'Pro Required'}
                </span>
              </div>
              <label
                className={`inline-flex items-center gap-1.5 text-xs font-medium ${
                  canSensor ? 'cursor-pointer text-slate-700' : 'cursor-not-allowed text-slate-500'
                }`}
              >
                <input
                  type="checkbox"
                  disabled={!canSensor}
                  checked={sensorEnabled}
                  onChange={(e) => {
                    setSensorEnabled(e.target.checked);
                    setSensorResult(null);
                  }}
                  className="h-3.5 w-3.5 rounded border-slate-300 disabled:opacity-50"
                />
                {isZh ? '启用探针' : 'Enable Sensor'}
              </label>
            </div>
            {sensorEnabled && (
              <p className="mt-1.5 text-xs text-slate-500">
                {isZh
                  ? '推送前校验上游数据就绪，未达阈值自动重试。'
                  : 'Checks upstream data readiness before delivery; retries until threshold is met.'}
              </p>
            )}

            {sensorEnabled && (
              <div className="mt-4 space-y-3.5 border-t border-slate-100 pt-4">
                <div className="grid gap-3.5 md:grid-cols-2">
                  <div>
                    <label className="cr-label">{isZh ? '探针数据源' : 'Datasource'}</label>
                    {datasources.length > 0 ? (
                      <select
                        value={sensorSource}
                        onChange={(e) => setSensorSource(e.target.value)}
                        className="cr-input !h-8 !text-xs"
                      >
                        <option value="">{isZh ? '选择数据源...' : 'Select datasource...'}</option>
                        {datasources.map((ds) => (
                          <option key={ds.id} value={ds.name}>
                            {ds.name} ({ds.type})
                          </option>
                        ))}
                      </select>
                    ) : (
                      <input
                        value={sensorSource}
                        onChange={(e) => setSensorSource(e.target.value)}
                        placeholder="analytics_pg"
                        className="cr-input !h-8 font-mono !text-xs"
                      />
                    )}
                  </div>
                  <div className="grid grid-cols-3 gap-2.5">
                    <div>
                      <label className="cr-label">{isZh ? '最小阈值' : 'Min Value'}</label>
                      <input
                        type="number"
                        value={sensorExpectedMin}
                        onChange={(e) => setSensorExpectedMin(e.target.value)}
                        className="cr-input !h-8 font-mono !text-xs"
                      />
                    </div>
                    <div>
                      <label className="cr-label">{isZh ? '重试次数' : 'Retries'}</label>
                      <input
                        type="number"
                        min={1}
                        max={20}
                        value={sensorMaxRetries}
                        onChange={(e) => setSensorMaxRetries(e.target.value)}
                        className="cr-input !h-8 font-mono !text-xs"
                      />
                    </div>
                    <div>
                      <label className="cr-label">{isZh ? '初始退避(s)' : 'Backoff(s)'}</label>
                      <input
                        type="number"
                        min={1}
                        value={sensorBackoffSec}
                        onChange={(e) => setSensorBackoffSec(e.target.value)}
                        className="cr-input !h-8 font-mono !text-xs"
                      />
                    </div>
                  </div>
                </div>

                <div>
                  <label className="cr-label">
                    {isZh ? '探针只读 SQL（返回单行单列数值）' : 'Read-only Probe SQL (returns single numeric scalar)'}
                  </label>
                  <textarea
                    rows={3}
                    value={sensorSQL}
                    onChange={(e) => setSensorSQL(e.target.value)}
                    placeholder="SELECT COUNT(*) FROM dwd_orders WHERE dt = CURRENT_DATE"
                    className="cr-input !h-auto py-2 font-mono !text-xs"
                  />
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <button
                    type="button"
                    disabled={testingSensor || !canSensor}
                    onClick={handleTestSensor}
                    className="cr-btn-sm"
                  >
                    {testingSensor ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Radar className="h-3.5 w-3.5 text-indigo-500" />
                    )}
                    {testingSensor
                      ? isZh
                        ? '探测中...'
                        : 'Probing...'
                      : isZh
                        ? '立即测试探针'
                        : 'Test Sensor'}
                  </button>

                  {sensorResult && (
                    <span
                      className={`inline-flex items-center gap-1.5 text-xs font-medium ${
                        sensorResult.ok && sensorResult.ready
                          ? 'text-emerald-700'
                          : sensorResult.ok
                            ? 'text-amber-700'
                            : 'text-rose-600'
                      }`}
                    >
                      {sensorResult.ok && sensorResult.ready ? (
                        <CheckCircle2 className="h-3.5 w-3.5" />
                      ) : (
                        <AlertCircle className="h-3.5 w-3.5" />
                      )}
                      {sensorResult.ok
                        ? isZh
                          ? `${sensorResult.ready ? '已就绪' : '未达阈值'}：返回值 ${sensorResult.value}（阈值 ≥ ${sensorResult.expected_min}，${sensorResult.latency_ms ?? 0} ms）`
                          : `${sensorResult.ready ? 'Ready' : 'Not ready'}: value ${sensorResult.value} (min ${sensorResult.expected_min}, ${sensorResult.latency_ms ?? 0} ms)`
                        : sensorResult.error}
                    </span>
                  )}
                </div>
              </div>
            )}
          </section>
            </div>
          )}
        </div>
      </div>
      </div>
    </form>
  );
}
