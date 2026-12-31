import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from './App';
import { I18nProvider } from './i18n';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function mockConsoleFetch(opts: {
  authStatus: {
    initialized: boolean;
    authenticated: boolean;
    user?: { username: string; display_name?: string; role: 'admin' | 'editor' | 'viewer'; project_ids: string[] };
  };
  onSetup?: (body: Record<string, unknown>) => Response;
  onLogin?: (body: Record<string, unknown>) => Response;
  onPasswordChange?: (body: Record<string, unknown>) => Response;
}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString();
    const path = url.split('?')[0];
    const method = (init?.method || 'GET').toUpperCase();

    if (path === '/api/v1/auth/status') {
      return jsonResponse(opts.authStatus);
    }
    if (path === '/api/v1/auth/setup' && method === 'POST') {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      return opts.onSetup
        ? opts.onSetup(body)
        : jsonResponse({
            initialized: true,
            authenticated: true,
            user: { username: 'admin', display_name: 'Admin', role: 'admin', project_ids: [] },
          });
    }
    if (path === '/api/v1/auth/login' && method === 'POST') {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      return opts.onLogin
        ? opts.onLogin(body)
        : jsonResponse({
            initialized: true,
            authenticated: true,
            user: { username: body.username || 'admin', display_name: 'Admin', role: 'admin', project_ids: [] },
          });
    }
    if (path === '/api/v1/auth/password' && method === 'PUT') {
      const body = init?.body ? JSON.parse(String(init.body)) : {};
      return opts.onPasswordChange ? opts.onPasswordChange(body) : jsonResponse({ ok: true });
    }
    if (path === '/api/v1/auth/logout' && method === 'POST') {
      return jsonResponse({ ok: true });
    }
    if (path === '/api/v1/projects') {
      return jsonResponse({ items: [{ id: 'default', name: 'Default' }] });
    }
    if (path === '/api/v1/license') {
      return jsonResponse({ edition: 'community', pro: false, licensed: false });
    }
    if (path === '/api/v1/settings/ui') {
      return jsonResponse({ hide_pro_ui: false, locked_by_env: false });
    }
    if (path === '/api/v1/pipelines') {
      return jsonResponse({
        items: [{ id: 'daily_roi', name: 'daily_roi', title_zh: '每日 ROI', description: '' }],
      });
    }
    if (path === '/api/v1/reports') {
      return jsonResponse({ items: [] });
    }
    if (path === '/api/v1/datasources') {
      return jsonResponse({ items: [] });
    }
    if (path === '/api/v1/tokens') {
      return jsonResponse({ items: [] });
    }
    if (path === '/api/v1/security/pii') {
      return jsonResponse({ mode: 'mask', column_hints: [] });
    }
    if (path === '/api/v1/mcp/config') {
      return jsonResponse({ binary_path: '/usr/local/bin/chartrun', db_path: '/tmp/db', workspace_dir: '/tmp/ws', public_url: '' });
    }
    if (path === '/api/v1/mcp/agents') {
      return jsonResponse({ available: false, items: [] });
    }
    if (path.startsWith('/api/v1/reports/') && path.endsWith('/preview')) {
      return jsonResponse({
        report: {
          name: 'call_1v1_quality_7d',
          title: '音视频通话接通率与时长分布看板',
          panels: [{ pipeline_id: 'call_connect_rate', title: '近 7 天 1v1 接通率趋势', col_span: 12 }],
        },
        panels: [
          {
            panel: { pipeline_id: 'call_connect_rate', title: '近 7 天 1v1 接通率趋势', col_span: 12 },
            result: {
              pipeline_name: 'call_connect_rate',
              columns: ['dt', 'rate'],
              row_count: 1,
              preview_rows: [{ dt: '2026-12-29', rate: 28.5 }],
              has_warnings: false,
              duration: 15,
            },
            chart: { type: 'table', title_zh: '近 7 天 1v1 接通率趋势' },
            from_snapshot: true,
          },
        ],
      });
    }
    if (path.startsWith('/api/v1/pipelines/') && path.endsWith('/preview')) {
      return jsonResponse({
        result: {
          pipeline_name: 'daily_roi',
          columns: ['dt', 'dau'],
          row_count: 1,
          preview_rows: [{ dt: '2026-12-29', dau: 500 }],
          has_warnings: false,
          duration: 12,
        },
        chart: { type: 'table', title_zh: '每日 ROI' },
        from_snapshot: true,
      });
    }
    if (path.startsWith('/api/v1/pipelines/') && path.endsWith('/versions')) {
      return jsonResponse({ items: [] });
    }
    if (path.startsWith('/api/v1/pipelines/') && path.endsWith('/runs')) {
      return jsonResponse({ items: [] });
    }
    return jsonResponse({});
  });

  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

