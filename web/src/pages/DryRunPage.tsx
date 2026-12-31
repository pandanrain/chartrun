import { useEffect, useMemo, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  FlaskConical,
  Lock,
  Rocket,
  ShieldCheck,
  Sparkles,
  Table2,
  X,
} from 'lucide-react';
import {
  formatPipelineLabel,
  getActiveProject,
  PipelineAuditReport,
  PipelineSummary,
  PipelineVersion,
  PreviewPayload,
} from '../api';
import { ChartCanvas } from '../components/ChartCanvas';
import { CopyIdButton } from '../components/CopyIdButton';
import { DataTable } from '../components/DataTable';
import { PageHeader } from '../components/PageHeader';
import { PipelineMasterList } from '../components/PipelineMasterList';
import { useI18n } from '../i18n';
import type { AIBuilderPrefill } from './AIBuilderPage';

interface DryRunPageProps {
  activeProject: string;
  isPro: boolean;
  hideProUI?: boolean;
  pipelines: PipelineSummary[];
  initialPipelineId?: string;
  onGoToBuilder: (prefill?: Omit<AIBuilderPrefill, 'token'>) => void;
  onDeployed: (pipelineId: string) => Promise<void> | void;
  onNotify: (msg: string) => void;
}

interface CachedDryRunEntry {
  result: PreviewPayload | null;
  blockedAudit: PipelineAuditReport | null;
  runError: string | null;
  cachedAt: string;
}

const DRY_RUN_CACHE_STORAGE_KEY = 'chartrun_dryrun_cache_v1';
const DRY_RUN_CACHE_MAX_ENTRIES = 30;
const memoryDryRunCache = new Map<string, CachedDryRunEntry>();
let cacheHydrated = false;

function hydrateDryRunCache() {
  if (cacheHydrated || typeof window === 'undefined') return;
  cacheHydrated = true;
  try {
    const raw = window.sessionStorage.getItem(DRY_RUN_CACHE_STORAGE_KEY);
    if (!raw) return;
    const parsed = JSON.parse(raw) as Record<string, CachedDryRunEntry>;
    for (const [k, v] of Object.entries(parsed || {})) {
      if (v && typeof v === 'object') {
        memoryDryRunCache.set(k, v);
      }
    }
  } catch {
    // Ignore storage read/parse errors.
  }
}

function persistDryRunCache() {
  if (typeof window === 'undefined') return;
  try {
    while (memoryDryRunCache.size > DRY_RUN_CACHE_MAX_ENTRIES) {
      const oldestKey = memoryDryRunCache.keys().next().value;
      if (!oldestKey) break;
      memoryDryRunCache.delete(oldestKey);
    }
    const obj: Record<string, CachedDryRunEntry> = {};
    memoryDryRunCache.forEach((v, k) => {
      obj[k] = v;
    });
    window.sessionStorage.setItem(DRY_RUN_CACHE_STORAGE_KEY, JSON.stringify(obj));
  } catch {
    // Ignore storage quota errors; in-memory cache still works across route switches.
  }
}

function buildDryRunCacheKey(project: string, pipelineId: string, checksum?: string): string {
  return `${project}::${pipelineId}::${checksum || 'none'}`;
}

function readDryRunCache(key: string): CachedDryRunEntry | null {
  hydrateDryRunCache();
  return memoryDryRunCache.get(key) || null;
}

function writeDryRunCache(key: string, entry: CachedDryRunEntry) {
  hydrateDryRunCache();
  memoryDryRunCache.delete(key);
  memoryDryRunCache.set(key, entry);
  persistDryRunCache();
}

function deleteDryRunCache(key: string) {
  hydrateDryRunCache();
  if (memoryDryRunCache.delete(key)) {
    persistDryRunCache();
  }
}

