import { useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronsUpDown, Plus, Search } from 'lucide-react';
import { ProjectItem } from '../api';
import { useI18n } from '../i18n';
import { resolveProjectTheme } from '../theme';

interface ProjectSwitcherProps {
  projects: ProjectItem[];
  activeProjectId: string;
  onSelect: (projectId: string) => void;
  onManageProjects: () => void;
}

function projectInitial(p: ProjectItem): string {
  const label = (p.name || p.id || '?').trim();
  return label.charAt(0).toUpperCase();
}

function primaryName(p: ProjectItem): string {
  return (p.name || p.id).trim();
}

function secondarySlug(p: ProjectItem): string | null {
  const n = (p.name || '').trim().toLowerCase();
  const id = (p.id || '').trim().toLowerCase();
  if (!n || n === id) return null;
  return p.id;
}

export function ProjectSwitcher({
  projects,
  activeProjectId,
  onSelect,
  onManageProjects,
}: ProjectSwitcherProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [highlightIdx, setHighlightIdx] = useState(0);
  const containerRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  const current = useMemo(
    () => projects.find((p) => p.id === activeProjectId) || projects[0] || { id: activeProjectId, name: activeProjectId },
    [projects, activeProjectId],
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return projects;
    return projects.filter(
      (p) => p.id.toLowerCase().includes(q) || (p.name || '').toLowerCase().includes(q),
    );
  }, [projects, query]);

  const showSearch = projects.length > 5;

  useEffect(() => {
    if (!open) {
      setQuery('');
      return;
    }
    const activeIdx = filtered.findIndex((p) => p.id === activeProjectId);
    setHighlightIdx(activeIdx >= 0 ? activeIdx : 0);
    if (showSearch) {
      requestAnimationFrame(() => searchRef.current?.focus());
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onMouseDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setHighlightIdx((i) => (filtered.length ? (i + 1) % filtered.length : 0));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setHighlightIdx((i) => (filtered.length ? (i - 1 + filtered.length) % filtered.length : 0));
      } else if (e.key === 'Enter' && filtered[highlightIdx]) {
        e.preventDefault();
        const chosen = filtered[highlightIdx];
        setOpen(false);
        if (chosen.id !== activeProjectId) {
          onSelect(chosen.id);
        }
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, filtered, highlightIdx, activeProjectId, onSelect]);

  const currentSlug = secondarySlug(current);
  const currentTheme = resolveProjectTheme(current.id, current.color);

  return (
    <div ref={containerRef} className="relative mb-5">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="listbox"
        aria-expanded={open}
        className={`group flex w-full items-center gap-2.5 rounded-xl border px-2.5 py-2 text-left transition-all ${
          open
            ? 'border-slate-300 bg-slate-50 ring-2 ring-[var(--cr-accent-ring)]'
            : 'border-slate-200/90 bg-white shadow-[0_1px_2px_rgba(15,23,42,0.04)] hover:border-slate-300 hover:bg-slate-50/70'
        }`}
      >
        <span
          style={{ backgroundColor: currentTheme.accent }}
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-xs font-bold text-white shadow-xs transition-colors"
        >
          {projectInitial(current)}
        </span>

        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold leading-tight text-slate-900">
            {primaryName(current)}
          </div>
          <div className="truncate text-[11px] leading-tight text-slate-500">
            {currentSlug ? <span className="font-mono">{currentSlug}</span> : t('common.project')}
          </div>
        </div>

        <ChevronsUpDown className="h-4 w-4 shrink-0 text-slate-400 transition-colors group-hover:text-slate-600" />
      </button>

      {open && (
        <div
          role="listbox"
          aria-label={t('switcher.ariaLabel')}
          className="absolute left-0 right-0 top-full z-40 mt-1.5 overflow-hidden rounded-xl border border-slate-200 bg-white shadow-lg shadow-slate-900/10"
        >
          {showSearch && (
            <div className="border-b border-slate-100 p-2">
              <div className="flex items-center gap-2 rounded-lg bg-slate-50 px-2.5 py-1.5 text-xs text-slate-500 focus-within:bg-white focus-within:ring-1 focus-within:ring-slate-300">
                <Search className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                <input
                  ref={searchRef}
                  value={query}
                  onChange={(e) => {
                    setQuery(e.target.value);
                    setHighlightIdx(0);
                  }}
                  placeholder={t('switcher.searchPlaceholder')}
                  className="w-full bg-transparent text-xs text-slate-800 outline-none placeholder:text-slate-500"
                />
              </div>
            </div>
          )}

          <div className="p-1.5">
            <div className="px-2 pb-1 pt-0.5 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
              {t('switcher.header', { count: projects.length })}
            </div>

            <div className="max-h-56 space-y-0.5 overflow-y-auto">
              {filtered.length === 0 ? (
                <div className="px-2.5 py-3 text-center text-xs text-slate-500">{t('switcher.noMatch')}</div>
              ) : (
                filtered.map((p, idx) => {
                  const isActive = p.id === activeProjectId;
                  const isHighlighted = idx === highlightIdx;
                  const slug = secondarySlug(p);
                  const theme = resolveProjectTheme(p.id, p.color);
                  return (
                    <button
                      key={p.id}
                      type="button"
                      role="option"
                      aria-selected={isActive}
                      onMouseEnter={() => setHighlightIdx(idx)}
                      onClick={() => {
                        setOpen(false);
                        if (p.id !== activeProjectId) {
                          onSelect(p.id);
                        }
                      }}
                      className={`flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors ${
                        isActive
                          ? 'bg-slate-100/90 text-slate-900'
                          : isHighlighted
                            ? 'bg-slate-50 text-slate-900'
                            : 'text-slate-700 hover:bg-slate-50'
                      }`}
                    >
                      <span
                        style={{ backgroundColor: theme.accent }}
                        className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[11px] font-bold text-white"
                      >
                        {projectInitial(p)}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[13px] font-medium leading-tight">
                          {primaryName(p)}
                        </div>
                        {slug && (
                          <div className="truncate font-mono text-[11px] leading-tight text-slate-500">
                            {slug}
                          </div>
                        )}
                      </div>
                      {isActive && <Check className="cr-accent-text h-3.5 w-3.5 shrink-0" />}
                    </button>
                  );
                })
              )}
            </div>
          </div>

          <div className="border-t border-slate-100 bg-slate-50/50 p-1.5">
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                onManageProjects();
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-xs font-medium text-slate-600 transition-colors hover:bg-white hover:text-slate-900"
            >
              <span className="flex h-5 w-5 items-center justify-center rounded-md border border-dashed border-slate-300 text-slate-500">
                <Plus className="h-3 w-3" />
              </span>
              {t('switcher.manage')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
