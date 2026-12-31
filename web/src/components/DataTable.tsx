import { useEffect, useRef, useState } from 'react';
import {
  Calendar,
  Check,
  CircleDollarSign,
  Hash,
  HelpCircle,
  Pencil,
  Percent,
  Tag,
  Users,
  X,
} from 'lucide-react';
import { api } from '../api';
import { ChartSpec, ColumnMetaSpec } from './ChartCanvas';
import { useI18n } from '../i18n';

interface BuiltinColumnInfo {
  labelZh: string;
  labelEn: string;
  descZh: string;
  descEn: string;
  formula?: string;
  kind: 'date' | 'users' | 'money' | 'percent' | 'count' | 'dimension';
}

const BUILTIN_COLUMNS: Record<string, BuiltinColumnInfo> = {
  dt: {
    labelZh: '日期',
    labelEn: 'Date',
    descZh: '按自然日（YYYY-MM-DD）统计的业务归属日期。',
    descEn: 'Calendar date (YYYY-MM-DD) for the aggregated metric.',
    kind: 'date',
  },
  date: {
    labelZh: '日期',
    labelEn: 'Date',
    descZh: '按自然日（YYYY-MM-DD）统计的业务归属日期。',
    descEn: 'Calendar date (YYYY-MM-DD) for the aggregated metric.',
    kind: 'date',
  },
  stat_date: {
    labelZh: '统计日期',
    labelEn: 'Stat Date',
    descZh: '指标聚合对应的自然日日期。',
    descEn: 'Reporting date of the aggregated metrics.',
    kind: 'date',
  },
  dau: {
    labelZh: '日活 (DAU)',
    labelEn: 'DAU',
    descZh: '当日产生有效活跃行为的去重用户数（COUNT DISTINCT user_id）。',
    descEn: 'Distinct users with valid activity on that day (COUNT DISTINCT user_id).',
    kind: 'users',
  },
  normal_dau: {
    labelZh: '有效日活',
    labelEn: 'Valid DAU',
    descZh: '剔除封禁、注销或测试账号后的当日活跃去重用户数。',
    descEn: 'Distinct active users excluding banned, deleted, or test accounts.',
    kind: 'users',
  },
  dau_male: {
    labelZh: '男性日活',
    labelEn: 'Male DAU',
    descZh: '当日活跃去重用户中性别为男性的用户数。',
    descEn: 'Distinct active male users on that day.',
    kind: 'users',
  },
  dau_female: {
    labelZh: '女性日活',
    labelEn: 'Female DAU',
    descZh: '当日活跃去重用户中性别为女性的用户数。',
    descEn: 'Distinct active female users on that day.',
    kind: 'users',
  },
  wau: {
    labelZh: '周活 (WAU)',
    labelEn: 'WAU',
    descZh: '统计周期内最近 7 天产生活跃行为的去重用户数。',
    descEn: 'Distinct active users over the trailing 7-day window.',
    kind: 'users',
  },
  mau: {
    labelZh: '月活 (MAU)',
    labelEn: 'MAU',
    descZh: '统计周期内最近 30 天产生活跃行为的去重用户数。',
    descEn: 'Distinct active users over the trailing 30-day window.',
    kind: 'users',
  },
  new_users: {
    labelZh: '新增注册',
    labelEn: 'New Users',
    descZh: '当日首次完成注册的新增去重用户数。',
    descEn: 'Newly registered distinct users on that day.',
    kind: 'users',
  },
  signups: {
    labelZh: '新增注册',
    labelEn: 'Signups',
    descZh: '当日完成注册的新增用户数。',
    descEn: 'Total newly registered users on that day.',
    kind: 'users',
  },
  normal_new_users: {
    labelZh: '有效新增',
    labelEn: 'Valid New Users',
    descZh: '剔除测试、风控异常或封禁账号后的当日新增注册用户数。',
    descEn: 'Newly registered users excluding test, flagged, or banned accounts.',
    kind: 'users',
  },
  new_male: {
    labelZh: '男性新增',
    labelEn: 'Male New Users',
    descZh: '当日新增注册用户中性别为男性的用户数。',
    descEn: 'Newly registered male users on that day.',
    kind: 'users',
  },
  new_female: {
    labelZh: '女性新增',
    labelEn: 'Female New Users',
    descZh: '当日新增注册用户中性别为女性的用户数。',
    descEn: 'Newly registered female users on that day.',
    kind: 'users',
  },
  new_user_ratio_pct: {
    labelZh: '新增占比 (%)',
    labelEn: 'New / DAU (%)',
    descZh: '当日新增注册用户占总日活用户的百分比，用于衡量拉新贡献与活跃结构。',
    descEn: 'Percentage of daily active users who registered on that same day.',
    formula: 'new_users / dau × 100%',
    kind: 'percent',
  },
  new_ratio_pct: {
    labelZh: '新增占比 (%)',
    labelEn: 'New / DAU (%)',
    descZh: '当日新增注册用户占总日活用户的百分比。',
    descEn: 'Percentage of daily active users who registered on that same day.',
    formula: 'new_users / dau × 100%',
    kind: 'percent',
  },
  revenue: {
    labelZh: '收入',
    labelEn: 'Revenue',
    descZh: '统计周期内已支付成功的订单总金额。',
    descEn: 'Total revenue from completed paid orders.',
    kind: 'money',
  },
  net_revenue: {
    labelZh: '净营收',
    labelEn: 'Net Revenue',
    descZh: '扣除退款与优惠立减后的实际净收入金额。',
    descEn: 'Actual net revenue after deducting refunds and discounts.',
    formula: 'gross_amount - discount_amount - refund_amount',
    kind: 'money',
  },
  gross_amount: {
    labelZh: '流水总额',
    labelEn: 'Gross Amount',
    descZh: '未扣减优惠立减和退款前的订单原价总额。',
    descEn: 'Total gross order amount before discounts and refunds.',
    kind: 'money',
  },
  paid_amount: {
    labelZh: '实付金额',
    labelEn: 'Paid Amount',
    descZh: '用户实际支付成功的金额（已扣减立减优惠）。',
    descEn: 'Actual amount paid by users after discounts.',
    kind: 'money',
  },
  discount_amount: {
    labelZh: '优惠立减',
    labelEn: 'Discount Amount',
    descZh: '支付渠道或平台活动承担的立减/满减优惠金额。',
    descEn: 'Total discount or coupon amount applied to orders.',
    kind: 'money',
  },
  refund_amount: {
    labelZh: '退款金额',
    labelEn: 'Refund Amount',
    descZh: '已成功退款的订单金额汇总。',
    descEn: 'Total refunded amount across refunded orders.',
    kind: 'money',
  },
  paid_orders: {
    labelZh: '成功订单数',
    labelEn: 'Paid Orders',
    descZh: '支付状态为成功的有效订单笔数。',
    descEn: 'Count of successfully paid orders.',
    kind: 'count',
  },
  orders: {
    labelZh: '订单数',
    labelEn: 'Orders',
    descZh: '统计周期内的订单总笔数。',
    descEn: 'Total number of orders in the period.',
    kind: 'count',
  },
  paid_users: {
    labelZh: '付费人数',
    labelEn: 'Paid Users',
    descZh: '当日至少完成一笔成功支付的去重用户数。',
    descEn: 'Distinct users with at least one successful payment.',
    kind: 'users',
  },
  first_paid_users: {
    labelZh: '首充人数',
    labelEn: 'First-Time Payers',
    descZh: '当日完成历史首次付费的去重用户数。',
    descEn: 'Distinct users making their first-ever payment.',
    kind: 'users',
  },
  aov: {
    labelZh: '客单价 (AOV)',
    labelEn: 'AOV',
    descZh: '平均每笔有效订单的成交金额。',
    descEn: 'Average revenue per paid order.',
    formula: 'net_revenue / paid_orders',
    kind: 'money',
  },
  arppu: {
    labelZh: 'ARPPU',
    labelEn: 'ARPPU',
    descZh: '平均每位付费用户贡献的实付金额。',
    descEn: 'Average revenue per paying user.',
    formula: 'paid_amount / paid_users',
    kind: 'money',
  },
  arpu: {
    labelZh: 'ARPU',
    labelEn: 'ARPU',
    descZh: '平均每位活跃用户贡献的收入金额。',
    descEn: 'Average revenue per active user.',
    formula: 'paid_amount / dau',
    kind: 'money',
  },
  conv_rate_pct: {
    labelZh: '付费转化率 (%)',
    labelEn: 'Conversion (%)',
    descZh: '付费用户数占新增注册或活跃用户的百分比。',
    descEn: 'Percentage of users converting to paid status.',
    formula: 'paid_users / signups × 100%',
    kind: 'percent',
  },
  d1_pct: {
    labelZh: '次日留存 (%)',
    labelEn: 'D1 Retention (%)',
    descZh: '当日新增用户在注册后第 1 天仍保持活跃的比例。',
    descEn: 'Share of cohort users returning 1 day after signup.',
    formula: 'd1_retained / cohort_size × 100%',
    kind: 'percent',
  },
  d7_pct: {
    labelZh: '7 日留存 (%)',
    labelEn: 'D7 Retention (%)',
    descZh: '当日新增用户在注册后第 7 天仍保持活跃的比例。',
    descEn: 'Share of cohort users returning 7 days after signup.',
    formula: 'd7_retained / cohort_size × 100%',
    kind: 'percent',
  },
  d30_pct: {
    labelZh: '30 日留存 (%)',
    labelEn: 'D30 Retention (%)',
    descZh: '当日新增用户在注册后第 30 天仍保持活跃的比例。',
    descEn: 'Share of cohort users returning 30 days after signup.',
    formula: 'd30_retained / cohort_size × 100%',
    kind: 'percent',
  },
  total_jobs: {
    labelZh: '总执行次数',
    labelEn: 'Total Runs',
    descZh: '统计周期内任务或接口的总触发次数。',
    descEn: 'Total number of job or request executions.',
    kind: 'count',
  },
  failed_jobs: {
    labelZh: '失败次数',
    labelEn: 'Failed Runs',
    descZh: '执行状态为失败或异常中断的次数。',
    descEn: 'Number of failed executions.',
    kind: 'count',
  },
  fail_rate_pct: {
    labelZh: '失败率 (%)',
    labelEn: 'Failure Rate (%)',
    descZh: '失败次数占总执行次数的百分比。',
    descEn: 'Percentage of executions that failed.',
    formula: 'failed_jobs / total_jobs × 100%',
    kind: 'percent',
  },
  channel: {
    labelZh: '渠道',
    labelEn: 'Channel',
    descZh: '流量来源或投放归因渠道名称。',
    descEn: 'Acquisition or attribution channel dimension.',
    kind: 'dimension',
  },
  app_id: {
    labelZh: '应用包',
    labelEn: 'App ID',
    descZh: '业务应用或客户端包标识。',
    descEn: 'Application or client package identifier.',
    kind: 'dimension',
  },
  pay_type: {
    labelZh: '支付方式',
    labelEn: 'Payment Method',
    descZh: '订单使用的支付通道类型。',
    descEn: 'Payment channel or method used for the order.',
    kind: 'dimension',
  },
};

