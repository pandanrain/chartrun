import { useMemo, useState } from 'react';
import { Search, X } from 'lucide-react';
import { formatPipelineLabel, PipelineSummary } from '../api';
import { useI18n } from '../i18n';

interface PipelineMasterListProps {
  pipelines: PipelineSummary[];
  selectedId: string;
  onSelect: (id: string) => void;
  activeProject?: string;
  hideFilterTabs?: boolean;
  listHeading?: string;
}

// Compact Master-Detail left sidebar list for DryRunPage and ReleasesPage.
// Supports instant search, "Changed only" filter, and non-overlapping status/version badges.
export function PipelineMasterList({
  pipelines,
  selectedId,
  onSelect,
  activeProject,
  hideFilterTabs = false,
  listHeading,
}: PipelineMasterListProps) {
  const { locale } = useI18n();
  const [query, setQuery] = useState('');
  const [onlyChanged, setOnlyChanged] = useState(false);

  const changedCount = useMemo(
    () => pipelines.filter((p) => p.has_unreleased_changes !== false).length,
    [pipelines],
  );

  const sortedAndFiltered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return [...pipelines]
      .filter((p) => {
        if (onlyChanged && p.has_unreleased_changes === false) return false;
        if (!q) return true;
        const label = formatPipelineLabel(p, locale, activeProject).toLowerCase();
        return label.includes(q) || p.id.toLowerCase().includes(q);
      })
      .sort((a, b) => {
        const aPending = a.has_unreleased_changes !== false ? 0 : 1;
        const bPending = b.has_unreleased_changes !== false ? 0 : 1;
        if (aPending !== bPending) return aPending - bPending;
        return formatPipelineLabel(a, locale, activeProject).localeCompare(
          formatPipelineLabel(b, locale, activeProject),
        );
      });
  }, [pipelines, query, onlyChanged, locale, activeProject]);

  return (
    <aside className="cr-card flex w-full shrink-0 flex-col overflow-hidden lg:sticky lg:top-0 lg:max-h-[calc(100vh-11rem)] lg:w-64">
      {/* Search + Quick Filter Header */}
      <div className="space-y-2 border-b border-slate-100 bg-slate-50/60 p-3">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={locale === 'zh-CN' ? '搜索报表名称或 ID...' : 'Filter pipelines...'}
            className="h-8 w-full rounded-lg border border-slate-200/90 bg-white pl-8 pr-7 text-[12px] text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:outline-none"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer text-slate-400 hover:text-slate-600"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>

        {hideFilterTabs ? (
          listHeading && (
            <div className="flex items-center justify-between px-0.5 text-[11px] font-medium text-slate-500">
              <span>{listHeading}</span>
              <span className="font-mono text-[11px] text-slate-500">{pipelines.length}</span>
            </div>
          )
        ) : (
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => setOnlyChanged(false)}
              className={`flex-1 cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors ${
                !onlyChanged
                  ? 'cr-accent-bg shadow-2xs'
                  : 'bg-white text-slate-600 ring-1 ring-slate-200/80 hover:text-slate-900'
              }`}
            >
              {locale === 'zh-CN' ? `全部 (${pipelines.length})` : `All (${pipelines.length})`}
            </button>
            <button
              type="button"
              onClick={() => setOnlyChanged(true)}
              className={`inline-flex flex-1 cursor-pointer items-center justify-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium transition-colors ${
                onlyChanged
                  ? 'bg-amber-600 text-white shadow-2xs'
                  : 'bg-white text-slate-600 ring-1 ring-slate-200/80 hover:text-slate-900'
              }`}
            >
              {changedCount > 0 && !onlyChanged && (
                <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
              )}
              {locale === 'zh-CN' ? `有变更 (${changedCount})` : `Changed (${changedCount})`}
            </button>
          </div>
        )}
      </div>

      {/* Scrollable Pipeline List */}
      <div className="flex-1 overflow-y-auto p-2.5">
        {sortedAndFiltered.length === 0 ? (
          <div className="px-3 py-8 text-center text-xs text-slate-500">
            {onlyChanged
              ? locale === 'zh-CN'
                ? '所有报表均已同步线上'
                : 'All pipelines are synced'
              : locale === 'zh-CN'
                ? '无匹配报表'
                : 'No matching pipelines'}
          </div>
        ) : (
          <div className="space-y-1">
            {sortedAndFiltered.map((p) => {
              const isSelected = p.id === selectedId;
              const pending = p.has_unreleased_changes !== false;
              const ver = p.active_version || p.latest_version || 0;
              const label = formatPipelineLabel(p, locale, activeProject);

              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => onSelect(p.id)}
                  title={`${label} (${p.id})`}
                  className={`group relative flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition-colors ${
                    isSelected
                      ? 'bg-slate-900/[0.06] text-slate-950'
                      : 'text-slate-700 hover:bg-slate-50 hover:text-slate-950'
                  }`}
                >
                  {isSelected && (
                    <span className="cr-accent-bar absolute bottom-1.5 left-0 top-1.5 w-0.5 rounded-r" />
                  )}
                  <span
                    className={`min-w-0 truncate text-[13px] leading-snug ${
                      isSelected ? 'font-semibold text-slate-950' : 'font-medium text-slate-800'
                    }`}
                  >
                    {label}
                  </span>
                  <span
                    className={`shrink-0 rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none ${
                      pending
                        ? 'bg-amber-50 text-amber-800 ring-1 ring-amber-200/80'
                        : 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    }`}
                  >
                    {pending
                      ? ver > 0
                        ? locale === 'zh-CN'
                          ? `已改·v${ver}`
                          : `Mod·v${ver}`
                        : locale === 'zh-CN'
                          ? '未发布'
                          : 'Draft'
                      : `v${ver}`}
                  </span>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </aside>
  );
}
