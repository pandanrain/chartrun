import { describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nProvider } from '../i18n';
import { DataTable } from './DataTable';
import { ChartSpec } from './ChartCanvas';

describe('DataTable component', () => {
  it('renders localized builtin column headers, rows, metric rule popover, and saves custom column metadata', async () => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    const user = userEvent.setup();
    const onChartUpdated = vi.fn();
    const onNotify = vi.fn();

    const updatedChart: ChartSpec = {
      type: 'line',
      columns: {
        dau: {
          label_zh: '核心活跃人数',
          description_zh: '剔除爬虫后的活跃用户数',
          formula: 'COUNT(DISTINCT uid)',
        },
      },
    };

    const fetchMock = vi.fn().mockResolvedValueOnce(
      new Response(JSON.stringify({ chart: updatedChart }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    vi.stubGlobal('fetch', fetchMock);

    render(
      <I18nProvider>
        <DataTable
          columns={['dt', 'dau', 'new_user_ratio_pct']}
          rows={[
            { dt: '2026-12-28', dau: 1200, new_user_ratio_pct: 15.5 },
            { dt: '2026-12-29', dau: 1350, new_user_ratio_pct: null },
          ]}
          pipelineId="daily_active"
          onChartUpdated={onChartUpdated}
          onNotify={onNotify}
        />
      </I18nProvider>,
    );

    // Builtin Chinese headers and cell values render
    expect(screen.getByText('日期')).toBeInTheDocument();
    expect(screen.getByText('日活 (DAU)')).toBeInTheDocument();
    expect(screen.getByText('新增占比 (%)')).toBeInTheDocument();
    expect(screen.getByText('2026-12-28')).toBeInTheDocument();
    expect(screen.getByText('1200')).toBeInTheDocument();

    // Click metric help icon on "新增占比 (%)" to inspect builtin formula
    const ratioHelpBtn = screen.getByRole('button', { name: /新增占比/ });
    await user.click(ratioHelpBtn);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByText('new_users / dau × 100%')).toBeInTheDocument();

    // Open DAU popover and edit its metadata
    const dauHelpBtn = screen.getByRole('button', { name: /日活 \(DAU\)/ });
    await user.click(dauHelpBtn);
    await user.click(screen.getByRole('button', { name: '编辑' }));

    const labelInput = screen.getByDisplayValue('日活 (DAU)');
    await user.clear(labelInput);
    await user.type(labelInput, '核心活跃人数');

    await user.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/pipelines/daily_active/chart/columns',
        expect.objectContaining({ method: 'PATCH' }),
      );
    });
    expect(onChartUpdated).toHaveBeenCalledWith(updatedChart);
    expect(onNotify).toHaveBeenCalled();
  });
});
