import { ReactNode } from 'react';
import { useI18n } from '../i18n';

export type PageScope =
  | { kind: 'project'; name: string }
  | { kind: 'global' }
  | { kind: 'none' };

interface PageHeaderProps {
  title: ReactNode;
  subtitle?: ReactNode;
  scope?: PageScope;
  /** Optional extra badges (e.g. PRO, multi-chart count, snapshot status) shown after title */
  badges?: ReactNode;
  /** Optional right-side controls / action buttons */
  actions?: ReactNode;
}

export function PageHeader({
  title,
  subtitle,
  scope = { kind: 'none' },
  badges,
  actions,
}: PageHeaderProps) {
  const { t } = useI18n();

  return (
    <div className={`flex flex-wrap justify-between gap-4 ${subtitle ? 'items-end' : 'items-center'}`}>
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          {typeof title === 'string' ? (
            <h1 className="text-[20px] font-semibold tracking-tight text-slate-900">{title}</h1>
          ) : (
            title
          )}
          {scope.kind === 'project' && scope.name && (
            <span className="inline-flex items-center gap-1.5 rounded-md border border-slate-200/90 bg-white px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600 shadow-2xs">
              <span
                className="h-1.5 w-1.5 shrink-0 rounded-full"
                style={{ backgroundColor: 'var(--cr-accent)' }}
              />
              {scope.name}
            </span>
          )}
          {scope.kind === 'global' && (
            <span className="rounded-md border border-slate-200/90 bg-white px-1.5 py-0.5 text-[11px] font-semibold uppercase tracking-wide text-slate-500 shadow-2xs">
              {t('common.global')}
            </span>
          )}
          {badges}
        </div>
        {subtitle && <p className="mt-0.5 text-[13px] text-slate-500">{subtitle}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}
