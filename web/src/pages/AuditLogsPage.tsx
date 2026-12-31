import { useCallback, useEffect, useState } from 'react';
import { Award, ChevronLeft, ChevronRight, History, Lock, RefreshCw } from 'lucide-react';
import { api, AuditLogItem, hasProFeature, LicenseStatus, ProjectItem } from '../api';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';

interface AuditLogsPageProps {
  activeProject: string;
  projects?: ProjectItem[];
  licenseStatus: LicenseStatus;
  embedded?: boolean;
  onGoToLicense: () => void;
  onNotify: (msg: string) => void;
}

const ALL_ACTION_OPTIONS: Array<{ value: string; zh: string; en: string }> = [
  { value: 'datasource.create', zh: '新建数据源', en: 'Create Datasource' },
  { value: 'datasource.update', zh: '更新数据源', en: 'Update Datasource' },
  { value: 'datasource.delete', zh: '删除数据源', en: 'Delete Datasource' },
  { value: 'datasource.reveal_secret', zh: '查看数据源密钥', en: 'Reveal Datasource Secret' },
  { value: 'pipeline.deploy', zh: '发布 / 提交报表', en: 'Deploy / Submit Pipeline' },
  { value: 'pipeline.activate', zh: '审批上线报表', en: 'Approve / Activate Pipeline' },
  { value: 'pipeline.reject_draft', zh: '驳回报表草稿', en: 'Reject Draft' },
  { value: 'token.create', zh: '签发 MCP 令牌', en: 'Issue MCP Token' },
  { value: 'token.revoke', zh: '吊销 MCP 令牌', en: 'Revoke MCP Token' },
  { value: 'user.create', zh: '新增成员账号', en: 'Create User' },
  { value: 'user.update', zh: '更新成员权限', en: 'Update User' },
  { value: 'user.delete', zh: '删除成员账号', en: 'Delete User' },
  { value: 'byok.update', zh: '更新 BYOK 配置', en: 'Update BYOK Config' },
  { value: 'draft_notify.update', zh: '更新审批通知', en: 'Update Draft Notify' },
  { value: 'media_push.update', zh: '更新富媒体推送凭据', en: 'Update Media Push Config' },
  { value: 'pii.update', zh: '更新脱敏策略', en: 'Update PII Policy' },
  { value: 'license.update', zh: '更新许可证', en: 'Update License' },
];

const EXTRA_ACTION_LABELS: Record<string, { zh: string; en: string }> = {
  'auth.setup': { zh: '初始化管理员密码', en: 'Initialize Admin Password' },
  'auth.login': { zh: '登录控制台', en: 'Sign In' },
  'auth.logout': { zh: '退出登录', en: 'Sign Out' },
  'auth.password_change': { zh: '修改登录密码', en: 'Change Password' },
  'settings.ui_update': { zh: '更新界面偏好', en: 'Update UI Preferences' },
  'report.save': { zh: '保存组合报表', en: 'Save Report' },
  'report.delete': { zh: '删除组合报表', en: 'Delete Report' },
  'builder.agent_run': { zh: 'AI 编排执行', en: 'AI Builder Run' },
  'builder_policy.update': { zh: '更新 CLI 策略', en: 'Update CLI Policy' },
};

const RESOURCE_TYPE_LABELS: Record<string, { zh: string; en: string }> = {
  datasource: { zh: '数据源', en: 'Datasource' },
  pipeline: { zh: '报表', en: 'Pipeline' },
  report: { zh: '组合报表', en: 'Report' },
  builder: { zh: 'AI 编排', en: 'Builder' },
  token: { zh: 'MCP 令牌', en: 'MCP Token' },
  user: { zh: '成员账号', en: 'User' },
  settings: { zh: '系统设置', en: 'Settings' },
  session: { zh: '会话', en: 'Session' },
};

function formatActionLabel(action: string, isZh: boolean): string {
  const matched = ALL_ACTION_OPTIONS.find((item) => item.value === action);
  if (matched) return isZh ? matched.zh : matched.en;
  const extra = EXTRA_ACTION_LABELS[action];
  if (extra) return isZh ? extra.zh : extra.en;
  return action;
}

function formatResourceType(type: string, isZh: boolean): string {
  const matched = RESOURCE_TYPE_LABELS[type];
  if (!matched) return type;
  return isZh ? matched.zh : matched.en;
}

