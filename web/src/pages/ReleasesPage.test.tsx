import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { PipelineSummary, ReportSpecItem } from '../api';
import { ReleasesPage } from './ReleasesPage';

const pipelines: PipelineSummary[] = [
  {
    id: 'recharge_tier',
    name: 'recharge_tier',
    title_zh: '近7天充值档位流水',
    description: '',
    active_version: 1,
    latest_version: 1,
    has_unreleased_changes: true,
  },
  {
    id: 'recharge_rate',
    name: 'recharge_rate',
    title_zh: '近7天支付成功率',
    description: '',
    active_version: 1,
    latest_version: 1,
    has_unreleased_changes: false,
  },
];

const reports: ReportSpecItem[] = [
  {
    name: 'recharge_daily',
    title: '金币充值核心日报',
    schedule: '0 6 * * *',
    enabled: true,
    panels: [
      { pipeline_id: 'recharge_tier', col_span: 6 },
      { pipeline_id: 'recharge_rate', col_span: 6 },
    ],
  },
  {
    name: 'synced_report',
    title: '已同步报表',
    schedule: '0 6 * * *',
    enabled: true,
    panels: [{ pipeline_id: 'recharge_rate', col_span: 12 }],
  },
];

function mockResponse(data: unknown, status = 200) {
  return Promise.resolve({
    ok: status >= 200 && status < 300,
    status,
    statusText: 'OK',
    json: () => Promise.resolve(data),
  });
}

describe('ReleasesPage in-page batch & report deploy', () => {
  beforeEach(() => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
  });

  it('switches to Reports tab inline, disables synced report deploy, and deploys pending report directly', async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('/versions')) {
        return mockResponse({ items: [] });
      }
      if (url === '/api/v1/pipelines/deploy-batch' && init?.method === 'POST') {
        return mockResponse({
          project_id: 'gochat-prod',
          report_name: 'recharge_daily',
          total: 2,
          deployed: 1,
          skipped: 1,
          failed: 0,
          items: [
            { pipeline_id: 'recharge_tier', status: 'deployed', version: 2, version_status: 'active' },
            { pipeline_id: 'recharge_rate', status: 'skipped', version: 1, version_status: 'active' },
          ],
        });
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    const onRefreshAll = vi.fn();

    render(
      <I18nProvider>
        <ReleasesPage
          activeProject="gochat-prod"
          pipelines={pipelines}
          reports={reports}
          onGoToDryRun={vi.fn()}
          onRefreshAll={onRefreshAll}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    // No modal should exist; switch left sidebar directly to Reports tab
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /按报表 \(2\)/ }));

    // Clicking a fully synced report disables deploy button directly in main panel
    await user.click(screen.getByRole('button', { name: /已同步报表/ }));
    expect(screen.getByRole('button', { name: '已同步' })).toBeDisabled();

    // Select pending report and deploy in-page
    await user.click(screen.getByRole('button', { name: /金币充值核心日报/ }));
    await user.click(screen.getByRole('button', { name: /发布报表 \(1\)/ }));

    await waitFor(() => {
      expect(screen.getByText('已发布 1')).toBeInTheDocument();
    });
    expect(screen.getByText('无变更跳过 1')).toBeInTheDocument();
    expect(onRefreshAll).toHaveBeenCalledTimes(1);

    const batchCall = fetchMock.mock.calls.find(([u]) => u === '/api/v1/pipelines/deploy-batch');
    expect(JSON.parse(String(batchCall?.[1]?.body))).toMatchObject({
      report_name: 'recharge_daily',
      draft: false,
      force: false,
    });
  });

  it('supports inline checkbox multi-select in Charts tab while disabling synced checkboxes', async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('/versions')) {
        return mockResponse({ items: [] });
      }
      if (url === '/api/v1/pipelines/deploy-batch' && init?.method === 'POST') {
        return mockResponse({
          project_id: 'gochat-prod',
          total: 1,
          deployed: 1,
          skipped: 0,
          failed: 0,
          items: [
            { pipeline_id: 'recharge_tier', status: 'deployed', version: 2, version_status: 'active' },
          ],
        });
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    render(
      <I18nProvider>
        <ReleasesPage
          activeProject="gochat-prod"
          pipelines={pipelines}
          reports={reports}
          onGoToDryRun={vi.fn()}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    const checkboxes = screen.getAllByRole('checkbox');
    expect(checkboxes[0]).toBeEnabled();
    expect(checkboxes[1]).toBeDisabled();

    await user.click(checkboxes[0]);
    await user.click(screen.getByRole('button', { name: '批量发布所选 (1)' }));

    await waitFor(() => {
      expect(screen.getByText('已发布 1')).toBeInTheDocument();
    });
    const batchCall = fetchMock.mock.calls.find(([u]) => u === '/api/v1/pipelines/deploy-batch');
    expect(JSON.parse(String(batchCall?.[1]?.body))).toMatchObject({
      pipeline_ids: ['recharge_tier'],
    });
  });
});
