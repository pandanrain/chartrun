import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  api,
  buildFrameURL,
  buildPreviewURL,
  buildRenderURL,
  buildReportFrameURL,
  buildReportPreviewURL,
  buildReportRenderURL,
  formatPipelineLabel,
  formatProjectLabel,
  getActiveProject,
  hasProFeature,
  resolveChartTitle,
  setActiveProject,
  stripProjectPrefix,
} from './api';

describe('api helpers & URL builders', () => {
  beforeEach(() => {
    setActiveProject('default');
  });

  it('formatProjectLabel handles matching and distinct id/name', () => {
    expect(formatProjectLabel({ id: 'default', name: 'Default' })).toBe('default');
    expect(formatProjectLabel({ id: 'growth', name: '增长分析' })).toBe('增长分析 (growth)');
    expect(formatProjectLabel({ id: 'sales', name: '' })).toBe('sales');
  });

  it('stripProjectPrefix removes bracketed and delimited prefixes safely', () => {
    expect(stripProjectPrefix('[gochat] 日活趋势', 'gochat')).toBe('日活趋势');
    expect(stripProjectPrefix('【gochat】日活趋势', 'gochat')).toBe('日活趋势');
    expect(stripProjectPrefix('gochat - Daily ROI', 'gochat')).toBe('Daily ROI');
    expect(stripProjectPrefix('gochat', 'gochat')).toBe('gochat');
    expect(stripProjectPrefix('  ', 'gochat')).toBe('');
  });

  it('formatPipelineLabel picks locale-appropriate titles and strips project prefix', () => {
    const p = {
      id: 'daily_roi',
      name: 'daily_roi',
      project_id: 'gochat',
      title: '[gochat] 每日 ROI',
      title_zh: '【gochat】每日 ROI 汇总',
      title_en: 'gochat - Daily ROI Summary',
    };
    expect(formatPipelineLabel(p, 'zh-CN')).toBe('每日 ROI 汇总');
    expect(formatPipelineLabel(p, 'en')).toBe('Daily ROI Summary');

    // English locale falls back to pipeline id/name when only CJK title exists
    const cjkOnly = { id: 'pay_funnel', name: 'pay_funnel', title: '付费转化漏斗' };
    expect(formatPipelineLabel(cjkOnly, 'en')).toBe('pay_funnel');
    expect(formatPipelineLabel(cjkOnly, 'zh-CN')).toBe('付费转化漏斗');
  });

  it('resolveChartTitle handles zh-CN / en and fallback', () => {
    expect(
      resolveChartTitle(
        { type: 'line', title: '每日营收', title_en: 'Daily Revenue' },
        'rev',
        'en',
      ),
    ).toBe('Daily Revenue');
    expect(
      resolveChartTitle(
        { type: 'line', title: '每日营收' },
        'rev_fallback',
        'en',
      ),
    ).toBe('rev_fallback');
    expect(resolveChartTitle(null, 'fallback_id', 'zh-CN')).toBe('fallback_id');
  });

  it('hasProFeature evaluates license flags, wildcard, and media_push aliases', () => {
    expect(hasProFeature(null, 'team_governance')).toBe(false);
    expect(hasProFeature({ edition: 'community', licensed: false }, 'team_governance')).toBe(false);
    expect(hasProFeature({ edition: 'pro', licensed: true, features: ['*'] }, 'anything')).toBe(true);
    expect(
      hasProFeature({ edition: 'pro', licensed: true, features: ['chromium_push'] }, 'media_push'),
    ).toBe(true);
    expect(
      hasProFeature({ edition: 'pro', licensed: true, features: ['im_push'] }, 'media_push'),
    ).toBe(true);
    expect(
      hasProFeature({ edition: 'pro', licensed: true, features: ['byok_attribution'] }, 'team_governance'),
    ).toBe(false);
    expect(hasProFeature({ edition: 'pro', licensed: true, features: [] }, 'team_governance')).toBe(true);
  });

  it('persists active project in localStorage and embeds it in URL builders', () => {
    setActiveProject('analytics');
    expect(getActiveProject()).toBe('analytics');
    expect(window.localStorage.getItem('chartrun_active_project')).toBe('analytics');

    expect(
      buildPreviewURL('daily_roi', {
        runId: 'r1',
        version: 3,
        start: '2026-12-01',
        end: '2026-12-07',
        rerun: true,
        format: 'csv',
        locale: 'zh-CN',
      }),
    ).toBe(
      '/api/v1/pipelines/daily_roi/preview?project=analytics&format=csv&locale=zh-CN&run_id=r1&version=3&start_date=2026-12-01&end_date=2026-12-07&rerun=true',
    );
    expect(buildRenderURL('daily_roi', 'png')).toBe(
      '/api/v1/pipelines/daily_roi/render?project=analytics&format=png',
    );
    expect(
      buildRenderURL('daily_roi', 'png', {
        locale: 'zh-CN',
        runId: 'r1',
        start: '2026-12-01',
        end: '2026-12-07',
      }),
    ).toBe(
      '/api/v1/pipelines/daily_roi/render?project=analytics&format=png&locale=zh-CN&run_id=r1&start_date=2026-12-01&end_date=2026-12-07',
    );
    expect(buildFrameURL('daily_roi')).toBe(
      '/_internal/render-frame?project=analytics&pipeline=daily_roi',
    );
    expect(buildFrameURL('daily_roi', { locale: 'zh-CN', start: '2026-12-01' })).toBe(
      '/_internal/render-frame?project=analytics&pipeline=daily_roi&locale=zh-CN&start_date=2026-12-01',
    );
    expect(buildReportPreviewURL('weekly_ops', { start: '2026-12-01', rerun: true })).toBe(
      '/api/v1/reports/weekly_ops/preview?project=analytics&start_date=2026-12-01&rerun=true',
    );
    expect(buildReportRenderURL('weekly_ops', 'pdf', { end: '2026-12-28', locale: 'zh-CN' })).toBe(
      '/api/v1/reports/weekly_ops/render?project=analytics&format=pdf&locale=zh-CN&end_date=2026-12-28',
    );
    expect(buildReportFrameURL('weekly_ops', { start: '2026-12-01', locale: 'zh-CN' })).toBe(
      '/_internal/render-frame?project=analytics&report=weekly_ops&locale=zh-CN&start_date=2026-12-01',
    );
  });

  it('api() sends credentials, X-Chartrun-Project header, handles 204 and structured errors', async () => {
    setActiveProject('billing');
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    const okData = await api<{ ok: boolean }>('/api/v1/ping');
    expect(okData).toEqual({ ok: true });
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/ping',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: expect.objectContaining({
          'Content-Type': 'application/json',
          'X-Chartrun-Project': 'billing',
        }),
      }),
    );

    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    const emptyData = await api<void>('/api/v1/items/1', { method: 'DELETE' });
    expect(emptyData).toBeUndefined();

    fetchMock.mockResolvedValueOnce(
      new Response(
        JSON.stringify({ error: 'Pro required', code: 'PRO_REQUIRED', feature: 'media_push' }),
        { status: 402, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    await expect(api('/api/v1/pro-only')).rejects.toMatchObject({
      message: 'Pro required',
      status: 402,
      code: 'PRO_REQUIRED',
      feature: 'media_push',
    });
  });
});
