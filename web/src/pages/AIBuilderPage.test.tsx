import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '../i18n';
import { AIBuilderPage } from './AIBuilderPage';

function mockResponse(data: unknown, status = 200) {
  return Promise.resolve({
    ok: status >= 200 && status < 300,
    status,
    statusText: status === 200 ? 'OK' : 'Accepted',
    json: () => Promise.resolve(data),
  });
}

class MockEventSource {
  static instances: MockEventSource[] = [];
  url: string;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  closed = false;

  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }

  emit(payload: unknown) {
    if (this.closed) return;
    this.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent);
  }

  close() {
    this.closed = true;
  }
}

describe('AIBuilderPage local agentrunner integration', () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    MockEventSource.instances = [];
    vi.stubGlobal('EventSource', MockEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('gracefully hides direct-run controls when local agent execution is disabled', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.startsWith('/api/v1/builder/engines')) {
          return mockResponse({
            enabled: false,
            disabled_reason: 'CHARTRUN_DISABLE_LOCAL_AGENT',
            default_engine: '',
            engines: [],
          });
        }
        return mockResponse({});
      }),
    );

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={false}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onOpenReleases={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText('实时生成的 Prompt')).toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: /运行编排/ })).not.toBeInTheDocument();
    expect(screen.getByText('待编排')).toBeInTheDocument();
  });

  it('runs local engine inline, streams SSE events & workspace diff, and supports multi-turn follow-up', async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.startsWith('/api/v1/builder/engines')) {
        return mockResponse({
          enabled: true,
          default_engine: 'claude',
          engines: [
            {
              engine: 'claude',
              name: 'Claude Code',
              available: true,
              mcp_status: 'installed',
              ready: true,
            },
            {
              engine: 'codex',
              name: 'OpenAI Codex',
              available: true,
              mcp_status: 'not_installed',
              ready: false,
            },
          ],
        });
      }
      if (url === '/api/v1/builder/runs' && init?.method === 'POST') {
        return mockResponse(
          {
            run_id: 'brun_test_1',
            engine: 'claude',
            status: 'running',
            started_at: '2026-12-28T00:00:00Z',
          },
          202,
        );
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    const onOpenDryRun = vi.fn();
    const onOpenReleases = vi.fn();
    const onRefreshAll = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={true}
          onNavigate={vi.fn()}
          onOpenDryRun={onOpenDryRun}
          onOpenReleases={onOpenReleases}
          onRefreshAll={onRefreshAll}
          onNotify={onNotify}
        />
      </I18nProvider>,
    );

    const runBtn = await screen.findByRole('button', { name: /运行编排/ });
    expect(runBtn).toBeDisabled();

    // Fill goal and launch run
    await user.type(
      screen.getByPlaceholderText(/统计每日支付流水/),
      '统计每日支付流水与订单数',
    );
    expect(runBtn).toBeEnabled();
    await user.click(runBtn);

    await waitFor(() => {
      expect(MockEventSource.instances).toHaveLength(1);
    });
    expect(MockEventSource.instances[0].url).toContain('/api/v1/builder/runs/brun_test_1/events');

    // Emit SSE events
    act(() => {
      const es = MockEventSource.instances[0];
      es.emit({
        type: 'session',
        session_id: 'sess_42',
        timestamp: '2026-12-28T00:00:01Z',
      });
      es.emit({
        type: 'tool_start',
        tool: { id: 't1', name: 'mcp__chartrun__dry_run_pipeline' },
        timestamp: '2026-12-28T00:00:02Z',
      });
      es.emit({
        type: 'tool_end',
        tool: { id: 't1', name: 'mcp__chartrun__dry_run_pipeline', status: 'completed' },
        timestamp: '2026-12-28T00:00:03Z',
      });
      es.emit({
        type: 'text_delta',
        text: '已生成 daily_payment 报表并通过沙盒试跑。',
        timestamp: '2026-12-28T00:00:04Z',
      });
      es.emit({
        type: 'workspace_diff',
        diff: {
          changed_pipelines: [{ id: 'daily_payment', title: '每日支付流水', action: 'created' }],
          changed_reports: [],
        },
        timestamp: '2026-12-28T00:00:05Z',
      });
      es.emit({
        type: 'done',
        status: 'succeeded',
        session_id: 'sess_42',
        duration_ms: 4200,
        diff: {
          changed_pipelines: [{ id: 'daily_payment', title: '每日支付流水', action: 'created' }],
          changed_reports: [],
        },
        timestamp: '2026-12-28T00:00:05Z',
      });
    });

    await waitFor(() => {
      expect(screen.getByText('执行完成')).toBeInTheDocument();
    });
    expect(screen.getByText('chartrun.dry_run_pipeline')).toBeInTheDocument();
    expect(screen.getByText(/已生成 daily_payment 报表/)).toBeInTheDocument();
    expect(screen.getByText('每日支付流水')).toBeInTheDocument();
    expect(screen.getByText('已生成 1 项')).toBeInTheDocument();
    expect(onRefreshAll).toHaveBeenCalledTimes(1);

    // Clicking diff action buttons routes to Dry-Run and Releases
    await user.click(screen.getByRole('button', { name: /去沙盒试跑/ }));
    expect(onOpenDryRun).toHaveBeenCalledWith('daily_payment');

    await user.click(screen.getByRole('button', { name: /去版本发布/ }));
    expect(onOpenReleases).toHaveBeenCalledWith('daily_payment');

    // Multi-turn follow-up uses captured session_id
    const followUpInput = screen.getByPlaceholderText(/继续追问微调/);
    await user.type(followUpInput, '增加按渠道拆分');
    await user.click(screen.getByRole('button', { name: /继续微调/ }));

    await waitFor(() => {
      const postCalls = fetchMock.mock.calls.filter(
        ([u, init]) => u === '/api/v1/builder/runs' && (init as RequestInit)?.method === 'POST',
      );
      expect(postCalls).toHaveLength(2);
      expect(JSON.parse(String(postCalls[1][1]?.body))).toMatchObject({
        engine: 'claude',
        prompt: '增加按渠道拆分',
        session_id: 'sess_42',
      });
    });
  });

  it('calls cancel endpoint when stopping an active run', async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.startsWith('/api/v1/builder/engines')) {
        return mockResponse({
          enabled: true,
          default_engine: 'claude',
          engines: [
            {
              engine: 'claude',
              name: 'Claude Code',
              available: true,
              mcp_status: 'installed',
              ready: true,
            },
          ],
        });
      }
      if (url === '/api/v1/builder/runs' && init?.method === 'POST') {
        return mockResponse({ run_id: 'brun_cancel_1', engine: 'claude', status: 'running' }, 202);
      }
      if (url === '/api/v1/builder/runs/brun_cancel_1/cancel' && init?.method === 'POST') {
        return mockResponse({ run_id: 'brun_cancel_1', status: 'canceling' });
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={true}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await user.type(
      screen.getByPlaceholderText(/统计每日支付流水/),
      '每日新增用户趋势',
    );
    await user.click(await screen.findByRole('button', { name: /运行编排/ }));

    const stopBtn = await screen.findByRole('button', { name: /停止/ });
    await user.click(stopBtn);

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([u, init]) =>
            u === '/api/v1/builder/runs/brun_cancel_1/cancel' &&
            (init as RequestInit)?.method === 'POST',
        ),
      ).toBe(true);
    });
  });

  it('auto-restores active latest_run after page refresh and replays SSE events', async () => {
    const fetchMock = vi.fn((url: string) => {
      if (url.startsWith('/api/v1/builder/engines')) {
        return mockResponse({
          enabled: true,
          default_engine: 'antigravity',
          engines: [
            {
              engine: 'antigravity',
              name: 'Antigravity',
              available: true,
              mcp_status: 'installed',
              ready: true,
            },
          ],
          latest_run: {
            run_id: 'brun_resume_1',
            engine: 'antigravity',
            status: 'running',
            started_at: new Date(Date.now() - 5000).toISOString(),
          },
        });
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={true}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await waitFor(() => {
      expect(MockEventSource.instances).toHaveLength(1);
    });
    expect(MockEventSource.instances[0].url).toContain('/api/v1/builder/runs/brun_resume_1/events');

    act(() => {
      MockEventSource.instances[0].emit({
        type: 'text_delta',
        text: '正在继续分析表结构...',
        timestamp: new Date().toISOString(),
      });
    });

    await waitFor(() => {
      expect(screen.getByText('正在继续分析表结构...')).toBeInTheDocument();
    });
    expect(screen.getByRole('button', { name: /停止/ })).toBeInTheDocument();
  });

  it('renders model selector when engine provides models and persists choice per engine', async () => {
    const user = userEvent.setup();
    window.localStorage.setItem('chartrun.builder.model.claude', 'claude-opus-4');
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.startsWith('/api/v1/builder/engines')) {
        return mockResponse({
          enabled: true,
          default_engine: 'claude',
          engines: [
            {
              engine: 'claude',
              name: 'Claude Code',
              available: true,
              default_model: 'claude-sonnet-4',
              models: [
                { label: 'Sonnet 4', value: 'claude-sonnet-4' },
                { label: 'Opus 4', value: 'claude-opus-4' },
              ],
              mcp_status: 'installed',
              ready: true,
            },
          ],
        });
      }
      if (url === '/api/v1/builder/runs' && init?.method === 'POST') {
        return mockResponse({ run_id: 'brun_model_1', engine: 'claude', status: 'running' }, 202);
      }
      return mockResponse({});
    });
    vi.stubGlobal('fetch', fetchMock);

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={true}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    const modelBtn = await screen.findByRole('button', { name: '选择编排模型' });
    expect(modelBtn).toHaveTextContent('Opus 4');

    await user.type(
      screen.getByPlaceholderText(/统计每日支付流水/),
      '每日支付流水趋势',
    );
    await user.click(screen.getByRole('button', { name: /运行编排/ }));

    await waitFor(() => {
      const postCall = fetchMock.mock.calls.find(
        ([u, init]) => u === '/api/v1/builder/runs' && (init as RequestInit)?.method === 'POST',
      );
      expect(postCall).toBeTruthy();
      expect(JSON.parse(String(postCall?.[1]?.body))).toMatchObject({
        engine: 'claude',
        model: 'claude-opus-4',
      });
    });
  });

  it('supports editing an existing composite report via action + target kind switcher', async () => {
    const user = userEvent.setup();
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.startsWith('/api/v1/builder/engines')) {
          return mockResponse({
            enabled: false,
            default_engine: '',
            engines: [],
          });
        }
        return mockResponse({});
      }),
    );

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          reports={[
            {
              name: 'coin_recharge_dashboard_7d',
              title: '金币充值支付看板',
              schedule: '0 9 * * *',
              enabled: true,
              panels: [
                { pipeline_id: 'daily_gmv', col_span: 12 },
                { pipeline_id: 'channel_share', col_span: 6 },
              ],
            },
          ]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={false}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await user.click(screen.getByRole('tab', { name: '修改' }));
    await user.click(screen.getByRole('tab', { name: '组合报表' }));

    const reportSelect = screen.getByRole('button', { name: '选择要修改的组合报表' });
    await user.click(reportSelect);
    await user.click(await screen.findByText('金币充值支付看板（2 图）'));

    await user.type(
      screen.getByPlaceholderText(/新增一张按渠道拆分的转化率子图/),
      '新增按地区拆分的支付成功率子图',
    );

    expect(screen.getByText(/reports\/coin_recharge_dashboard_7d\.yaml/)).toBeInTheDocument();
    expect(screen.getByText(/daily_gmv, channel_share/)).toBeInTheDocument();
    expect(screen.getByText(/修改需求：新增按地区拆分的支付成功率子图/)).toBeInTheDocument();
  });

  it('folds consecutive tool calls into a coarse Airhelm-style summary bar and expands details on demand', async () => {
    const user = userEvent.setup();
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.startsWith('/api/v1/builder/engines')) {
          return mockResponse({
            enabled: true,
            default_engine: 'antigravity',
            engines: [
              {
                engine: 'antigravity',
                name: 'Antigravity',
                available: true,
                mcp_status: 'installed',
                ready: true,
              },
            ],
          });
        }
        if (url === '/api/v1/builder/runs' && init?.method === 'POST') {
          return mockResponse(
            {
              run_id: 'brun_fold_1',
              engine: 'antigravity',
              status: 'running',
              started_at: '2026-12-30T00:00:00Z',
            },
            202,
          );
        }
        return mockResponse({});
      }),
    );

    render(
      <I18nProvider>
        <AIBuilderPage
          activeProject="demo"
          datasources={[]}
          pipelines={[]}
          mcpConfigInfo={null}
          mcpAgents={[]}
          mcpAgentsAvailable={true}
          onNavigate={vi.fn()}
          onOpenDryRun={vi.fn()}
          onRefreshAll={vi.fn().mockResolvedValue(undefined)}
          onNotify={vi.fn()}
        />
      </I18nProvider>,
    );

    await user.type(screen.getByPlaceholderText(/统计每日支付流水/), '统计近 7 天充值流水');
    await user.click(await screen.findByRole('button', { name: /运行编排/ }));

    await waitFor(() => {
      expect(MockEventSource.instances).toHaveLength(1);
    });

    act(() => {
      const es = MockEventSource.instances[0];
      const events = [
        {
          type: 'tool_start',
          tool: { id: 's1', name: 'read_file', input: JSON.stringify({ path: '/ws/pipelines/daily_gmv/query.sql' }) },
        },
        {
          type: 'tool_end',
          tool: { id: 's1', name: 'read_file', status: 'completed', output: 'SELECT * FROM orders' },
        },
        {
          type: 'tool_start',
          tool: { id: 's2', name: 'read_file', input: JSON.stringify({ path: '/ws/pipelines/daily_gmv/chart.json' }) },
        },
        {
          type: 'tool_end',
          tool: { id: 's2', name: 'read_file', status: 'completed' },
        },
        {
          type: 'tool_start',
          tool: { id: 's3', name: 'call_mcp_tool', input: JSON.stringify({ tool_name: 'mcp__chartrun__dry_run_pipeline' }) },
        },
        {
          type: 'tool_end',
          tool: { id: 's3', name: 'call_mcp_tool', status: 'failed', output: 'timeout' },
        },
        {
          type: 'tool_start',
          tool: { id: 's4', name: 'call_mcp_tool', input: JSON.stringify({ tool_name: 'mcp__chartrun__dry_run_pipeline' }) },
        },
        {
          type: 'tool_end',
          tool: { id: 's4', name: 'call_mcp_tool', status: 'completed' },
        },
        {
          type: 'tool_start',
          tool: { id: 's5', name: 'run_command', input: JSON.stringify({ command: 'chartrun validate' }) },
        },
        {
          type: 'tool_end',
          tool: { id: 's5', name: 'run_command', status: 'completed' },
        },
        {
          type: 'text_delta',
          text: '已完成充值流水报表配置与试跑验证。',
        },
        {
          type: 'done',
          status: 'succeeded',
          duration_ms: 8500,
        },
      ];
      for (const ev of events) {
        es.emit({ ...ev, timestamp: '2026-12-30T00:00:01Z' });
      }
    });

    // Collapsed by default into a single coarse fold bar
    const foldBtn = await screen.findByRole('button', { name: /已执行 5 步/ });
    expect(foldBtn).toHaveAttribute('aria-expanded', 'false');
    expect(foldBtn).toHaveTextContent('读取 2 · MCP 2 · 命令 1');
    expect(foldBtn).toHaveTextContent('1 失败');
    expect(screen.queryByText('daily_gmv/query.sql')).not.toBeInTheDocument();

    // Expand to inspect individual steps and click one to view output drawer
    await user.click(foldBtn);
    expect(foldBtn).toHaveAttribute('aria-expanded', 'true');
    const firstStepBtn = screen.getByRole('button', { name: /daily_gmv\/query\.sql/ });
    expect(firstStepBtn).toBeInTheDocument();
    expect(screen.getByText('chartrun validate')).toBeInTheDocument();

    await user.click(firstStepBtn);
    expect(screen.getByText('SELECT * FROM orders')).toBeInTheDocument();
  });
});
