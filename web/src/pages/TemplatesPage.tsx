import { useState } from 'react';
import { ArrowLeft, Search, Sparkles, X } from 'lucide-react';
import { ChartCanvas, ChartSpec } from '../components/ChartCanvas';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';
import type { TranslationKey } from '../i18n/locales/en';
import type { AIBuilderPrefill } from './AIBuilderPage';

type TemplateCategory = 'all' | 'growth' | 'revenue' | 'marketing' | 'ops';

interface ReportTemplate {
  id: string;
  category: Exclude<TemplateCategory, 'all'>;
  titleZh: string;
  titleEn: string;
  descZh: string;
  descEn: string;
  tagsZh: string[];
  tagsEn: string[];
  columns: string[];
  rows: Record<string, unknown>[];
  chartZh: ChartSpec;
  chartEn: ChartSpec;
  goalZh: string;
  goalEn: string;
  defaultRange: 'daily' | '7d' | '30d' | '90d';
  defaultChartType: 'line' | 'bar' | 'combo' | 'pie' | 'table';
}

const TEMPLATES: ReportTemplate[] = [
  {
    id: 'daily_active_new_trend',
    category: 'growth',
    titleZh: '每日活跃与新增趋势',
    titleEn: 'Daily Active & New Users Trend',
    descZh: '双轴柱线组合，一图看清每日新增注册、日活用户（DAU）与拉新占比变化。',
    descEn: 'Dual-axis bar + line chart tracking daily signups, DAU, and new-user share.',
    tagsZh: ['双轴柱线', '日粒度', '增长核心'],
    tagsEn: ['Dual-Axis', 'Daily', 'Growth'],
    columns: ['dt', 'new_users', 'dau', 'new_ratio_pct'],
    rows: [
      { dt: '12-12', new_users: 42, dau: 210, new_ratio_pct: 20.0 },
      { dt: '12-14', new_users: 58, dau: 245, new_ratio_pct: 23.7 },
      { dt: '12-16', new_users: 76, dau: 290, new_ratio_pct: 26.2 },
      { dt: '12-18', new_users: 51, dau: 268, new_ratio_pct: 19.0 },
      { dt: '12-20', new_users: 64, dau: 312, new_ratio_pct: 20.5 },
      { dt: '12-22', new_users: 89, dau: 356, new_ratio_pct: 25.0 },
      { dt: '12-24', new_users: 95, dau: 382, new_ratio_pct: 24.9 },
    ],
    chartZh: {
      xAxis: 'dt',
      series: [
        { field: 'new_users', label: '每日新增注册', type: 'bar', yAxis: 'left' },
        { field: 'dau', label: '日活跃用户 (DAU)', type: 'line', yAxis: 'left' },
        { field: 'new_ratio_pct', label: '新增占日活比 (%)', type: 'line', yAxis: 'right' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      series: [
        { field: 'new_users', label: 'New Users', type: 'bar', yAxis: 'left' },
        { field: 'dau', label: 'DAU', type: 'line', yAxis: 'left' },
        { field: 'new_ratio_pct', label: 'New / DAU (%)', type: 'line', yAxis: 'right' },
      ],
    },
    goalZh:
      '统计每日活跃与新增趋势，展示每日新增注册、日活跃用户（DAU）和新增占日活比例，按业务口径剔除测试账号。',
    goalEn:
      'Track daily active and new users trend showing daily signups, DAU, and new-user share, excluding test accounts per business rules.',
    defaultRange: '30d',
    defaultChartType: 'combo',
  },
  {
    id: 'daily_revenue_aov',
    category: 'revenue',
    titleZh: '每日营收、订单与客单价',
    titleEn: 'Daily Revenue, Orders & AOV',
    descZh: '跟踪每日净营收（剔除退款）、有效订单量与客单价走势，快速定位收入波动原因。',
    descEn: 'Track net paid revenue (excluding refunds), order volume, and average order value.',
    tagsZh: ['双轴柱线', '剔除退款', '财务口径'],
    tagsEn: ['Dual-Axis', 'Net Revenue', 'Finance'],
    columns: ['dt', 'net_revenue', 'paid_orders', 'aov'],
    rows: [
      { dt: '12-12', net_revenue: 12400, paid_orders: 98, aov: 126.5 },
      { dt: '12-14', net_revenue: 15800, paid_orders: 121, aov: 130.6 },
      { dt: '12-16', net_revenue: 14200, paid_orders: 112, aov: 126.8 },
      { dt: '12-18', net_revenue: 18900, paid_orders: 138, aov: 137.0 },
      { dt: '12-20', net_revenue: 22100, paid_orders: 156, aov: 141.7 },
      { dt: '12-22', net_revenue: 19600, paid_orders: 144, aov: 136.1 },
      { dt: '12-24', net_revenue: 25400, paid_orders: 175, aov: 145.1 },
    ],
    chartZh: {
      xAxis: 'dt',
      series: [
        { field: 'net_revenue', label: '净营收', type: 'bar', yAxis: 'left' },
        { field: 'aov', label: '客单价 (AOV)', type: 'line', yAxis: 'right' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      series: [
        { field: 'net_revenue', label: 'Net Revenue', type: 'bar', yAxis: 'left' },
        { field: 'aov', label: 'AOV', type: 'line', yAxis: 'right' },
      ],
    },
    goalZh:
      '统计每日净营收、有效订单量与客单价（AOV）趋势，按业务订单状态剔除退款与测试单。',
    goalEn:
      'Track daily net revenue, paid orders, and AOV trend, excluding refunded and test orders per business logic.',
    defaultRange: '30d',
    defaultChartType: 'combo',
  },
  {
    id: 'cohort_retention_trend',
    category: 'growth',
    titleZh: '新用户留存趋势（次日 / 7日）',
    titleEn: 'User Retention Trend (D1 / D7)',
    descZh: '按注册日期队列统计次日留存与 7 日留存率，评估产品改版或投放质量变化。',
    descEn: 'Cohort-based D1 and D7 retention rates by signup date to measure product stickiness.',
    tagsZh: ['多折线对比', '队列分析', '产品留存'],
    tagsEn: ['Multi-Line', 'Cohort', 'Retention'],
    columns: ['dt', 'd1_pct', 'd7_pct'],
    rows: [
      { dt: '12-08', d1_pct: 41.2, d7_pct: 21.5 },
      { dt: '12-10', d1_pct: 43.8, d7_pct: 22.9 },
      { dt: '12-12', d1_pct: 39.5, d7_pct: 20.1 },
      { dt: '12-14', d1_pct: 46.4, d7_pct: 25.3 },
      { dt: '12-16', d1_pct: 48.1, d7_pct: 26.8 },
      { dt: '12-18', d1_pct: 45.7, d7_pct: 24.4 },
    ],
    chartZh: {
      xAxis: 'dt',
      series: [
        { field: 'd1_pct', label: '次日留存率 (%)', type: 'line', yAxis: 'left' },
        { field: 'd7_pct', label: '7 日留存率 (%)', type: 'line', yAxis: 'left' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      series: [
        { field: 'd1_pct', label: 'D1 Retention (%)', type: 'line', yAxis: 'left' },
        { field: 'd7_pct', label: 'D7 Retention (%)', type: 'line', yAxis: 'left' },
      ],
    },
    goalZh:
      '统计新增用户次日留存率与 7 日留存率趋势，按注册日期队列统计并处理未满周期的近期日期。',
    goalEn:
      'Track signup cohort D1 and D7 retention trend by signup date, handling immature recent cohorts cleanly.',
    defaultRange: '30d',
    defaultChartType: 'line',
  },
  {
    id: 'channel_marketing_roi',
    category: 'marketing',
    titleZh: '分渠道获客与收入对比',
    titleEn: 'Channel Acquisition & Revenue',
    descZh: '按渠道分组对比新增与收入贡献，支持图表顶部一键切换指标，适合多源联邦归因。',
    descEn: 'Grouped by channel with an interactive metric switcher—ideal for multi-source attribution.',
    tagsZh: ['分组切换', '多源联邦', '渠道归因'],
    tagsEn: ['Grouped', 'Multi-Source', 'Attribution'],
    columns: ['dt', 'channel', 'revenue', 'new_users'],
    rows: [
      { dt: '12-18', channel: 'Organic', revenue: 4200, new_users: 48 },
      { dt: '12-18', channel: 'TikTok', revenue: 6800, new_users: 82 },
      { dt: '12-18', channel: 'Google', revenue: 5100, new_users: 54 },
      { dt: '12-20', channel: 'Organic', revenue: 4600, new_users: 51 },
      { dt: '12-20', channel: 'TikTok', revenue: 7900, new_users: 96 },
      { dt: '12-20', channel: 'Google', revenue: 5500, new_users: 60 },
      { dt: '12-22', channel: 'Organic', revenue: 4900, new_users: 55 },
      { dt: '12-22', channel: 'TikTok', revenue: 8400, new_users: 105 },
      { dt: '12-22', channel: 'Google', revenue: 6100, new_users: 66 },
    ],
    chartZh: {
      xAxis: 'dt',
      groupBy: 'channel',
      series: [
        { field: 'revenue', label: '渠道收入', type: 'bar', yAxis: 'left' },
        { field: 'new_users', label: '新增用户', type: 'bar', yAxis: 'left' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      groupBy: 'channel',
      series: [
        { field: 'revenue', label: 'Channel Revenue', type: 'bar', yAxis: 'left' },
        { field: 'new_users', label: 'New Users', type: 'bar', yAxis: 'left' },
      ],
    },
    goalZh:
      '分渠道对比获客与收入贡献，按渠道分组展示新增用户和渠道收入，并对齐渠道名称。',
    goalEn:
      'Compare acquisition and revenue by channel, showing new users and revenue per channel with normalized channel names.',
    defaultRange: '30d',
    defaultChartType: 'bar',
  },
  {
    id: 'conversion_funnel_daily',
    category: 'revenue',
    titleZh: '每日注册到付费转化漏斗',
    titleEn: 'Daily Signup-to-Paid Conversion',
    descZh: '将新增注册、首单付费人数与付费转化率放在同一视图，一眼看出转化瓶颈。',
    descEn: 'Compare daily signups, first-time payers, and conversion rate in a single view.',
    tagsZh: ['转化漏斗', '双轴柱线', '变现效率'],
    tagsEn: ['Funnel', 'Dual-Axis', 'Conversion'],
    columns: ['dt', 'signups', 'paid_users', 'conv_rate_pct'],
    rows: [
      { dt: '12-12', signups: 120, paid_users: 14, conv_rate_pct: 11.7 },
      { dt: '12-14', signups: 145, paid_users: 19, conv_rate_pct: 13.1 },
      { dt: '12-16', signups: 132, paid_users: 16, conv_rate_pct: 12.1 },
      { dt: '12-18', signups: 168, paid_users: 25, conv_rate_pct: 14.9 },
      { dt: '12-20', signups: 190, paid_users: 31, conv_rate_pct: 16.3 },
      { dt: '12-22', signups: 174, paid_users: 27, conv_rate_pct: 15.5 },
    ],
    chartZh: {
      xAxis: 'dt',
      series: [
        { field: 'signups', label: '新增注册', type: 'bar', yAxis: 'left' },
        { field: 'paid_users', label: '付费用户', type: 'bar', yAxis: 'left' },
        { field: 'conv_rate_pct', label: '付费转化率 (%)', type: 'line', yAxis: 'right' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      series: [
        { field: 'signups', label: 'Signups', type: 'bar', yAxis: 'left' },
        { field: 'paid_users', label: 'Paid Users', type: 'bar', yAxis: 'left' },
        { field: 'conv_rate_pct', label: 'Conversion (%)', type: 'line', yAxis: 'right' },
      ],
    },
    goalZh:
      '统计每日注册到付费转化漏斗，展示每日新增注册、付费用户数及付费转化率。',
    goalEn:
      'Track daily signup-to-paid conversion funnel showing signups, paying users, and conversion rate.',
    defaultRange: '30d',
    defaultChartType: 'combo',
  },
  {
    id: 'service_health_daily',
    category: 'ops',
    titleZh: '业务任务 / 接口健康度监控',
    titleEn: 'Operations & Service Health',
    descZh: '监控每日任务或请求吞吐量、失败率与耗时，适合后台作业、支付回调或 API 巡检。',
    descEn: 'Monitor daily job or API volume alongside failure rate for reliability tracking.',
    tagsZh: ['异常巡检', '双轴柱线', '运维保障'],
    tagsEn: ['Reliability', 'Dual-Axis', 'Operations'],
    columns: ['dt', 'total_jobs', 'failed_jobs', 'fail_rate_pct'],
    rows: [
      { dt: '12-12', total_jobs: 4200, failed_jobs: 18, fail_rate_pct: 0.43 },
      { dt: '12-14', total_jobs: 4680, failed_jobs: 24, fail_rate_pct: 0.51 },
      { dt: '12-16', total_jobs: 5120, failed_jobs: 62, fail_rate_pct: 1.21 },
      { dt: '12-18', total_jobs: 4890, failed_jobs: 15, fail_rate_pct: 0.31 },
      { dt: '12-20', total_jobs: 5340, failed_jobs: 19, fail_rate_pct: 0.36 },
      { dt: '12-22', total_jobs: 5610, failed_jobs: 14, fail_rate_pct: 0.25 },
    ],
    chartZh: {
      xAxis: 'dt',
      series: [
        { field: 'total_jobs', label: '总执行次数', type: 'bar', yAxis: 'left' },
        { field: 'fail_rate_pct', label: '失败率 (%)', type: 'line', yAxis: 'right' },
      ],
    },
    chartEn: {
      xAxis: 'dt',
      series: [
        { field: 'total_jobs', label: 'Total Executions', type: 'bar', yAxis: 'left' },
        { field: 'fail_rate_pct', label: 'Failure Rate (%)', type: 'line', yAxis: 'right' },
      ],
    },
    goalZh:
      '监控每日业务任务或接口健康度趋势，展示每日总执行次数、失败次数与失败率。',
    goalEn:
      'Track daily service and job health trend showing total executions, failed runs, and failure rate.',
    defaultRange: '30d',
    defaultChartType: 'combo',
  },
];

const CATEGORIES: { id: TemplateCategory; labelKey: TranslationKey }[] = [
  { id: 'all', labelKey: 'templates.catAll' },
  { id: 'growth', labelKey: 'templates.catGrowth' },
  { id: 'revenue', labelKey: 'templates.catRevenue' },
  { id: 'marketing', labelKey: 'templates.catMarketing' },
  { id: 'ops', labelKey: 'templates.catOps' },
];

interface TemplatesPageProps {
  onBack?: () => void;
  onUseTemplate: (prefill: Omit<AIBuilderPrefill, 'token'>) => void;
}

export function TemplatesPage({ onBack, onUseTemplate }: TemplatesPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const [category, setCategory] = useState<TemplateCategory>('all');
  const [query, setQuery] = useState('');

  const trimmedQuery = query.trim().toLowerCase();
  const filtered = TEMPLATES.filter((item) => {
    if (category !== 'all' && item.category !== category) return false;
    if (!trimmedQuery) return true;
    const haystack = [
      item.id,
      item.titleZh,
      item.titleEn,
      item.descZh,
      item.descEn,
      ...item.tagsZh,
      ...item.tagsEn,
      ...item.columns,
    ]
      .join(' ')
      .toLowerCase();
    return haystack.includes(trimmedQuery);
  });

  const handleUseTemplate = (tpl: ReportTemplate) => {
    onUseTemplate({
      templateTitle: isZh ? tpl.titleZh : tpl.titleEn,
      goal: isZh ? tpl.goalZh : tpl.goalEn,
      range: tpl.defaultRange,
      chartType: tpl.defaultChartType,
    });
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('templates.title')}
        scope={{ kind: 'none' }}
        actions={
          <div className="flex flex-wrap items-center gap-2.5">
            {onBack && (
              <button
                type="button"
                onClick={onBack}
                className="cr-btn-secondary !h-9 !text-xs"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                {isZh ? '返回报表编排' : 'Back to Builder'}
              </button>
            )}
            <div className="relative w-60">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('templates.searchPlaceholder')}
                className="cr-input !h-9 !pl-8 !pr-7 !text-xs"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  aria-label={t('common.close')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              )}
            </div>

            <div className="cr-segmented flex-wrap">
              {CATEGORIES.map((cat) => (
                <button
                  key={cat.id}
                  type="button"
                  onClick={() => setCategory(cat.id)}
                  className={`cr-segmented-item ${category === cat.id ? 'cr-segmented-item-active' : ''}`}
                >
                  {t(cat.labelKey)}
                </button>
              ))}
            </div>
          </div>
        }
      />

      {filtered.length === 0 ? (
        <section className="cr-card border-dashed px-6 py-14 text-center">
          <p className="text-[13px] text-slate-500">
            {t('templates.noMatch', { query: query.trim() || category })}
          </p>
          <button
            type="button"
            onClick={() => {
              setQuery('');
              setCategory('all');
            }}
            className="cr-btn-secondary mt-3 !h-8 !text-xs"
          >
            {t('templates.resetFilters')}
          </button>
        </section>
      ) : (
        <div className="grid gap-5 lg:grid-cols-2">
          {filtered.map((tpl) => {
            const title = isZh ? tpl.titleZh : tpl.titleEn;
            const desc = isZh ? tpl.descZh : tpl.descEn;
            const tags = isZh ? tpl.tagsZh : tpl.tagsEn;
            const chart = isZh ? tpl.chartZh : tpl.chartEn;

            return (
              <article key={tpl.id} className="cr-card flex flex-col p-5">
                <div className="mb-2.5 flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-[15px] font-semibold text-slate-900">{title}</h2>
                      <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-500">
                        {t('templates.demoDataBadge')}
                      </span>
                    </div>
                    <p className="mt-1 text-xs leading-relaxed text-slate-500">{desc}</p>
                  </div>

                  <button
                    type="button"
                    onClick={() => handleUseTemplate(tpl)}
                    className="cr-btn-primary !h-7.5 shrink-0 !px-3 !text-[12px]"
                  >
                    <Sparkles className="h-3.5 w-3.5" />
                    {isZh ? '使用模版' : 'Use'}
                  </button>
                </div>

                <div className="mb-3 flex flex-wrap gap-1.5">
                  {tags.map((tag) => (
                    <span
                      key={tag}
                      className="rounded-md border border-slate-200/80 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-600"
                    >
                      {tag}
                    </span>
                  ))}
                </div>

                <div className="mt-auto rounded-xl border border-slate-100 bg-slate-50/40 p-3">
                  <ChartCanvas
                    rows={tpl.rows}
                    columns={tpl.columns}
                    chart={chart}
                    height={210}
                    animate={false}
                  />
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