export function AuditLogsPage({
  activeProject,
  projects = [],
  licenseStatus,
  embedded = false,
  onGoToLicense,
  onNotify,
}: AuditLogsPageProps) {
  const { locale } = useI18n();
  const isZh = locale === 'zh-CN';
  const unlocked = hasProFeature(licenseStatus, 'team_governance');

  const [auditLogs, setAuditLogs] = useState<AuditLogItem[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [projectFilter, setProjectFilter] = useState<string>('');
  const [actionFilter, setActionFilter] = useState('');

  const projectOptions = projects.length > 0
    ? projects.map((p) => ({ id: p.id, label: p.name && p.name !== p.id ? `${p.id} (${p.name})` : p.id }))
    : [{ id: activeProject, label: activeProject }];

  const loadLogs = useCallback(async () => {
    if (!unlocked) return;
    setLoading(true);
    try {
      const qs = new URLSearchParams({
        page: String(page),
        page_size: String(pageSize),
      });
      if (projectFilter) {
        qs.set('project', projectFilter);
      }
      if (actionFilter) qs.set('action', actionFilter);
      const res = await api<{
        items: AuditLogItem[];
        total?: number;
        page?: number;
        page_size?: number;
        total_pages?: number;
      }>(`/api/v1/audit-logs?${qs.toString()}`);
      const items = res.items || [];
      const nextTotal = typeof res.total === 'number' ? res.total : items.length;
      const maxPage = Math.max(1, Math.ceil(nextTotal / pageSize));
      if (page > maxPage) {
        setPage(maxPage);
        return;
      }
      setAuditLogs(items);
      setTotal(nextTotal);
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, [actionFilter, onNotify, page, pageSize, projectFilter, unlocked]);

  useEffect(() => {
    void loadLogs();
  }, [loadLogs]);

  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const pageStart = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const pageEnd = Math.min(page * pageSize, total);

  const filterControls = unlocked ? (
    <div className="flex flex-wrap items-center gap-2">
      <select
        value={projectFilter}
        onChange={(e) => {
          setProjectFilter(e.target.value);
          setPage(1);
        }}
        aria-label={isZh ? '按项目筛选' : 'Filter by project'}
        className="cr-input !h-8 !w-auto !py-0 !text-xs"
      >
        <option value="">{isZh ? '全部项目' : 'All Projects'}</option>
        {projectOptions.map((opt) => (
          <option key={opt.id} value={opt.id}>
            {opt.label}
          </option>
        ))}
      </select>
      <select
        value={actionFilter}
        onChange={(e) => {
          setActionFilter(e.target.value);
          setPage(1);
        }}
        className="cr-input !h-8 !w-auto !py-0 !text-xs"
      >
        <option value="">{isZh ? '全部动作' : 'All Actions'}</option>
        {ALL_ACTION_OPTIONS.map((opt) => (
          <option key={opt.value} value={opt.value}>
            {isZh ? opt.zh : opt.en}
          </option>
        ))}
      </select>
      <button
        type="button"
        onClick={() => void loadLogs()}
        disabled={loading}
        className="cr-btn-secondary !h-8 !px-2.5 !text-xs"
      >
        <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
        {isZh ? '刷新' : 'Refresh'}
      </button>
    </div>
  ) : null;

  return (
    <div className="space-y-4">
      {!embedded && (
        <PageHeader
          title={isZh ? '审计日志' : 'Audit Logs'}
          scope={{ kind: 'global' }}
          badges={
            <span
              className={`rounded-full px-2 py-0.5 text-[11px] font-semibold uppercase ${
                unlocked
                  ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                  : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/80'
              }`}
            >
              {unlocked ? (isZh ? 'Pro 已解锁' : 'Pro') : 'Pro'}
            </span>
          }
          actions={
            unlocked ? (
              filterControls
            ) : (
              <button
                type="button"
                onClick={onGoToLicense}
                className="cr-btn-secondary !h-8 !px-3 !text-xs"
              >
                <Award className="h-3.5 w-3.5 text-amber-500" />
                {isZh ? '前往激活许可证' : 'Activate Pro'}
              </button>
            )
          }
        />
      )}

      {!unlocked ? (
        <section className="cr-card p-6">
          <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div className="flex flex-wrap items-center gap-2">
              <History className="h-4 w-4 text-slate-500" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isZh ? '操作审计日志' : 'Operation Audit Logs'}
              </h2>
              <span className="rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 ring-1 ring-amber-200/70">
                Pro
              </span>
            </div>
            <div className="pointer-events-none flex flex-wrap items-center gap-2 opacity-55">
              <select disabled className="cr-input !h-8 !w-auto !py-0 !text-xs">
                <option>{isZh ? '全部项目' : 'All Projects'}</option>
              </select>
              <select disabled className="cr-input !h-8 !w-auto !py-0 !text-xs">
                <option>{isZh ? '全部动作' : 'All Actions'}</option>
              </select>
              <button type="button" disabled className="cr-btn-secondary !h-8 !px-2.5 !text-xs">
                <RefreshCw className="h-3.5 w-3.5" />
                {isZh ? '刷新' : 'Refresh'}
              </button>
            </div>
          </div>

          <div className="pointer-events-none mb-5 select-none overflow-x-auto rounded-xl border border-slate-200/80 opacity-65">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200/80 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
                  <th className="px-4 py-2.5">{isZh ? '时间 (UTC)' : 'Time (UTC)'}</th>
                  <th className="px-4 py-2.5">{isZh ? '操作人' : 'Actor'}</th>
                  <th className="px-4 py-2.5">{isZh ? '项目' : 'Project'}</th>
                  <th className="px-4 py-2.5">{isZh ? '动作' : 'Action'}</th>
                  <th className="px-4 py-2.5">{isZh ? '资源' : 'Resource'}</th>
                  <th className="px-4 py-2.5">{isZh ? '摘要' : 'Summary'}</th>
                  <th className="px-4 py-2.5">{isZh ? '来源 IP' : 'Client IP'}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 bg-white">
                {[
                  {
                    time: '2026-12-29 02:41:18',
                    actor: 'admin',
                    project: activeProject,
                    action: 'pipeline.activate',
                    resourceType: 'pipeline',
                    resourceId: 'payment_conversion_funnel',
                    summary: isZh ? '审批通过 v3 草稿并上线至数据报表' : 'Approved and activated draft v3',
                    ip: '10.0.12.8',
                  },
                  {
                    time: '2026-12-29 02:15:04',
                    actor: 'alice',
                    project: activeProject,
                    action: 'pipeline.deploy',
                    resourceType: 'pipeline',
                    resourceId: 'daily_active_new_trend',
                    summary: isZh ? '通过 MCP 提交草稿版本 v4 等待审批' : 'Submitted draft v4 via MCP',
                    ip: '10.0.12.21',
                  },
                  {
                    time: '2026-12-28 18:09:33',
                    actor: 'admin',
                    project: activeProject,
                    action: 'datasource.reveal_secret',
                    resourceType: 'datasource',
                    resourceId: 'prod_postgres_ro',
                    summary: isZh ? '查看数据源只读连接凭据' : 'Revealed datasource credentials',
                    ip: '10.0.12.8',
                  },
                  {
                    time: '2026-12-28 15:22:47',
                    actor: 'admin',
                    project: 'global',
                    action: 'user.create',
                    resourceType: 'user',
                    resourceId: 'alice',
                    summary: isZh ? '创建 Editor 成员并授权项目范围' : 'Created Editor account with project scope',
                    ip: '10.0.12.8',
                  },
                  {
                    time: '2026-12-28 11:04:12',
                    actor: 'admin',
                    project: 'global',
                    action: 'media_push.update',
                    resourceType: 'settings',
                    resourceId: 'media_push',
                    summary: isZh ? '更新 SMTP 与飞书应用富媒体推送凭据' : 'Updated SMTP & Feishu push credentials',
                    ip: '10.0.12.8',
                  },
                ].map((row, idx) => (
                  <tr key={idx}>
                    <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-500">
                      {row.time}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 font-medium text-slate-700">
                      {row.actor}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-500">
                      {row.project}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5">
                      <span className="rounded bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-700">
                        {formatActionLabel(row.action, isZh)}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 text-slate-600">
                      <span className="mr-1.5 rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500">
                        {formatResourceType(row.resourceType, isZh)}
                      </span>
                      <span className="font-mono text-[11px] text-slate-700">{row.resourceId}</span>
                    </td>
                    <td className="px-4 py-2.5 text-slate-600">{row.summary}</td>
                    <td className="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-500">
                      {row.ip}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200/80 bg-amber-50/50 px-3.5 py-2.5 text-xs text-amber-900">
            <span className="inline-flex items-center gap-2 font-medium">
              <Lock className="h-3.5 w-3.5 shrink-0 text-amber-600" />
              {isZh ? '激活 Chartrun Pro 后可检索完整审计日志' : 'Activate Chartrun Pro to browse audit logs'}
            </span>
            <button
              type="button"
              onClick={onGoToLicense}
              className="cr-btn-sm !border-amber-300/90 !bg-white !text-amber-800 hover:!bg-amber-50"
            >
              <Award className="h-3.5 w-3.5 text-amber-500" />
              {isZh ? '激活许可证' : 'Activate Pro'}
            </button>
          </div>
        </section>
      ) : (
        <section className="cr-card overflow-hidden">
          {embedded && (
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-6 py-4">
              <div className="flex items-center gap-2">
                <History className="h-4 w-4 text-slate-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">
                  {isZh ? '操作审计日志' : 'Operation Audit Logs'}
                </h2>
                <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                  {isZh ? 'Pro 已解锁' : 'Pro Unlocked'}
                </span>
              </div>
              {filterControls}
            </div>
          )}

          {auditLogs.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-16 text-center">
              <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-xl bg-slate-100 text-slate-500">
                <History className="h-5 w-5" />
              </div>
              <p className="text-[13px] text-slate-500">
                {loading
                  ? isZh
                    ? '加载审计日志中...'
                    : 'Loading audit logs...'
                  : projectFilter
                    ? isZh
                      ? `项目「${projectFilter}」暂无符合条件的审计记录`
                      : `No audit logs found for project "${projectFilter}"`
                    : isZh
                      ? '暂无符合条件的审计记录'
                      : 'No matching audit logs found'}
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-100 bg-slate-50/70 text-[11px] font-medium text-slate-500">
                    <th className="px-4 py-3">{isZh ? '时间 (UTC)' : 'Time (UTC)'}</th>
                    <th className="px-4 py-3">{isZh ? '操作人' : 'Actor'}</th>
                    {!projectFilter && <th className="px-4 py-3">{isZh ? '项目' : 'Project'}</th>}
                    <th className="px-4 py-3">{isZh ? '动作' : 'Action'}</th>
                    <th className="px-4 py-3">{isZh ? '资源' : 'Resource'}</th>
                    <th className="px-4 py-3">{isZh ? '摘要' : 'Summary'}</th>
                    <th className="px-4 py-3">{isZh ? '来源 IP' : 'Client IP'}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {auditLogs.map((log) => (
                    <tr key={log.id} className="hover:bg-slate-50/60">
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-500">
                        {log.created_at.slice(0, 19).replace('T', ' ')}
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 font-medium text-slate-700">
                        {log.actor}
                      </td>
                      {!projectFilter && (
                        <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-500">
                          {log.project_id || '-'}
                        </td>
                      )}
                      <td className="whitespace-nowrap px-4 py-3">
                        <span
                          title={log.action}
                          className="rounded bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-700"
                        >
                          {formatActionLabel(log.action, isZh)}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 text-slate-600">
                        <span className="mr-1.5 rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500">
                          {formatResourceType(log.resource_type, isZh)}
                        </span>
                        <span className="font-mono text-[11px] text-slate-700">{log.resource_id}</span>
                      </td>
                      <td className="px-4 py-3 text-slate-600">{log.summary}</td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-500">
                        {log.client_ip || '-'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}

          {total > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-100 bg-slate-50/60 px-5 py-3 text-xs text-slate-500">
              <div className="flex flex-wrap items-center gap-3">
                <span>
                  {isZh
                    ? `第 ${pageStart}–${pageEnd} 条，共 ${total} 条`
                    : `${pageStart}–${pageEnd} of ${total}`}
                </span>
                <select
                  value={pageSize}
                  onChange={(e) => {
                    setPageSize(Number(e.target.value));
                    setPage(1);
                  }}
                  aria-label={isZh ? '每页条数' : 'Rows per page'}
                  className="cr-input !h-7 !w-auto !py-0 !text-xs"
                >
                  {[20, 50, 100].map((size) => (
                    <option key={size} value={size}>
                      {isZh ? `${size} 条/页` : `${size} / page`}
                    </option>
                  ))}
                </select>
              </div>
              <div className="inline-flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  disabled={loading || page <= 1}
                  className="cr-btn-sm"
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                  {isZh ? '上一页' : 'Prev'}
                </button>
                <span className="px-2 font-mono text-slate-600">
                  {page} / {totalPages}
                </span>
                <button
                  type="button"
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                  disabled={loading || page >= totalPages}
                  className="cr-btn-sm"
                >
                  {isZh ? '下一页' : 'Next'}
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
