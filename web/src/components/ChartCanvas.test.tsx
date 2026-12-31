import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { I18nProvider } from '../i18n';
import { ChartCanvas, ChartSpec } from './ChartCanvas';

const sampleRows = [
  { dt: '2026-12-23', call_type: '视频', connect_rate: 62.1, calls: 120, avg_dur: 45 },
  { dt: '2026-12-23', call_type: '语音', connect_rate: 64.5, calls: 180, avg_dur: 52 },
  { dt: '2026-12-24', call_type: '视频', connect_rate: 61.0, calls: 135, avg_dur: 48 },
  { dt: '2026-12-24', call_type: '语音', connect_rate: 61.5, calls: 170, avg_dur: 50 },
];

const groupedMultiMetricChart: ChartSpec = {
  type: 'line',
  xAxis: 'dt',
  groupBy: 'call_type',
  series: [
    { field: 'connect_rate', label_zh: '总接通率 (%)', label_en: 'Overall Connect Rate (%)', type: 'line' },
    { field: 'calls', label_zh: '发起通话数', label_en: 'Initiated Calls', type: 'bar' },
    { field: 'avg_dur', label_zh: '平均通话时长 (秒)', label_en: 'Avg Call Duration (s)', type: 'line' },
  ],
};

describe('ChartCanvas', () => {
  it('expands all grouped metric tabs into a sub-chart grid when expandAllMetrics is true', () => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    const { container } = render(
      <I18nProvider>
        <ChartCanvas
          rows={sampleRows}
          columns={['dt', 'call_type', 'connect_rate', 'calls', 'avg_dur']}
          chart={groupedMultiMetricChart}
          animate={false}
          expandAllMetrics
        />
      </I18nProvider>,
    );

    const gridWrapper = container.querySelector('[data-expanded-metrics="3"]');
    expect(gridWrapper).not.toBeNull();
    expect(screen.getByText('总接通率 (%)')).toBeInTheDocument();
    expect(screen.getByText('发起通话数')).toBeInTheDocument();
    expect(screen.getByText('平均通话时长 (秒)')).toBeInTheDocument();
    // Shared group legend rendered once
    expect(screen.getByText('视频')).toBeInTheDocument();
    expect(screen.getByText('语音')).toBeInTheDocument();
  });
});
