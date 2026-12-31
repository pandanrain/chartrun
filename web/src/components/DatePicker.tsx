import { useEffect, useMemo, useRef, useState } from 'react';
import { Calendar, ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight, X } from 'lucide-react';
import { useI18n } from '../i18n';

interface DatePickerProps {
  value: string; // YYYY-MM-DD or ''
  onChange: (next: string) => void;
  placeholder?: string;
  ariaLabel?: string;
  minDate?: string;
  maxDate?: string;
  rangeStart?: string;
  rangeEnd?: string;
}

const WEEKDAYS_ZH = ['日', '一', '二', '三', '四', '五', '六'];
const WEEKDAYS_EN = ['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'];
const MONTHS_EN = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
];

function pad2(n: number): string {
  return n < 10 ? `0${n}` : String(n);
}

export function formatLocalDate(d: Date): string {
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

function parseYMD(str: string): Date | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(str)) return null;
  const [y, m, d] = str.split('-').map(Number);
  const dt = new Date(y, m - 1, d);
  if (dt.getFullYear() !== y || dt.getMonth() !== m - 1 || dt.getDate() !== d) return null;
  return dt;
}

export function DatePicker({
  value,
  onChange,
  placeholder,
  ariaLabel,
  minDate,
  maxDate,
  rangeStart,
  rangeEnd,
}: DatePickerProps) {
  const { locale, t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  const initialView = () => {
    const parsed = parseYMD(value);
    const base = parsed || new Date();
    return { year: base.getFullYear(), month: base.getMonth() };
  };

  const [view, setView] = useState<{ year: number; month: number }>(initialView);

  useEffect(() => {
    if (open) {
      const parsed = parseYMD(value);
      if (parsed) {
        setView({ year: parsed.getFullYear(), month: parsed.getMonth() });
      }
    }
  }, [open, value]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const todayStr = useMemo(() => formatLocalDate(new Date()), []);

  const cells = useMemo(() => {
    const first = new Date(view.year, view.month, 1);
    const startWeekday = first.getDay();
    const daysInMonth = new Date(view.year, view.month + 1, 0).getDate();
    const prevMonthDays = new Date(view.year, view.month, 0).getDate();

    const list: { dateStr: string; day: number; inMonth: boolean }[] = [];

    for (let i = startWeekday - 1; i >= 0; i--) {
      const dt = new Date(view.year, view.month - 1, prevMonthDays - i);
      list.push({ dateStr: formatLocalDate(dt), day: dt.getDate(), inMonth: false });
    }
    for (let d = 1; d <= daysInMonth; d++) {
      const dt = new Date(view.year, view.month, d);
      list.push({ dateStr: formatLocalDate(dt), day: d, inMonth: true });
    }
    while (list.length < 42) {
      const nextDay = list.length - (startWeekday + daysInMonth) + 1;
      const dt = new Date(view.year, view.month + 1, nextDay);
      list.push({ dateStr: formatLocalDate(dt), day: dt.getDate(), inMonth: false });
    }
    return list;
  }, [view.year, view.month]);

  const shiftMonth = (delta: number) => {
    setView((prev) => {
      const dt = new Date(prev.year, prev.month + delta, 1);
      return { year: dt.getFullYear(), month: dt.getMonth() };
    });
  };

  const shiftYear = (delta: number) => {
    setView((prev) => ({ year: prev.year + delta, month: prev.month }));
  };

  const weekdays = locale === 'zh-CN' ? WEEKDAYS_ZH : WEEKDAYS_EN;
  const headerLabel =
    locale === 'zh-CN'
      ? `${view.year} 年 ${view.month + 1} 月`
      : `${MONTHS_EN[view.month]} ${view.year}`;

  const isDisabled = (dateStr: string) => {
    if (minDate && dateStr < minDate) return true;
    if (maxDate && dateStr > maxDate) return true;
    return false;
  };

  const isInRange = (dateStr: string) => {
    if (!rangeStart || !rangeEnd) return false;
    return dateStr > rangeStart && dateStr < rangeEnd;
  };

  return (
    <div ref={rootRef} className="relative inline-block">
      <div
        className={`inline-flex h-8 w-[144px] items-center justify-between gap-1.5 rounded-lg border bg-white px-2.5 text-xs shadow-[0_1px_2px_rgba(15,23,42,0.02)] transition-all ${
          open
            ? 'border-slate-400 ring-3 ring-slate-900/5'
            : 'border-slate-200 hover:border-slate-300'
        }`}
      >
        <button
          type="button"
          aria-label={ariaLabel}
          onClick={() => setOpen((o) => !o)}
          className="flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 text-left focus:outline-none"
        >
          <Calendar className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          <span
            className={`truncate font-mono ${
              value ? 'text-slate-800' : 'font-sans text-slate-500'
            }`}
          >
            {value || placeholder || 'YYYY-MM-DD'}
          </span>
        </button>
        {value && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onChange('');
            }}
            aria-label={t('date.clear')}
            className="shrink-0 cursor-pointer rounded p-0.5 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
          >
            <X className="h-3 w-3" />
          </button>
        )}
      </div>

      {open && (
        <div className="absolute left-0 top-full z-40 mt-1.5 w-[272px] rounded-xl border border-slate-200/90 bg-white p-3 shadow-xl shadow-slate-900/10">
          {/* Header */}
          <div className="mb-2.5 flex items-center justify-between">
            <div className="inline-flex items-center gap-0.5">
              <button
                type="button"
                onClick={() => shiftYear(-1)}
                title={t('date.prevYear')}
                className="cursor-pointer rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
              >
                <ChevronsLeft className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                onClick={() => shiftMonth(-1)}
                title={t('date.prevMonth')}
                className="cursor-pointer rounded-md p-1 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900"
              >
                <ChevronLeft className="h-3.5 w-3.5" />
              </button>
            </div>

            <span className="text-[13px] font-semibold text-slate-800">{headerLabel}</span>

            <div className="inline-flex items-center gap-0.5">
              <button
                type="button"
                onClick={() => shiftMonth(1)}
                title={t('date.nextMonth')}
                className="cursor-pointer rounded-md p-1 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900"
              >
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                onClick={() => shiftYear(1)}
                title={t('date.nextYear')}
                className="cursor-pointer rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
              >
                <ChevronsRight className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          {/* Weekday Headers */}
          <div className="mb-1 grid grid-cols-7 text-center text-[11px] font-medium text-slate-500">
            {weekdays.map((w) => (
              <div key={w} className="py-1">
                {w}
              </div>
            ))}
          </div>

          {/* Days Grid */}
          <div className="grid grid-cols-7 gap-y-0.5 text-center text-xs">
            {cells.map((cell) => {
              const disabled = isDisabled(cell.dateStr);
              const selected = value === cell.dateStr;
              const isEdge = cell.dateStr === rangeStart || cell.dateStr === rangeEnd;
              const inRange = isInRange(cell.dateStr);
              const isToday = cell.dateStr === todayStr;

              return (
                <button
                  key={cell.dateStr}
                  type="button"
                  disabled={disabled}
                  onClick={() => {
                    onChange(cell.dateStr);
                    setOpen(false);
                  }}
                  className={`relative mx-auto flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg font-mono text-[12px] transition-colors ${
                    disabled
                      ? 'cursor-not-allowed text-slate-300'
                      : selected || isEdge
                        ? 'cr-accent-bg font-semibold shadow-2xs'
                        : inRange
                          ? 'rounded-none bg-slate-100 font-medium text-slate-800 hover:bg-slate-200/80'
                          : cell.inMonth
                            ? 'text-slate-700 hover:bg-slate-100'
                            : 'text-slate-300 hover:bg-slate-50 hover:text-slate-500'
                  }`}
                >
                  {cell.day}
                  {isToday && !selected && !isEdge && (
                    <span className="cr-accent-bg absolute bottom-1 h-1 w-1 rounded-full" />
                  )}
                </button>
              );
            })}
          </div>

          {/* Footer */}
          <div className="mt-2.5 flex items-center justify-between border-t border-slate-100 pt-2 text-xs">
            <button
              type="button"
              onClick={() => {
                onChange('');
                setOpen(false);
              }}
              className="cursor-pointer rounded-md px-2 py-1 font-medium text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-800"
            >
              {t('date.clear')}
            </button>
            <button
              type="button"
              disabled={isDisabled(todayStr)}
              onClick={() => {
                onChange(todayStr);
                setOpen(false);
              }}
              className="cursor-pointer rounded-md px-2 py-1 font-medium text-blue-600 transition-colors hover:bg-blue-50 disabled:cursor-not-allowed disabled:opacity-40"
            >
              {t('date.today')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