describe('App authentication, RBAC navigation, password modal, and render frame', () => {
  beforeEach(() => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    window.history.replaceState(null, '', '/dashboard');
  });

  it('validates first-time setup password and completes setup into console', async () => {
    const user = userEvent.setup();
    const fetchMock = mockConsoleFetch({
      authStatus: { initialized: false, authenticated: false },
    });

    render(
      <I18nProvider>
        <App />
      </I18nProvider>,
    );

    expect(await screen.findByText(/首次使用 · 设置管理员密码/)).toBeInTheDocument();

    const pwdInput = screen.getByPlaceholderText('输入登录密码...');
    const confirmInput = screen.getByPlaceholderText('再次输入密码...');
    const submitBtn = screen.getByRole('button', { name: '设置密码并进入控制台' });

    // Too short
    await user.type(pwdInput, 'short');
    await user.click(submitBtn);
    expect(screen.getByText('管理员密码长度至少为 8 位')).toBeInTheDocument();

    // Mismatch
    await user.clear(pwdInput);
    await user.type(pwdInput, 'secret1234');
    await user.type(confirmInput, 'different1234');
    await user.click(submitBtn);
    expect(screen.getByText('两次输入的密码不一致')).toBeInTheDocument();

    // Valid setup
    await user.clear(confirmInput);
    await user.type(confirmInput, 'secret1234');
    await user.click(submitBtn);

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/auth/setup',
        expect.objectContaining({ method: 'POST' }),
      );
    });
    expect(await screen.findByText('治理中心')).toBeInTheDocument();
  });

  it('handles login failure and successful login', async () => {
    const user = userEvent.setup();
    let attempt = 0;
    mockConsoleFetch({
      authStatus: { initialized: true, authenticated: false },
      onLogin: () => {
        attempt++;
        if (attempt === 1) {
          return jsonResponse({ error: 'invalid credentials' }, 401);
        }
        return jsonResponse({
          initialized: true,
          authenticated: true,
          user: { username: 'admin', display_name: 'Admin', role: 'admin', project_ids: [] },
        });
      },
    });

    render(
      <I18nProvider>
        <App />
      </I18nProvider>,
    );

    expect(await screen.findByText('控制台登录')).toBeInTheDocument();
    const pwdInput = screen.getByPlaceholderText('输入登录密码...');
    await user.type(pwdInput, 'wrongpass');
    await user.click(screen.getByRole('button', { name: '进入控制台' }));
    expect(await screen.findByText('invalid credentials')).toBeInTheDocument();

    await user.clear(pwdInput);
    await user.type(pwdInput, 'correctpass');
    await user.click(screen.getByRole('button', { name: '进入控制台' }));
    expect(await screen.findByText('治理中心')).toBeInTheDocument();
  });

  it('isolates viewer role navigation and shows neutral password change modal', async () => {
    const user = userEvent.setup();
    const fetchMock = mockConsoleFetch({
      authStatus: {
        initialized: true,
        authenticated: true,
        user: { username: 'alice', display_name: 'Alice', role: 'viewer', project_ids: ['default'] },
      },
    });

    render(
      <I18nProvider>
        <App />
      </I18nProvider>,
    );

    // Wait for authenticated sidebar
    expect(await screen.findByText('Alice')).toBeInTheDocument();
    // Viewer should NOT see admin/editor sections
    expect(screen.queryByText('治理中心')).not.toBeInTheDocument();
    expect(screen.queryByText('系统设置')).not.toBeInTheDocument();
    expect(screen.queryByText('数据源')).not.toBeInTheDocument();

    // Open account menu and password change modal
    await user.click(screen.getByRole('button', { name: /Alice/ }));
    await user.click(screen.getByRole('menuitem', { name: '修改密码' }));

    // Verify neutral title (not "修改管理员密码")
    expect(screen.getByRole('heading', { name: '修改登录密码' })).toBeInTheDocument();

    await user.type(screen.getByPlaceholderText('输入当前密码'), 'oldpass123');
    await user.type(screen.getByPlaceholderText('输入新密码'), 'newpass123');
    await user.type(screen.getByPlaceholderText('再次输入新密码'), 'newpass123');
    await user.click(screen.getByRole('button', { name: '更新密码' }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/auth/password',
        expect.objectContaining({ method: 'PUT' }),
      );
    });
    expect(await screen.findByText('登录密码已更新')).toBeInTheDocument();
  });

  it('renders frameless /_internal/render-frame with render_token query param', async () => {
    window.history.replaceState(
      null,
      '',
      '/_internal/render-frame?project=default&pipeline=daily_roi&render_token=tok_xyz',
    );
    const fetchMock = mockConsoleFetch({
      authStatus: { initialized: true, authenticated: false },
    });

    render(
      <I18nProvider>
        <App />
      </I18nProvider>,
    );

    expect(await screen.findByRole('heading', { name: '每日 ROI' })).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/pipelines/daily_roi/preview?project=default&render_token=tok_xyz',
      expect.any(Object),
    );
  });

  it('renders frameless /share read-only report view without sidebar or login', async () => {
    window.history.replaceState(
      null,
      '',
      '/share?project=gochat-prod&report=call_1v1_quality_7d&share_token=tok_share',
    );
    const fetchMock = mockConsoleFetch({
      authStatus: { initialized: true, authenticated: false },
    });

    render(
      <I18nProvider>
        <App />
      </I18nProvider>,
    );

    expect(await screen.findByRole('heading', { name: '音视频通话接通率与时长分布看板' })).toBeInTheDocument();
    expect(screen.getByText(/只读看板 · 共 1 张图表/)).toBeInTheDocument();
    expect(screen.queryByText('控制台登录')).not.toBeInTheDocument();
    expect(screen.queryByText('治理中心')).not.toBeInTheDocument();
    expect(screen.queryByText('报表编排')).not.toBeInTheDocument();
    expect(screen.queryByText('详情 / 数据表')).not.toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/reports/call_1v1_quality_7d/preview?project=gochat-prod&share_token=tok_share',
      expect.any(Object),
    );
  });
});
