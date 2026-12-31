import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  ArrowRight,
  BarChart3,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  Database,
  FlaskConical,
  Layers,
  LayoutTemplate,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  Sparkles,
  Square,
  Terminal,
} from 'lucide-react';
import {
  api,
  buildBuilderRunEventsURL,
  BuilderEngineInfo,
  BuilderEnginesResponse,
  BuilderQuotaInfo,
  BuilderRunStartResponse,
  BuilderSSEEvent,
  BuilderWorkspaceDiff,
  DataSourceItem,
  formatPipelineLabel,
  MCPAgentStatus,
  MCPConfigInfo,
  NavSection,
  PipelineSummary,
  ReportSpecItem,
} from '../api';
import {
  BuilderSessionTimeline,
  SessionPart,
  SessionTurn,
} from '../components/BuilderSessionTimeline';
import { PageHeader } from '../components/PageHeader';
import { SelectDropdown } from '../components/SelectDropdown';
import { useI18n } from '../i18n';

export type RangeKey = 'daily' | '7d' | '30d' | '90d';
export type ChartTypeKey = 'line' | 'bar' | 'combo' | 'pie' | 'table';

export interface AIBuilderPrefill {
  token: number;
  templateTitle: string;
  goal: string;
  mode?: BuilderMode;
  targetPipelineId?: string;
  targetReportName?: string;
  range?: RangeKey | '';
  chartType?: ChartTypeKey | '';
  notes?: string;
}

interface AIBuilderPageProps {
  activeProject: string;
  datasources: DataSourceItem[];
  pipelines: PipelineSummary[];
  reports?: ReportSpecItem[];
  mcpConfigInfo: MCPConfigInfo | null;
  mcpAgents: MCPAgentStatus[];
  mcpAgentsAvailable: boolean;
  prefill?: AIBuilderPrefill | null;
  onClearPrefill?: () => void;
  onNavigate: (section: NavSection) => void;
  onOpenDryRun: (pipelineId?: string) => void;
  onOpenReleases?: (pipelineId?: string) => void;
  onRefreshAll: () => Promise<void>;
  onNotify: (msg: string) => void;
}

type BuilderMode = 'create' | 'modify' | 'report';
type BuilderAction = 'create' | 'modify';
type BuilderTargetKind = 'chart' | 'report';
type BuilderComboKey = 'create_chart' | 'modify_chart' | 'create_report' | 'modify_report';
type RightPanelTab = 'prompt' | 'run';
type RunStatus = 'idle' | 'running' | 'succeeded' | 'failed' | 'canceled';

const RANGE_OPTIONS: { key: RangeKey; zh: string; en: string }[] = [
  { key: 'daily', zh: '每天', en: 'Daily' },
  { key: '7d', zh: '近 7 天', en: 'Last 7 days' },
  { key: '30d', zh: '近 30 天', en: 'Last 30 days' },
  { key: '90d', zh: '近 90 天', en: 'Last 90 days' },
];

const CHART_OPTIONS: { key: ChartTypeKey; zh: string; en: string }[] = [
  { key: 'line', zh: '折线图', en: 'Line' },
  { key: 'bar', zh: '柱状图', en: 'Bar' },
  { key: 'combo', zh: '折线+柱状', en: 'Combo' },
  { key: 'pie', zh: '饼图', en: 'Pie' },
  { key: 'table', zh: '明细表', en: 'Table' },
];

const EXAMPLES: Record<BuilderComboKey, { zh: string[]; en: string[] }> = {
  create_chart: {
    zh: [
      '每日活跃用户、新增注册与新增占比趋势',
      '各渠道支付流水、订单数与客单价对比',
      '用户次日 / 7 日 / 30 日留存率按日趋势',
      '付费转化漏斗：访问 → 注册 → 首充 → 复购',
      '各应用包 / 地区收入贡献与环比增速',
      '核心异常监控：每日报错率、超时率与失败订单明细',
    ],
    en: [
      'Daily DAU, new signups, and new-user ratio trend',
      'Payment revenue, paid orders, and AOV by channel',
      'Daily D1, D7, and D30 user retention rates',
      'Conversion funnel: visit → signup → first pay → repeat',
      'Revenue share and MoM growth by app and region',
      'Daily error rate, timeout rate, and failed order details',
    ],
  },
  modify_chart: {
    zh: [
      '增加按国家/地区的维度拆分，并过滤测试账号',
      '优化 SQL 查询性能，避免大表全表扫描',
      '新增同比增长率字段，并改成折线+柱状组合图',
      '补齐空日期（补零），避免折线图断点',
      '增加付费金额区间分桶汇总，方便看客单分布',
      '调整指标中文名称与单位格式化（保留两位小数）',
    ],
    en: [
      'Add country/region breakdown and exclude test accounts',
      'Optimize SQL query to avoid full-table scans',
      'Add YoY growth rate column and switch to combo chart',
      'Fill missing dates with zeros to prevent chart gaps',
      'Add order amount bucket distribution',
      'Refine metric labels and number formatting (2 decimals)',
    ],
  },
  create_report: {
    zh: [
      '核心营收总览：每日流水趋势、渠道占比分布、高价值用户明细',
      '用户增长看板：日活与新增趋势、注册转化漏斗、留存率表现',
      '商业化经营周报：ARPU/ARPPU 趋势、付费人群分布、退款率监控',
      '渠道投放效果看板：各渠道成本、新增付费与 ROI 对比',
      '产品健康度总览：核心接口耗时、失败率趋势、异常事件列表',
    ],
    en: [
      'Revenue overview: daily GMV trend, channel mix, top customer breakdown',
      'Growth dashboard: DAU/new users trend, signup funnel, retention',
      'Monetization weekly: ARPU/ARPPU trends, payer tiers, refund rate',
      'Channel ROI dashboard: spend, new payers, and ROI comparison',
      'Reliability overview: latency p95, error rate trend, incident list',
    ],
  },
  modify_report: {
    zh: [
      '新增一张按地区拆分的付费转化对比子图，并调整为两列布局',
      '统一所有子图的时间范围与测试账号过滤口径',
      '把底部明细表替换为渠道 ROI 趋势折线图',
      '调整子图排序，把核心大盘趋势放到第一行全宽展示',
      '补充退款率监控子图，并优化各子图标题与指标命名',
    ],
    en: [
      'Add a regional conversion panel and switch to a two-column layout',
      'Unify date range and test-account filters across all panels',
      'Replace the bottom table with a channel ROI trend line chart',
      'Reorder panels so the executive overview spans full width on top',
      'Add a refund-rate panel and polish panel titles and metric labels',
    ],
  },
};

