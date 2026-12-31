import { useEffect, useMemo, useState } from 'react';
import { ChevronDown, ChevronRight, LayoutDashboard } from 'lucide-react';
import { formatPipelineLabel, PipelineSummary, ReportSpecItem } from '../api';
import { useI18n } from '../i18n';

export type DashboardTarget =
  | { kind: 'report'; name: string }
  | { kind: 'pipeline'; id: string }
  | null;

interface DashboardNavTreeProps {
  activeSection: boolean;
  activeProject: string;
  reports: ReportSpecItem[];
  pipelines: PipelineSummary[];
  target: DashboardTarget;
  onSelectTarget: (target: DashboardTarget) => void;
}

// Clean 2-level sidebar navigation:
// Level 1: Dashboard (expand/collapse only, no inline creation clutter)
// Level 2: Multi-chart reports + standalone charts
export function DashboardNavTree({
  activeSection,
  activeProject,
  reports,
  pipelines,
  target,
  onSelectTarget,
}: DashboardNavTreeProps) {
  const { locale, t } = useI18n();
  const [treeOpen, setTreeOpen] = useState(true);

  useEffect(() => {
    if (activeSection) {
      setTreeOpen(true);
    }
  }, [activeSection]);

  const pipelineById = useMemo(() => {
    const map = new Map<string, PipelineSummary>();
    for (const p of pipelines) {
      map.set(p.id, p);
    }
    return map;
  }, [pipelines]);

  const isPublished = (p?: PipelineSummary) => Boolean(p && (p.active_version || 0) > 0);

  // Only show reports that have at least one published (active_version > 0) panel in Data Reports.
  const publishedReports = useMemo(() => {
    return reports
      .map((r) => {
        const publishedCount = (r.panels || []).filter((panel) =>
          isPublished(pipelineById.get(panel.pipeline_id)),
        ).length;
        return { report: r, publishedCount };
      })
      .filter((item) => item.publishedCount > 0);
  }, [reports, pipelineById]);

  const standalonePipelines = useMemo(() => {
    const used = new Set<string>();
    for (const r of reports) {
      for (const panel of r.panels || []) {
        used.add(panel.pipeline_id);
      }
    }
    return pipelines.filter((p) => !used.has(p.id) && isPublished(p));
  }, [reports, pipelines]);

  const activeParentReport = useMemo(() => {
    if (!activeSection || !target) return null;
    if (target.kind === 'report') return target.name;
    const parent = findParentReport(reports, target.id);
    return parent ? parent.name : null;
  }, [activeSection, target, reports]);

  const hasChildren = publishedReports.length + standalonePipelines.length > 0;

  const handleRootClick = () => {
    if (!activeSection) {
      if (target) {
        onSelectTarget(target);
      } else if (publishedReports.length > 0) {
        onSelectTarget({ kind: 'report', name: publishedReports[0].report.name });
      } else if (standalonePipelines.length > 0) {
        onSelectTarget({ kind: 'pipeline', id: standalonePipelines[0].id });
      } else {
        onSelectTarget(null);
      }
      setTreeOpen(true);
      return;
    }
    setTreeOpen((v) => !v);
  };

  return (
    <div>
      {/* Level 1: Dashboard */}
      <div
        className={`group flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-[13px] transition-colors ${
          activeSection
            ? 'bg-slate-900/[0.07] font-semibold text-slate-950'
            : 'font-medium text-slate-600 hover:bg-slate-900/[0.04] hover:text-slate-900'
        }`}
      >
        <button
          type="button"
          onClick={handleRootClick}
          className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 py-0.5 text-left"
        >
          <LayoutDashboard
            className={`h-4 w-4 shrink-0 transition-colors ${
              activeSection ? 'text-slate-900' : 'text-slate-400 group-hover:text-slate-600'
            }`}
          />
          <span className="truncate">{t('nav.dashboard')}</span>
        </button>
        {hasChildren && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setTreeOpen((v) => !v);
            }}
            aria-label={treeOpen ? 'Collapse' : 'Expand'}
            className="flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded text-slate-400 transition-colors hover:bg-slate-900/[0.08] hover:text-slate-700"
          >
            {treeOpen ? (
              <ChevronDown className="h-3.5 w-3.5" />
            ) : (
              <ChevronRight className="h-3.5 w-3.5" />
            )}
          </button>
        )}
      </div>

      {/* Level 2: Clean flat list of multi-chart reports + standalone charts */}
      {treeOpen && hasChildren && (
        <div className="mt-1 mb-1.5 space-y-0.5">
          {publishedReports.map(({ report: r, publishedCount }) => {
            const isActive = activeParentReport === r.name;
            return (
              <button
                key={r.name}
                type="button"
                onClick={() => onSelectTarget({ kind: 'report', name: r.name })}
                title={r.title || r.name}
                className={`group flex w-full cursor-pointer items-center justify-between gap-2 rounded-md py-1.5 pl-9 pr-2.5 text-left text-[13px] transition-colors ${
                  isActive
                    ? 'bg-slate-900/[0.06] font-medium text-slate-950'
                    : 'text-slate-600 hover:bg-slate-900/[0.035] hover:text-slate-900'
                }`}
              >
                <span className="truncate">{r.title || r.name}</span>
                <span
                  className={`shrink-0 font-mono text-[11px] tabular-nums ${
                    isActive ? 'text-slate-600' : 'text-slate-500'
                  }`}
                >
                  {publishedCount}
                </span>
              </button>
            );
          })}

          {publishedReports.length > 0 && standalonePipelines.length > 0 && (
            <div className="my-1.5 ml-9 mr-2.5 border-t border-slate-200/60" />
          )}

          {standalonePipelines.map((p) => {
            const label = formatPipelineLabel(p, locale, activeProject);
            const isActive =
              activeSection && target?.kind === 'pipeline' && target.id === p.id;
            return (
              <button
                key={p.id}
                type="button"
                onClick={() => onSelectTarget({ kind: 'pipeline', id: p.id })}
                title={label}
                className={`flex w-full cursor-pointer items-center rounded-md py-1.5 pl-9 pr-2.5 text-left text-[13px] transition-colors ${
                  isActive
                    ? 'bg-slate-900/[0.06] font-medium text-slate-950'
                    : 'text-slate-600 hover:bg-slate-900/[0.035] hover:text-slate-900'
                }`}
              >
                <span className="truncate">{label}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

// Helper for finding parent report of a pipeline
export function findParentReport(
  reports: ReportSpecItem[],
  pipelineId: string,
): ReportSpecItem | null {
  for (const r of reports) {
    if ((r.panels || []).some((p) => p.pipeline_id === pipelineId)) {
      return r;
    }
  }
  return null;
}

export { type ReportSpecItem };
