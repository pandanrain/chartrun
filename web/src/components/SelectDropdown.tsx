import { ReactNode, useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronDown, Search, X } from 'lucide-react';

export interface SelectOption {
  value: string;
  label: string;
  sublabel?: string;
  group?: string;
  badge?: {
    text: string;
    tone?: 'amber' | 'emerald' | 'slate';
  };
}

interface SelectDropdownProps {
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  placeholder?: string;
  disabled?: boolean;
  icon?: ReactNode;
  size?: 'sm' | 'md';
  searchable?: boolean;
  searchPlaceholder?: string;
  className?: string;
  menuClassName?: string;
  align?: 'left' | 'right';
  'aria-label'?: string;
}

export function SelectDropdown({
  value,
  options,
  onChange,
  placeholder = '',
  disabled = false,
  icon,
  size = 'md',
  searchable = false,
  searchPlaceholder = 'Search...',
  className = '',
  menuClassName = '',
  align = 'left',
  'aria-label': ariaLabel,
}: SelectDropdownProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const rootRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) {
      setQuery('');
      return;
    }
    if (searchable || options.length >= 8) {
      window.setTimeout(() => inputRef.current?.focus(), 0);
    }
    const onMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open, searchable, options.length]);

  const showSearch = searchable || options.length >= 8;
  const filteredOptions = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter(
      (o) =>
        o.label.toLowerCase().includes(q) ||
        (o.sublabel || '').toLowerCase().includes(q) ||
        o.value.toLowerCase().includes(q),
    );
  }, [options, query]);

  // Preserve option order while rendering compact group headers whenever `group` changes.
  const groupedSections = useMemo(() => {
    const sections: { group: string; items: SelectOption[] }[] = [];
    for (const opt of filteredOptions) {
      const grp = opt.group || '';
      const last = sections[sections.length - 1];
      if (!last || last.group !== grp) {
        sections.push({ group: grp, items: [opt] });
      } else {
        last.items.push(opt);
      }
    }
    return sections;
  }, [filteredOptions]);

  const selected = options.find((o) => o.value === value);
  const displayLabel = selected ? selected.label : placeholder || value;

  const heightCls = size === 'sm' ? 'h-8 px-2.5 text-xs' : 'h-9 px-3 text-[13px]';

  const badgeToneClass = (tone?: 'amber' | 'emerald' | 'slate') => {
    if (tone === 'amber') return 'bg-amber-50 text-amber-800 ring-1 ring-amber-200/80';
    if (tone === 'emerald') return 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/80';
    return 'bg-slate-100 text-slate-600';
  };

  return (
    <div ref={rootRef} className={`relative inline-block ${className}`}>
      <button
        type="button"
        disabled={disabled}
        onClick={() => !disabled && setOpen((v) => !v)}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        className={`inline-flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border bg-white font-medium text-slate-800 shadow-[0_1px_2px_rgba(15,23,42,0.03)] transition-all disabled:cursor-not-allowed disabled:bg-slate-50 disabled:text-slate-400 ${heightCls} ${
          open
            ? 'border-slate-400 ring-3 ring-slate-900/5'
            : 'border-slate-200 hover:border-slate-300'
        }`}
      >
        <span className="inline-flex min-w-0 items-center gap-1.5">
          {icon && <span className="shrink-0 text-slate-500">{icon}</span>}
          <span className={`truncate ${selected ? 'text-slate-800' : 'text-slate-500'}`}>
            {displayLabel}
          </span>
        </span>
        <ChevronDown
          className={`h-3.5 w-3.5 shrink-0 text-slate-400 transition-transform duration-150 ${
            open ? 'rotate-180 text-slate-600' : ''
          }`}
        />
      </button>

      {open && options.length > 0 && (
        <div
          role="listbox"
          className={`absolute top-full z-40 mt-1.5 min-w-full overflow-hidden rounded-xl border border-slate-200/90 bg-white shadow-xl shadow-slate-900/10 ${
            align === 'right' ? 'right-0' : 'left-0'
          } ${menuClassName}`}
        >
          {showSearch && (
            <div className="border-b border-slate-100 p-1.5">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  ref={inputRef}
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={searchPlaceholder}
                  className="h-8 w-full rounded-lg border border-slate-200/90 bg-slate-50/70 pl-8 pr-7 text-xs text-slate-800 placeholder:text-slate-500 focus:border-slate-400 focus:bg-white focus:outline-none"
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
            </div>
          )}

          <div className="max-h-72 overflow-y-auto p-1">
            {filteredOptions.length === 0 ? (
              <div className="px-3 py-4 text-center text-xs text-slate-500">No matches</div>
            ) : (
              groupedSections.map((sec, sIdx) => (
                <div key={`${sec.group}-${sIdx}`} className={sIdx > 0 ? 'mt-1 border-t border-slate-100 pt-1' : ''}>
                  {sec.group && (
                    <div className="px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                      {sec.group}
                    </div>
                  )}
                  {sec.items.map((opt) => {
                    const isSelected = opt.value === value;
                    return (
                      <button
                        key={opt.value}
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        onClick={() => {
                          onChange(opt.value);
                          setOpen(false);
                        }}
                        className={`flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-left text-[13px] transition-colors ${
                          isSelected
                            ? 'bg-slate-900/[0.06] font-semibold text-slate-950'
                            : 'font-normal text-slate-700 hover:bg-slate-50 hover:text-slate-950'
                        }`}
                      >
                        <span className="min-w-0 flex-1">
                          <span className="block whitespace-nowrap">{opt.label}</span>
                          {opt.sublabel && (
                            <span className="mt-0.5 block font-mono text-[11px] text-slate-500">
                              {opt.sublabel}
                            </span>
                          )}
                        </span>
                        <span className="inline-flex shrink-0 items-center gap-1.5">
                          {opt.badge && (
                            <span
                              className={`rounded-full px-1.5 py-0.5 text-[11px] font-medium ${badgeToneClass(
                                opt.badge.tone,
                              )}`}
                            >
                              {opt.badge.text}
                            </span>
                          )}
                          <Check
                            className={`h-3.5 w-3.5 shrink-0 ${
                              isSelected ? 'text-slate-900 opacity-100' : 'opacity-0'
                            }`}
                          />
                        </span>
                      </button>
                    );
                  })}
                </div>
              ))
            )}
          </div>
        </div>
      )}
    </div>
  );
}
