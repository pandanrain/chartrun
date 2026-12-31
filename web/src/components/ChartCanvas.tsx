import { useEffect, useMemo, useState } from 'react';
import { BarChart2, TrendingUp } from 'lucide-react';
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { useI18n } from '../i18n';

export interface ChartSeriesSpec {
  field: string;
  label?: string;
  label_zh?: string;
  label_en?: string;
  type?: 'bar' | 'line';
  yAxis?: 'left' | 'right';
}

export interface ColumnMetaSpec {
  label?: string;
  label_zh?: string;
  label_en?: string;
  description?: string;
  description_zh?: string;
  description_en?: string;
  formula?: string;
  unit?: string;
}

export interface VegaLiteEncodingChannel {
  field?: string;
  type?: string;
  title?: string;
}

export interface ChartSpec {
  title?: string;
  title_zh?: string;
  title_en?: string;
  engine?: 'recharts' | 'vega-lite';
  type?: string;
  xAxis?: string;
  groupBy?: string;
  series?: ChartSeriesSpec[];
  columns?: Record<string, ColumnMetaSpec>;
  // Vega-Lite declarative spec subset (mark + encoding) automatically adapted for zero-bloat rendering.
  mark?: string | { type?: string };
  encoding?: {
    x?: VegaLiteEncodingChannel;
    y?: VegaLiteEncodingChannel;
    color?: VegaLiteEncodingChannel;
  };
}

interface ChartCanvasProps {
  rows: Record<string, unknown>[];
  columns: string[];
  chart?: ChartSpec | null;
  height?: number;
  animate?: boolean;
  expandAllMetrics?: boolean;
}

const PALETTE = ['#2563eb', '#0f766e', '#d97706', '#7c3aed', '#e11d48', '#0284c7', '#65a30d', '#c026d3'];
const CJK_RE = /[\u4e00-\u9fff]/;

function humanizeFieldName(field: string): string {
  return field
    .split('_')
    .filter(Boolean)
    .map((part) => {
      const upper = part.toUpperCase();
      if (['DAU', 'WAU', 'MAU', 'AOV', 'ARPPU', 'ARPU', 'ROI', 'CPC', 'CPM', 'CTR', 'VIP', 'ID', 'CNY', 'USD', 'GMV'].includes(upper)) {
        return upper;
      }
      if (part.toLowerCase() === 'pct') return '(%)';
      return part.charAt(0).toUpperCase() + part.slice(1).toLowerCase();
    })
    .join(' ')
    .replace(/\s+\(%\)$/, ' (%)');
}

function resolveSeriesLabel(
  s: ChartSeriesSpec,
  chart: ChartSpec | null | undefined,
  locale: 'zh-CN' | 'en',
  isGroupValue = false,
): string {
  if (isGroupValue) {
    return s.label || s.field;
  }
  const key = s.field.toLowerCase();
  const colMeta = chart?.columns?.[s.field] || chart?.columns?.[key];
  if (locale === 'zh-CN') {
    return (
      s.label_zh?.trim() ||
      colMeta?.label_zh?.trim() ||
      (s.label && CJK_RE.test(s.label) ? s.label.trim() : '') ||
      colMeta?.label?.trim() ||
      s.label?.trim() ||
      humanizeFieldName(s.field)
    );
  }
  return (
    s.label_en?.trim() ||
    colMeta?.label_en?.trim() ||
    (s.label && !CJK_RE.test(s.label) ? s.label.trim() : '') ||
    (colMeta?.label && !CJK_RE.test(colMeta.label) ? colMeta.label.trim() : '') ||
    humanizeFieldName(s.field)
  );
}

const TRAILING_UNIT_RE = /[（(]([^()（）]{1,12})[)）]\s*$/;