const CJK_RE = /[\u4e00-\u9fff]/;

function humanizeColumnName(col: string): string {
  return col
    .split('_')
    .filter(Boolean)
    .map((part) => {
      const upper = part.toUpperCase();
      if (['DAU', 'WAU', 'MAU', 'AOV', 'ARPPU', 'ARPU', 'ROI', 'CPC', 'CPM', 'CTR', 'VIP', 'ID', 'CNY', 'USD'].includes(upper)) {
        return upper;
      }
      if (part.toLowerCase() === 'pct') return '(%)';
      return part.charAt(0).toUpperCase() + part.slice(1).toLowerCase();
    })
    .join(' ')
    .replace(/\s+\(%\)$/, ' (%)');
}

function inferColumnKind(col: string, unit?: string): BuiltinColumnInfo['kind'] {
  const lower = col.toLowerCase();
  if (unit === '%' || lower.endsWith('_pct') || lower.includes('ratio') || lower.includes('rate')) {
    return 'percent';
  }
  if (lower === 'dt' || lower.endsWith('_date') || lower === 'date' || lower.endsWith('_day')) {
    return 'date';
  }
  if (
    lower.includes('revenue') ||
    lower.includes('amount') ||
    lower.includes('price') ||
    lower.includes('cost') ||
    lower === 'aov' ||
    lower === 'arppu' ||
    lower === 'arpu' ||
    lower.includes('gmv')
  ) {
    return 'money';
  }
  if (
    lower.includes('user') ||
    lower.includes('dau') ||
    lower.includes('wau') ||
    lower.includes('mau') ||
    lower.includes('male') ||
    lower.includes('female') ||
    lower.includes('signup') ||
    lower.includes('payer')
  ) {
    return 'users';
  }
  if (lower.includes('count') || lower.includes('orders') || lower.includes('jobs') || lower.includes('num')) {
    return 'count';
  }
  return 'dimension';
}

