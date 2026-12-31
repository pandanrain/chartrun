import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BarChart3,
  CornerDownLeft,
  Database,
  FlaskConical,
  FolderKanban,
  Layers,
  LayoutDashboard,
  LayoutTemplate,
  Plus,
  Rocket,
  Search,
  Settings,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import { formatPipelineLabel, NavSection, PipelineSummary, ReportSpecItem } from '../api';
import { useI18n } from '../i18n';
import { DashboardTarget } from './DashboardNavTree';

interface GlobalSearchModalProps {
  open: boolean;
  activeProject: string;
  reports: ReportSpecItem[];
  pipelines: PipelineSummary[];
  hideGovernance?: boolean;
  onClose: () => void;
  onSelectDashboardTarget: (target: DashboardTarget) => void;
  onNavigate: (section: NavSection) => void;
  onCreateReport: () => void;
}

interface SearchEntry {
  key: string;
  group: 'reports' | 'pipelines' | 'actions' | 'pages';
  label: string;
  sublabel?: string;
  keywords: string;
  icon: typeof LayoutDashboard;
  badge?: string;
  onSelect: () => void;
}

export function GlobalSearchModal({
  open,
  activeProject,
  reports,
  pipelines,
  hideGovernance = false,
  onClose,
  onSelectDashboardTarget,
  onNavigate,
  onCreateReport,
}: GlobalSearchModalProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (open) {
      setQuery('');
      setActiveIndex(0);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
  }, [open]);

  const allEntries = useMemo<SearchEntry[]>(() => {
    const items: SearchEntry[] = [];

    for (const r of reports) {
      const title = r.title || r.name;
      const panelKw = (r.panels || [])
        .map((p) => `${p.title || ''} ${p.pipeline_id}`)
        .join(' ');
      items.push({
        key: `report:${r.name}`,
        group: 'reports',
        label: title,
        keywords: `${title} ${r.name} ${panelKw}`.toLowerCase(),
        icon: Layers,
        badge: isZh ? `${r.panels.length} 图` : `${r.panels.length} charts`,
        onSelect: () => {
          onSelectDashboardTarget({ kind: 'report', name: r.name });
          onClose();
        },
      });
    }

    for (const p of pipelines) {
      const label = formatPipelineLabel(p, locale, activeProject);
      items.push({
        key: `pipeline:${p.id}`,
        group: 'pipelines',
        label,
        keywords: `${label} ${p.id}`.toLowerCase(),
        icon: BarChart3,
        badge: p.active_version ? `v${p.active_version}` : isZh ? '草稿' : 'Draft',
        onSelect: () => {
          onSelectDashboardTarget({ kind: 'pipeline', id: p.id });
          onClose();
        },
      });
    }

    if (pipelines.length > 0) {
      items.push({
        key: 'action:new-report',
        group: 'actions',
        label: t('report.newBtn'),
        sublabel: isZh ? '将多张图表自由拼装成组合报表' : 'Combine multiple charts into a multi-chart report',
        keywords: `${t('report.newBtn')} new report create multi-chart 新建 组合报表 看板`.toLowerCase(),
        icon: Plus,
        onSelect: () => {
          onClose();
          onCreateReport();
        },
      });
    }

    const navPages: { id: NavSection; label: string; extra: string; icon: typeof LayoutDashboard }[] = [
      { id: 'dashboard', label: t('nav.dashboard'), extra: 'dashboard reports kanban 数据报表 数据看板 报表', icon: LayoutDashboard },
      { id: 'builder', label: t('nav.builder'), extra: 'report builder ai prompt new report 报表编排 编排 新建报表 提示词', icon: Sparkles },
      { id: 'dryrun', label: t('nav.dryrun'), extra: 'dry-run sandbox 沙盒试跑 调试', icon: FlaskConical },
      { id: 'releases', label: t('nav.releases'), extra: 'releases version deploy 版本发布 回滚', icon: Rocket },
      { id: 'monitoring', label: t('nav.monitoring'), extra: 'schedules cron runs logs 定时与执行 日志', icon: Activity },
      { id: 'datasources', label: t('nav.datasources'), extra: 'datasources mysql postgres 数据源', icon: Database },
      { id: 'templates', label: t('nav.templates'), extra: 'templates 报表模版 模板', icon: LayoutTemplate },
      { id: 'projects', label: t('nav.projects'), extra: 'projects 项目管理', icon: FolderKanban },
      ...(!hideGovernance
        ? [
            {
              id: 'governance' as NavSection,
              label: isZh ? '治理中心' : 'Governance',
              extra: 'governance rbac users roles audit logs byok approval webhook notify media push pro 治理中心 成员 权限 审计日志 推送 异常归因 审批通知',
              icon: ShieldCheck,
            },
          ]
        : []),
      { id: 'settings', label: t('nav.settings'), extra: 'settings mcp token 系统设置', icon: Settings },
    ];
    for (const nav of navPages) {
      items.push({
        key: `page:${nav.id}`,
        group: 'pages',
        label: nav.label,
        keywords: `${nav.label} ${nav.extra}`.toLowerCase(),
        icon: nav.icon,
        onSelect: () => {
          onNavigate(nav.id);
          onClose();
        },
      });
    }

    return items;
  }, [reports, pipelines, locale, activeProject, isZh, hideGovernance, t, onSelectDashboardTarget, onNavigate, onCreateReport, onClose]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return allEntries;
    return allEntries.filter((item) => item.keywords.includes(q));
  }, [allEntries, query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setActiveIndex((idx) => (filtered.length === 0 ? 0 : (idx + 1) % filtered.length));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setActiveIndex((idx) =>
          filtered.length === 0 ? 0 : (idx - 1 + filtered.length) % filtered.length,
        );
      } else if (e.key === 'Enter') {
        const chosen = filtered[activeIndex];
        if (chosen) {
          e.preventDefault();
          chosen.onSelect();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, filtered, activeIndex, onClose]);

  if (!open) return null;

  const groupOrder: { id: SearchEntry['group']; label: string }[] = [
    { id: 'reports', label: isZh ? '组合报表' : 'Multi-Chart Reports' },
    { id: 'pipelines', label: isZh ? '单图报表' : 'Charts' },
    { id: 'actions', label: isZh ? '快捷操作' : 'Quick Actions' },
    { id: 'pages', label: isZh ? '页面导航' : 'Pages' },
  ];

  // Map flat index for keyboard navigation
  const indexByKey = new Map<string, number>();
  filtered.forEach((item, i) => indexByKey.set(item.key, i));

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-slate-900/30 px-4 pt-[12vh] backdrop-blur-[1px]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="flex w-full max-w-lg flex-col overflow-hidden rounded-xl border border-slate-200/90 bg-white shadow-2xl shadow-slate-900/15">
        {/* Search Input */}
        <div className="flex items-center gap-2.5 border-b border-slate-100 px-4 py-3">
          <Search className="h-4 w-4 shrink-0 text-slate-400" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={isZh ? '搜索报表、图表、页面或操作...' : 'Search reports, charts, pages, or actions...'}
            className="min-w-0 flex-1 bg-transparent text-[14px] text-slate-900 placeholder:text-slate-500 focus:outline-none"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              className="flex h-5 w-5 cursor-pointer items-center justify-center rounded text-slate-400 hover:bg-slate-100 hover:text-slate-600"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
          <kbd className="rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 font-mono text-[11px] text-slate-500">
            ESC
          </kbd>
        </div>

        {/* Results */}
        <div className="max-h-[56vh] overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="px-4 py-10 text-center text-[13px] text-slate-500">
              {isZh ? '没有找到匹配的报表或页面' : 'No matching reports or pages'}
            </div>
          ) : (
            <div className="space-y-2.5">
              {groupOrder.map((grp) => {
                const grpItems = filtered.filter((i) => i.group === grp.id);
                if (grpItems.length === 0) return null;
                return (
                  <div key={grp.id}>
                    <div className="px-2.5 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                      {grp.label}
                    </div>
                    <div className="space-y-0.5">
                      {grpItems.map((item) => {
                        const Icon = item.icon;
                        const flatIdx = indexByKey.get(item.key) ?? -1;
                        const isActive = flatIdx === activeIndex;
                        return (
                          <button
                            key={item.key}
                            type="button"
                            onMouseEnter={() => flatIdx >= 0 && setActiveIndex(flatIdx)}
                            onClick={item.onSelect}
                            className={`flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-left transition-colors ${
                              isActive
                                ? 'bg-slate-900/[0.06] text-slate-950'
                                : 'text-slate-700 hover:bg-slate-50'
                            }`}
                          >
                            <div className="flex min-w-0 items-center gap-2.5">
                              <span
                                className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-md ${
                                  isActive
                                    ? 'bg-white text-slate-900 shadow-2xs ring-1 ring-slate-200/80'
                                    : 'bg-slate-100/80 text-slate-500'
                                }`}
                              >
                                <Icon className="h-3.5 w-3.5" />
                              </span>
                              <div className="min-w-0">
                                <div className="truncate text-[13px] font-medium">{item.label}</div>
                                {item.sublabel && (
                                  <div className="truncate text-[11px] text-slate-500">{item.sublabel}</div>
                                )}
                              </div>
                            </div>
                            <div className="flex shrink-0 items-center gap-2">
                              {item.badge && (
                                <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-500">
                                  {item.badge}
                                </span>
                              )}
                              {isActive && <CornerDownLeft className="h-3.5 w-3.5 text-slate-400" />}
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-slate-100 bg-slate-50/60 px-4 py-2 text-[11px] text-slate-500">
          <div className="flex items-center gap-3">
            <span>↑↓ {isZh ? '选择' : 'Navigate'}</span>
            <span>↵ {isZh ? '打开' : 'Open'}</span>
          </div>
          <span>{isZh ? `当前项目：${activeProject}` : `Project: ${activeProject}`}</span>
        </div>
      </div>
    </div>
  );
}