function resolveSeriesUnit(
  s: ChartSeriesSpec | null | undefined,
  chart: ChartSpec | null | undefined,
  locale: 'zh-CN' | 'en',
): string {
  if (!s) return '';
  const key = s.field.toLowerCase();
  const colMeta = chart?.columns?.[s.field] || chart?.columns?.[key];
  const explicit = colMeta?.unit?.trim();
  if (explicit) return explicit;
  const label = resolveSeriesLabel(s, chart, locale);
  const match = TRAILING_UNIT_RE.exec(label);
  return match ? match[1].trim() : '';
}

function formatTooltipValue(value: unknown, unit: string): string {
  if (value === null || value === undefined || value === '') return '-';
  const formatted =
    typeof value === 'number'
      ? Number.isInteger(value)
        ? value.toLocaleString()
        : value.toLocaleString(undefined, { maximumFractionDigits: 4 })
      : String(value);
  if (!unit) return formatted;
  if (unit === '%') return `${formatted}%`;
  if (/^[\u4e00-\u9fff]{1,4}$/.test(unit)) return `${formatted} ${unit}`;
  return `${formatted} ${unit}`;
}

// Normalizes either native Chartrun Recharts spec or a Vega-Lite (mark + encoding) spec into a unified plot spec.
function normalizeSpec(chart: ChartSpec | null | undefined, columns: string[], rows: Record<string, unknown>[]) {
  const isVega = chart?.engine === 'vega-lite' || Boolean(chart?.encoding);
  const vegaMark = typeof chart?.mark === 'string' ? chart.mark : chart?.mark?.type;
  const xKey = (isVega ? chart?.encoding?.x?.field : chart?.xAxis) || columns[0] || 'dt';
  const groupKey = (isVega ? chart?.encoding?.color?.field : chart?.groupBy) || undefined;

  let baseSeries: ChartSeriesSpec[];
  if (isVega && chart?.encoding?.y?.field) {
    baseSeries = [
      {
        field: chart.encoding.y.field,
        label: chart.encoding.y.title || chart.encoding.y.field,
        type: vegaMark === 'line' || vegaMark === 'area' ? 'line' : 'bar',
        yAxis: 'left',
      },
    ];
  } else if (chart?.series && chart.series.length > 0) {
    baseSeries = chart.series;
  } else {
    baseSeries = columns
      .filter((c) => c !== xKey && c !== groupKey && typeof rows[0]?.[c] === 'number')
      .slice(0, 4)
      .map((c, idx) => ({ field: c, label: c, type: idx === 0 ? 'bar' : 'line', yAxis: 'left' }));
  }

  return { xKey, groupKey, baseSeries, engineLabel: isVega ? 'vega-lite' : 'recharts' };
}

function pivotGroupedRows(
  rows: Record<string, unknown>[],
  xKey: string,
  groupKey: string,
  metricSeries: ChartSeriesSpec,
): { plotRows: Record<string, unknown>[]; plotSeries: ChartSeriesSpec[] } {
  const groupSet = new Set<string>();
  const xOrder: string[] = [];
  const byX = new Map<string, Record<string, unknown>>();

  for (const r of rows) {
    const xVal = String(r[xKey] ?? '');
    const gVal = String(r[groupKey] ?? 'other');
    groupSet.add(gVal);
    if (!byX.has(xVal)) {
      xOrder.push(xVal);
      byX.set(xVal, { [xKey]: xVal });
    }
    const bucket = byX.get(xVal)!;
    const rawMetric = r[metricSeries.field];
    const numVal = typeof rawMetric === 'number' ? rawMetric : Number(rawMetric ?? 0);
    bucket[gVal] = Number.isFinite(numVal) ? numVal : 0;
  }

  const groups = Array.from(groupSet).sort().slice(0, 8);
  const pivoted = xOrder.map((x) => byX.get(x)!);
  const seriesList: ChartSeriesSpec[] = groups.map((g) => ({
    field: g,
    label: g,
    type: metricSeries.type || 'bar',
    yAxis: 'left',
  }));
  return { plotRows: pivoted, plotSeries: seriesList };
}