interface ResolvedColumnMeta {
  field: string;
  label: string;
  description: string;
  hasRealDescription: boolean;
  formula?: string;
  kind: BuiltinColumnInfo['kind'];
  isCustomRule: boolean;
}

function resolveColumnMeta(
  col: string,
  chart: ChartSpec | null | undefined,
  locale: 'zh-CN' | 'en',
  canEdit: boolean,
): ResolvedColumnMeta {
  const key = col.toLowerCase();
  const explicit: ColumnMetaSpec | undefined = chart?.columns?.[col] || chart?.columns?.[key];
  const seriesMatch = chart?.series?.find((s) => s.field === col || s.field.toLowerCase() === key);
  const builtin = BUILTIN_COLUMNS[key];

  // Resolve display label: explicit column meta -> builtin (localized) -> series label -> humanized field
  let label = '';
  if (locale === 'zh-CN') {
    label =
      explicit?.label_zh?.trim() ||
      explicit?.label?.trim() ||
      (seriesMatch?.label_zh?.trim()) ||
      (seriesMatch?.label && CJK_RE.test(seriesMatch.label) ? seriesMatch.label.trim() : '') ||
      builtin?.labelZh ||
      seriesMatch?.label?.trim() ||
      humanizeColumnName(col);
  } else {
    label =
      explicit?.label_en?.trim() ||
      (explicit?.label && !CJK_RE.test(explicit.label) ? explicit.label.trim() : '') ||
      seriesMatch?.label_en?.trim() ||
      (seriesMatch?.label && !CJK_RE.test(seriesMatch.label) ? seriesMatch.label.trim() : '') ||
      builtin?.labelEn ||
      humanizeColumnName(col);
  }

  // Resolve calculation description
  const explicitDesc =
    locale === 'zh-CN'
      ? explicit?.description_zh?.trim() || explicit?.description?.trim()
      : explicit?.description_en?.trim() ||
        (explicit?.description && !CJK_RE.test(explicit.description) ? explicit.description.trim() : '');

  const builtinDesc = locale === 'zh-CN' ? builtin?.descZh : builtin?.descEn;

  const fallbackDesc =
    locale === 'zh-CN'
      ? canEdit
        ? `由 transform.sql 输出的字段「${col}」，暂未配置口径说明。点击右上角「编辑」可直接修改名称与口径并保存。`
        : `由流水线 transform.sql 输出的指标字段「${col}」。`
      : canEdit
        ? `Column "${col}" from transform.sql. Click Edit above to set its display name and calculation rule.`
        : `Metric column "${col}" produced by transform.sql.`;

  const realDesc = explicitDesc || builtinDesc || '';
  return {
    field: col,
    label,
    description: realDesc || fallbackDesc,
    hasRealDescription: Boolean(realDesc),
    formula: explicit?.formula?.trim() || builtin?.formula,
    kind: builtin?.kind || inferColumnKind(col, explicit?.unit),
    isCustomRule: Boolean(explicitDesc),
  };
}