function formatDurationMs(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '';
  if (ms < 1000) return `${ms}ms`;
  const sec = ms / 1000;
  if (sec < 60) return `${sec.toFixed(1)}s`;
  const m = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${m}m ${rem}s`;
}

function formatElapsedSec(totalSec: number): string {
  const s = Math.max(0, Math.floor(totalSec));
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return `${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`;
}

function dismissedRunKey(project: string): string {
  return `chartrun.builder.dismissedRun.${project}`;
}

function readDismissedRunId(project: string): string {
  try {
    return window.localStorage.getItem(dismissedRunKey(project)) || '';
  } catch {
    return '';
  }
}

function writeDismissedRunId(project: string, runId: string): void {
  try {
    if (runId) {
      window.localStorage.setItem(dismissedRunKey(project), runId);
    } else {
      window.localStorage.removeItem(dismissedRunKey(project));
    }
  } catch {
    // ignore storage errors
  }
}

function engineModelStorageKey(engine: string): string {
  return `chartrun.builder.model.${engine}`;
}

function readSavedEngineModel(engine: string): string {
  if (!engine) return '';
  try {
    return window.localStorage.getItem(engineModelStorageKey(engine)) || '';
  } catch {
    return '';
  }
}

function writeSavedEngineModel(engine: string, model: string): void {
  if (!engine) return;
  try {
    if (model) {
      window.localStorage.setItem(engineModelStorageKey(engine), model);
    } else {
      window.localStorage.removeItem(engineModelStorageKey(engine));
    }
  } catch {
    // ignore storage errors
  }
}

function engineEffortStorageKey(engine: string): string {
  return `chartrun.builder.effort.${engine}`;
}

function readSavedEngineEffort(engine: string): string {
  if (!engine) return '';
  try {
    return window.localStorage.getItem(engineEffortStorageKey(engine)) || '';
  } catch {
    return '';
  }
}

function writeSavedEngineEffort(engine: string, effort: string): void {
  if (!engine) return;
  try {
    if (effort) {
      window.localStorage.setItem(engineEffortStorageKey(engine), effort);
    } else {
      window.localStorage.removeItem(engineEffortStorageKey(engine));
    }
  } catch {
    // ignore storage errors
  }
}

const BUILDER_ENGINES_CACHE_KEY = 'chartrun.builder.enginesCache.v1';
const BUILDER_SELECTED_ENGINE_KEY = 'chartrun.builder.selectedEngine';

interface CachedBuilderEngines {
  enabled: boolean;
  default_engine: string;
  engines: BuilderEngineInfo[];
}

function readCachedBuilderEngines(): CachedBuilderEngines | null {
  try {
    const raw = window.localStorage.getItem(BUILDER_ENGINES_CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<CachedBuilderEngines>;
    if (!parsed || typeof parsed.enabled !== 'boolean' || !Array.isArray(parsed.engines)) {
      return null;
    }
    return {
      enabled: parsed.enabled,
      default_engine: typeof parsed.default_engine === 'string' ? parsed.default_engine : '',
      engines: parsed.engines,
    };
  } catch {
    return null;
  }
}

function writeCachedBuilderEngines(data: CachedBuilderEngines | null): void {
  try {
    if (!data || !data.enabled) {
      window.localStorage.removeItem(BUILDER_ENGINES_CACHE_KEY);
    } else {
      window.localStorage.setItem(BUILDER_ENGINES_CACHE_KEY, JSON.stringify(data));
    }
  } catch {
    // ignore storage errors
  }
}

function readSavedEngine(): string {
  try {
    return window.localStorage.getItem(BUILDER_SELECTED_ENGINE_KEY) || '';
  } catch {
    return '';
  }
}

function writeSavedEngine(engine: string): void {
  try {
    if (engine) {
      window.localStorage.setItem(BUILDER_SELECTED_ENGINE_KEY, engine);
    } else {
      window.localStorage.removeItem(BUILDER_SELECTED_ENGINE_KEY);
    }
  } catch {
    // ignore storage errors
  }
}

function formatEffortLabel(effort: string, isZh: boolean): string {
  switch (effort.toLowerCase()) {
    case '__default__':
      return isZh ? '默认强度' : 'Default';
    case 'none':
      return isZh ? '无思考' : 'None';
    case 'low':
      return isZh ? '低' : 'Low';
    case 'medium':
      return isZh ? '中' : 'Medium';
    case 'high':
      return isZh ? '高' : 'High';
    case 'xhigh':
      return isZh ? '极高' : 'Extra High';
    case 'max':
      return isZh ? '最高' : 'Max';
    default:
      return effort;
  }
}

function createTurnId(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
}

export function AIBuilderPage({
  activeProject,
  datasources,
  pipelines,
  reports = [],
  mcpAgents,
  mcpAgentsAvailable,
  prefill,
  onClearPrefill,
  onNavigate,
  onOpenDryRun,
  onOpenReleases,
  onRefreshAll,
  onNotify,
}: AIBuilderPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';

  const enabledSources = useMemo(() => datasources.filter((d) => d.enabled), [datasources]);
  const pendingPipelines = useMemo(
    () => pipelines.filter((p) => p.has_unreleased_changes !== false),
    [pipelines],
  );

  const installedAgents = useMemo(
    () => mcpAgents.filter((a) => a.status === 'installed'),
    [mcpAgents],
  );
  const outdatedAgents = useMemo(
    () => mcpAgents.filter((a) => a.status === 'outdated'),
    [mcpAgents],
  );

  const [action, setAction] = useState<BuilderAction>('create');
  const [targetKind, setTargetKind] = useState<BuilderTargetKind>('chart');
  const [targetPipelineId, setTargetPipelineId] = useState<string>('');
  const [targetReportName, setTargetReportName] = useState<string>('');
  const [targetError, setTargetError] = useState(false);
  const [goal, setGoal] = useState('');
  const [range, setRange] = useState<RangeKey | ''>('');
  const [chartType, setChartType] = useState<ChartTypeKey | ''>('');
  const [selectedSources, setSelectedSources] = useState<string[]>([]);
  const [notes, setNotes] = useState('');
  const [appliedTemplate, setAppliedTemplate] = useState('');
  const [examplesExpanded, setExamplesExpanded] = useState(false);
  const [copiedPrompt, setCopiedPrompt] = useState(false);
  const [refreshing, setRefreshing] = useState(false);

  // Local Agent Runner state (hydrated immediately from localStorage cache for 0ms render)
  const initialEngineCache = useMemo(() => readCachedBuilderEngines(), []);
  const [enginesEnabled, setEnginesEnabled] = useState(() => Boolean(initialEngineCache?.enabled));
  const [engines, setEngines] = useState<BuilderEngineInfo[]>(() => initialEngineCache?.engines || []);
  const [selectedEngine, setSelectedEngine] = useState(() => {
    const list = initialEngineCache?.engines || [];
    const saved = readSavedEngine();
    if (saved && list.some((e) => e.engine === saved && e.available)) {
      return saved;
    }
    return initialEngineCache?.default_engine || list.find((e) => e.available)?.engine || saved;
  });
  const [selectedModel, setSelectedModel] = useState('');
  const [selectedEffort, setSelectedEffort] = useState('');
  const [quota, setQuota] = useState<BuilderQuotaInfo | null>(null);
  const [rightTab, setRightTab] = useState<RightPanelTab>('prompt');
  const [runStatus, setRunStatus] = useState<RunStatus>('idle');
  const [activeRunId, setActiveRunId] = useState('');
  const [runEngineName, setRunEngineName] = useState('');
  const [runTurns, setRunTurns] = useState<SessionTurn[]>([]);
  const [runDurationMs, setRunDurationMs] = useState<number>(0);
  const [runSessionId, setRunSessionId] = useState('');
  const [runDiff, setRunDiff] = useState<BuilderWorkspaceDiff | null>(null);
  const [followUpInput, setFollowUpInput] = useState('');
  const [cancelingRun, setCancelingRun] = useState(false);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [runStartedAtMs, setRunStartedAtMs] = useState<number>(0);
  const eventSourceRef = useRef<EventSource | null>(null);
  const outputEndRef = useRef<HTMLDivElement | null>(null);
  const activeRunIdRef = useRef<string>('');

  const updateActiveAssistantTurn = useCallback(
    (updater: (turn: SessionTurn) => SessionTurn) => {
      setRunTurns((prev) => {
        for (let i = prev.length - 1; i >= 0; i -= 1) {
          if (prev[i].role === 'assistant') {
            const next = [...prev];
            next[i] = updater(prev[i]);
            return next;
          }
        }
        const created: SessionTurn = {
          id: createTurnId('assistant'),
          role: 'assistant',
          parts: [],
          status: 'running',
        };
        return [...prev, updater(created)];
      });
    },
    [],
  );

  useEffect(() => {
    if (runStatus !== 'running') {
      return;
    }
    const anchor = runStartedAtMs > 0 ? runStartedAtMs : Date.now();
    setElapsedSec(Math.max(0, Math.floor((Date.now() - anchor) / 1000)));
    const timer = window.setInterval(() => {
      setElapsedSec(Math.max(0, Math.floor((Date.now() - anchor) / 1000)));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [runStatus, activeRunId, runStartedAtMs]);

  // Auto-detect newly created / updated drafts when returning from IDE after copying a prompt.
  const [watchingWorkspace, setWatchingWorkspace] = useState(false);
  const [detectedDraft, setDetectedDraft] = useState<PipelineSummary | null>(null);
  const baselineChecksumsRef = useRef<Map<string, string>>(new Map());
  const lastAutoRefreshRef = useRef<number>(0);

  const availableEngines = useMemo(
    () => engines.filter((e) => e.available),
    [engines],
  );
  const canDirectRun = enginesEnabled && availableEngines.length > 0;
  const selectedEngineObj = useMemo(
    () => availableEngines.find((e) => e.engine === selectedEngine) || availableEngines[0] || null,
    [availableEngines, selectedEngine],
  );
  const availableModels = useMemo(
    () => (selectedEngineObj?.models || []).filter((m) => m && m.value),
    [selectedEngineObj],
  );

  const defaultSelectedModel = useMemo(() => {
    const engId = selectedEngineObj?.engine || '';
    if (!engId) return '';
    const saved = readSavedEngineModel(engId);
    if (availableModels.length > 0) {
      if (saved && availableModels.some((m) => m.value === saved)) {
        return saved;
      }
      if (
        selectedEngineObj?.default_model &&
        availableModels.some((m) => m.value === selectedEngineObj.default_model)
      ) {
        return selectedEngineObj.default_model;
      }
      return availableModels[0].value;
    }
    return saved || selectedEngineObj?.default_model || '';
  }, [selectedEngineObj, availableModels]);

  useEffect(() => {
    setSelectedModel(defaultSelectedModel);
  }, [defaultSelectedModel]);

  const resolvedSelectedModel =
    availableModels.length > 0
      ? availableModels.some((m) => m.value === selectedModel)
        ? selectedModel
        : defaultSelectedModel
      : selectedModel || defaultSelectedModel;

  const handleModelChange = (val: string) => {
    setSelectedModel(val);
    if (selectedEngineObj?.engine) {
      writeSavedEngineModel(selectedEngineObj.engine, val);
    }
  };

  const selectedModelObj = useMemo(
    () => availableModels.find((m) => m.value === resolvedSelectedModel) || null,
    [availableModels, resolvedSelectedModel],
  );

  const availableEfforts = useMemo(() => {
    if (selectedModelObj?.effortMode === 'none') {
      return [] as string[];
    }
    const raw = selectedModelObj?.efforts?.length
      ? selectedModelObj.efforts
      : selectedEngineObj?.efforts || [];
    const cleaned = raw.map((e) => e.trim()).filter(Boolean);
    if (cleaned.length === 0) return [] as string[];
    return ['__default__', ...cleaned.filter((e) => e !== '__default__')];
  }, [selectedModelObj, selectedEngineObj]);

  const defaultSelectedEffort = useMemo(() => {
    const engId = selectedEngineObj?.engine || '';
    if (!engId || availableEfforts.length === 0) return '';
    const saved = readSavedEngineEffort(engId);
    if (saved && availableEfforts.includes(saved)) {
      return saved;
    }
    const modelDef = selectedModelObj?.defaultEffort || selectedEngineObj?.default_effort || '';
    if (modelDef && availableEfforts.includes(modelDef)) {
      return modelDef;
    }
    return availableEfforts[0];
  }, [selectedEngineObj, selectedModelObj, availableEfforts]);

  useEffect(() => {
    setSelectedEffort(defaultSelectedEffort);
  }, [defaultSelectedEffort]);

  const resolvedSelectedEffort =
    availableEfforts.length > 0
      ? availableEfforts.includes(selectedEffort)
        ? selectedEffort
        : defaultSelectedEffort
      : '';

  const handleEffortChange = (val: string) => {
    setSelectedEffort(val);
    if (selectedEngineObj?.engine) {
      writeSavedEngineEffort(selectedEngineObj.engine, val);
    }
  };

  const closeEventSource = useCallback(() => {
    if (eventSourceRef.current) {
      eventSourceRef.current.close();
      eventSourceRef.current = null;
    }
  }, []);

  const attachToRunStream = useCallback(
    (runId: string, opts?: { silentOnDone?: boolean }) => {
      closeEventSource();
      activeRunIdRef.current = runId;
      setActiveRunId(runId);

      const es = new EventSource(buildBuilderRunEventsURL(runId));
      eventSourceRef.current = es;

      es.onmessage = (msg) => {
        if (activeRunIdRef.current !== runId) return;
        let ev: BuilderSSEEvent;
        try {
          ev = JSON.parse(msg.data) as BuilderSSEEvent;
        } catch {
          return;
        }
        if (ev.session_id) {
          setRunSessionId(ev.session_id);
        }
        switch (ev.type) {
          case 'text_delta':
            if (ev.text) {
              updateActiveAssistantTurn((turn) => {
                const parts = [...(turn.parts || [])];
                const last = parts[parts.length - 1];
                if (last && last.kind === 'text') {
                  parts[parts.length - 1] = { ...last, text: last.text + ev.text };
                } else {
                  parts.push({ kind: 'text', id: createTurnId('txt'), text: ev.text || '' });
                }
                return { ...turn, parts, phaseHint: '' };
              });
            }
            break;
          case 'text':
            if (ev.text) {
              updateActiveAssistantTurn((turn) => {
                const parts = [...(turn.parts || [])];
                const last = parts[parts.length - 1];
                if (last && last.kind === 'text') {
                  const sep = last.text && !last.text.endsWith('\n') ? '\n' : '';
                  parts[parts.length - 1] = { ...last, text: `${last.text}${sep}${ev.text}` };
                } else {
                  parts.push({ kind: 'text', id: createTurnId('txt'), text: ev.text || '' });
                }
                return { ...turn, parts, phaseHint: '' };
              });
            }
            break;
          case 'result':
            if (ev.text) {
              updateActiveAssistantTurn((turn) => {
                const parts = [...(turn.parts || [])];
                const hasText = parts.some((p) => p.kind === 'text' && p.text.trim());
                if (!hasText) {
                  parts.push({ kind: 'text', id: createTurnId('res'), text: ev.text || '' });
                }
                return { ...turn, parts, phaseHint: '' };
              });
            }
            break;
          case 'thinking':
            updateActiveAssistantTurn((turn) => ({
              ...turn,
              phaseHint: isZh ? '正在分析需求与表结构…' : 'Analyzing schema and requirements…',
            }));
            break;
          case 'log':
            if (ev.text) {
              const firstLine = ev.text.trim().split('\n')[0] || '';
              if (firstLine) {
                updateActiveAssistantTurn((turn) => ({
                  ...turn,
                  phaseHint: firstLine.slice(0, 80),
                }));
              }
            }
            break;
          case 'tool_start':
          case 'tool_update': {
            if (ev.tool) {
              const rawName = ev.tool.name || 'tool';
              const stepId = ev.tool.id || `${rawName}-${ev.timestamp}`;
              const incomingInput = ev.tool.input;
              const incomingOutput = ev.tool.output;
              updateActiveAssistantTurn((turn) => {
                const parts: SessionPart[] = [...(turn.parts || [])];
                const existingIdx = parts.findIndex((p) => p.kind === 'tool' && p.id === stepId);
                if (existingIdx >= 0) {
                  const prevTool = parts[existingIdx];
                  if (prevTool.kind === 'tool') {
                    parts[existingIdx] = {
                      ...prevTool,
                      input: incomingInput ?? prevTool.input,
                      output: incomingOutput ?? prevTool.output,
                    };
                  }
                } else {
                  parts.push({
                    kind: 'tool',
                    id: stepId,
                    rawName,
                    input: incomingInput,
                    output: incomingOutput,
                    status: 'running',
                    startedAt: Date.now(),
                  });
                }
                return { ...turn, parts };
              });
            }
            break;
          }
          case 'tool_end': {
            if (ev.tool) {
              const targetId = ev.tool.id;
              const rawName = ev.tool.name || 'tool';
              const nextStatus: 'done' | 'error' = ev.tool.status === 'failed' ? 'error' : 'done';
              const incomingInput = ev.tool.input;
              const incomingOutput = ev.tool.output;
              updateActiveAssistantTurn((turn) => {
                const parts: SessionPart[] = [...(turn.parts || [])];
                let matched = false;
                for (let i = 0; i < parts.length; i += 1) {
                  const item = parts[i];
                  if (
                    !matched &&
                    item.kind === 'tool' &&
                    ((targetId && item.id === targetId) ||
                      (!targetId && item.rawName === rawName && item.status === 'running'))
                  ) {
                    matched = true;
                    parts[i] = {
                      ...item,
                      status: nextStatus,
                      input: incomingInput ?? item.input,
                      output: incomingOutput ?? item.output,
                      endedAt: Date.now(),
                    };
                  }
                }
                if (!matched) {
                  parts.push({
                    kind: 'tool',
                    id: targetId || `${rawName}-${ev.timestamp}`,
                    rawName,
                    input: incomingInput,
                    output: incomingOutput,
                    status: nextStatus,
                    endedAt: Date.now(),
                  });
                }
                return { ...turn, parts };
              });
            }
            break;
          }
          case 'workspace_diff':
            if (ev.diff) {
              setRunDiff(ev.diff);
              updateActiveAssistantTurn((turn) => ({ ...turn, diff: ev.diff }));
            }
            break;
          case 'error':
            if (ev.error) {
              updateActiveAssistantTurn((turn) => ({ ...turn, error: ev.error }));
            }
            break;
          case 'done': {
            closeEventSource();
            const finalStatus =
              ev.status === 'succeeded' || ev.status === 'failed' || ev.status === 'canceled'
                ? ev.status
                : ev.error
                  ? 'failed'
                  : 'succeeded';
            setRunStatus(finalStatus);
            if (ev.duration_ms) setRunDurationMs(ev.duration_ms);
            if (ev.diff) setRunDiff(ev.diff);
            updateActiveAssistantTurn((turn) => ({
              ...turn,
              status: finalStatus,
              durationMs: ev.duration_ms || turn.durationMs,
              error: ev.error || turn.error,
              diff: ev.diff || turn.diff,
              phaseHint: '',
              parts: (turn.parts || []).map((item) =>
                item.kind === 'tool' && item.status === 'running'
                  ? { ...item, status: finalStatus === 'failed' ? 'error' : 'done' }
                  : item,
              ),
            }));
            if (!opts?.silentOnDone) {
              void onRefreshAll();
              if (finalStatus === 'succeeded') {
                const changedCount =
                  (ev.diff?.changed_pipelines?.length || 0) + (ev.diff?.changed_reports?.length || 0);
                onNotify(
                  isZh
                    ? changedCount > 0
                      ? `编排完成，检测到 ${changedCount} 项工作区变更`
                      : '编排运行完成'
                    : changedCount > 0
                      ? `Run completed with ${changedCount} workspace change(s)`
                      : 'Builder run completed',
                );
              } else if (finalStatus === 'canceled') {
                onNotify(isZh ? '编排任务已停止' : 'Builder run stopped');
              }
            }
            break;
          }
          default:
            break;
        }
      };

      es.onerror = () => {
        if (activeRunIdRef.current !== runId) return;
        closeEventSource();
        setRunStatus((prev) => {
          if (prev === 'running') {
            const disconnectMsg = isZh ? '实时事件流连接中断' : 'Live event stream disconnected';
            updateActiveAssistantTurn((turn) => ({
              ...turn,
              status: 'failed',
              error: turn.error || disconnectMsg,
            }));
            return 'failed';
          }
          return prev;
        });
      };
    },
    [closeEventSource, isZh, onNotify, onRefreshAll, updateActiveAssistantTurn],
  );

  const loadBuilderEngines = useCallback(async (forceRefresh = false) => {
    try {
      const qs = forceRefresh ? '?refresh=1' : '';
      const res = await api<BuilderEnginesResponse>(`/api/v1/builder/engines${qs}`);
      const enabled = Boolean(res.enabled);
      const list = Array.isArray(res.engines) ? res.engines : [];
      setEnginesEnabled(enabled);
      setEngines(list);
      setQuota(res.quota || null);
      writeCachedBuilderEngines(
        enabled ? { enabled, default_engine: res.default_engine || '', engines: list } : null,
      );
      setSelectedEngine((prev) => {
        const preferred = prev || readSavedEngine();
        if (preferred && list.some((e) => e.engine === preferred && e.available)) {
          return preferred;
        }
        return res.default_engine || list.find((e) => e.available)?.engine || '';
      });

      const latest = res.latest_run;
      if (latest && latest.run_id && !activeRunIdRef.current) {
        const dismissed = readDismissedRunId(activeProject);
        if (latest.status === 'running' || latest.run_id !== dismissed) {
          const engObj = list.find((e) => e.engine === latest.engine);
          const parsedStart = latest.started_at ? Date.parse(latest.started_at) : 0;
          const restoredStatus: RunStatus =
            latest.status === 'running' ||
            latest.status === 'succeeded' ||
            latest.status === 'failed' ||
            latest.status === 'canceled'
              ? latest.status
              : 'succeeded';
          setRightTab('run');
          setRunEngineName(engObj?.name || latest.engine);
          setRunStatus(restoredStatus);
          setRunStartedAtMs(Number.isFinite(parsedStart) && parsedStart > 0 ? parsedStart : Date.now());
          setRunDurationMs(latest.duration_ms || 0);
          setRunSessionId(latest.session_id || '');
          setRunDiff(latest.diff || null);
          setRunTurns([
            {
              id: createTurnId('assistant'),
              role: 'assistant',
              parts: [],
              status: restoredStatus,
              engineName: engObj?.name || latest.engine,
              durationMs: latest.duration_ms || 0,
              error: latest.error || '',
              diff: latest.diff || null,
            },
          ]);
          attachToRunStream(latest.run_id, { silentOnDone: latest.status !== 'running' });
        }
      }
    } catch {
      setEnginesEnabled(false);
      setEngines([]);
    }
  }, [activeProject, attachToRunStream]);

  useEffect(() => {
    void loadBuilderEngines(false);
  }, [loadBuilderEngines]);

  useEffect(() => {
    return () => {
      closeEventSource();
    };
  }, [closeEventSource]);

  useEffect(() => {
    if (rightTab === 'run' && outputEndRef.current && typeof outputEndRef.current.scrollIntoView === 'function') {
      outputEndRef.current.scrollIntoView({ behavior: 'smooth', block: 'end' });
    }
  }, [runTurns, rightTab]);

  useEffect(() => {
    if (!prefill) return;
    if (prefill.mode === 'report') {
      setAction('create');
      setTargetKind('report');
    } else if (prefill.mode === 'modify') {
      setAction('modify');
      setTargetKind(prefill.targetReportName ? 'report' : 'chart');
    } else {
      setAction('create');
      setTargetKind('chart');
    }
    setTargetPipelineId(prefill.targetPipelineId ?? '');
    setTargetReportName(prefill.targetReportName ?? '');
    setTargetError(false);
    setGoal(prefill.goal);
    setRange(prefill.range ?? '');
    setChartType(prefill.chartType ?? '');
    setNotes(prefill.notes ?? '');
    setAppliedTemplate(prefill.templateTitle);
    setCopiedPrompt(false);
    setRightTab('prompt');
  }, [prefill?.token]);

  // Refresh workspace silently when the user switches back to this browser tab after copying a prompt.
  useEffect(() => {
    if (!watchingWorkspace) return;
    const triggerSilentRefresh = () => {
      const now = Date.now();
      if (now - lastAutoRefreshRef.current < 1500) return;
      lastAutoRefreshRef.current = now;
      void onRefreshAll();
    };
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        triggerSilentRefresh();
      }
    };
    window.addEventListener('focus', triggerSilentRefresh);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      window.removeEventListener('focus', triggerSilentRefresh);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [watchingWorkspace, onRefreshAll]);

  // Compare updated pipelines against the snapshot taken when the prompt was copied.
  useEffect(() => {
    if (!watchingWorkspace) return;
    const baseline = baselineChecksumsRef.current;
    const changed = pipelines.find((p) => {
      if (p.has_unreleased_changes === false) return false;
      const prev = baseline.get(p.id);
      if (prev === undefined) return true;
      return prev !== (p.workspace_checksum || '');
    });
    if (changed) {
      setDetectedDraft(changed);
      setWatchingWorkspace(false);
    }
  }, [pipelines, watchingWorkspace]);

  const selectedTargetPipeline = useMemo(
    () => pipelines.find((p) => p.id === targetPipelineId) || null,
    [pipelines, targetPipelineId],
  );
  const selectedTargetReport = useMemo(
    () => reports.find((r) => r.name === targetReportName) || null,
    [reports, targetReportName],
  );

  const toggleSource = (name: string) => {
    setSelectedSources((prev) =>
      prev.includes(name) ? prev.filter((item) => item !== name) : [...prev, name],
    );
  };

  const handleActionChange = (nextAction: BuilderAction) => {
    setAction(nextAction);
    setExamplesExpanded(false);
    setTargetError(false);
  };

  const handleTargetKindChange = (nextKind: BuilderTargetKind) => {
    setTargetKind(nextKind);
    setExamplesExpanded(false);
    setTargetError(false);
  };

  const resetForm = () => {
    setGoal('');
    setTargetPipelineId('');
    setTargetReportName('');
    setTargetError(false);
    setRange('');
    setChartType('');
    setSelectedSources([]);
    setNotes('');
    setAppliedTemplate('');
    setCopiedPrompt(false);
    onClearPrefill?.();
  };

  const resetRunSession = () => {
    if (activeRunIdRef.current) {
      writeDismissedRunId(activeProject, activeRunIdRef.current);
    }
    closeEventSource();
    activeRunIdRef.current = '';
    setActiveRunId('');
    setRunStatus('idle');
    setRunStartedAtMs(0);
    setRunTurns([]);
    setRunDurationMs(0);
    setRunSessionId('');
    setRunDiff(null);
    setFollowUpInput('');
    setRightTab('prompt');
  };

  const comboKey: BuilderComboKey = `${action}_${targetKind}`;
  const missingModifyTarget =
    action === 'modify' && (targetKind === 'chart' ? !selectedTargetPipeline : !selectedTargetReport);

  const promptText = useMemo(() => {
    const trimmedGoal = goal.trim();
    const rangeObj = range ? RANGE_OPTIONS.find((r) => r.key === range) : undefined;
    const chartObj = chartType ? CHART_OPTIONS.find((c) => c.key === chartType) : undefined;
    const trimmedNotes = notes.trim();
    const targetPipelineLabel = selectedTargetPipeline
      ? `${formatPipelineLabel(selectedTargetPipeline, locale, activeProject)} (${selectedTargetPipeline.id})`
      : '';
    const targetReportLabel = selectedTargetReport
      ? selectedTargetReport.title && selectedTargetReport.title !== selectedTargetReport.name
        ? `${selectedTargetReport.title} (${selectedTargetReport.name})`
        : selectedTargetReport.name
      : '';
    const targetReportPanels = (selectedTargetReport?.panels || [])
      .map((p) => p.pipeline_id)
      .filter(Boolean);

    if (isZh) {
      const lines: string[] = [];
      if (action === 'modify' && targetKind === 'report') {
        lines.push(`使用 chartrun 修改项目「${activeProject}」中的已有组合报表：`);
        lines.push(
          selectedTargetReport
            ? `- 目标组合报表：${targetReportLabel}（文件 reports/${selectedTargetReport.name}.yaml）`
            : `- 目标组合报表：[请先在左侧必选要修改的组合报表]`,
        );
        if (targetReportPanels.length > 0) {
          lines.push(`- 当前包含子图：${targetReportPanels.join(', ')}`);
        }
        lines.push(`- 修改需求：${trimmedGoal || '[请填写你希望调整的子图、布局、指标口径或新增图表]'}`);
      } else if (action === 'modify') {
        lines.push(`使用 chartrun 修改项目「${activeProject}」中的已有单图：`);
        lines.push(
          selectedTargetPipeline
            ? `- 目标单图：${targetPipelineLabel}（目录 pipelines/${selectedTargetPipeline.id}/）`
            : `- 目标单图：[请先在左侧必选要修改的单图]`,
        );
        lines.push(`- 修改需求：${trimmedGoal || '[请填写你希望调整的指标、口径、性能或图表样式]'}`);
      } else if (targetKind === 'report') {
        lines.push(`使用 chartrun 在项目「${activeProject}」中规划并生成一组多图组合报表：`);
        lines.push(`- 报表需求：${trimmedGoal || '[请填写你想要的业务总览主题与包含的子图]'}`);
      } else {
        lines.push(`使用 chartrun 在项目「${activeProject}」中生成新报表：`);
        lines.push(`- 业务需求：${trimmedGoal || '[请填写你想要的报表指标与维度]'}`);
      }
      if (rangeObj) {
        lines.push(`- 时间维度/范围：${rangeObj.zh}`);
      }
      if (chartObj && targetKind !== 'report') {
        lines.push(`- 图表形式：${chartObj.zh}`);
      }
      if (selectedSources.length > 0) {
        lines.push(`- 数据源：${selectedSources.join(', ')}`);
      }
      if (trimmedNotes) {
        lines.push(`- 补充口径/过滤：${trimmedNotes}`);
      }
      if (action === 'modify' && targetKind === 'report') {
        const specPath = selectedTargetReport ? `reports/${selectedTargetReport.name}.yaml` : 'reports/<name>.yaml';
        lines.push(
          `请先读取组合报表配置（${specPath}）及关联子图 Pipeline，按需修改或新增子图与布局；完成后对涉及变更的每条 Pipeline 自行调用 MCP 的 dry_run_pipeline 跑沙盒试跑，若存在审计/性能告警或断言失败（has_warnings=true），请直接继续优化并重跑直至 0 告警（ready_for_handoff=true）再交付。`,
        );
      } else if (action === 'modify') {
        lines.push(
          '请先读取现有 SQL 与 chart.json，按需修改后自行调用 MCP 的 dry_run_pipeline 跑沙盒试跑；若存在审计/性能告警、断言失败或缺失列说明（has_warnings=true），请直接继续优化并重跑直至 0 告警（ready_for_handoff=true）再交付。',
        );
      } else if (targetKind === 'report') {
        lines.push(
          '请按 Chartrun MCP 规范探索表结构、拆分并生成所需单图 Pipeline 及组合报表配置，完成后对每条 Pipeline 自行调用 dry_run_pipeline；若存在审计/性能告警或断言失败，请直接继续优化并重跑直至 0 告警（ready_for_handoff=true）再交付。',
        );
      } else {
        lines.push(
          '请按 Chartrun MCP 规范探索表结构、自行选择最合适的数据源与图表展示，编写 SQL 与 chart.json；完成后自行调用 dry_run_pipeline 跑沙盒试跑，若存在审计/性能告警、断言失败或缺失列说明，请直接继续优化并重跑直至 0 告警（ready_for_handoff=true）再交付。',
        );
      }
      return lines.join('\n');
    }

    const lines: string[] = [];
    if (action === 'modify' && targetKind === 'report') {
      lines.push(`Use chartrun to update an existing multi-chart report in project "${activeProject}":`);
      lines.push(
        selectedTargetReport
          ? `- Target report: ${targetReportLabel} (file: reports/${selectedTargetReport.name}.yaml)`
          : `- Target report: [select a target composite report first]`,
      );
      if (targetReportPanels.length > 0) {
        lines.push(`- Current panels: ${targetReportPanels.join(', ')}`);
      }
      lines.push(`- Requested changes: ${trimmedGoal || '[describe the panel, layout, metric, or chart changes]'}`);
    } else if (action === 'modify') {
      lines.push(`Use chartrun to update an existing chart in project "${activeProject}":`);
      lines.push(
        selectedTargetPipeline
          ? `- Target pipeline: ${targetPipelineLabel} (dir: pipelines/${selectedTargetPipeline.id}/)`
          : `- Target pipeline: [select a target pipeline first]`,
      );
      lines.push(`- Requested changes: ${trimmedGoal || '[describe the SQL, metric, or chart changes]'}`);
    } else if (targetKind === 'report') {
      lines.push(`Use chartrun to design and build a multi-chart dashboard report in project "${activeProject}":`);
      lines.push(`- Dashboard goal: ${trimmedGoal || '[describe the overview theme and charts to include]'}`);
    } else {
      lines.push(`Use chartrun to create a new report in project "${activeProject}":`);
      lines.push(`- Goal: ${trimmedGoal || '[describe the metrics and dimensions you want]'}`);
    }
    if (rangeObj) {
      lines.push(`- Time granularity / range: ${rangeObj.en}`);
    }
    if (chartObj && targetKind !== 'report') {
      lines.push(`- Chart type: ${chartObj.en}`);
    }
    if (selectedSources.length > 0) {
      lines.push(`- Data source(s): ${selectedSources.join(', ')}`);
    }
    if (trimmedNotes) {
      lines.push(`- Filters / definitions: ${trimmedNotes}`);
    }
    if (action === 'modify' && targetKind === 'report') {
      const specPath = selectedTargetReport ? `reports/${selectedTargetReport.name}.yaml` : 'reports/<name>.yaml';
      lines.push(
        `Inspect the existing report spec (${specPath}) and its referenced pipelines first, apply the requested layout or chart changes, and run MCP dry_run_pipeline on every modified or added pipeline. If any audit/EXPLAIN warnings or assertion failures appear (has_warnings=true), automatically optimize and re-run until ready_for_handoff=true before replying.`,
      );
    } else if (action === 'modify') {
      lines.push(
        'Inspect the existing SQL and chart.json first, apply changes, and run MCP dry_run_pipeline. If any audit/EXPLAIN warnings, assertion failures, or missing column docs appear (has_warnings=true), automatically optimize and re-run until ready_for_handoff=true before replying.',
      );
    } else if (targetKind === 'report') {
      lines.push(
        'Follow Chartrun MCP workflow: inspect schema, author the required pipelines and multi-chart report spec, then run MCP dry_run_pipeline on each pipeline. If any audit/EXPLAIN warnings or assertion failures appear, automatically optimize and re-run until ready_for_handoff=true before replying.',
      );
    } else {
      lines.push(
        'Follow Chartrun MCP workflow: inspect schema, choose the best data source and visualization, author SQL & chart.json, then run MCP dry_run_pipeline. If any audit/EXPLAIN warnings, assertion failures, or missing column docs appear, automatically optimize and re-run until ready_for_handoff=true before replying.',
      );
    }
    return lines.join('\n');
  }, [activeProject, action, targetKind, selectedTargetPipeline, selectedTargetReport, goal, range, chartType, selectedSources, notes, isZh, locale]);

  const handleCopyPrompt = async () => {
    if (missingModifyTarget) {
      setTargetError(true);
      onNotify(
        targetKind === 'report'
          ? isZh
            ? '请先选择要修改的组合报表'
            : 'Please select a target composite report first'
          : isZh
            ? '请先选择要修改的单图'
            : 'Please select a target chart first',
      );
      return;
    }
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(promptText);
      } else {
        const ta = document.createElement('textarea');
        ta.value = promptText;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      // Snapshot current workspace state so returning from IDE auto-detects newly generated drafts.
      const snap = new Map<string, string>();
      for (const p of pipelines) {
        snap.set(p.id, p.workspace_checksum || '');
      }
      baselineChecksumsRef.current = snap;
      setDetectedDraft(null);
      setWatchingWorkspace(true);

      setCopiedPrompt(true);
      onNotify(
        isZh
          ? '提示词已复制，粘贴给 AI Agent 生成后切回本页将自动检测新草稿'
          : 'Prompt copied — return here after your AI agent finishes to auto-detect new drafts',
      );
      window.setTimeout(() => setCopiedPrompt(false), 2000);
    } catch {
      onNotify(t('common.copyFailed'));
    }
  };

  const startBuilderRun = async (customPrompt?: string, resumeSessionId?: string) => {
    if (!customPrompt) {
      if (missingModifyTarget) {
        setTargetError(true);
        onNotify(
          targetKind === 'report'
            ? isZh
              ? '请先选择要修改的组合报表'
              : 'Please select a target composite report first'
            : isZh
              ? '请先选择要修改的单图'
              : 'Please select a target chart first',
        );
        return;
      }
      if (!goal.trim()) {
        onNotify(isZh ? '请先填写报表需求' : 'Please enter your report goal first');
        return;
      }
    }
    if (!selectedEngineObj) {
      onNotify(isZh ? '未检测到可用的本地编排引擎' : 'No local builder engine available');
      return;
    }

    const promptToSend = (customPrompt || promptText).trim();
    if (!promptToSend) return;

    const userBubbleText = customPrompt ? promptToSend : goal.trim();
    const engineDisplay = selectedEngineObj.name || selectedEngineObj.engine;
    const newAssistantTurn: SessionTurn = {
      id: createTurnId('assistant'),
      role: 'assistant',
      parts: [],
      status: 'running',
      engineName: engineDisplay,
    };

    closeEventSource();
    setWatchingWorkspace(false);
    setDetectedDraft(null);
    setRightTab('run');
    setRunStatus('running');
    setRunEngineName(engineDisplay);
    setRunDurationMs(0);
    setRunDiff(null);
    if (resumeSessionId) {
      setRunTurns((prev) => [
        ...prev,
        { id: createTurnId('user'), role: 'user', text: userBubbleText },
        newAssistantTurn,
      ]);
      setFollowUpInput('');
    } else {
      setRunTurns([
        ...(userBubbleText ? [{ id: createTurnId('user'), role: 'user' as const, text: userBubbleText }] : []),
        newAssistantTurn,
      ]);
      setRunSessionId('');
    }

    try {
      const effectiveModel =
        resolvedSelectedModel && resolvedSelectedModel !== '__default__' ? resolvedSelectedModel : undefined;
      const effectiveEffort =
        resolvedSelectedEffort && resolvedSelectedEffort !== '__default__' ? resolvedSelectedEffort : undefined;
      const started = await api<BuilderRunStartResponse>('/api/v1/builder/runs', {
        method: 'POST',
        body: JSON.stringify({
          engine: selectedEngineObj.engine,
          model: effectiveModel,
          effort: effectiveEffort,
          prompt: promptToSend,
          session_id: resumeSessionId || undefined,
        }),
      });
      const runId = started.run_id;
      const parsedStart = started.started_at ? Date.parse(started.started_at) : 0;
      setRunStartedAtMs(Number.isFinite(parsedStart) && parsedStart > 0 ? parsedStart : Date.now());
      setQuota((prev) =>
        prev && prev.daily_limit > 0 && !prev.exempt
          ? { ...prev, used_today: prev.used_today + 1, remaining: Math.max(0, prev.remaining - 1) }
          : prev,
      );
      writeDismissedRunId(activeProject, '');
      attachToRunStream(runId);
    } catch (err) {
      const msg = (err as Error).message || (isZh ? '启动编排失败' : 'Failed to start run');
      setRunStatus('failed');
      updateActiveAssistantTurn((turn) => ({ ...turn, status: 'failed', error: msg }));
      onNotify(msg);
    }
  };

  const handleCancelRun = async () => {
    if (!activeRunId || cancelingRun) return;
    setCancelingRun(true);
    try {
      await api(`/api/v1/builder/runs/${encodeURIComponent(activeRunId)}/cancel`, {
        method: 'POST',
      });
    } catch (err) {
      onNotify((err as Error).message || (isZh ? '停止任务失败' : 'Failed to stop run'));
    } finally {
      setCancelingRun(false);
    }
  };

  const handleFollowUpSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const text = followUpInput.trim();
    if (!text || runStatus === 'running' || !runSessionId) return;
    void startBuilderRun(text, runSessionId);
  };

  const hasCustomInput = Boolean(
    goal.trim() ||
      notes.trim() ||
      range !== '' ||
      chartType !== '' ||
      selectedSources.length > 0 ||
      targetPipelineId !== '' ||
      targetReportName !== '' ||
      appliedTemplate !== '',
  );

  const actionOptions: { id: BuilderAction; zh: string; en: string; icon: typeof Plus }[] = [
    { id: 'create', zh: '新建', en: 'New', icon: Plus },
    { id: 'modify', zh: '修改', en: 'Edit', icon: Pencil },
  ];

  const targetKindOptions: { id: BuilderTargetKind; zh: string; en: string; icon: typeof BarChart3 }[] = [
    { id: 'chart', zh: '单图', en: 'Single Chart', icon: BarChart3 },
    { id: 'report', zh: '组合报表', en: 'Composite Report', icon: Layers },
  ];

  const exampleList = isZh ? EXAMPLES[comboKey].zh : EXAMPLES[comboKey].en;
  const visibleExamples = examplesExpanded ? exampleList : exampleList.slice(0, 2);

  const hasRunActivity = runStatus !== 'idle';

  return (
    <div className="space-y-5">
      {/* Header */}
      <PageHeader
        title={isZh ? '报表编排' : 'Report Builder'}
        scope={{ kind: 'project', name: activeProject }}
        actions={
          <button
            type="button"
            onClick={async () => {
              setRefreshing(true);
              try {
                await Promise.all([onRefreshAll(), loadBuilderEngines(true)]);
              } finally {
                setRefreshing(false);
              }
            }}
            disabled={refreshing}
            className="cr-btn-secondary"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${refreshing ? 'animate-spin' : ''}`} />
            {isZh ? '刷新工作区状态' : 'Refresh workspace'}
          </button>
        }
      />

      {/* 2-Column Studio */}
      <div className="grid gap-5 lg:grid-cols-12 lg:items-stretch">
        {/* Left: Structured Intent Builder */}
        <section className="cr-card space-y-5 p-6 lg:col-span-7">
          {/* Two-Dimension Switcher: Action (Create/Edit) + Target Kind (Single Chart/Composite Report) */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div className="flex flex-wrap items-center gap-2">
              <div
                role="tablist"
                aria-label={isZh ? '编排操作' : 'Action'}
                className="inline-flex items-center gap-1 rounded-xl border border-slate-200/80 bg-slate-100/80 p-1"
              >
                {actionOptions.map((opt) => {
                  const Icon = opt.icon;
                  const active = action === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => handleActionChange(opt.id)}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-[13px] font-semibold transition-all whitespace-nowrap ${
                        active
                          ? 'cr-accent-bg shadow-sm'
                          : 'text-slate-600 hover:bg-white/70 hover:text-slate-900'
                      }`}
                    >
                      <Icon className="h-3.5 w-3.5" />
                      {isZh ? opt.zh : opt.en}
                    </button>
                  );
                })}
              </div>

              <div
                role="tablist"
                aria-label={isZh ? '报表类型' : 'Target type'}
                className="inline-flex items-center gap-1 rounded-xl border border-slate-200/80 bg-slate-100/80 p-1"
              >
                {targetKindOptions.map((opt) => {
                  const Icon = opt.icon;
                  const active = targetKind === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => handleTargetKindChange(opt.id)}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-3 py-1.5 text-[13px] font-semibold transition-all whitespace-nowrap ${
                        active
                          ? 'bg-white text-slate-900 shadow-2xs ring-1 ring-slate-200/70'
                          : 'text-slate-600 hover:bg-white/70 hover:text-slate-900'
                      }`}
                    >
                      <Icon className="h-3.5 w-3.5" />
                      {isZh ? opt.zh : opt.en}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => onNavigate('templates')}
                className="cr-btn-sm"
              >
                <LayoutTemplate className="h-3.5 w-3.5 text-slate-500" />
                {isZh ? '报表模版' : 'Templates'}
              </button>
              {hasCustomInput && (
                <button type="button" onClick={resetForm} className="cr-btn-sm">
                  <RotateCcw className="h-3 w-3" />
                  {isZh ? '重置' : 'Reset'}
                </button>
              )}
            </div>
          </div>

          {appliedTemplate && (
            <div className="cr-accent-soft flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--cr-accent-border)] px-3.5 py-2 text-xs">
              <span className="inline-flex items-center gap-1.5 font-medium">
                <Sparkles className="h-3.5 w-3.5 shrink-0" />
                {isZh
                  ? action === 'modify'
                    ? `已带入「${appliedTemplate}」修复上下文`
                    : `已套用模版「${appliedTemplate}」`
                  : action === 'modify'
                    ? `Fix context loaded: "${appliedTemplate}"`
                    : `Template applied: "${appliedTemplate}"`}
              </span>
              <button
                type="button"
                onClick={resetForm}
                className="cursor-pointer font-medium underline-offset-2 opacity-80 transition-opacity hover:opacity-100 hover:underline"
              >
                {isZh ? '清空' : 'Clear'}
              </button>
            </div>
          )}

          {/* Target Existing Chart or Composite Report Picker (required in modify mode) */}
          {action === 'modify' && targetKind === 'chart' && (
            <div>
              <label className="mb-1.5 flex items-center gap-1 text-xs font-semibold text-slate-800">
                <span>{isZh ? '选择要修改的单图' : 'Target chart to modify'}</span>
                <span className="text-rose-500" aria-hidden="true">*</span>
              </label>
              {pipelines.length > 0 ? (
                <>
                  <SelectDropdown
                    value={targetPipelineId}
                    onChange={(val) => {
                      setTargetPipelineId(val);
                      if (val) setTargetError(false);
                    }}
                    placeholder={isZh ? '请选择要修改的单图...' : 'Select a chart to modify...'}
                    aria-label={isZh ? '选择要修改的单图' : 'Select a chart to modify'}
                    className={`w-full ${targetError ? 'rounded-lg ring-2 ring-rose-500/20' : ''}`}
                    options={pipelines.map((p) => ({
                      value: p.id,
                      label: formatPipelineLabel(p, locale, activeProject),
                    }))}
                  />
                  {targetError && (
                    <p className="mt-1.5 inline-flex items-center gap-1 text-[12px] font-medium text-rose-600">
                      <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                      {isZh
                        ? '请先指定要修改的单图，避免 AI 误改其他文件'
                        : 'Please select a target chart so AI edits the right file'}
                    </p>
                  )}
                </>
              ) : (
                <div className="rounded-lg border border-amber-200/80 bg-amber-50/50 px-3 py-2 text-xs text-amber-800">
                  {isZh
                    ? '当前项目还没有可修改的单图，请先切换为「新建」。'
                    : 'No charts in this project yet. Switch to "New" first.'}
                </div>
              )}
            </div>
          )}

          {action === 'modify' && targetKind === 'report' && (
            <div>
              <label className="mb-1.5 flex items-center gap-1 text-xs font-semibold text-slate-800">
                <span>{isZh ? '选择要修改的组合报表' : 'Target composite report to modify'}</span>
                <span className="text-rose-500" aria-hidden="true">*</span>
              </label>
              {reports.length > 0 ? (
                <>
                  <SelectDropdown
                    value={targetReportName}
                    onChange={(val) => {
                      setTargetReportName(val);
                      if (val) setTargetError(false);
                    }}
                    placeholder={isZh ? '请选择要修改的组合报表...' : 'Select a composite report to modify...'}
                    aria-label={isZh ? '选择要修改的组合报表' : 'Select a composite report to modify'}
                    className={`w-full ${targetError ? 'rounded-lg ring-2 ring-rose-500/20' : ''}`}
                    options={reports.map((r) => ({
                      value: r.name,
                      label: isZh
                        ? `${r.title || r.name}（${r.panels?.length || 0} 图）`
                        : `${r.title || r.name} (${r.panels?.length || 0} charts)`,
                    }))}
                  />
                  {targetError && (
                    <p className="mt-1.5 inline-flex items-center gap-1 text-[12px] font-medium text-rose-600">
                      <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                      {isZh
                        ? '请先指定要修改的组合报表，避免 AI 误改其他文件'
                        : 'Please select a target composite report so AI edits the right file'}
                    </p>
                  )}
                </>
              ) : (
                <div className="rounded-lg border border-amber-200/80 bg-amber-50/50 px-3 py-2 text-xs text-amber-800">
                  {isZh
                    ? '当前项目还没有可修改的组合报表，请先切换为「新建」。'
                    : 'No composite reports in this project yet. Switch to "New" first.'}
                </div>
              )}
            </div>
          )}

          {/* Goal Textarea */}
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-slate-800">
              {action === 'modify' && targetKind === 'report'
                ? isZh
                  ? '你想怎么修改这份组合报表？'
                  : 'What would you like to change in this report?'
                : action === 'modify'
                  ? isZh
                    ? '你想怎么修改这张单图？'
                    : 'What would you like to change?'
                  : targetKind === 'report'
                    ? isZh
                      ? '你想要什么样的组合报表？'
                      : 'What multi-chart report do you want?'
                    : isZh
                      ? '你想要什么报表？'
                      : 'What report do you want?'}
            </label>
            <textarea
              rows={3}
              value={goal}
              onChange={(e) => setGoal(e.target.value)}
              placeholder={
                action === 'modify' && targetKind === 'report'
                  ? isZh
                    ? '例如：新增一张按渠道拆分的转化率子图、调整两列布局、统一过滤测试账号'
                    : 'e.g., add a channel conversion panel, switch to 2-column layout, unify test-account filter'
                  : action === 'modify'
                    ? isZh
                      ? '例如：增加按渠道维度拆分、排除测试账号、优化 SQL 避免全表扫描'
                      : 'e.g., break down by channel, exclude test accounts, optimize SQL performance'
                    : targetKind === 'report'
                      ? isZh
                        ? '例如：搭建支付营收总览看板，包含每日流水趋势、渠道分布、客单价对比 3 张图'
                        : 'e.g., payment revenue dashboard with daily trend, channel distribution, and AOV comparison'
                      : isZh
                        ? '例如：统计每日支付流水、订单数与付费人数，按渠道拆分对比'
                        : 'e.g., Daily revenue, paid orders, and paying users broken down by channel'
              }
              className="w-full resize-y rounded-xl border border-slate-200/90 bg-white px-3.5 py-2.5 text-[13px] leading-relaxed text-slate-900 placeholder:text-slate-500 focus:border-[var(--cr-accent-border)] focus:outline-none focus:ring-2 focus:ring-[var(--cr-accent-ring)]"
            />

            {/* Single-row collapsible examples + template library shortcut */}
            <div className="mt-2.5 flex items-start gap-2">
              <span className="shrink-0 pt-1 text-[11px] text-slate-500">
                {isZh ? '常用示例：' : 'Examples:'}
              </span>
              <div className="min-w-0 flex-1">
                <div
                  className={
                    examplesExpanded
                      ? 'flex flex-wrap items-center gap-1.5'
                      : 'flex items-center gap-1.5 overflow-hidden'
                  }
                >
                  {visibleExamples.map((ex) => (
                    <button
                      key={ex}
                      type="button"
                      onClick={() => setGoal(ex)}
                      title={ex}
                      className={`cursor-pointer rounded-full border border-slate-200/80 bg-slate-50/80 px-2.5 py-0.5 text-[11px] text-slate-600 transition-colors hover:border-[var(--cr-accent-border)] hover:bg-[var(--cr-accent-soft)] hover:text-[var(--cr-accent-text)] ${
                        examplesExpanded ? '' : 'max-w-[200px] truncate'
                      }`}
                    >
                      {ex}
                    </button>
                  ))}
                  {exampleList.length > 2 && (
                    <button
                      type="button"
                      onClick={() => setExamplesExpanded((v) => !v)}
                      className="cr-accent-text inline-flex shrink-0 cursor-pointer items-center gap-0.5 px-1 py-0.5 text-[11px] font-medium hover:underline"
                    >
                      {examplesExpanded
                        ? isZh
                          ? '收起'
                          : 'Less'
                        : isZh
                          ? `展开 (${exampleList.length})`
                          : `More (${exampleList.length})`}
                      {examplesExpanded ? (
                        <ChevronUp className="h-3 w-3" />
                      ) : (
                        <ChevronDown className="h-3 w-3" />
                      )}
                    </button>
                  )}

                </div>
              </div>
            </div>
          </div>

          {/* Optional Constraints */}
          <div className="space-y-4 border-t border-slate-100 pt-4">
            <div className="flex items-center justify-between">
              <span className="text-[12px] font-semibold text-slate-700">
                {isZh ? '可选约束' : 'Optional Preferences'}
              </span>
            </div>

            <div className="space-y-3.5">
              <div>
                <span className="mb-1.5 block text-xs font-medium text-slate-600">
                  {isZh ? '时间维度 / 范围' : 'Time granularity / range'}
                </span>
                <div className="flex flex-wrap items-center gap-1.5 sm:flex-nowrap">
                  {RANGE_OPTIONS.map((opt) => {
                    const active = range === opt.key;
                    return (
                      <button
                        key={opt.key}
                        type="button"
                        onClick={() => setRange((prev) => (prev === opt.key ? '' : opt.key))}
                        className={`shrink-0 cursor-pointer whitespace-nowrap rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-colors ${
                          active
                            ? 'cr-accent-pill-active'
                            : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900'
                        }`}
                      >
                        {isZh ? opt.zh : opt.en}
                      </button>
                    );
                  })}
                </div>
              </div>

              {targetKind !== 'report' && (
                <div>
                  <span className="mb-1.5 block text-xs font-medium text-slate-600">
                    {isZh ? '图表形式' : 'Chart type'}
                  </span>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {CHART_OPTIONS.map((opt) => {
                      const active = chartType === opt.key;
                      return (
                        <button
                          key={opt.key}
                          type="button"
                          onClick={() => setChartType((prev) => (prev === opt.key ? '' : opt.key))}
                          className={`shrink-0 cursor-pointer whitespace-nowrap rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-colors ${
                            active
                              ? 'cr-accent-pill-active'
                              : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900'
                          }`}
                        >
                          {isZh ? opt.zh : opt.en}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>

            {enabledSources.length > 0 && (
              <div>
                <span className="mb-1.5 block text-xs font-medium text-slate-600">
                  {isZh ? '指定数据源' : 'Data sources'}
                </span>
                <div className="flex flex-wrap gap-1.5">
                  {enabledSources.map((ds) => {
                    const active = selectedSources.includes(ds.name);
                    return (
                      <button
                        key={ds.id}
                        type="button"
                        onClick={() => toggleSource(ds.name)}
                        className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-[12px] font-medium transition-colors ${
                          active
                            ? 'cr-accent-pill-active'
                            : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900'
                        }`}
                      >
                        <span className="font-mono">{ds.name}</span>
                        <span className="text-[11px] uppercase opacity-65">{ds.type}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            <div>
              <label className="mb-1.5 block text-xs font-medium text-slate-600">
                {isZh ? '补充口径 / 过滤条件' : 'Extra definitions / filters'}
              </label>
              <textarea
                rows={3}
                value={notes}
                onChange={(e) => setNotes(e.target.value)}
                placeholder={
                  isZh
                    ? '例如：排除机器人账号、仅统计已支付订单、金额保留两位小数'
                    : 'e.g., exclude test accounts, paid orders only, round to 2 decimals'
                }
                className="w-full resize-y rounded-xl border border-slate-200/90 bg-white px-3.5 py-2.5 text-[13px] leading-relaxed text-slate-900 placeholder:text-slate-500 focus:border-[var(--cr-accent-border)] focus:outline-none focus:ring-2 focus:ring-[var(--cr-accent-ring)]"
              />
            </div>
          </div>
        </section>

        {/* Right: Execution & Live Prompt Panel + Status Strip */}
        <div className="flex flex-col space-y-3.5 lg:col-span-5">
          {/* 1. Primary Right Card (Prompt / Live Run) */}
          <section className="cr-card flex flex-1 flex-col p-5">
            {/* Local Engine Selector & Direct Run Bar (shown only when local engines are available) */}
            {canDirectRun && (
              <div className="mb-4 space-y-2.5 border-b border-slate-100 pb-4">
                <div className="flex items-center gap-2">
                  <div className="flex min-w-0 flex-1 items-center gap-1.5">
                    <SelectDropdown
                      size="sm"
                      value={selectedEngineObj?.engine || ''}
                      onChange={(val) => {
                        setSelectedEngine(val);
                        writeSavedEngine(val);
                      }}
                      disabled={runStatus === 'running'}
                      aria-label={isZh ? '选择本地编排引擎' : 'Select local engine'}
                      className="min-w-0 max-w-[148px] shrink"
                      menuClassName="w-max max-w-[260px]"
                      options={availableEngines.map((eng) => ({
                        value: eng.engine,
                        label: `${eng.name}${eng.ready ? '' : isZh ? ' (未装 MCP)' : ' (No MCP)'}`,
                      }))}
                    />
                    {availableModels.length > 0 && (
                      <SelectDropdown
                        size="sm"
                        value={resolvedSelectedModel}
                        onChange={handleModelChange}
                        disabled={runStatus === 'running'}
                        aria-label={isZh ? '选择编排模型' : 'Select model'}
                        className="min-w-0 max-w-[172px] shrink"
                        menuClassName="w-max max-w-[280px]"
                        options={availableModels.map((m) => ({
                          value: m.value,
                          label: m.label || m.value,
                        }))}
                      />
                    )}
                    {availableEfforts.length > 0 && (
                      <SelectDropdown
                        size="sm"
                        value={resolvedSelectedEffort}
                        onChange={handleEffortChange}
                        disabled={runStatus === 'running'}
                        aria-label={isZh ? '选择推理强度' : 'Select reasoning effort'}
                        className="min-w-0 max-w-[96px] shrink-0"
                        menuClassName="w-max max-w-[180px]"
                        options={availableEfforts.map((eff) => ({
                          value: eff,
                          label: formatEffortLabel(eff, isZh),
                        }))}
                      />
                    )}
                  </div>
                  <div className="shrink-0">
                    {runStatus === 'running' ? (
                      <button
                        type="button"
                        onClick={handleCancelRun}
                        disabled={cancelingRun}
                        className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-lg border border-rose-200 bg-rose-50 px-2.5 text-[12px] font-semibold text-rose-700 transition-colors hover:bg-rose-100 disabled:opacity-50"
                      >
                        <Square className="h-3 w-3 fill-current" />
                        {isZh ? '停止' : 'Stop'}
                      </button>
                    ) : (
                      <button
                        type="button"
                        onClick={() => void startBuilderRun()}
                        disabled={
                          missingModifyTarget ||
                          !goal.trim() ||
                          Boolean(quota && quota.daily_limit > 0 && !quota.exempt && quota.remaining <= 0)
                        }
                        className="cr-btn-primary h-8 shrink-0 whitespace-nowrap !px-2.5 text-[12px] disabled:cursor-not-allowed disabled:opacity-50"
                      >
                        <Play className="h-3 w-3 fill-current" />
                        {isZh ? '运行编排' : 'Run'}
                      </button>
                    )}
                  </div>
                </div>

                {quota && quota.daily_limit > 0 && !quota.exempt && (
                  <div
                    className={`flex items-center justify-between rounded-lg border px-2.5 py-1 text-[11px] ${
                      quota.remaining <= 0
                        ? 'border-rose-200 bg-rose-50/80 text-rose-700'
                        : quota.remaining <= 2
                          ? 'border-amber-200 bg-amber-50/70 text-amber-800'
                          : 'border-slate-200/70 bg-slate-50/70 text-slate-600'
                    }`}
                  >
                    <span>
                      {isZh ? '今日共享 CLI 编排配额' : 'Daily shared CLI quota'}
                    </span>
                    <span className="font-mono font-medium tabular-nums">
                      {isZh
                        ? `剩余 ${quota.remaining} / ${quota.daily_limit} 次`
                        : `${quota.remaining} / ${quota.daily_limit} left`}
                    </span>
                  </div>
                )}

                {selectedEngineObj && !selectedEngineObj.ready && (
                  <div className="flex items-center justify-between gap-2 rounded-lg border border-amber-200/80 bg-amber-50/70 px-3 py-1.5 text-[12px] text-amber-800">
                    <span className="inline-flex items-center gap-1.5">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600" />
                      {selectedEngineObj.mcp_status === 'outdated'
                        ? isZh
                          ? `${selectedEngineObj.name} 的 Chartrun MCP 配置待更新`
                          : `${selectedEngineObj.name} Chartrun MCP config is outdated`
                        : isZh
                          ? `${selectedEngineObj.name} 尚未安装 Chartrun MCP，建议先接入`
                          : `Chartrun MCP is not installed for ${selectedEngineObj.name}`}
                    </span>
                    <button
                      type="button"
                      onClick={() => onNavigate('settings')}
                      className="shrink-0 cursor-pointer font-semibold underline-offset-2 hover:underline"
                    >
                      {isZh ? '去配置' : 'Setup'}
                    </button>
                  </div>
                )}
              </div>
            )}

            {/* Header Row: Title or Segmented Toggle + Copy Button */}
            <div className="mb-3 flex items-center justify-between gap-2">
              {hasRunActivity ? (
                <div className="inline-flex items-center gap-1 rounded-lg border border-slate-200/80 bg-slate-100/80 p-0.5">
                  <button
                    type="button"
                    onClick={() => setRightTab('run')}
                    className={`inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1 text-[12px] font-semibold transition-colors ${
                      rightTab === 'run'
                        ? 'bg-white text-slate-900 shadow-2xs'
                        : 'text-slate-500 hover:text-slate-800'
                    }`}
                  >
                    {runStatus === 'running' ? (
                      <Loader2 className="h-3 w-3 animate-spin text-emerald-600" />
                    ) : (
                      <Terminal className="h-3 w-3" />
                    )}
                    {isZh ? '实时执行' : 'Live Run'}
                  </button>
                  <button
                    type="button"
                    onClick={() => setRightTab('prompt')}
                    className={`inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1 text-[12px] font-semibold transition-colors ${
                      rightTab === 'prompt'
                        ? 'bg-white text-slate-900 shadow-2xs'
                        : 'text-slate-500 hover:text-slate-800'
                    }`}
                  >
                    <Sparkles className="h-3 w-3" />
                    Prompt
                  </button>
                </div>
              ) : (
                <div className="flex items-center gap-1.5">
                  <Sparkles className="cr-accent-text h-4 w-4" />
                  <h2 className="text-[13.5px] font-semibold text-slate-900">
                    {isZh ? '实时生成的 Prompt' : 'Generated Prompt'}
                  </h2>
                </div>
              )}

              <div className="flex items-center gap-2">
                {hasRunActivity && rightTab === 'run' ? (
                  <div
                    className="flex items-center gap-2 text-[12px]"
                    title={runEngineName || undefined}
                  >
                    {runStatus === 'running' ? (
                      <span className="inline-flex items-center gap-1.5 font-semibold text-emerald-700">
                        <Loader2 className="h-3.5 w-3.5 animate-spin text-emerald-600" />
                        {isZh ? '编排执行中' : 'Running'}
                      </span>
                    ) : runStatus === 'succeeded' ? (
                      <span className="inline-flex items-center gap-1.5 font-semibold text-emerald-700">
                        <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />
                        {isZh ? '执行完成' : 'Completed'}
                      </span>
                    ) : runStatus === 'canceled' ? (
                      <span className="inline-flex items-center gap-1.5 font-semibold text-slate-600">
                        <Square className="h-3 w-3" />
                        {isZh ? '已停止' : 'Stopped'}
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1.5 font-semibold text-rose-700">
                        <AlertCircle className="h-3.5 w-3.5 text-rose-600" />
                        {isZh ? '执行失败' : 'Failed'}
                      </span>
                    )}
                    {runStatus === 'running' ? (
                      <span className="font-mono text-[11px] tabular-nums text-emerald-700/80">
                        {formatElapsedSec(elapsedSec)}
                      </span>
                    ) : runDurationMs > 0 ? (
                      <span className="font-mono text-[11px] tabular-nums text-slate-500">
                        {formatDurationMs(runDurationMs)}
                      </span>
                    ) : null}
                    {runStatus !== 'running' && (
                      <button
                        type="button"
                        onClick={resetRunSession}
                        title={isZh ? '清空本次运行记录' : 'Clear run log'}
                        className="cr-btn-sm"
                      >
                        <RotateCcw className="h-3 w-3" />
                        {isZh ? '新会话' : 'Reset'}
                      </button>
                    )}
                  </div>
                ) : (
                  <>
                    {watchingWorkspace && (
                      <span className="inline-flex shrink-0 items-center gap-1.5 text-[11px] font-medium text-emerald-600">
                        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
                        {isZh ? '等待新草稿' : 'Listening'}
                      </span>
                    )}
                    <button
                      type="button"
                      onClick={handleCopyPrompt}
                      title={
                        missingModifyTarget
                          ? isZh
                            ? '请先选择要修改的报表'
                            : 'Select a target report first'
                          : copiedPrompt
                            ? t('common.copied')
                            : isZh
                              ? '复制提示词'
                              : 'Copy Prompt'
                      }
                      aria-label={isZh ? '复制提示词' : 'Copy Prompt'}
                      className={`flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border transition-colors ${
                        missingModifyTarget
                          ? 'border-slate-200 bg-slate-50 text-slate-300 hover:border-amber-300 hover:text-amber-500'
                          : copiedPrompt
                            ? 'border-emerald-200 bg-emerald-50 text-emerald-600'
                            : 'border-slate-200/90 bg-white text-slate-500 hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900'
                      }`}
                    >
                      {copiedPrompt ? (
                        <Check className="h-4 w-4" />
                      ) : (
                        <Copy className="h-4 w-4" />
                      )}
                    </button>
                  </>
                )}
              </div>
            </div>

            {/* Body: Prompt View OR Live Execution View */}
            {rightTab === 'prompt' || !hasRunActivity ? (
              <pre className="min-h-[260px] max-h-[620px] flex-1 overflow-y-auto whitespace-pre-wrap break-words rounded-xl border border-slate-200/80 bg-slate-50/60 p-3.5 font-sans text-[13px] leading-relaxed text-slate-700 select-text">
                {promptText}
              </pre>
            ) : (
              <div className="flex min-h-0 flex-1 flex-col space-y-3">
                {/* Airhelm-style Chronological Session Stream */}
                <BuilderSessionTimeline
                  turns={runTurns}
                  isZh={isZh}
                  elapsedSec={elapsedSec}
                  onOpenDryRun={onOpenDryRun}
                  onOpenReleases={onOpenReleases}
                  onNavigateDashboard={() => onNavigate('dashboard')}
                  endRef={outputEndRef}
                />

                {/* Multi-turn Follow-Up Bar (resumes session_id) */}
                {runStatus !== 'running' && runSessionId && (
                  <form onSubmit={handleFollowUpSubmit} className="flex items-center gap-2 pt-1">
                    <input
                      type="text"
                      value={followUpInput}
                      onChange={(e) => setFollowUpInput(e.target.value)}
                      placeholder={
                        isZh
                          ? '继续追问微调（如：把 Y 轴改成百分比、再加一条均值线）...'
                          : 'Follow up to refine (e.g., format Y-axis as percentage)...'
                      }
                      className="cr-input flex-1 !py-1.5 text-[12px]"
                    />
                    <button
                      type="submit"
                      disabled={!followUpInput.trim()}
                      className="cr-btn-primary h-8 shrink-0 !px-3 text-[12px] disabled:opacity-50"
                    >
                      <Send className="h-3 w-3" />
                      {isZh ? '继续微调' : 'Send'}
                    </button>
                  </form>
                )}
              </div>
            )}
          </section>

          {/* 2. Auto-Detected New Draft Ready Banner (Copy-Prompt fallback path) */}
          {detectedDraft && (
            <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-emerald-200/90 bg-emerald-50/70 px-4 py-3 text-xs text-emerald-900 shadow-2xs">
              <div className="flex min-w-0 items-center gap-2">
                <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-600" />
                <span className="truncate font-medium">
                  {isZh
                    ? `检测到新草稿「${formatPipelineLabel(detectedDraft, locale, activeProject)}」已就绪`
                    : `New draft "${formatPipelineLabel(detectedDraft, locale, activeProject)}" detected`}
                </span>
              </div>
              <button
                type="button"
                onClick={() => onOpenDryRun(detectedDraft.id)}
                className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-lg cr-accent-bg px-3 py-1.5 text-[12px] font-semibold transition-colors cr-accent-bg-hover"
              >
                {isZh ? '进入沙盒试跑' : 'Open Dry-Run'}
                <ArrowRight className="h-3 w-3" />
              </button>
            </div>
          )}

          {/* 3. Live-Status 4-Step Workflow Strip */}
          <div className="flex flex-wrap items-center gap-x-2 gap-y-2 px-1 text-[12px]">
            {/* Step 1: Datasource readiness */}
            <button
              type="button"
              onClick={() => onNavigate('datasources')}
              className="inline-flex cursor-pointer items-center gap-1.5 whitespace-nowrap text-slate-600 transition-colors hover:text-slate-950"
            >
              {enabledSources.length > 0 ? (
                <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
              ) : (
                <Database className="h-3.5 w-3.5 shrink-0 text-amber-500" />
              )}
              <span>
                {enabledSources.length > 0
                  ? isZh
                    ? `数据源 (${enabledSources.length})`
                    : `Datasources (${enabledSources.length})`
                  : isZh
                    ? '去配置数据源'
                    : 'Add datasource'}
              </span>
            </button>

            <ArrowRight className="h-3 w-3 shrink-0 text-slate-300" aria-hidden="true" />

            {/* Step 2: Live MCP Agent status */}
            <button
              type="button"
              onClick={() => onNavigate('settings')}
              title={
                installedAgents.length > 0
                  ? `${isZh ? '已接入：' : 'Connected: '}${installedAgents.map((a) => a.display_name).join(', ')}`
                  : outdatedAgents.length > 0
                    ? `${isZh ? '配置已过期：' : 'Outdated: '}${outdatedAgents.map((a) => a.display_name).join(', ')}`
                    : undefined
              }
              className="inline-flex cursor-pointer items-center gap-1.5 whitespace-nowrap text-slate-600 transition-colors hover:text-slate-950"
            >
              {!mcpAgentsAvailable ? (
                <Terminal className="h-3.5 w-3.5 shrink-0 text-slate-400" />
              ) : outdatedAgents.length > 0 ? (
                <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-500" />
              ) : installedAgents.length > 0 ? (
                <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
              ) : (
                <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-500" />
              )}
              <span>
                {!mcpAgentsAvailable
                  ? isZh
                    ? 'MCP 接入配置'
                    : 'MCP Setup'
                  : outdatedAgents.length > 0
                    ? isZh
                      ? `MCP 待更新 (${outdatedAgents.length})`
                      : `MCP outdated (${outdatedAgents.length})`
                    : installedAgents.length > 0
                      ? isZh
                        ? `MCP 已接入 (${installedAgents.length})`
                        : `MCP connected (${installedAgents.length})`
                      : isZh
                        ? '未接入 MCP'
                        : 'MCP not installed'}
              </span>
            </button>

            <ArrowRight className="h-3 w-3 shrink-0 text-slate-300" aria-hidden="true" />

            {/* Step 3: Build / Orchestrate status */}
            {(() => {
              const diffCount = runDiff
                ? runDiff.changed_pipelines.length + runDiff.changed_reports.length
                : 0;
              return (
                <button
                  type="button"
                  onClick={() => {
                    if (hasRunActivity) setRightTab('run');
                  }}
                  className={`inline-flex items-center gap-1.5 whitespace-nowrap transition-colors ${
                    hasRunActivity ? 'cursor-pointer hover:opacity-85' : 'cursor-default'
                  } ${
                    runStatus === 'running'
                      ? 'font-semibold text-emerald-700'
                      : runStatus === 'succeeded'
                        ? 'font-medium text-emerald-700'
                        : runStatus === 'failed'
                          ? 'font-medium text-rose-600'
                          : runStatus === 'canceled'
                            ? 'font-medium text-slate-500'
                            : 'text-slate-400'
                  }`}
                >
                  {runStatus === 'running' ? (
                    <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-emerald-600" />
                  ) : runStatus === 'succeeded' ? (
                    <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                  ) : runStatus === 'failed' ? (
                    <AlertCircle className="h-3.5 w-3.5 shrink-0 text-rose-500" />
                  ) : runStatus === 'canceled' ? (
                    <Square className="h-3 w-3 shrink-0 text-slate-400" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                  )}
                  <span>
                    {runStatus === 'running'
                      ? isZh
                        ? '编排执行中'
                        : 'Building'
                      : runStatus === 'succeeded'
                        ? diffCount > 0
                          ? isZh
                            ? `已生成 ${diffCount} 项`
                            : `${diffCount} updated`
                          : isZh
                            ? '编排完成'
                            : 'Built'
                        : runStatus === 'failed'
                          ? isZh
                            ? '编排失败'
                            : 'Build failed'
                          : runStatus === 'canceled'
                            ? isZh
                              ? '已停止'
                              : 'Stopped'
                            : isZh
                              ? '待编排'
                              : 'Build'}
                  </span>
                </button>
              );
            })()}

            <ArrowRight className="h-3 w-3 shrink-0 text-slate-300" aria-hidden="true" />

            {/* Step 4: Sandbox Dry-Run with pending draft highlight */}
            <button
              type="button"
              onClick={() => onOpenDryRun(pendingPipelines[0]?.id)}
              className={`inline-flex cursor-pointer items-center gap-1.5 whitespace-nowrap transition-colors ${
                pendingPipelines.length > 0
                  ? 'cr-accent-text font-semibold hover:opacity-85'
                  : 'font-medium text-slate-700 hover:text-slate-950'
              }`}
            >
              <FlaskConical
                className={`h-3.5 w-3.5 shrink-0 ${
                  pendingPipelines.length > 0 ? 'cr-accent-text' : 'text-slate-400'
                }`}
              />
              <span>
                {pendingPipelines.length > 0
                  ? isZh
                    ? `沙盒试跑 (${pendingPipelines.length} 待验收)`
                    : `Dry-Run (${pendingPipelines.length} pending)`
                  : isZh
                    ? '沙盒试跑'
                    : 'Dry-Run'}
              </span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
