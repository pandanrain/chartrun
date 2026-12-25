import { useMemo, useState } from 'react';
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Legend,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';

export interface ChartSeriesSpec {
  field: string;
  label?: string;
  type?: 'bar' | 'line';
  yAxis?: 'left' | 'right';
}

export interface VegaLiteEncodingChannel {
  field?: string;
  type?: string;
  title?: string;
}

export interface ChartSpec {
  title?: string;
  engine?: 'recharts' | 'vega-lite';
  type?: string;
  xAxis?: string;
  groupBy?: string;
  series?: ChartSeriesSpec[];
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
}

const PALETTE = ['#2563eb', '#0f766e', '#d97706', '#7c3aed', '#e11d48', '#0284c7', '#65a30d', '#c026d3'];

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

export function ChartCanvas({ rows, columns, chart, height = 340 }: ChartCanvasProps) {
  const { xKey, groupKey, baseSeries, engineLabel } = useMemo(
    () => normalizeSpec(chart, columns, rows),
    [chart, columns, rows],
  );

  const [activeMetric, setActiveMetric] = useState<string>('');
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
      const rawMetric = r[selectedSeries.field];
      const numVal = typeof rawMetric === 'number' ? rawMetric : Number(rawMetric ?? 0);
      bucket[gVal] = Number.isFinite(numVal) ? numVal : 0;
    }

    const groups = Array.from(groupSet).sort().slice(0, 8);
    const pivoted = xOrder.map((x) => byX.get(x)!);
    const seriesList: ChartSeriesSpec[] = groups.map((g) => ({
      field: g,
      label: g,
      type: selectedSeries.type || 'bar',
      yAxis: 'left',
    }));
    return { plotRows: pivoted, plotSeries: seriesList, isGrouped: true };
  }, [rows, xKey, groupKey, selectedSeries, baseSeries]);

  if (!rows || rows.length === 0) {
    return (
      <div className="flex h-64 items-center justify-center rounded-lg border border-dashed border-slate-200 text-sm text-slate-400">
        No rows returned for this preview.
      </div>
    );
  }

  const hasRightAxis = plotSeries.some((s) => s.yAxis === 'right');

  return (
    <div>
      {(isGrouped && baseSeries.length > 1) || engineLabel === 'vega-lite' ? (
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex flex-wrap items-center gap-1.5">
            {isGrouped && baseSeries.length > 1 && (
              <>
                <span className="mr-1 text-slate-400">Metric ({groupKey}):</span>
                {baseSeries.map((s) => {
                  const active = selectedSeries?.field === s.field;
                  return (
                    <button
                      key={s.field}
                      type="button"
                      onClick={() => setActiveMetric(s.field)}
                      className={`rounded-full px-2.5 py-1 font-medium transition-colors ${
                        active
                          ? 'bg-slate-900 text-white'
                          : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
                      }`}
                    >
                      {s.label || s.field}
                    </button>
                  );
                })}
              </>
            )}
          </div>
          {engineLabel === 'vega-lite' && (
            <span className="rounded bg-indigo-50 px-2 py-0.5 text-[10px] font-medium text-indigo-600">
              Vega-Lite spec
            </span>
          )}
        </div>
      ) : null}

      <div style={{ width: '100%', height }}>
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={plotRows} margin={{ top: 12, right: 20, left: 4, bottom: 8 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
            <XAxis dataKey={xKey} tick={{ fontSize: 12, fill: '#475569' }} />
            <YAxis yAxisId="left" tick={{ fontSize: 12, fill: '#475569' }} />
            {hasRightAxis && <YAxis yAxisId="right" orientation="right" tick={{ fontSize: 12, fill: '#475569' }} />}
            <Tooltip
              contentStyle={{
                borderRadius: '8px',
                borderColor: '#e2e8f0',
                fontSize: '12px',
              }}
            />
            <Legend wrapperStyle={{ fontSize: '12px' }} />
            {plotSeries.map((s, idx) => {
              const color = PALETTE[idx % PALETTE.length];
              const axisId = s.yAxis === 'right' ? 'right' : 'left';
              if (s.type === 'line') {
                return (
                  <Line
                    key={s.field}
                    yAxisId={axisId}
                    type="monotone"
                    dataKey={s.field}
                    name={s.label || s.field}
                    stroke={color}
                    strokeWidth={2}
                    dot={{ r: 3 }}
                  />
                );
              }
              return (
                <Bar
                  key={s.field}
                  yAxisId={axisId}
                  dataKey={s.field}
                  name={s.label || s.field}
                  fill={color}
                  radius={[4, 4, 0, 0]}
                />
              );
            })}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}