export function ChartCanvas({
  rows,
  columns,
  chart,
  height = 340,
  animate = true,
  expandAllMetrics = false,
}: ChartCanvasProps) {
  const { t, locale } = useI18n();
  const { xKey, groupKey, baseSeries, engineLabel } = useMemo(
    () => normalizeSpec(chart, columns, rows),
    [chart, columns, rows],
  );

  const [activeMetric, setActiveMetric] = useState<string>('');
  const [hiddenFields, setHiddenFields] = useState<Set<string>>(() => new Set());
  const [chartTypeOverrides, setChartTypeOverrides] = useState<Record<string, 'line' | 'bar'>>({});
  const selectedSeries =
    baseSeries.find((s) => s.field === activeMetric) || baseSeries[0] || null;

  // When groupBy / Vega-Lite color encoding is configured, pivot the long table by xAxis
  // so every group renders as a clean series without duplicate X-axis ticks.
  const { plotRows, plotSeries, isGrouped } = useMemo(() => {
    if (!rows || rows.length === 0) {
      return { plotRows: [], plotSeries: [] as ChartSeriesSpec[], isGrouped: false };
    }
    const canGroup = Boolean(
      groupKey && selectedSeries && rows.some((r) => r[groupKey] !== undefined && r[groupKey] !== null),
    );
    if (!canGroup || !groupKey || !selectedSeries) {
      return { plotRows: rows, plotSeries: baseSeries, isGrouped: false };
    }
    const pivoted = pivotGroupedRows(rows, xKey, groupKey, selectedSeries);
    return { ...pivoted, isGrouped: true };
  }, [rows, xKey, groupKey, selectedSeries, baseSeries]);

  const expandedMetricPanels = useMemo(() => {
    if (!expandAllMetrics || !isGrouped || !groupKey || baseSeries.length <= 1) {
      return null;
    }
    return baseSeries.map((metric) => ({
      metric,
      label: resolveSeriesLabel(metric, chart, locale),
      ...pivotGroupedRows(rows, xKey, groupKey, metric),
    }));
  }, [expandAllMetrics, isGrouped, groupKey, baseSeries, chart, locale, rows, xKey]);

  const seriesSignature = plotSeries.map((s) => s.field).join('|');
  const baseSeriesSignature = baseSeries.map((s) => s.field).join('|');
  const activeTabKey = isGrouped ? (selectedSeries?.field || '__default__') : '__default__';
  const chartTypeOverride = chartTypeOverrides[activeTabKey] ?? null;

  useEffect(() => {
    setHiddenFields(new Set());
  }, [seriesSignature]);

  useEffect(() => {
    setChartTypeOverrides({});
  }, [chart, baseSeriesSignature]);

  const setActiveChartTypeOverride = (next: 'line' | 'bar' | null) => {
    setChartTypeOverrides((prev) => {
      if (next === null) {
        if (!(activeTabKey in prev)) return prev;
        const copy = { ...prev };
        delete copy[activeTabKey];
        return copy;
      }
      return { ...prev, [activeTabKey]: next };
    });
  };

  const isOriginalCombo = useMemo(
    () => plotSeries.some((s) => s.type === 'line') && plotSeries.some((s) => s.type !== 'line'),
    [plotSeries],
  );

  const effectivePlotSeries = useMemo(() => {
    if (!chartTypeOverride) return plotSeries;
    return plotSeries.map((s) => ({ ...s, type: chartTypeOverride }));
  }, [plotSeries, chartTypeOverride]);

  const activeChartKind: 'combo' | 'line' | 'bar' | null = useMemo(() => {
    if (chartTypeOverride) return chartTypeOverride;
    if (plotSeries.length === 0) return null;
    if (isOriginalCombo) return 'combo';
    if (plotSeries.every((s) => s.type === 'line')) return 'line';
    if (plotSeries.every((s) => s.type !== 'line')) return 'bar';
    return null;
  }, [plotSeries, chartTypeOverride, isOriginalCombo]);

  const toggleSeries = (field: string) => {
    setHiddenFields((prev) => {
      const next = new Set(prev);
      if (next.has(field)) {
        next.delete(field);
      } else {
        next.add(field);
      }
      return next;
    });
  };

  if (!rows || rows.length === 0) {
    return (
      <div className="flex h-64 items-center justify-center rounded-xl border border-dashed border-slate-200 text-sm text-slate-500">
        {t('chart.noRows')}
      </div>
    );
  }

  // In static PNG/PDF export mode, expand multi-metric grouped tabs into a clean sub-grid
  // so every metric tab is visible without requiring user clicks.
  if (expandedMetricPanels && expandedMetricPanels.length > 1) {
    const subHeight = Math.max(200, Math.min(260, Math.round(height * 0.78)));
    const sharedGroups = expandedMetricPanels[0].plotSeries;
    const allLine = expandedMetricPanels.every((p) => p.metric.type === 'line');
    const allBar = expandedMetricPanels.every((p) => p.metric.type !== 'line');
    return (
      <div data-expanded-metrics={expandedMetricPanels.length}>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {expandedMetricPanels.map((panel) => (
            <div
              key={panel.metric.field}
              className="min-w-0 break-inside-avoid rounded-lg border border-slate-200/75 bg-slate-50/35 p-3"
            >
              <div className="mb-2 text-xs font-semibold text-slate-700">{panel.label}</div>
              <div style={{ width: '100%', height: subHeight }}>
                <ResponsiveContainer width="100%" height="100%">
                  <ComposedChart data={panel.plotRows} margin={{ top: 8, right: 16, left: 0, bottom: 2 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                    <XAxis dataKey={xKey} tick={{ fontSize: 11, fill: '#475569' }} />
                    <YAxis yAxisId="left" tick={{ fontSize: 11, fill: '#475569' }} />
                    {panel.plotSeries.map((s, idx) => {
                      const color = PALETTE[idx % PALETTE.length];
                      const seriesName = resolveSeriesLabel(s, chart, locale, true);
                      if (s.type === 'line') {
                        return (
                          <Line
                            key={s.field}
                            yAxisId="left"
                            type="monotone"
                            dataKey={s.field}
                            name={seriesName}
                            stroke={color}
                            strokeWidth={2}
                            dot={{ r: 2.5 }}
                            isAnimationActive={false}
                          />
                        );
                      }
                      return (
                        <Bar
                          key={s.field}
                          yAxisId="left"
                          dataKey={s.field}
                          name={seriesName}
                          fill={color}
                          radius={[3, 3, 0, 0]}
                          isAnimationActive={false}
                        />
                      );
                    })}
                  </ComposedChart>
                </ResponsiveContainer>
              </div>
            </div>
          ))}
        </div>
        {sharedGroups.length > 0 && (
          <div className="mt-3 flex flex-wrap items-center justify-center gap-x-4 gap-y-1.5">
            {sharedGroups.map((s, idx) => {
              const color = PALETTE[idx % PALETTE.length];
              const label = resolveSeriesLabel(s, chart, locale, true);
              return (
                <span
                  key={s.field}
                  className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-700"
                >
                  {allLine ? (
                    <span className="inline-flex items-center">
                      <span className="h-[2px] w-3 rounded-full" style={{ backgroundColor: color }} />
                      <span
                        className="-ml-2 h-2 w-2 rounded-full border-2 bg-white"
                        style={{ borderColor: color }}
                      />
                    </span>
                  ) : allBar ? (
                    <span className="h-2.5 w-2.5 rounded-[3px]" style={{ backgroundColor: color }} />
                  ) : (
                    <span className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: color }} />
                  )}
                  <span>{label}</span>
                </span>
              );
            })}
          </div>
        )}
      </div>
    );
  }

  const hasRightAxis = effectivePlotSeries.some((s) => s.yAxis === 'right');
  const showTypeToggle = animate && plotSeries.length > 0;
  const showTopBar = (isGrouped && baseSeries.length > 1) || engineLabel === 'vega-lite' || showTypeToggle;
  const isOriginalAllLine = !isOriginalCombo && plotSeries.every((s) => s.type === 'line');
  const isOriginalAllBar = !isOriginalCombo && plotSeries.every((s) => s.type !== 'line');

  return (
    <div>
      {showTopBar ? (
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex flex-wrap items-center gap-1.5">
            {isGrouped && baseSeries.length > 1 && (
              <>
                <span className="mr-1 text-slate-500">{t('chart.metric', { group: groupKey || '' })}</span>
                {baseSeries.map((s) => {
                  const active = selectedSeries?.field === s.field;
                  return (
                    <button
                      key={s.field}
                      type="button"
                      onClick={() => setActiveMetric(s.field)}
                      className={`cursor-pointer rounded-full px-2.5 py-1 font-medium transition-colors ${
                        active
                          ? 'bg-slate-900 text-white'
                          : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
                      }`}
                    >
                      {resolveSeriesLabel(s, chart, locale)}
                    </button>
                  );
                })}
              </>
            )}
          </div>
          <div className="ml-auto flex items-center gap-2">
            {engineLabel === 'vega-lite' && (
              <span className="rounded bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-600">
                Vega-Lite spec
              </span>
            )}
            {showTypeToggle && (
              <div
                role="group"
                aria-label={locale === 'zh-CN' ? '切换图表形式' : 'Switch chart type'}
                className="inline-flex items-center rounded-lg border border-slate-200/80 bg-slate-50/80 p-0.5"
              >
                {isOriginalCombo && (
                  <button
                    type="button"
                    onClick={() => setActiveChartTypeOverride(null)}
                    title={locale === 'zh-CN' ? '组合图（原始）' : 'Combo chart (default)'}
                    aria-label={locale === 'zh-CN' ? '组合图（原始）' : 'Combo chart (default)'}
                    aria-pressed={activeChartKind === 'combo'}
                    className={`flex h-6 w-6 cursor-pointer items-center justify-center rounded-md transition-colors ${
                      activeChartKind === 'combo'
                        ? 'bg-white text-slate-900 shadow-2xs ring-1 ring-slate-200/80'
                        : 'text-slate-400 hover:text-slate-700'
                    }`}
                  >
                    <svg
                      viewBox="0 0 16 16"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.6"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      className="h-3.5 w-3.5"
                      aria-hidden="true"
                    >
                      <path d="M3 13V9" />
                      <path d="M8 13V7" />
                      <path d="M13 13V8.5" />
                      <path d="M2.5 6.5L6.5 3.5L10 5.5L13.5 2.5" />
                    </svg>
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setActiveChartTypeOverride(isOriginalAllLine ? null : 'line')}
                  title={locale === 'zh-CN' ? '折线图' : 'Line chart'}
                  aria-label={locale === 'zh-CN' ? '折线图' : 'Line chart'}
                  aria-pressed={activeChartKind === 'line'}
                  className={`flex h-6 w-6 cursor-pointer items-center justify-center rounded-md transition-colors ${
                    activeChartKind === 'line'
                      ? 'bg-white text-slate-900 shadow-2xs ring-1 ring-slate-200/80'
                      : 'text-slate-400 hover:text-slate-700'
                  }`}
                >
                  <TrendingUp className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => setActiveChartTypeOverride(isOriginalAllBar ? null : 'bar')}
                  title={locale === 'zh-CN' ? '柱状图' : 'Bar chart'}
                  aria-label={locale === 'zh-CN' ? '柱状图' : 'Bar chart'}
                  aria-pressed={activeChartKind === 'bar'}
                  className={`flex h-6 w-6 cursor-pointer items-center justify-center rounded-md transition-colors ${
                    activeChartKind === 'bar'
                      ? 'bg-white text-slate-900 shadow-2xs ring-1 ring-slate-200/80'
                      : 'text-slate-400 hover:text-slate-700'
                  }`}
                >
                  <BarChart2 className="h-3.5 w-3.5" />
                </button>
              </div>
            )}
          </div>
        </div>
      ) : null}

      <div style={{ width: '100%', height }}>
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={plotRows} margin={{ top: 12, right: 20, left: 4, bottom: 4 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
            <XAxis dataKey={xKey} tick={{ fontSize: 12, fill: '#475569' }} />
            <YAxis yAxisId="left" tick={{ fontSize: 12, fill: '#475569' }} />
            {hasRightAxis && <YAxis yAxisId="right" orientation="right" tick={{ fontSize: 12, fill: '#475569' }} />}
            <Tooltip
              formatter={(value: unknown, name: string, item: { dataKey?: string | number }) => {
                const targetSeries = isGrouped
                  ? selectedSeries
                  : effectivePlotSeries.find((s) => s.field === String(item?.dataKey ?? ''));
                const unit = resolveSeriesUnit(targetSeries, chart, locale);
                return [formatTooltipValue(value, unit), name];
              }}
              contentStyle={{
                borderRadius: '10px',
                borderColor: '#e2e8f0',
                fontSize: '12px',
                boxShadow: '0 4px 12px rgba(15, 23, 42, 0.08)',
              }}
            />
            {effectivePlotSeries.map((s, idx) => {
              const color = PALETTE[idx % PALETTE.length];
              const axisId = s.yAxis === 'right' ? 'right' : 'left';
              const isHidden = hiddenFields.has(s.field);
              const seriesName = resolveSeriesLabel(s, chart, locale, isGrouped);
              if (s.type === 'line') {
                return (
                  <Line
                    key={s.field}
                    yAxisId={axisId}
                    type="monotone"
                    dataKey={s.field}
                    name={seriesName}
                    stroke={color}
                    strokeWidth={2}
                    dot={{ r: 3 }}
                    hide={isHidden}
                    isAnimationActive={animate}
                  />
                );
              }
              return (
                <Bar
                  key={s.field}
                  yAxisId={axisId}
                  dataKey={s.field}
                  name={seriesName}
                  fill={color}
                  radius={[4, 4, 0, 0]}
                  hide={isHidden}
                  isAnimationActive={animate}
                />
              );
            })}
          </ComposedChart>
        </ResponsiveContainer>
      </div>

      {/* Interactive clickable legend — click any item to show/hide its series */}
      {effectivePlotSeries.length > 0 && (
        <div className="mt-3 flex flex-wrap items-center justify-center gap-x-2 gap-y-1.5">
          {effectivePlotSeries.map((s, idx) => {
            const color = PALETTE[idx % PALETTE.length];
            const isHidden = hiddenFields.has(s.field);
            const label = resolveSeriesLabel(s, chart, locale, isGrouped);
            return (
              <button
                key={s.field}
                type="button"
                onClick={() => toggleSeries(s.field)}
                title={isHidden ? t('chart.clickToShow', { label }) : t('chart.clickToHide', { label })}
                className={`inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium transition-all hover:bg-slate-100 ${
                  isHidden ? 'text-slate-400 line-through opacity-55' : 'text-slate-700'
                }`}
              >
                {s.type === 'line' ? (
                  <span className="inline-flex items-center">
                    <span className="h-[2px] w-3 rounded-full" style={{ backgroundColor: color }} />
                    <span
                      className="-ml-2 h-2 w-2 rounded-full border-2 bg-white"
                      style={{ borderColor: color }}
                    />
                  </span>
                ) : (
                  <span className="h-2.5 w-2.5 rounded-[3px]" style={{ backgroundColor: color }} />
                )}
                <span>{label}</span>
              </button>
            );
          })}
          {hiddenFields.size > 0 && (
            <button
              type="button"
              onClick={() => setHiddenFields(new Set())}
              className="ml-1 cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-700"
            >
              {t('chart.showAll')}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