function formatTimeHHMMSS(d = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

// Role scope: Developer (`pipeline:dry_run`, `pipeline:deploy`) —
// verify workspace draft pipelines in sandbox mode, then submit as Draft (Pro) or publish Active to Releases.
export function DryRunPage({
  activeProject,
  isPro,
  hideProUI = false,
  pipelines,
  initialPipelineId,
  onGoToBuilder,
  onDeployed,
  onNotify,
}: DryRunPageProps) {
  const { locale, t } = useI18n();
  const [selectedId, setSelectedId] = useState<string>(initialPipelineId || '');
  const [dryRunResult, setDryRunResult] = useState<PreviewPayload | null>(null);
  const [blockedAudit, setBlockedAudit] = useState<PipelineAuditReport | null>(null);
  const [runError, setRunError] = useState<string | null>(null);
  const [cachedAt, setCachedAt] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<'audit' | 'error' | null>(null);
  const [busy, setBusy] = useState(false);
  const [deploying, setDeploying] = useState(false);
  const [warnConfirmModal, setWarnConfirmModal] = useState<{ asDraft: boolean } | null>(null);

  const pendingPipelines = useMemo(
    () => pipelines.filter((p) => p.has_unreleased_changes !== false),
    [pipelines],
  );

  useEffect(() => {
    if (initialPipelineId && pendingPipelines.some((p) => p.id === initialPipelineId)) {
      setSelectedId(initialPipelineId);
    }
  }, [initialPipelineId, pendingPipelines]);

  useEffect(() => {
    if (pendingPipelines.length > 0 && (!selectedId || !pendingPipelines.some((p) => p.id === selectedId))) {
      setSelectedId(pendingPipelines[0].id);
    } else if (pendingPipelines.length === 0) {
      setSelectedId('');
    }
  }, [pendingPipelines, selectedId]);

  const currentPipeline = pendingPipelines.find((p) => p.id === selectedId);
  const currentCacheKey = selectedId
    ? buildDryRunCacheKey(activeProject, selectedId, currentPipeline?.workspace_checksum)
    : '';

  useEffect(() => {
    setCopiedKey(null);
    setWarnConfirmModal(null);
    if (!currentCacheKey) {
      setDryRunResult(null);
      setBlockedAudit(null);
      setRunError(null);
      setCachedAt(null);
      return;
    }
    const cached = readDryRunCache(currentCacheKey);
    if (cached) {
      setDryRunResult(cached.result);
      setBlockedAudit(cached.blockedAudit);
      setRunError(cached.runError);
      setCachedAt(cached.cachedAt);
    } else {
      setDryRunResult(null);
      setBlockedAudit(null);
      setRunError(null);
      setCachedAt(null);
    }
  }, [currentCacheKey]);
  const currentLabel = currentPipeline ? formatPipelineLabel(currentPipeline, locale, activeProject) : selectedId;
  const hasUnreleasedChanges = currentPipeline ? currentPipeline.has_unreleased_changes !== false : false;
  const deployedVer = currentPipeline?.active_version || currentPipeline?.latest_version || 0;
  const canDeploy = Boolean(selectedId) && hasUnreleasedChanges;

  const copyTextToClipboard = async (text: string, key: 'audit' | 'error') => {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
      }
      setCopiedKey(key);
      onNotify(
        key === 'audit'
          ? locale === 'zh-CN'
            ? '已复制审计详情到剪贴板'
            : 'Audit details copied to clipboard'
          : locale === 'zh-CN'
            ? '已复制报错详情到剪贴板'
            : 'Error details copied to clipboard',
      );
      window.setTimeout(() => setCopiedKey((prev) => (prev === key ? null : prev)), 2000);
    } catch {
      onNotify(locale === 'zh-CN' ? '复制失败，请手动选中复制' : 'Copy failed, please select text manually');
    }
  };

  const handleDryRun = async () => {
    if (!selectedId) return;
    const keyForRun = currentCacheKey;
    setBusy(true);
    setBlockedAudit(null);
    setRunError(null);
    setCopiedKey(null);
    try {
      const resp = await fetch(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/dry-run`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          'X-Chartrun-Project': getActiveProject(),
        },
        body: JSON.stringify({}),
      });
      const payload = await resp.json().catch(() => ({ error: resp.statusText }));
      const nowStamp = formatTimeHHMMSS();
      if (!resp.ok) {
        const errMsg = String(payload?.error || `HTTP ${resp.status}`);
        const nextAudit = payload?.audit ? (payload.audit as PipelineAuditReport) : null;
        const nextError = !nextAudit || !nextAudit.blocked ? errMsg : null;
        setDryRunResult(null);
        setBlockedAudit(nextAudit);
        setRunError(nextError);
        setCachedAt(nowStamp);
        if (keyForRun) {
          writeDryRunCache(keyForRun, {
            result: null,
            blockedAudit: nextAudit,
            runError: nextError,
            cachedAt: nowStamp,
          });
        }
        onNotify(
          payload?.audit?.blocked
            ? locale === 'zh-CN'
              ? `试跑被安全与性能审计拦截（${payload.audit.block_count || 1} 项阻断），详见下方报告`
              : `Dry-run blocked by audit (${payload.audit.block_count || 1} blocking), see details below`
            : locale === 'zh-CN'
              ? '试跑执行失败，详见下方报错信息'
              : 'Dry-run failed, see error details below',
        );
        return;
      }
      const res = payload as PreviewPayload;
      setDryRunResult(res);
      setCachedAt(nowStamp);
      if (keyForRun) {
        writeDryRunCache(keyForRun, {
          result: res,
          blockedAudit: null,
          runError: null,
          cachedAt: nowStamp,
        });
      }
      const warns = (res.result.assertions || []).filter((a) => !a.passed).length;
      onNotify(
        warns === 0
          ? t('dryrun.notifyPassed', { id: currentLabel || selectedId, count: res.result.row_count })
          : t('dryrun.notifyIssues', { id: currentLabel || selectedId, warns }),
      );
    } catch (e) {
      const msg = (e as Error).message;
      const nowStamp = formatTimeHHMMSS();
      setDryRunResult(null);
      setRunError(msg);
      setCachedAt(nowStamp);
      if (keyForRun) {
        writeDryRunCache(keyForRun, {
          result: null,
          blockedAudit: null,
          runError: msg,
          cachedAt: nowStamp,
        });
      }
      onNotify(locale === 'zh-CN' ? '试跑请求失败，详见下方报错信息' : 'Dry-run request failed, see details below');
    } finally {
      setBusy(false);
    }
  };

  const formatAuditPlainText = (audit: PipelineAuditReport): string => {
    const lines: string[] = [];
    const statusTitle =
      locale === 'zh-CN'
        ? audit.blocked
          ? `安全与性能审计拦截（${audit.block_count} 项阻断${audit.warn_count > 0 ? `，${audit.warn_count} 项提醒` : ''}）`
          : audit.warn_count > 0
            ? `安全与性能审计通过（${audit.warn_count} 项提醒）`
            : '安全与性能审计通过'
        : audit.blocked
          ? `Security & Performance Audit Blocked (${audit.block_count} blocking${audit.warn_count > 0 ? `, ${audit.warn_count} warning(s)` : ''})`
          : audit.warn_count > 0
            ? `Security & Performance Audit Passed (${audit.warn_count} warning(s))`
            : 'Security & Performance Audit Passed';
    lines.push(statusTitle);
    lines.push(`Pipeline: ${currentLabel || selectedId} (${selectedId})`);
    if (audit.explain_plans && audit.explain_plans.length > 0) {
      lines.push('');
      lines.push('EXPLAIN Plans:');
      for (const p of audit.explain_plans) {
        const scans = p.full_table_scans?.length ? ` | full_table_scans: ${p.full_table_scans.join(', ')}` : '';
        const err = p.error ? ` | error: ${p.error}` : '';
        lines.push(
          `- ${p.extract} [${p.dialect || 'sql'}]: max_estimated_rows=${(p.max_estimated_rows || 0).toLocaleString()}${scans}${err}`,
        );
      }
    }
    if (audit.findings && audit.findings.length > 0) {
      lines.push('');
      lines.push('Findings:');
      for (const f of audit.findings) {
        const loc = [f.extract, f.table].filter(Boolean).join(' / ');
        lines.push(`[${f.severity.toUpperCase()}] [${f.category}] ${f.rule}${loc ? ` (${loc})` : ''}`);
        lines.push(`  Message: ${f.message}`);
        if (f.hint) {
          lines.push(`  Hint: ${f.hint}`);
        }
      }
    }
    return lines.join('\n');
  };

  const renderAuditCard = (audit: PipelineAuditReport) => {
    const explainPlans = audit.explain_plans || [];
    const findings = audit.findings || [];
    return (
      <div
        className={`rounded-xl border p-4 text-xs ${
          audit.blocked
            ? 'border-rose-200 bg-rose-50/70 text-rose-900'
            : audit.warn_count > 0
              ? 'border-amber-200 bg-amber-50/60 text-amber-900'
              : 'border-emerald-200/80 bg-emerald-50/50 text-emerald-900'
        }`}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 font-semibold">
            {audit.blocked ? (
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-600" />
            ) : audit.warn_count > 0 ? (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
            ) : (
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
            )}
            <span>
              {locale === 'zh-CN'
                ? audit.blocked
                  ? `安全与性能审计拦截（${audit.block_count} 项阻断${audit.warn_count > 0 ? `，${audit.warn_count} 项提醒` : ''}）`
                  : audit.warn_count > 0
                    ? `安全与性能审计通过（${audit.warn_count} 项提醒）`
                    : '安全与性能审计通过'
                : audit.blocked
                  ? `Security & Performance Audit Blocked (${audit.block_count} blocking${audit.warn_count > 0 ? `, ${audit.warn_count} warning(s)` : ''})`
                  : audit.warn_count > 0
                    ? `Security & Performance Audit Passed (${audit.warn_count} warning(s))`
                    : 'Security & Performance Audit Passed'}
            </span>
          </div>
          <div className="flex items-center gap-2">
            {explainPlans.length > 0 && (
              <span className="font-mono text-[11px] opacity-80">
                EXPLAIN max rows:{' '}
                {Math.max(...explainPlans.map((p) => p.max_estimated_rows || 0)).toLocaleString()}
              </span>
            )}
            {(audit.blocked || audit.warn_count > 0) && selectedId && (
              <button
                type="button"
                onClick={() => onGoToBuilder(buildFixPrefill({ audit }))}
                className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-indigo-200/90 bg-white/95 px-2.5 py-1 text-[11px] font-semibold text-indigo-700 transition-colors hover:border-indigo-300 hover:bg-indigo-50"
                title={
                  locale === 'zh-CN'
                    ? '携带此告警上下文跳转到报表编排自动修复'
                    : 'Open Report Builder with this audit context to fix'
                }
              >
                <Sparkles className="h-3 w-3" />
                <span>{locale === 'zh-CN' ? '去编排修复' : 'Fix in Builder'}</span>
              </button>
            )}
            <button
              type="button"
              onClick={() => copyTextToClipboard(formatAuditPlainText(audit), 'audit')}
              className={`inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-md border transition-colors ${
                copiedKey === 'audit'
                  ? 'border-emerald-200 bg-emerald-50 text-emerald-600'
                  : 'border-slate-200/90 bg-white/90 text-slate-600 hover:border-slate-300 hover:bg-white hover:text-slate-950'
              }`}
              title={
                copiedKey === 'audit'
                  ? locale === 'zh-CN'
                    ? '已复制'
                    : 'Copied'
                  : locale === 'zh-CN'
                    ? '复制完整审计详情'
                    : 'Copy full audit report'
              }
              aria-label={locale === 'zh-CN' ? '复制完整审计详情' : 'Copy full audit report'}
            >
              {copiedKey === 'audit' ? (
                <Check className="h-3.5 w-3.5 text-emerald-600" />
              ) : (
                <Copy className="h-3.5 w-3.5" />
              )}
            </button>
          </div>
        </div>

        {explainPlans.length > 0 && (
          <div className="mt-2.5 flex flex-wrap gap-1.5 select-text">
            {explainPlans.map((p, idx) => (
              <div
                key={`${p.extract}-${idx}`}
                className="rounded-lg border border-black/5 bg-white/85 px-2.5 py-1.5 font-mono text-[11px] leading-relaxed text-slate-700 whitespace-pre-wrap break-words"
              >
                <span className="font-semibold text-slate-900">{p.extract}</span>
                {p.dialect && <span className="ml-1 text-slate-500">[{p.dialect}]</span>}
                <span className="ml-2 text-slate-600">
                  rows: {(p.max_estimated_rows || 0).toLocaleString()}
                </span>
                {p.full_table_scans && p.full_table_scans.length > 0 && (
                  <span className="ml-2 text-amber-700">
                    full_scan: {p.full_table_scans.join(', ')}
                  </span>
                )}
                {p.error && (
                  <span className="ml-2 text-rose-600">
                    error: {p.error}
                  </span>
                )}
              </div>
            ))}
          </div>
        )}

        {findings.length > 0 && (
          <ul className="mt-2.5 space-y-2 select-text">
            {findings.map((f, idx) => (
              <li
                key={`${f.rule}-${idx}`}
                className="rounded-lg border border-black/5 bg-white/90 px-3 py-2.5 text-[12px] leading-relaxed text-slate-700"
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold uppercase ${
                      f.severity === 'block'
                        ? 'bg-rose-100 text-rose-700'
                        : f.severity === 'warn'
                          ? 'bg-amber-100 text-amber-800'
                          : 'bg-slate-100 text-slate-600'
                    }`}
                  >
                    {f.severity}
                  </span>
                  <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                    {f.category}
                  </span>
                  <code className="font-mono text-[11px] font-medium text-slate-700 break-all">{f.rule}</code>
                  {f.extract && <span className="font-mono text-[11px] text-slate-500">· {f.extract}</span>}
                  {f.table && <span className="font-mono text-[11px] text-slate-500">({f.table})</span>}
                </div>
                <p className="mt-1.5 whitespace-pre-wrap break-words text-slate-900">{f.message}</p>
                {f.hint && (
                  <p className="mt-1 whitespace-pre-wrap break-words text-slate-600">
                    <span className="font-medium text-slate-500">{locale === 'zh-CN' ? '建议：' : 'Hint: '}</span>
                    {f.hint}
                  </p>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    );
  };

  const renderRunErrorCard = (message: string) => (
    <div className="rounded-xl border border-rose-200 bg-rose-50/70 p-4 text-xs text-rose-900">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 font-semibold">
          <AlertCircle className="h-4 w-4 shrink-0 text-rose-600" />
          <span>{locale === 'zh-CN' ? '试跑执行失败' : 'Dry-Run Execution Failed'}</span>
        </div>
        <div className="flex items-center gap-2">
          {selectedId && (
            <button
              type="button"
              onClick={() => onGoToBuilder(buildFixPrefill({ error: message }))}
              className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-indigo-200/90 bg-white/95 px-2.5 py-1 text-[11px] font-semibold text-indigo-700 transition-colors hover:border-indigo-300 hover:bg-indigo-50"
            >
              <Sparkles className="h-3 w-3" />
              <span>{locale === 'zh-CN' ? '去编排修复' : 'Fix in Builder'}</span>
            </button>
          )}
          <button
            type="button"
            onClick={() =>
              copyTextToClipboard(
                `Pipeline: ${currentLabel || selectedId} (${selectedId})\nError:\n${message}`,
                'error',
              )
            }
            className={`inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-md border transition-colors ${
              copiedKey === 'error'
                ? 'border-emerald-200 bg-emerald-50 text-emerald-600'
                : 'border-slate-200/90 bg-white/90 text-slate-600 hover:border-slate-300 hover:bg-white hover:text-slate-950'
            }`}
            title={
              copiedKey === 'error'
                ? locale === 'zh-CN'
                  ? '已复制'
                  : 'Copied'
                : locale === 'zh-CN'
                  ? '复制完整报错信息'
                  : 'Copy full error message'
            }
            aria-label={locale === 'zh-CN' ? '复制完整报错信息' : 'Copy full error message'}
          >
            {copiedKey === 'error' ? (
              <Check className="h-3.5 w-3.5 text-emerald-600" />
            ) : (
              <Copy className="h-3.5 w-3.5" />
            )}
          </button>
        </div>
      </div>
      <pre className="mt-2.5 overflow-x-auto whitespace-pre-wrap break-words rounded-lg border border-black/5 bg-white/90 p-3 font-mono text-[12px] leading-relaxed text-rose-900 select-text">
        {message}
      </pre>
    </div>
  );

  const handleDeployWorkspace = async (asDraft: boolean) => {
    if (!selectedId || !hasUnreleasedChanges) return;
    if (asDraft && !isPro) return;
    setDeploying(true);
    setBlockedAudit(null);
    setRunError(null);
    try {
      const resp = await fetch(`/api/v1/pipelines/${encodeURIComponent(selectedId)}/deploy-workspace`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          'X-Chartrun-Project': getActiveProject(),
        },
        body: JSON.stringify({ draft: asDraft, created_by: 'web-dryrun' }),
      });
      const payload = await resp.json().catch(() => ({ error: resp.statusText }));
      if (!resp.ok) {
        const errMsg = String(payload?.error || `HTTP ${resp.status}`);
        if (payload?.audit) {
          setDryRunResult(null);
          setBlockedAudit(payload.audit as PipelineAuditReport);
        } else {
          setDryRunResult(null);
          setRunError(errMsg);
        }
        onNotify(
          payload?.audit?.blocked
            ? locale === 'zh-CN'
              ? `发布被安全与性能审计拦截（${payload.audit.block_count || 1} 项阻断），详见下方报告`
              : `Deploy blocked by audit (${payload.audit.block_count || 1} blocking), see details below`
            : errMsg,
        );
        return;
      }
      const pv = payload as PipelineVersion;
      if (currentCacheKey) {
        deleteDryRunCache(currentCacheKey);
      }
      onNotify(
        asDraft
          ? t('dryrun.notifyDraft', { version: pv.version, id: currentLabel || selectedId })
          : t('dryrun.notifyActive', { version: pv.version, id: currentLabel || selectedId }),
      );
      await onDeployed(selectedId);
    } catch (e) {
      const msg = (e as Error).message;
      setRunError(msg);
      onNotify(msg);
    } finally {
      setDeploying(false);
    }
  };

  const assertions = dryRunResult?.result.assertions || [];
  const failedAssertions = assertions.filter((a) => !a.passed);
  const failedCount = failedAssertions.length;
  const previewRows = (dryRunResult?.result.preview_rows || []).slice(0, 10);
  const columns = dryRunResult?.result.columns || [];
  const currentAudit = blockedAudit || dryRunResult?.audit || null;
  const warnFindings = (currentAudit?.findings || []).filter((f) => f.severity === 'warn');
  const warnCount = currentAudit?.warn_count || warnFindings.length;
  const hasBlockingIssue = Boolean(currentAudit?.blocked || runError || failedCount > 0);
  const canDeployNow = canDeploy && !hasBlockingIssue;

  const buildFixPrefill = (opts?: {
    audit?: PipelineAuditReport | null;
    error?: string | null;
  }): Omit<AIBuilderPrefill, 'token'> => {
    const auditTarget = opts?.audit ?? currentAudit;
    const errorTarget = opts?.error ?? runError;
    const notesParts: string[] = [];

    if (errorTarget) {
      notesParts.push(
        locale === 'zh-CN' ? `试跑报错：\n${errorTarget}` : `Dry-run error:\n${errorTarget}`,
      );
    }
    if (failedAssertions.length > 0) {
      const aLines = failedAssertions.map(
        (a) => `- ${a.name} (${a.type})${a.message ? `: ${a.message}` : ''}`,
      );
      notesParts.push(
        locale === 'zh-CN'
          ? `未通过的断言：\n${aLines.join('\n')}`
          : `Failed assertions:\n${aLines.join('\n')}`,
      );
    }
    if (auditTarget && (auditTarget.blocked || auditTarget.warn_count > 0 || (auditTarget.findings?.length || 0) > 0)) {
      notesParts.push(formatAuditPlainText(auditTarget));
    }

    const goalText =
      locale === 'zh-CN'
        ? errorTarget
          ? '修复沙箱试跑执行报错，确保 SQL 与 chart.json 正常通过试跑且 0 告警'
          : auditTarget?.blocked
            ? '修复沙箱试跑中的阻断级安全/性能审计问题，确保审计通过且 0 告警'
            : failedAssertions.length > 0
              ? '修复沙箱试跑中未通过的断言与告警，确保全部断言通过且 0 告警'
              : '优化沙箱试跑中的性能/规范告警（如 EXPLAIN 扫描或临时表/排序），实现 0 告警交付'
        : errorTarget
          ? 'Fix the dry-run execution error so SQL and chart.json pass with zero warnings'
          : auditTarget?.blocked
            ? 'Fix blocking security/performance audit issues so dry-run passes cleanly'
            : failedAssertions.length > 0
              ? 'Fix failed assertions and audit warnings so all checks pass'
              : 'Optimize the dry-run performance/style warnings so ready_for_handoff=true';

    return {
      mode: 'modify',
      targetPipelineId: selectedId,
      templateTitle: currentLabel || selectedId,
      goal: goalText,
      notes: notesParts.join('\n\n'),
    };
  };

  const requestDeploy = (asDraft: boolean) => {
    if (!canDeployNow || busy || deploying) return;
    if (warnCount > 0) {
      setWarnConfirmModal({ asDraft });
      return;
    }
    void handleDeployWorkspace(asDraft);
  };

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('dryrun.title')}
        scope={{ kind: 'project', name: activeProject }}
        actions={
          <button
            type="button"
            onClick={() => onGoToBuilder()}
            className="inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-indigo-200/80 bg-white px-3 text-[13px] font-medium text-indigo-700 transition-colors hover:border-indigo-300 hover:bg-indigo-50/60"
          >
            <Sparkles className="h-3.5 w-3.5" />
            {t('nav.builder')}
          </button>
        }
      />

      <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
        {pendingPipelines.length > 0 && (
          <PipelineMasterList
            pipelines={pendingPipelines}
            selectedId={selectedId}
            onSelect={setSelectedId}
            activeProject={activeProject}
            hideFilterTabs
            listHeading={locale === 'zh-CN' ? '待试跑 / 有变更' : 'Pending changes'}
          />
        )}

        <div className="min-w-0 flex-1 space-y-5">
          {/* Selected Pipeline Action Bar */}
          {currentPipeline && (
            <div className="cr-card flex flex-wrap items-center justify-between gap-3 px-4 py-3">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <h2 className="truncate text-[14px] font-semibold text-slate-900">{currentLabel}</h2>
                <span
                  className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                    !hasUnreleasedChanges
                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                      : 'bg-amber-50 text-amber-800 ring-1 ring-amber-200/70'
                  }`}
                >
                  {!hasUnreleasedChanges
                    ? t('dryrun.statusUpToDate', { version: deployedVer })
                    : deployedVer > 0
                      ? t('dryrun.statusModified', { version: deployedVer })
                      : t('dryrun.statusUnreleased')}
                </span>
                <CopyIdButton id={currentPipeline.id} onNotify={onNotify} />
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={handleDryRun}
                  disabled={busy || deploying || !selectedId}
                  className={dryRunResult && !hasBlockingIssue ? 'cr-btn-secondary' : 'cr-btn-primary'}
                >
                  <FlaskConical className="h-3.5 w-3.5" />
                  {busy
                    ? t('dryrun.runningBtn')
                    : dryRunResult || blockedAudit || runError
                      ? locale === 'zh-CN'
                        ? '重新试跑'
                        : 'Re-run'
                      : t('dryrun.runBtn')}
                </button>
                {(isPro || !hideProUI) && (
                  <button
                    type="button"
                    onClick={() => requestDeploy(true)}
                    disabled={!isPro || !canDeployNow || busy || deploying}
                    title={
                      !isPro
                        ? t('dryrun.draftTooltipPro')
                        : !hasUnreleasedChanges
                          ? t('dryrun.noChangesTooltip', { version: deployedVer })
                          : hasBlockingIssue
                            ? locale === 'zh-CN'
                              ? '存在阻断级问题或断言未通过，请先去编排修复后再提交'
                              : 'Resolve blocking issues or failed assertions before deploying'
                            : warnCount > 0
                              ? locale === 'zh-CN'
                                ? `存在 ${warnCount} 项性能/规范提醒，点击后需二次确认`
                                : `${warnCount} warning(s) found — confirmation required`
                              : t('dryrun.draftTooltipReady')
                    }
                    className={
                      isPro && canDeployNow
                        ? 'inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-amber-200 bg-amber-50/80 px-3 text-[13px] font-medium text-amber-800 transition-colors hover:bg-amber-100/80 disabled:pointer-events-none disabled:opacity-45'
                        : 'inline-flex h-9 cursor-not-allowed items-center justify-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 text-[13px] font-medium text-slate-400'
                    }
                  >
                    {!isPro && <Lock className="h-3.5 w-3.5 text-slate-400" />}
                    {t('dryrun.deployDraft')}
                    {!isPro && (
                      <span className="rounded bg-slate-200/80 px-1 py-0.5 text-[11px] font-semibold uppercase text-slate-500">
                        {t('common.pro')}
                      </span>
                    )}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => requestDeploy(false)}
                  disabled={!canDeployNow || busy || deploying}
                  title={
                    !hasUnreleasedChanges
                      ? t('dryrun.noChangesActiveTooltip', { version: deployedVer })
                      : hasBlockingIssue
                        ? locale === 'zh-CN'
                          ? '存在阻断级问题或断言未通过，请先去编排修复后再发布'
                          : 'Resolve blocking issues or failed assertions before deploying'
                        : warnCount > 0
                          ? locale === 'zh-CN'
                            ? `存在 ${warnCount} 项性能/规范提醒，点击后需二次确认`
                            : `${warnCount} warning(s) found — confirmation required`
                          : t('dryrun.activeTooltipReady')
                  }
                  className={
                    canDeployNow && dryRunResult && failedCount === 0
                      ? 'inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg cr-accent-bg px-3.5 text-[13px] font-medium shadow-xs transition-all cr-accent-bg-hover disabled:pointer-events-none disabled:opacity-45'
                      : 'cr-btn-secondary'
                  }
                >
                  <Rocket className="h-3.5 w-3.5" />
                  {deploying
                    ? t('dryrun.deploying')
                    : hasUnreleasedChanges
                      ? t('dryrun.deployActive')
                      : t('dryrun.syncedBtn', { version: deployedVer })}
                </button>
              </div>
            </div>
          )}

          {!dryRunResult ? (
            blockedAudit || runError ? (
              <section className="cr-card space-y-4 p-6">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <AlertCircle className="h-4 w-4 text-rose-600" />
                    <h2 className="text-[14px] font-semibold text-slate-900">
                      {t('dryrun.sandboxResult', { id: currentLabel })}
                    </h2>
                    <span className="rounded-full bg-rose-50 px-2.5 py-0.5 text-[11px] font-medium text-rose-700 ring-1 ring-rose-200/80">
                      {blockedAudit?.blocked
                        ? locale === 'zh-CN'
                          ? '审计拦截'
                          : 'Blocked by Audit'
                        : locale === 'zh-CN'
                          ? '执行失败'
                          : 'Failed'}
                    </span>
                  </div>
                </div>
                {blockedAudit && renderAuditCard(blockedAudit)}
                {runError && renderRunErrorCard(runError)}
              </section>
            ) : (
              <section className="cr-card border-dashed px-6 py-14 text-center">
                <div
                  className={`mx-auto mb-3 flex h-10 w-10 items-center justify-center rounded-xl ${
                    pipelines.length > 0 && pendingPipelines.length === 0
                      ? 'bg-emerald-50 text-emerald-600'
                      : 'bg-slate-100 text-slate-500'
                  }`}
                >
                  {pipelines.length > 0 && pendingPipelines.length === 0 ? (
                    <CheckCircle2 className="h-5 w-5" />
                  ) : (
                    <FlaskConical className="h-5 w-5" />
                  )}
                </div>
                <h2 className="text-[14px] font-semibold text-slate-900">
                  {pendingPipelines.length > 0
                    ? t('dryrun.emptyReadyTitle', { id: currentLabel, project: activeProject })
                    : pipelines.length > 0
                      ? locale === 'zh-CN'
                        ? `所有报表均已同步线上（共 ${pipelines.length} 个）`
                        : `All ${pipelines.length} pipelines are synced with production`
                      : t('dryrun.emptyNoneTitle', { project: activeProject })}
                </h2>
                <p className="mx-auto mt-1.5 max-w-md text-[13px] leading-relaxed text-slate-500">
                  {pendingPipelines.length > 0
                    ? t('dryrun.emptyReadyDesc')
                    : pipelines.length > 0
                      ? locale === 'zh-CN'
                        ? '当前没有未发布或有逻辑改动的草稿。修改工作区中的 SQL 或计算配置后，对应报表会自动出现在这里进行沙盒试跑与发布。'
                        : 'No unreleased drafts or logic changes. Edit any pipeline SQL or config in your workspace to verify and release it here.'
                      : t('dryrun.emptyNoneDesc')}
                </p>
                {pendingPipelines.length === 0 && (
                  <button
                    type="button"
                    onClick={() => onGoToBuilder()}
                    className="cr-btn-secondary mt-5"
                  >
                    <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
                    {locale === 'zh-CN' ? '前往报表编排新建或修改报表' : 'Open Report Builder'}
                  </button>
                )}
              </section>
            )
          ) : (
            <div className="space-y-6">
              {/* Summary, Compact Assertions & Interactive Chart */}
              <section className="cr-card p-6">
                <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <ShieldCheck
                      className={`h-4 w-4 ${failedCount === 0 ? 'text-emerald-600' : 'text-amber-600'}`}
                    />
                    <h2 className="text-[14px] font-semibold text-slate-900">
                      {t('dryrun.sandboxResult', { id: currentLabel })}
                    </h2>
                    <span className="rounded-full bg-slate-100 px-2.5 py-0.5 text-[11px] font-medium text-slate-600">
                      {t('dryrun.sandboxMeta', { count: dryRunResult.result.row_count })}
                    </span>
                    {cachedAt && (
                      <span className="rounded-full bg-slate-50 px-2 py-0.5 font-mono text-[11px] text-slate-500 ring-1 ring-slate-200/70">
                        {locale === 'zh-CN' ? `已缓存 · ${cachedAt}` : `Cached · ${cachedAt}`}
                      </span>
                    )}
                  </div>
                  {assertions.length > 0 && (
                    <span
                      className={`text-xs font-medium ${
                        failedCount === 0 ? 'text-emerald-700' : 'text-amber-700'
                      }`}
                    >
                      {t('dryrun.assertionsPassed', {
                        passed: assertions.length - failedCount,
                        total: assertions.length,
                      })}
                    </span>
                  )}
                </div>

                {assertions.length > 0 && (
                  <div className="mb-5 flex flex-wrap items-center gap-2">
                    {assertions.map((a) => (
                      <span
                        key={a.name}
                        title={a.message || `${a.name} (${a.type})`}
                        className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium ${
                          a.passed
                            ? 'border-emerald-200/80 bg-emerald-50/60 text-emerald-800'
                            : 'border-amber-200/80 bg-amber-50/70 text-amber-800'
                        }`}
                      >
                        {a.passed ? (
                          <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />
                        ) : (
                          <AlertTriangle className="h-3.5 w-3.5 text-amber-600" />
                        )}
                        <span className="font-mono text-[11px]">{a.name}</span>
                        {!a.passed && a.message && <span className="text-amber-700">· {a.message}</span>}
                      </span>
                    ))}
                  </div>
                )}

                {dryRunResult.audit && <div className="mb-5">{renderAuditCard(dryRunResult.audit)}</div>}

                <ChartCanvas
                  rows={dryRunResult.result.preview_rows || []}
                  columns={columns}
                  chart={dryRunResult.chart}
                  height={300}
                />
              </section>

              {/* Sample Rows Table */}
              {columns.length > 0 && previewRows.length > 0 && (
                <section className="cr-card p-6">
                  <div className="mb-3 flex items-center gap-2">
                    <Table2 className="h-4 w-4 text-slate-500" />
                    <h3 className="text-[14px] font-semibold text-slate-900">
                      {t('dryrun.sampleRows', {
                        shown: previewRows.length,
                        total: dryRunResult.result.row_count,
                      })}
                    </h3>
                  </div>
                  <DataTable
                    columns={columns}
                    rows={previewRows}
                    chart={dryRunResult.chart}
                    pipelineId={selectedId}
                    onChartUpdated={(nextChart) =>
                      setDryRunResult((prev) => {
                        if (!prev) return prev;
                        const updated = { ...prev, chart: nextChart };
                        if (currentCacheKey) {
                          writeDryRunCache(currentCacheKey, {
                            result: updated,
                            blockedAudit: null,
                            runError: null,
                            cachedAt: cachedAt || formatTimeHHMMSS(),
                          });
                        }
                        return updated;
                      })
                    }
                    onNotify={onNotify}
                  />
                </section>
              )}
            </div>
          )}
        </div>
      </div>

      {warnConfirmModal && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-[1px]"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget && !deploying) setWarnConfirmModal(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            className="w-full max-w-lg rounded-xl border border-slate-200 bg-white p-5 shadow-2xl"
          >
            <div className="mb-3 flex items-start justify-between gap-3">
              <div className="flex items-center gap-2">
                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-amber-50 text-amber-600 ring-1 ring-amber-200/80">
                  <AlertTriangle className="h-4 w-4" />
                </span>
                <div>
                  <h3 className="text-[15px] font-semibold text-slate-900">
                    {locale === 'zh-CN'
                      ? `存在 ${warnCount} 项性能/规范提醒，确认仍要发布？`
                      : `Publish with ${warnCount} warning(s)?`}
                  </h3>
                  <p className="mt-0.5 text-xs text-slate-500">
                    {locale === 'zh-CN'
                      ? '建议先带告警上下文回到「报表编排」让 Agent 优化至 0 告警再上线。'
                      : 'Consider fixing these warnings in Report Builder before publishing.'}
                  </p>
                </div>
              </div>
              <button
                type="button"
                disabled={deploying}
                onClick={() => setWarnConfirmModal(null)}
                aria-label={t('common.close')}
                className="cursor-pointer rounded-md p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 disabled:opacity-50"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {warnFindings.length > 0 && (
              <ul className="mb-4 max-h-56 space-y-2 overflow-y-auto rounded-xl border border-amber-200/70 bg-amber-50/40 p-3 text-xs">
                {warnFindings.map((f, idx) => (
                  <li key={`${f.rule}-${idx}`} className="rounded-lg border border-black/5 bg-white px-3 py-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="rounded bg-amber-100 px-1.5 py-0.5 font-mono text-[11px] font-semibold uppercase text-amber-800">
                        {f.severity}
                      </span>
                      <code className="font-mono text-[11px] font-medium text-slate-800">{f.rule}</code>
                      {f.table && <span className="font-mono text-[11px] text-slate-500">({f.table})</span>}
                    </div>
                    <p className="mt-1 text-[12px] leading-relaxed text-slate-700">{f.message}</p>
                    {f.hint && (
                      <p className="mt-0.5 text-[12px] leading-relaxed text-slate-500">
                        {locale === 'zh-CN' ? '建议：' : 'Hint: '}
                        {f.hint}
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            )}

            <div className="flex flex-wrap items-center justify-end gap-2">
              <button
                type="button"
                disabled={deploying}
                onClick={() => setWarnConfirmModal(null)}
                className="cr-btn-secondary !h-8 !text-xs"
              >
                {locale === 'zh-CN' ? '取消' : 'Cancel'}
              </button>
              <button
                type="button"
                disabled={deploying}
                onClick={() => {
                  const { asDraft } = warnConfirmModal;
                  setWarnConfirmModal(null);
                  void handleDeployWorkspace(asDraft);
                }}
                className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-amber-300 bg-amber-50 px-3 text-xs font-semibold text-amber-900 transition-colors hover:bg-amber-100 disabled:opacity-50"
              >
                <Rocket className="h-3.5 w-3.5" />
                {locale === 'zh-CN' ? '仍要发布' : 'Publish Anyway'}
              </button>
              <button
                type="button"
                onClick={() => {
                  setWarnConfirmModal(null);
                  onGoToBuilder(buildFixPrefill());
                }}
                className="cr-btn-primary !h-8 !text-xs"
              >
                <Sparkles className="h-3.5 w-3.5" />
                {locale === 'zh-CN' ? '去编排修复' : 'Fix in Builder'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