function ColumnKindIcon({ kind }: { kind: BuiltinColumnInfo['kind'] }) {
  const cls = 'h-3 w-3 shrink-0 text-slate-400';
  switch (kind) {
    case 'date':
      return <Calendar className={cls} />;
    case 'users':
      return <Users className={cls} />;
    case 'money':
      return <CircleDollarSign className={cls} />;
    case 'percent':
      return <Percent className={cls} />;
    case 'count':
      return <Hash className={cls} />;
    default:
      return <Tag className={cls} />;
  }
}

interface DataTableProps {
  columns: string[];
  rows: Record<string, unknown>[];
  chart?: ChartSpec | null;
  pipelineId?: string;
  onChartUpdated?: (nextChart: ChartSpec) => void;
  onNotify?: (msg: string) => void;
  stickyHeader?: boolean;
  maxHeightClass?: string;
  rowKeyOffset?: number;
}

export function DataTable({
  columns,
  rows,
  chart,
  pipelineId,
  onChartUpdated,
  onNotify,
  stickyHeader = false,
  maxHeightClass = '',
  rowKeyOffset = 0,
}: DataTableProps) {
  const { locale, t } = useI18n();
  const [openCol, setOpenCol] = useState<string | null>(null);
  const [popoverPos, setPopoverPos] = useState<{ top: number; left: number } | null>(null);
  const [editing, setEditing] = useState(false);
  const [draftLabel, setDraftLabel] = useState('');
  const [draftDesc, setDraftDesc] = useState('');
  const [draftFormula, setDraftFormula] = useState('');
  const [saving, setSaving] = useState(false);
  const popoverRef = useRef<HTMLDivElement>(null);

  const canEdit = Boolean(pipelineId);

  const closePopover = () => {
    setOpenCol(null);
    setEditing(false);
  };

  useEffect(() => {
    if (!openCol) return;
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (popoverRef.current?.contains(target)) return;
      if (target?.closest('[data-col-help-trigger="true"]')) return;
      closePopover();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closePopover();
    };
    const onScroll = () => {
      if (!editing) closePopover();
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    window.addEventListener('scroll', onScroll, true);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('scroll', onScroll, true);
    };
  }, [openCol, editing]);

  const metas = columns.map((c) => resolveColumnMeta(c, chart, locale, canEdit));
  const activeMeta = openCol ? metas.find((m) => m.field === openCol) : null;

  const openPopoverAt = (field: string, rect: DOMRect, startEditing = false) => {
    const popWidth = startEditing ? 320 : 288;
    const popHeight = startEditing ? 320 : 180;
    const margin = 12;
    const left = Math.max(margin, Math.min(rect.left - 16, window.innerWidth - popWidth - margin));
    const top = Math.max(margin, Math.min(rect.bottom + 8, window.innerHeight - popHeight - margin));
    setPopoverPos({ top, left });
    setOpenCol(field);
    if (startEditing) {
      const targetMeta = metas.find((m) => m.field === field);
      if (targetMeta) {
        setDraftLabel(targetMeta.label);
        setDraftDesc(targetMeta.hasRealDescription ? targetMeta.description : '');
        setDraftFormula(targetMeta.formula || '');
        setEditing(true);
      }
    } else {
      setEditing(false);
    }
  };

  const handleToggleHelp = (field: string, e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    if (openCol === field) {
      closePopover();
      return;
    }
    openPopoverAt(field, e.currentTarget.getBoundingClientRect(), false);
  };

  const handleStartEdit = () => {
    if (!activeMeta) return;
    setDraftLabel(activeMeta.label);
    setDraftDesc(activeMeta.hasRealDescription ? activeMeta.description : '');
    setDraftFormula(activeMeta.formula || '');
    setEditing(true);
    setPopoverPos((prev) => {
      if (!prev) return prev;
      const margin = 12;
      return {
        left: Math.max(margin, Math.min(prev.left, window.innerWidth - 320 - margin)),
        top: Math.max(margin, Math.min(prev.top, window.innerHeight - 330 - margin)),
      };
    });
  };

  const handleSaveColumnMeta = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pipelineId || !activeMeta || saving) return;
    setSaving(true);
    try {
      const res = await api<{ chart: ChartSpec }>(
        `/api/v1/pipelines/${encodeURIComponent(pipelineId)}/chart/columns`,
        {
          method: 'PATCH',
          body: JSON.stringify({
            field: activeMeta.field,
            locale,
            label: draftLabel.trim(),
            description: draftDesc.trim(),
            formula: draftFormula.trim(),
          }),
        },
      );
      if (res.chart) {
        onChartUpdated?.(res.chart);
      }
      setEditing(false);
      onNotify?.(t('table.savedNotify', { field: activeMeta.field }));
    } catch (err) {
      onNotify?.((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <div className={`${maxHeightClass} overflow-auto rounded-lg border border-slate-100`}>
        <table className="min-w-full border-collapse text-left text-xs">
          <thead
            className={`${
              stickyHeader
                ? 'sticky top-0 z-10 bg-slate-50 shadow-[inset_0_-1px_0_0_#e2e8f0]'
                : 'border-b border-slate-100 bg-slate-50/70'
            } text-[12px] text-slate-600`}
          >
            <tr>
              {metas.map((meta) => {
                const isOpen = openCol === meta.field;
                return (
                  <th key={meta.field} className="whitespace-nowrap px-3.5 py-2.5 font-medium">
                    <div className="inline-flex items-center gap-1.5">
                      <ColumnKindIcon kind={meta.kind} />
                      <span
                        onDoubleClick={(e) => {
                          if (!canEdit) return;
                          openPopoverAt(meta.field, e.currentTarget.getBoundingClientRect(), true);
                        }}
                        className={canEdit ? 'cursor-pointer hover:text-slate-900' : ''}
                      >
                        {meta.label}
                      </span>
                      <button
                        type="button"
                        data-col-help-trigger="true"
                        onClick={(e) => handleToggleHelp(meta.field, e)}
                        aria-label={t('table.metricRuleAria', { label: meta.label })}
                        title={t('table.clickForRule')}
                        className={`inline-flex h-4 w-4 cursor-pointer items-center justify-center rounded-full transition-colors ${
                          isOpen
                            ? 'bg-indigo-100 text-indigo-600'
                            : 'text-slate-400 hover:bg-slate-200/70 hover:text-slate-700'
                        }`}
                      >
                        <HelpCircle className="h-3 w-3" />
                      </button>
                    </div>
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 bg-white">
            {rows.map((row, idx) => (
              <tr key={rowKeyOffset + idx} className="hover:bg-slate-50/70">
                {columns.map((c) => (
                  <td
                    key={c}
                    className="whitespace-nowrap px-3.5 py-2.5 font-mono tabular-nums text-slate-700"
                  >
                    {row[c] === null || row[c] === undefined ? '' : String(row[c])}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {activeMeta && popoverPos && (
        <div
          ref={popoverRef}
          role="dialog"
          style={{ top: popoverPos.top, left: popoverPos.left }}
          className={`fixed z-50 rounded-xl border border-slate-200/90 bg-white p-3.5 shadow-xl shadow-slate-900/12 ${
            editing ? 'w-80' : 'w-72'
          }`}
        >
          <div className="mb-2 flex items-start justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <ColumnKindIcon kind={activeMeta.kind} />
              <span className="text-[13px] font-semibold text-slate-900">{activeMeta.label}</span>
              <code className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-500">
                {activeMeta.field}
              </code>
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {canEdit && !editing && (
                <button
                  type="button"
                  onClick={handleStartEdit}
                  className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-indigo-600 transition-colors hover:bg-indigo-50"
                >
                  <Pencil className="h-3 w-3" />
                  {t('table.edit')}
                </button>
              )}
              <button
                type="button"
                onClick={closePopover}
                className="cursor-pointer rounded p-0.5 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                aria-label={t('common.close')}
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          {editing ? (
            <form onSubmit={handleSaveColumnMeta} className="space-y-2.5">
              <div>
                <label className="mb-1 block text-[11px] font-medium text-slate-500">
                  {t('table.labelField')}
                </label>
                <input
                  type="text"
                  value={draftLabel}
                  onChange={(e) => setDraftLabel(e.target.value)}
                  placeholder={t('table.labelPlaceholder')}
                  className="cr-input !h-8 !text-xs"
                  autoFocus
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] font-medium text-slate-500">
                  {t('table.descField')}
                </label>
                <textarea
                  rows={3}
                  value={draftDesc}
                  onChange={(e) => setDraftDesc(e.target.value)}
                  placeholder={t('table.descPlaceholder')}
                  className="cr-input !h-auto py-1.5 !text-xs leading-relaxed"
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] font-medium text-slate-500">
                  {t('table.formulaField')}
                </label>
                <input
                  type="text"
                  value={draftFormula}
                  onChange={(e) => setDraftFormula(e.target.value)}
                  placeholder={t('table.formulaPlaceholder')}
                  className="cr-input !h-8 font-mono !text-[11px]"
                />
              </div>
              <div className="flex items-center justify-end gap-1.5 pt-1">
                <button
                  type="button"
                  onClick={() => setEditing(false)}
                  disabled={saving}
                  className="cr-btn-sm"
                >
                  {t('table.cancel')}
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="cr-btn-sm-primary"
                >
                  <Check className="h-3 w-3" />
                  {saving ? t('common.saving') : t('common.save')}
                </button>
              </div>
            </form>
          ) : (
            <>
              <p className="text-xs leading-relaxed text-slate-600">{activeMeta.description}</p>
              {activeMeta.formula && (
                <div className="mt-2 rounded-lg border border-slate-200/80 bg-slate-50 px-2.5 py-1.5">
                  <div className="text-[11px] font-medium uppercase tracking-wider text-slate-500">
                    {t('table.formula')}
                  </div>
                  <code className="mt-0.5 block font-mono text-[11px] text-indigo-700">
                    {activeMeta.formula}
                  </code>
                </div>
              )}
            </>
          )}
        </div>
      )}
    </>
  );
}
