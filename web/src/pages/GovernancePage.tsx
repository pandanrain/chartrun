import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Award,
  Bell,
  Check,
  CheckCircle2,
  History,
  Loader2,
  Lock,
  Mail,
  Pencil,
  Plus,
  Send,
  Sparkles,
  Terminal,
  Trash2,
  Users,
  X,
  Zap,
} from 'lucide-react';
import {
  api,
  BuilderEngineInfo,
  BuilderEnginesResponse,
  BuilderPolicyConfig,
  BYOKConfig,
  DEFAULT_CHARTS_SCOPE,
  DraftNotifyConfig,
  hasProFeature,
  LicenseStatus,
  MediaPushConfig,
  ProjectItem,
  ReportSpecItem,
  UserItem,
  UserRole,
} from '../api';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';
import { AuditLogsPage } from './AuditLogsPage';

export type GovernanceTab = 'rbac' | 'notify' | 'byok' | 'audit';

interface GovernancePageProps {
  activeProject: string;
  activeTab?: GovernanceTab;
  onTabChange?: (tab: GovernanceTab) => void;
  licenseStatus: LicenseStatus;
  projects: ProjectItem[];
  onGoToLicense: () => void;
  onNotify: (msg: string) => void;
}

function isValidHttpUrl(raw: string): boolean {
  const s = raw.trim().toLowerCase();
  return s.startsWith('http://') || s.startsWith('https://');
}

export function GovernancePage({
  activeProject,
  activeTab,
  onTabChange,
  licenseStatus,
  projects,
  onGoToLicense,
  onNotify,
}: GovernancePageProps) {
  const { locale } = useI18n();
  const isZh = locale === 'zh-CN';
  const [localTab, setLocalTab] = useState<GovernanceTab>(activeTab || 'rbac');
  const [pendingTab, setPendingTab] = useState<GovernanceTab | null>(null);
  const subTab = activeTab ?? localTab;
  const applySubTab = (next: GovernanceTab) => {
    setPendingTab(null);
    setLocalTab(next);
    onTabChange?.(next);
  };

  // BYOK & Local CLI Attribution state
  const [byokCfg, setByokCfg] = useState<BYOKConfig | null>(null);
  const [byokMode, setByokMode] = useState<'api' | 'cli'>('api');
  const [byokBaseUrl, setByokBaseUrl] = useState('');
  const [byokModel, setByokModel] = useState('');
  const [byokApiKey, setByokApiKey] = useState('');
  const [byokCliEngine, setByokCliEngine] = useState('');
  const [byokCliModel, setByokCliModel] = useState('');
  const [byokError, setByokError] = useState('');
  const [savingByok, setSavingByok] = useState(false);
  const [testingByok, setTestingByok] = useState(false);
  const [byokTestResult, setByokTestResult] = useState<{
    ok: boolean;
    latency_ms?: number;
    reply?: string;
    error?: string;
  } | null>(null);

  // Shared CLI Policy & Detected Engines state
  const [cliEngines, setCliEngines] = useState<BuilderEngineInfo[]>([]);
  const [localAgentEnabled, setLocalAgentEnabled] = useState(false);
  const [policyCfg, setPolicyCfg] = useState<BuilderPolicyConfig | null>(null);
  const [policyQuota, setPolicyQuota] = useState('0');
  const [policyModels, setPolicyModels] = useState<string[]>([]);
  const [activePolicyAgent, setActivePolicyAgent] = useState('');
  const [customPolicyModel, setCustomPolicyModel] = useState('');
  const [policyError, setPolicyError] = useState('');
  const [savingPolicy, setSavingPolicy] = useState(false);

  // Draft Approval Notify state
  const [draftCfg, setDraftCfg] = useState<DraftNotifyConfig | null>(null);
  const [draftUrl, setDraftUrl] = useState('');
  const [draftKind, setDraftKind] = useState('webhook');
  const [draftError, setDraftError] = useState('');
  const [savingDraft, setSavingDraft] = useState(false);
  const [testingDraft, setTestingDraft] = useState(false);
  const [draftTestResult, setDraftTestResult] = useState<{
    ok: boolean;
    error?: string;
  } | null>(null);

  // Media Push Credentials state
  const [mediaCfg, setMediaCfg] = useState<MediaPushConfig | null>(null);
  const [smtpHost, setSmtpHost] = useState('');
  const [smtpPort, setSmtpPort] = useState('587');
  const [smtpUser, setSmtpUser] = useState('');
  const [smtpFrom, setSmtpFrom] = useState('');
  const [smtpPass, setSmtpPass] = useState('');
  const [feishuAppId, setFeishuAppId] = useState('');
  const [feishuAppSecret, setFeishuAppSecret] = useState('');
  const [slackBotToken, setSlackBotToken] = useState('');
  const [mediaError, setMediaError] = useState('');
  const [savingMedia, setSavingMedia] = useState(false);

  // RBAC Users state
  const [users, setUsers] = useState<UserItem[]>([]);
  const [usersProUnlocked, setUsersProUnlocked] = useState(false);
  const [editingUserId, setEditingUserId] = useState<string | null>(null);
  const userFormRef = useRef<HTMLFormElement>(null);
  const [formUsername, setFormUsername] = useState('');
  const [formDisplayName, setFormDisplayName] = useState('');
  const [formRole, setFormRole] = useState<UserRole>('viewer');
  const [formPassword, setFormPassword] = useState('');
  const [formProjectIds, setFormProjectIds] = useState<string[]>([]);
  const [formReportScopes, setFormReportScopes] = useState<string[]>([]);
  const [projectReports, setProjectReports] = useState<Record<string, ReportSpecItem[]>>({});
  const [userError, setUserError] = useState('');
  const [savingUser, setSavingUser] = useState(false);
  const [confirmDeleteUserId, setConfirmDeleteUserId] = useState<string | null>(null);
  const [deletingUserId, setDeletingUserId] = useState('');

  const loadGovernance = useCallback(async () => {
    try {
      const targetProjectIds = projects.length > 0 ? projects.map((p) => p.id) : [activeProject || 'default'];
      const [b, d, m, u, bp, eng, repEntries] = await Promise.all([
        api<BYOKConfig>('/api/v1/security/byok'),
        api<DraftNotifyConfig>('/api/v1/security/draft-notify'),
        api<MediaPushConfig>('/api/v1/security/media-push').catch(() => null),
        api<{ items: UserItem[]; pro_unlocked: boolean }>('/api/v1/users').catch(() => null),
        api<BuilderPolicyConfig>('/api/v1/security/builder-policy').catch(() => null),
        api<BuilderEnginesResponse>('/api/v1/builder/engines').catch(() => null),
        Promise.all(
          targetProjectIds.map(async (pid) => {
            try {
              const res = await api<{ items: ReportSpecItem[] }>(
                `/api/v1/reports?project=${encodeURIComponent(pid)}`,
              );
              return [pid, res.items || []] as const;
            } catch {
              return [pid, [] as ReportSpecItem[]] as const;
            }
          }),
        ),
      ]);
      setByokCfg(b);
      setByokMode(b.mode === 'cli' ? 'cli' : 'api');
      setByokBaseUrl(b.base_url || '');
      setByokModel(b.model || '');
      setByokCliEngine(b.cli_engine || '');
      setByokCliModel(b.cli_model || '');
      setDraftCfg(d);
      setDraftUrl(d.url || '');
      setDraftKind(d.kind || 'webhook');
      if (m) {
        setMediaCfg(m);
        setSmtpHost(m.smtp_host || '');
        setSmtpPort(m.smtp_port ? String(m.smtp_port) : '587');
        setSmtpUser(m.smtp_user || '');
        setSmtpFrom(m.smtp_from || '');
        setFeishuAppId(m.feishu_app_id || '');
      }
      if (u) {
        setUsers(u.items || []);
        setUsersProUnlocked(Boolean(u.pro_unlocked));
      }
      if (bp) {
        setPolicyCfg(bp);
        setPolicyQuota(String(bp.daily_quota ?? 0));
        setPolicyModels(normalizePolicyEntries(bp.allowed_models || []));
      }
      if (eng) {
        const enginesList = eng.engines || [];
        setCliEngines(enginesList);
        setLocalAgentEnabled(Boolean(eng.enabled));
        setActivePolicyAgent((prev) => {
          if (prev && enginesList.some((item) => item.engine === prev)) return prev;
          const firstAvail = enginesList.find((item) => item.available) || enginesList[0];
          return firstAvail?.engine || '';
        });
      } else {
        setLocalAgentEnabled(Boolean(b.local_agent_enabled || bp?.local_agent_enabled));
      }
      const nextReports: Record<string, ReportSpecItem[]> = {};
      for (const [pid, items] of repEntries) {
        nextReports[pid] = items;
      }
      setProjectReports(nextReports);
    } catch (err) {
      onNotify((err as Error).message);
    }
  }, [activeProject, onNotify, projects]);

  useEffect(() => {
    void loadGovernance();
  }, [loadGovernance]);

  const handleSaveBYOK = async (e: React.FormEvent) => {
    e.preventDefault();
    setByokError('');
    setByokTestResult(null);

    if (byokMode === 'cli') {
      const cliEngine = byokCliEngine.trim();
      const cliModel = byokCliModel.trim();
      if (!cliEngine) {
        setByokError(isZh ? '请选择本地 CLI 引擎' : 'Please select a local CLI engine');
        return;
      }
      setSavingByok(true);
      try {
        const saved = await api<BYOKConfig>('/api/v1/security/byok', {
          method: 'PUT',
          body: JSON.stringify({
            mode: 'cli',
            cli_engine: cliEngine,
            cli_model: cliModel,
          }),
        });
        setByokCfg(saved);
        setByokMode(saved.mode === 'cli' ? 'cli' : 'api');
        setByokCliEngine(saved.cli_engine || '');
        setByokCliModel(saved.cli_model || '');
        onNotify(isZh ? 'AI 异常归因（本地 CLI）配置已保存' : 'AI attribution (Local CLI) saved');
      } catch (err) {
        setByokError((err as Error).message);
      } finally {
        setSavingByok(false);
      }
      return;
    }

    const baseUrl = byokBaseUrl.trim();
    const model = byokModel.trim();
    const apiKey = byokApiKey.trim();

    if (!baseUrl || !isValidHttpUrl(baseUrl)) {
      setByokError(
        isZh
          ? '请填写有效的 API Base URL（需以 http:// 或 https:// 开头）'
          : 'Please enter a valid API Base URL starting with http:// or https://',
      );
      return;
    }
    if (!model) {
      setByokError(isZh ? '请填写模型名称' : 'Please enter a model name');
      return;
    }
    if (!apiKey && !byokCfg?.has_api_key) {
      setByokError(isZh ? '请填写 API Key' : 'Please enter an API Key');
      return;
    }

    setSavingByok(true);
    try {
      const saved = await api<BYOKConfig>('/api/v1/security/byok', {
        method: 'PUT',
        body: JSON.stringify({
          mode: 'api',
          base_url: baseUrl,
          model,
          api_key: apiKey,
        }),
      });
      setByokCfg(saved);
      setByokMode(saved.mode === 'cli' ? 'cli' : 'api');
      setByokApiKey('');
      onNotify(isZh ? 'BYOK 异常归因配置已保存' : 'BYOK attribution settings saved');
    } catch (err) {
      setByokError((err as Error).message);
    } finally {
      setSavingByok(false);
    }
  };

  const handleClearBYOK = async () => {
    setByokError('');
    setByokTestResult(null);
    setSavingByok(true);
    try {
      const saved = await api<BYOKConfig>('/api/v1/security/byok', {
        method: 'PUT',
        body: JSON.stringify({ clear_all: true }),
      });
      setByokCfg(saved);
      setByokMode(saved.mode === 'cli' ? 'cli' : 'api');
      setByokBaseUrl(saved.base_url || '');
      setByokModel(saved.model || '');
      setByokApiKey('');
      setByokCliEngine(saved.cli_engine || '');
      setByokCliModel(saved.cli_model || '');
      onNotify(isZh ? '已清空 AI 异常归因配置' : 'Cleared AI attribution settings');
    } catch (err) {
      setByokError((err as Error).message);
    } finally {
      setSavingByok(false);
    }
  };

  const normalizePolicyEntries = (list: string[]): string[] => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const part of list) {
      const trimmed = part.trim();
      if (!trimmed) continue;
      const key = trimmed.toLowerCase();
      if (key === '__default__' || key.endsWith(':__default__')) continue;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(trimmed);
    }
    return out;
  };

  const isEngineModelSelected = (engineId: string, modelValue: string, entries: string[]) => {
    const scoped = `${engineId}:${modelValue}`.toLowerCase();
    const plain = modelValue.toLowerCase();
    return entries.some((entry) => {
      const lower = entry.toLowerCase();
      return lower === scoped || lower === plain;
    });
  };

  const togglePolicyEngineModel = (engineId: string, modelValue: string) => {
    const scopedKey = `${engineId}:${modelValue}`;
    const scopedLower = scopedKey.toLowerCase();
    const plainLower = modelValue.toLowerCase();
    setPolicyModels((prev) => {
      const exists = prev.some((m) => {
        const lower = m.toLowerCase();
        return lower === scopedLower || lower === plainLower;
      });
      if (exists) {
        return prev.filter((m) => {
          const lower = m.toLowerCase();
          return lower !== scopedLower && lower !== plainLower;
        });
      }
      return [...prev, scopedKey];
    });
    if (policyError) setPolicyError('');
  };

  const toggleAllModelsForEngine = (engineId: string, modelValues: string[]) => {
    if (modelValues.length === 0) return;
    setPolicyModels((prev) => {
      const allSelected = modelValues.every((mv) => isEngineModelSelected(engineId, mv, prev));
      if (allSelected) {
        const scopedSet = new Set(modelValues.map((mv) => `${engineId}:${mv}`.toLowerCase()));
        const plainSet = new Set(modelValues.map((mv) => mv.toLowerCase()));
        return prev.filter((m) => {
          const lower = m.toLowerCase();
          return !scopedSet.has(lower) && !plainSet.has(lower);
        });
      }
      const next = [...prev];
      for (const mv of modelValues) {
        if (!isEngineModelSelected(engineId, mv, next)) {
          next.push(`${engineId}:${mv}`);
        }
      }
      return next;
    });
    if (policyError) setPolicyError('');
  };

  const handleAddCustomPolicyModel = () => {
    const raw = customPolicyModel.trim();
    if (!raw || raw.toLowerCase() === '__default__') return;
    const entry = activePolicyAgent && !raw.includes(':') ? `${activePolicyAgent}:${raw}` : raw;
    setPolicyModels((prev) => normalizePolicyEntries([...prev, entry]));
    setCustomPolicyModel('');
    if (policyError) setPolicyError('');
  };

  const removePolicyEntry = (entry: string) => {
    const target = entry.toLowerCase();
    setPolicyModels((prev) => prev.filter((item) => item.toLowerCase() !== target));
    if (policyError) setPolicyError('');
  };

  const handleSavePolicy = async (e: React.FormEvent) => {
    e.preventDefault();
    setPolicyError('');
    const quotaStr = policyQuota.trim();
    const quotaNum = quotaStr === '' ? 0 : Number(quotaStr);
    if (!Number.isInteger(quotaNum) || quotaNum < 0) {
      setPolicyError(isZh ? '每日配额需为大于等于 0 的整数' : 'Daily quota must be an integer >= 0');
      return;
    }
    const models = normalizePolicyEntries(policyModels);
    setSavingPolicy(true);
    try {
      const saved = await api<BuilderPolicyConfig>('/api/v1/security/builder-policy', {
        method: 'PUT',
        body: JSON.stringify({
          daily_quota: quotaNum,
          allowed_models: models,
        }),
      });
      setPolicyCfg(saved);
      setPolicyQuota(String(saved.daily_quota ?? 0));
      setPolicyModels(normalizePolicyEntries(saved.allowed_models || []));
      onNotify(isZh ? '共享 CLI 编排策略已保存' : 'Shared CLI builder policy saved');
    } catch (err) {
      setPolicyError((err as Error).message);
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleResetPolicy = async () => {
    setPolicyError('');
    setSavingPolicy(true);
    try {
      const saved = await api<BuilderPolicyConfig>('/api/v1/security/builder-policy', {
        method: 'PUT',
        body: JSON.stringify({ clear_all: true }),
      });
      setPolicyCfg(saved);
      setPolicyQuota(String(saved.daily_quota ?? 0));
      setPolicyModels(normalizePolicyEntries(saved.allowed_models || []));
      onNotify(isZh ? '已重置共享 CLI 编排策略' : 'Reset shared CLI builder policy');
    } catch (err) {
      setPolicyError((err as Error).message);
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleTestBYOK = async () => {
    setByokError('');
    setByokTestResult(null);
    setTestingByok(true);
    try {
      const res = await api<{ ok: boolean; latency_ms?: number; reply?: string; error?: string }>(
        '/api/v1/security/byok/test',
        { method: 'POST', body: JSON.stringify({}) },
      );
      setByokTestResult(res);
      if (res.ok) {
        onNotify(
          isZh
            ? `BYOK 模型连通测试通过（${res.latency_ms ?? 0} ms）`
            : `BYOK test passed (${res.latency_ms ?? 0} ms)`,
        );
      }
    } catch (err) {
      setByokTestResult({ ok: false, error: (err as Error).message });
    } finally {
      setTestingByok(false);
    }
  };

  const handleSaveDraftNotify = async (e: React.FormEvent) => {
    e.preventDefault();
    const url = draftUrl.trim();
    if (!url || !isValidHttpUrl(url)) {
      setDraftError(
        isZh
          ? '请填写有效的 Webhook URL（需以 http:// 或 https:// 开头）'
          : 'Please enter a valid Webhook URL starting with http:// or https://',
      );
      return;
    }

    setDraftError('');
    setDraftTestResult(null);
    setSavingDraft(true);
    try {
      const saved = await api<DraftNotifyConfig>('/api/v1/security/draft-notify', {
        method: 'PUT',
        body: JSON.stringify({
          url,
          kind: draftKind,
        }),
      });
      setDraftCfg(saved);
      onNotify(isZh ? '草稿审批通知配置已保存' : 'Draft approval webhook saved');
    } catch (err) {
      setDraftError((err as Error).message);
    } finally {
      setSavingDraft(false);
    }
  };

  const handleClearDraftNotify = async () => {
    setDraftError('');
    setDraftTestResult(null);
    setSavingDraft(true);
    try {
      const saved = await api<DraftNotifyConfig>('/api/v1/security/draft-notify', {
        method: 'PUT',
        body: JSON.stringify({
          kind: draftKind,
          clear: true,
        }),
      });
      setDraftCfg(saved);
      setDraftUrl('');
      onNotify(isZh ? '已清空草稿审批通知配置' : 'Cleared draft approval webhook');
    } catch (err) {
      setDraftError((err as Error).message);
    } finally {
      setSavingDraft(false);
    }
  };

  const handleTestDraftNotify = async () => {
    setDraftError('');
    setDraftTestResult(null);
    setTestingDraft(true);
    try {
      const res = await api<{ ok: boolean; error?: string }>('/api/v1/security/draft-notify/test', {
        method: 'POST',
        body: JSON.stringify({}),
      });
      setDraftTestResult(res);
      if (res.ok) {
        onNotify(isZh ? '测试审批通知已发送' : 'Test approval notification sent');
      }
    } catch (err) {
      setDraftTestResult({ ok: false, error: (err as Error).message });
    } finally {
      setTestingDraft(false);
    }
  };

  const handleSaveMediaPush = async (e: React.FormEvent) => {
    e.preventDefault();
    const portNum = Number(smtpPort.trim() || '587');
    if (smtpHost.trim() && (!Number.isInteger(portNum) || portNum <= 0 || portNum > 65535)) {
      setMediaError(isZh ? 'SMTP 端口需为 1–65535 的整数' : 'SMTP port must be between 1 and 65535');
      return;
    }

    setMediaError('');
    setSavingMedia(true);
    try {
      const saved = await api<MediaPushConfig>('/api/v1/security/media-push', {
        method: 'PUT',
        body: JSON.stringify({
          smtp_host: smtpHost.trim(),
          smtp_port: smtpHost.trim() ? String(portNum) : '',
          smtp_user: smtpUser.trim(),
          smtp_from: smtpFrom.trim(),
          smtp_pass: smtpPass.trim(),
          feishu_app_id: feishuAppId.trim(),
          feishu_app_secret: feishuAppSecret.trim(),
          slack_bot_token: slackBotToken.trim(),
        }),
      });
      setMediaCfg(saved);
      setSmtpPass('');
      setFeishuAppSecret('');
      setSlackBotToken('');
      onNotify(isZh ? '富媒体推送通道凭据已保存' : 'Media push credentials saved');
    } catch (err) {
      setMediaError((err as Error).message);
    } finally {
      setSavingMedia(false);
    }
  };

  const handleClearMediaPush = async () => {
    setMediaError('');
    setSavingMedia(true);
    try {
      const saved = await api<MediaPushConfig>('/api/v1/security/media-push', {
        method: 'PUT',
        body: JSON.stringify({ clear_all: true }),
      });
      setMediaCfg(saved);
      setSmtpHost(saved.smtp_host || '');
      setSmtpPort(saved.smtp_port ? String(saved.smtp_port) : '587');
      setSmtpUser(saved.smtp_user || '');
      setSmtpFrom(saved.smtp_from || '');
      setSmtpPass('');
      setFeishuAppId(saved.feishu_app_id || '');
      setFeishuAppSecret('');
      setSlackBotToken('');
      onNotify(isZh ? '已清空富媒体推送凭据' : 'Cleared media push credentials');
    } catch (err) {
      setMediaError((err as Error).message);
    } finally {
      setSavingMedia(false);
    }
  };

  const resetUserForm = () => {
    setEditingUserId(null);
    setFormUsername('');
    setFormDisplayName('');
    setFormRole('viewer');
    setFormPassword('');
    setFormProjectIds([]);
    setFormReportScopes([]);
    setUserError('');
  };

  const startEditUser = (u: UserItem) => {
    setEditingUserId(u.id);
    setFormUsername(u.username);
    setFormDisplayName(u.display_name || '');
    setFormRole(u.role);
    setFormPassword('');
    const rawProjIds = u.project_ids || [];
    const projIds =
      u.role !== 'admin' && (rawProjIds.length === 0 || rawProjIds.includes('*'))
        ? projects.map((p) => p.id)
        : rawProjIds.filter((p) => p !== '*');
    setFormProjectIds(projIds);
    const defaultPid = projects[0]?.id || activeProject || 'default';
    const repScopes = (u.report_scopes || [])
      .filter((s) => s !== '*')
      .map((s) => (s.includes(':') ? s : `${defaultPid}:${s}`));
    setFormReportScopes(repScopes);
    setUserError('');
    requestAnimationFrame(() => {
      userFormRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    });
  };

  const toggleProjectScope = (pid: string) => {
    setFormProjectIds((prev) => {
      const next = prev.includes(pid) ? prev.filter((id) => id !== pid) : [...prev, pid];
      setFormReportScopes((cur) =>
        cur.filter((s) => {
          const idx = s.indexOf(':');
          return idx < 0 || next.includes(s.slice(0, idx));
        }),
      );
      return next;
    });
    if (userError) setUserError('');
  };

  const toggleProjectAllReports = (pid: string, visibleProjectIds: string[]) => {
    const wildcard = `${pid}:*`;
    setFormReportScopes((prev) => {
      if (prev.length === 0) return prev;
      let next: string[];
      if (prev.includes(wildcard)) {
        next = prev.filter((s) => s !== wildcard);
      } else {
        next = [...prev.filter((s) => !s.startsWith(`${pid}:`)), wildcard];
      }
      if (visibleProjectIds.length > 0 && visibleProjectIds.every((id) => next.includes(`${id}:*`))) {
        return [];
      }
      return next;
    });
  };

  const toggleReportScope = (pid: string, itemKey: string) => {
    const scopeKey = `${pid}:${itemKey}`;
    const wildcard = `${pid}:*`;
    setFormReportScopes((prev) => {
      if (prev.length === 0) {
        return [scopeKey];
      }
      if (prev.includes(wildcard)) {
        return [...prev.filter((s) => s !== wildcard), scopeKey];
      }
      return prev.includes(scopeKey) ? prev.filter((s) => s !== scopeKey) : [...prev, scopeKey];
    });
  };

  const resolveReportLabel = (pid: string, key: string) => {
    if (key === '*') return isZh ? '全部' : 'All';
    if (key === DEFAULT_CHARTS_SCOPE) return isZh ? '默认图表' : 'Default Charts';
    const found = (projectReports[pid] || []).find((r) => r.name === key);
    return found?.title || key;
  };

  const groupReportScopesByProject = (scopes: string[]) => {
    const map = new Map<string, string[]>();
    for (const raw of scopes) {
      const idx = raw.indexOf(':');
      const proj = idx >= 0 ? raw.slice(0, idx) : '';
      const key = idx >= 0 ? raw.slice(idx + 1) : raw;
      const list = map.get(proj) || [];
      if (!list.includes(key)) list.push(key);
      map.set(proj, list);
    }
    return Array.from(map.entries());
  };

  const handleSaveUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setUserError('');
    if (!editingUserId) {
      const uname = formUsername.trim().toLowerCase();
      if (!uname || uname.length < 2) {
        setUserError(isZh ? '请输入 2-64 位用户名（字母、数字、._-）' : 'Username must be 2-64 chars');
        return;
      }
      if (formPassword.length < 8) {
        setUserError(isZh ? '初始密码长度至少为 8 位' : 'Password must be at least 8 characters');
        return;
      }
    } else if (formPassword && formPassword.length < 8) {
      setUserError(isZh ? '新密码长度至少为 8 位' : 'New password must be at least 8 characters');
      return;
    }
    if (formRole !== 'admin' && formProjectIds.length === 0) {
      setUserError(isZh ? '请至少选择一个授权项目' : 'Please select at least one authorized project');
      return;
    }

    setSavingUser(true);
    try {
      const scopeIds = formRole === 'admin' ? [] : formProjectIds;
      const repScopes = formRole === 'admin' ? ['*'] : formReportScopes.length > 0 ? formReportScopes : ['*'];
      if (editingUserId) {
        await api<UserItem>(`/api/v1/users/${encodeURIComponent(editingUserId)}`, {
          method: 'PUT',
          body: JSON.stringify({
            display_name: formDisplayName.trim(),
            role: formRole,
            project_ids: scopeIds,
            report_scopes: repScopes,
            ...(formPassword ? { password: formPassword } : {}),
          }),
        });
        onNotify(isZh ? '用户权限已更新' : 'User updated');
      } else {
        await api<UserItem>('/api/v1/users', {
          method: 'POST',
          body: JSON.stringify({
            username: formUsername.trim().toLowerCase(),
            display_name: formDisplayName.trim(),
            role: formRole,
            project_ids: scopeIds,
            report_scopes: repScopes,
            password: formPassword,
          }),
        });
        onNotify(isZh ? '团队成员已创建' : 'User created');
      }
      resetUserForm();
      await loadGovernance();
    } catch (err) {
      setUserError((err as Error).message);
    } finally {
      setSavingUser(false);
    }
  };

  const handleToggleUserDisabled = async (u: UserItem) => {
    try {
      await api<UserItem>(`/api/v1/users/${encodeURIComponent(u.id)}`, {
        method: 'PUT',
        body: JSON.stringify({ disabled: !u.disabled }),
      });
      onNotify(
        u.disabled
          ? isZh ? `已重新启用账号 ${u.username}` : `Enabled ${u.username}`
          : isZh ? `已禁用账号 ${u.username}` : `Disabled ${u.username}`,
      );
      await loadGovernance();
    } catch (err) {
      onNotify((err as Error).message);
    }
  };

  const handleDeleteUser = async (u: UserItem) => {
    setDeletingUserId(u.id);
    try {
      await api(`/api/v1/users/${encodeURIComponent(u.id)}`, { method: 'DELETE' });
      setConfirmDeleteUserId(null);
      if (editingUserId === u.id) resetUserForm();
      onNotify(isZh ? `已删除账号 ${u.username}` : `Deleted ${u.username}`);
      await loadGovernance();
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setDeletingUserId('');
    }
  };

  const savedByokMode: 'api' | 'cli' = byokCfg?.mode === 'cli' ? 'cli' : 'api';
  const savedPolicyQuota = String(policyCfg?.daily_quota ?? 0);
  const savedPolicyModels = useMemo(
    () => normalizePolicyEntries(policyCfg?.allowed_models || []),
    [policyCfg],
  );

  const policyAgentGroups = useMemo(() => {
    return cliEngines.map((eng) => {
      const seen = new Set<string>();
      const models: { value: string; label: string }[] = [];
      for (const m of eng.models || []) {
        const val = (m.value || '').trim();
        if (!val || val.toLowerCase() === '__default__') continue;
        const key = val.toLowerCase();
        if (seen.has(key)) continue;
        seen.add(key);
        models.push({ value: val, label: m.label || val });
      }
      const defModel = (eng.default_model || '').trim();
      if (defModel && defModel.toLowerCase() !== '__default__' && !seen.has(defModel.toLowerCase())) {
        models.unshift({ value: defModel, label: defModel });
      }
      return {
        engine: eng.engine,
        name: eng.name || eng.engine,
        available: eng.available,
        models,
      };
    });
  }, [cliEngines]);

  const activePolicyGroup = useMemo(
    () => policyAgentGroups.find((g) => g.engine === activePolicyAgent) || policyAgentGroups[0] || null,
    [policyAgentGroups, activePolicyAgent],
  );

  const engineNameMap = useMemo(() => {
    const map = new Map<string, string>();
    for (const eng of cliEngines) {
      map.set(eng.engine.toLowerCase(), eng.name || eng.engine);
    }
    return map;
  }, [cliEngines]);

  const selectedCliEngineInfo = useMemo(
    () => cliEngines.find((e) => e.engine === byokCliEngine),
    [cliEngines, byokCliEngine],
  );
  const availableCliCount = useMemo(
    () => cliEngines.filter((e) => e.available).length,
    [cliEngines],
  );

  const hasUnsavedChanges =
    (subTab === 'rbac' &&
      (Boolean(editingUserId) ||
        formUsername.trim() !== '' ||
        formDisplayName.trim() !== '' ||
        formPassword !== '')) ||
    (subTab === 'notify' &&
      (draftUrl.trim() !== (draftCfg?.url || '') ||
        draftKind !== (draftCfg?.kind || 'webhook') ||
        smtpHost.trim() !== (mediaCfg?.smtp_host || '') ||
        smtpPort.trim() !== (mediaCfg?.smtp_port ? String(mediaCfg.smtp_port) : '587') ||
        smtpUser.trim() !== (mediaCfg?.smtp_user || '') ||
        smtpFrom.trim() !== (mediaCfg?.smtp_from || '') ||
        smtpPass !== '' ||
        feishuAppId.trim() !== (mediaCfg?.feishu_app_id || '') ||
        feishuAppSecret !== '' ||
        slackBotToken !== '')) ||
    (subTab === 'byok' &&
      (byokMode !== savedByokMode ||
        byokBaseUrl.trim() !== (byokCfg?.base_url || '') ||
        byokModel.trim() !== (byokCfg?.model || '') ||
        byokApiKey !== '' ||
        byokCliEngine.trim() !== (byokCfg?.cli_engine || '') ||
        byokCliModel.trim() !== (byokCfg?.cli_model || '') ||
        policyQuota.trim() !== savedPolicyQuota ||
        normalizePolicyEntries(policyModels).join('\0').toLowerCase() !==
          savedPolicyModels.join('\0').toLowerCase()));

  useEffect(() => {
    if (!hasUnsavedChanges) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [hasUnsavedChanges]);

  const setSubTab = (next: GovernanceTab) => {
    if (next === subTab) return;
    if (hasUnsavedChanges) {
      setPendingTab(next);
      return;
    }
    applySubTab(next);
  };

  const byokUnlocked = Boolean(byokCfg?.pro_unlocked || hasProFeature(licenseStatus, 'byok_attribution'));
  const draftUnlocked = Boolean(draftCfg?.pro_unlocked || hasProFeature(licenseStatus, 'draft_approval'));
  const mediaUnlocked = Boolean(mediaCfg?.pro_unlocked || hasProFeature(licenseStatus, 'media_push'));
  const rbacUnlocked = Boolean(usersProUnlocked || hasProFeature(licenseStatus, 'team_governance'));
  const hasSavedByok = Boolean(
    byokCfg?.enabled ||
      byokCfg?.base_url ||
      byokCfg?.model ||
      byokCfg?.has_api_key ||
      byokCfg?.cli_engine,
  );
  const hasSavedPolicy = Boolean(
    (policyCfg?.daily_quota ?? 0) > 0 || (policyCfg?.allowed_models?.length ?? 0) > 0,
  );
  const hasSavedDraft = Boolean(draftCfg?.url);
  const hasSavedMedia = Boolean(
    mediaCfg?.smtp_host ||
      mediaCfg?.has_smtp_pass ||
      mediaCfg?.feishu_app_id ||
      mediaCfg?.has_feishu_app_secret ||
      mediaCfg?.has_slack_bot_token,
  );

  const tabClass = (active: boolean) =>
    `inline-flex cursor-pointer items-center gap-1.5 border-b-2 pb-2.5 text-[13px] font-medium transition-colors ${
      active
        ? 'border-[var(--cr-accent)] text-slate-900'
        : 'border-transparent text-slate-500 hover:text-slate-800'
    }`;

  const renderLockedFooter = () => (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200/80 bg-amber-50/50 px-3.5 py-2.5 text-xs text-amber-900">
      <span className="inline-flex items-center gap-2 font-medium">
        <Lock className="h-3.5 w-3.5 shrink-0 text-amber-600" />
        {isZh ? '激活 Chartrun Pro 后可用' : 'Requires Chartrun Pro'}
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
  );

  return (
    <div className="space-y-6">
      <PageHeader
        title={isZh ? '治理中心' : 'Governance Center'}
        scope={{ kind: 'global' }}
        badges={
          <span className="rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-semibold uppercase text-amber-700 ring-1 ring-amber-200/80">
            Pro
          </span>
        }
        actions={
          !byokUnlocked || !draftUnlocked || !mediaUnlocked || !rbacUnlocked ? (
            <button
              type="button"
              onClick={onGoToLicense}
              className="cr-btn-secondary !h-8 !px-3 !text-xs"
            >
              <Award className="h-3.5 w-3.5 text-amber-500" />
              {isZh ? '前往激活许可证' : 'Manage License'}
            </button>
          ) : undefined
        }
      />

      {/* Clean Underline Tabs (aligned with SettingsPage) */}
      <div className="flex flex-wrap gap-6 border-b border-slate-200/80">
        <button type="button" onClick={() => setSubTab('rbac')} className={tabClass(subTab === 'rbac')}>
          <Users className="h-3.5 w-3.5" />
          {isZh ? '成员与权限' : 'Members & RBAC'}
          {users.length > 0 && (
            <span className="rounded-full bg-slate-100 px-1.5 py-px font-mono text-[11px] text-slate-600">
              {users.length + 1}
            </span>
          )}
        </button>
        <button type="button" onClick={() => setSubTab('notify')} className={tabClass(subTab === 'notify')}>
          <Bell className="h-3.5 w-3.5" />
          {isZh ? '推送与审批' : 'Push & Approvals'}
          {(hasSavedDraft || hasSavedMedia) && (
            <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
          )}
        </button>
        <button type="button" onClick={() => setSubTab('byok')} className={tabClass(subTab === 'byok')}>
          <Sparkles className="h-3.5 w-3.5" />
          {isZh ? 'AI 与 CLI' : 'AI & CLI'}
          {(hasSavedByok || hasSavedPolicy) && <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />}
        </button>
        <button type="button" onClick={() => setSubTab('audit')} className={tabClass(subTab === 'audit')}>
          <History className="h-3.5 w-3.5" />
          {isZh ? '审计日志' : 'Audit Logs'}
        </button>
      </div>

      {pendingTab && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/90 px-4 py-2.5 text-xs text-amber-900">
          <div className="flex items-center gap-2">
            <AlertCircle className="h-4 w-4 shrink-0 text-amber-600" />
            <span>
              {isZh
                ? '当前标签页有尚未保存的配置更改，确定放弃并切换吗？'
                : 'You have unsaved changes on this tab. Discard and switch?'}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <button type="button" onClick={() => setPendingTab(null)} className="cr-btn-sm !h-7">
              {isZh ? '继续编辑' : 'Keep Editing'}
            </button>
            <button
              type="button"
              onClick={() => {
                resetUserForm();
                setByokMode(savedByokMode);
                setByokBaseUrl(byokCfg?.base_url || '');
                setByokModel(byokCfg?.model || '');
                setByokApiKey('');
                setByokCliEngine(byokCfg?.cli_engine || '');
                setByokCliModel(byokCfg?.cli_model || '');
                setPolicyQuota(savedPolicyQuota);
                setPolicyModels(savedPolicyModels);
                setCustomPolicyModel('');
                setDraftUrl(draftCfg?.url || '');
                setDraftKind(draftCfg?.kind || 'webhook');
                setSmtpHost(mediaCfg?.smtp_host || '');
                setSmtpPort(mediaCfg?.smtp_port ? String(mediaCfg.smtp_port) : '587');
                setSmtpUser(mediaCfg?.smtp_user || '');
                setSmtpFrom(mediaCfg?.smtp_from || '');
                setSmtpPass('');
                setFeishuAppId(mediaCfg?.feishu_app_id || '');
                setFeishuAppSecret('');
                setSlackBotToken('');
                applySubTab(pendingTab);
              }}
              className="inline-flex h-7 cursor-pointer items-center rounded-lg bg-amber-600 px-3 text-xs font-medium text-white transition-colors hover:bg-amber-700"
            >
              {isZh ? '放弃并切换' : 'Discard & Switch'}
            </button>
          </div>
        </div>
      )}

      {subTab === 'rbac' && (
      <section className="cr-card p-6">
        <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <Users className="h-4 w-4 text-slate-600" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isZh ? '多账号与角色权限（RBAC）' : 'Multi-User & Role Access Control (RBAC)'}
              </h2>
              <span
                className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                  rbacUnlocked
                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/70'
                }`}
              >
                {rbacUnlocked ? (isZh ? 'Pro 已解锁' : 'Pro Unlocked') : 'Pro'}
              </span>
            </div>

          </div>
          <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-[11px] text-slate-600">
            {isZh ? `内置 admin + ${users.length} 位成员` : `Built-in admin + ${users.length} users`}
          </span>
        </div>

        {/* User list */}
        <div className="mb-5 overflow-x-auto rounded-xl border border-slate-200/80">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-slate-200/80 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
              <tr>
                <th className="px-3.5 py-2.5">{isZh ? '账号' : 'User'}</th>
                <th className="px-3.5 py-2.5">{isZh ? '显示名称' : 'Display Name'}</th>
                <th className="px-3.5 py-2.5">{isZh ? '角色' : 'Role'}</th>
                <th className="px-3.5 py-2.5">{isZh ? '授权项目' : 'Projects'}</th>
                <th className="px-3.5 py-2.5">{isZh ? '授权报表' : 'Reports'}</th>
                <th className="px-3.5 py-2.5">{isZh ? '状态' : 'Status'}</th>
                <th className="px-3.5 py-2.5 text-right">{isZh ? '操作' : 'Actions'}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 bg-white">
              <tr>
                <td className="px-3.5 py-2.5">
                  <div className="font-mono font-semibold text-slate-900">admin</div>
                </td>
                <td className="px-3.5 py-2.5 text-slate-600">
                  {isZh ? '内置主管理员' : 'Built-in root admin'}
                </td>
                <td className="px-3.5 py-2.5">
                  <span className="rounded-full bg-slate-900 px-2 py-0.5 text-[11px] font-medium text-white">
                    admin
                  </span>
                </td>
                <td className="px-3.5 py-2.5 text-slate-500">{isZh ? '全部项目' : 'All projects'}</td>
                <td className="px-3.5 py-2.5 text-slate-500">{isZh ? '全部报表' : 'All reports'}</td>
                <td className="px-3.5 py-2.5">
                  <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700">
                    {isZh ? '启用中' : 'Active'}
                  </span>
                </td>
                <td className="px-3.5 py-2.5 text-right text-[11px] text-slate-500">—</td>
              </tr>
              {users.map((u) => (
                <tr
                  key={u.id}
                  className={
                    editingUserId === u.id
                      ? 'bg-indigo-50/40'
                      : u.disabled
                        ? 'bg-slate-50/50 text-slate-500'
                        : ''
                  }
                >
                  <td className="px-3.5 py-2.5">
                    <div className="font-mono font-semibold text-slate-900">{u.username}</div>
                  </td>
                  <td className="px-3.5 py-2.5 text-slate-600">
                    {u.display_name || <span className="text-slate-400">—</span>}
                  </td>
                  <td className="px-3.5 py-2.5">
                    <span
                      className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                        u.role === 'admin'
                          ? 'bg-slate-900 text-white'
                          : u.role === 'editor'
                            ? 'bg-blue-50 text-blue-700 ring-1 ring-blue-200/70'
                            : 'bg-slate-100 text-slate-600 ring-1 ring-slate-200/80'
                      }`}
                    >
                      {u.role}
                    </span>
                  </td>
                  <td className="px-3.5 py-2.5">
                    {u.role === 'admin' || !u.project_ids || u.project_ids.length === 0 || u.project_ids.includes('*') ? (
                      <span className="text-slate-500">{isZh ? '全部项目' : 'All projects'}</span>
                    ) : (
                      <div className="flex flex-wrap gap-1">
                        {u.project_ids.map((pid) => (
                          <span
                            key={pid}
                            className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-700"
                          >
                            {pid}
                          </span>
                        ))}
                      </div>
                    )}
                  </td>
                  <td className="px-3.5 py-2.5">
                    {u.role === 'admin' || !u.report_scopes || u.report_scopes.length === 0 || u.report_scopes.includes('*') ? (
                      <span className="text-slate-500">{isZh ? '全部报表' : 'All reports'}</span>
                    ) : (
                      <div className="space-y-1">
                        {groupReportScopesByProject(u.report_scopes).map(([proj, keys]) => (
                          <div key={proj || '_'} className="flex flex-wrap items-center gap-1">
                            {proj && (
                              <span className="font-mono text-[11px] font-semibold text-slate-500">
                                {proj}:
                              </span>
                            )}
                            {keys.map((k) => (
                              <span
                                key={`${proj}:${k}`}
                                className="rounded bg-indigo-50 px-1.5 py-0.5 text-[11px] font-medium text-indigo-700"
                              >
                                {resolveReportLabel(proj, k)}
                              </span>
                            ))}
                          </div>
                        ))}
                      </div>
                    )}
                  </td>
                  <td className="px-3.5 py-2.5">
                    <span
                      className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                        u.disabled
                          ? 'bg-slate-100 text-slate-500'
                          : 'bg-emerald-50 text-emerald-700'
                      }`}
                    >
                      {u.disabled ? (isZh ? '已禁用' : 'Disabled') : isZh ? '启用中' : 'Active'}
                    </span>
                  </td>
                  <td className="px-3.5 py-2.5 text-right">
                    {rbacUnlocked && (
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => startEditUser(u)}
                          className={`cr-btn-sm !h-7 !px-2 ${
                            editingUserId === u.id
                              ? '!border-indigo-300 !bg-indigo-50 !text-indigo-700'
                              : ''
                          }`}
                          title={isZh ? '编辑' : 'Edit'}
                        >
                          <Pencil className="h-3 w-3" />
                        </button>
                        <button
                          type="button"
                          onClick={() => handleToggleUserDisabled(u)}
                          className="cr-btn-sm !h-7 !px-2 !text-[11px]"
                        >
                          {u.disabled ? (isZh ? '启用' : 'Enable') : isZh ? '禁用' : 'Disable'}
                        </button>
                        {confirmDeleteUserId === u.id ? (
                          <div className="inline-flex items-center gap-1 rounded-md border border-rose-200 bg-rose-50 px-1.5 py-0.5">
                            <button
                              type="button"
                              disabled={deletingUserId === u.id}
                              onClick={() => handleDeleteUser(u)}
                              className="cursor-pointer rounded bg-rose-600 px-1.5 py-0.5 text-[11px] font-medium text-white hover:bg-rose-700 disabled:opacity-60"
                            >
                              {deletingUserId === u.id
                                ? isZh ? '删除中' : '...'
                                : isZh ? '确认' : 'Delete'}
                            </button>
                            <button
                              type="button"
                              disabled={deletingUserId === u.id}
                              onClick={() => setConfirmDeleteUserId(null)}
                              className="cursor-pointer rounded px-1 py-0.5 text-[11px] text-slate-600 hover:bg-white"
                            >
                              {isZh ? '取消' : 'Cancel'}
                            </button>
                          </div>
                        ) : (
                          <button
                            type="button"
                            onClick={() => setConfirmDeleteUserId(u.id)}
                            className="cr-btn-sm !h-7 !px-2 !text-rose-600 hover:!bg-rose-50"
                            title={isZh ? '删除' : 'Delete'}
                          >
                            <Trash2 className="h-3 w-3" />
                          </button>
                        )}
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {/* Create / Edit User Form */}
        <form
          ref={userFormRef}
          onSubmit={handleSaveUser}
          noValidate
          className={`rounded-xl border p-4 transition-colors ${
            editingUserId
              ? 'border-indigo-200/90 bg-indigo-50/20'
              : 'border-slate-200/80 bg-slate-50/40'
          }`}
        >
          <fieldset disabled={!rbacUnlocked} className="space-y-4 disabled:opacity-60">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-slate-800">
                  {editingUserId
                    ? isZh
                      ? `编辑成员：${formUsername}`
                      : `Edit User: ${formUsername}`
                    : isZh
                      ? '新增团队成员'
                      : 'Add Team Member'}
                </span>
                {editingUserId && (
                  <span className="rounded-full bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-700 ring-1 ring-indigo-200/70">
                    {isZh ? '编辑中' : 'Editing'}
                  </span>
                )}
              </div>
              {editingUserId && (
                <button
                  type="button"
                  onClick={resetUserForm}
                  className="cursor-pointer text-[11px] font-medium text-slate-500 hover:text-slate-800"
                >
                  {isZh ? '取消编辑' : 'Cancel edit'}
                </button>
              )}
            </div>

            <div
              className={`grid gap-3 ${
                formRole !== 'admin' && projects.length > 0
                  ? 'sm:grid-cols-2 lg:grid-cols-[1fr_1fr_1fr_1fr_1.35fr]'
                  : 'sm:grid-cols-2 lg:grid-cols-4'
              }`}
            >
              <div>
                <label className="cr-label">{isZh ? '用户名' : 'Username'}</label>
                <input
                  value={formUsername}
                  disabled={Boolean(editingUserId)}
                  onChange={(e) => setFormUsername(e.target.value)}
                  placeholder="alice"
                  className="cr-input font-mono !text-xs disabled:bg-slate-100"
                />
              </div>
              <div>
                <label className="cr-label">{isZh ? '显示名称' : 'Display Name'}</label>
                <input
                  value={formDisplayName}
                  onChange={(e) => setFormDisplayName(e.target.value)}
                  placeholder={isZh ? '如：数据分析师' : 'e.g. Data Analyst'}
                  className="cr-input !text-xs"
                />
              </div>
              <div>
                <label className="cr-label">{isZh ? '角色' : 'Role'}</label>
                <select
                  value={formRole}
                  onChange={(e) => setFormRole(e.target.value as UserRole)}
                  className="cr-input !text-xs"
                >
                  <option value="viewer">{isZh ? 'Viewer（只读报表）' : 'Viewer (Read-only)'}</option>
                  <option value="editor">{isZh ? 'Editor（编排与发布）' : 'Editor (Build & Deploy)'}</option>
                  <option value="admin">{isZh ? 'Admin（系统管理员）' : 'Admin (Full Access)'}</option>
                </select>
              </div>
              <div>
                <label className="cr-label">
                  {editingUserId
                    ? isZh ? '重置密码（可选）' : 'Reset Password (opt.)'
                    : isZh ? '初始密码（至少 8 位）' : 'Password (min 8)'}
                </label>
                <input
                  type="password"
                  value={formPassword}
                  onChange={(e) => setFormPassword(e.target.value)}
                  placeholder={editingUserId ? (isZh ? '留空不修改' : 'Leave blank') : '••••••••'}
                  className="cr-input font-mono !text-xs"
                />
              </div>
              {formRole !== 'admin' && projects.length > 0 && (
                <div>
                  <label className="cr-label">
                    {isZh ? '授权项目' : 'Projects'}
                    <span className="ml-0.5 text-rose-500">*</span>
                    <span className="ml-1 font-normal text-slate-500">
                      {isZh ? '(必选)' : '(required)'}
                    </span>
                  </label>
                  <div className="flex min-h-9 flex-wrap items-center gap-1.5 rounded-lg border border-slate-200/80 bg-white px-2 py-1">
                    {projects.map((proj) => {
                      const checked = formProjectIds.includes(proj.id);
                      return (
                        <label
                          key={proj.id}
                          className={`inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition-colors ${
                            checked
                              ? 'border-slate-900 bg-slate-900 text-white'
                              : 'border-slate-200 bg-slate-50/70 text-slate-700 hover:border-slate-300 hover:bg-white'
                          }`}
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggleProjectScope(proj.id)}
                            className="sr-only"
                          />
                          <span className="font-mono">{proj.id}</span>
                        </label>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>

            {formRole !== 'admin' && (() => {
              if (formProjectIds.length === 0) {
                return (
                  <div>
                    <label className="cr-label">
                      {isZh ? '授权报表与图表范围' : 'Report & Chart Scopes'}
                    </label>
                    <div className="rounded-lg border border-dashed border-slate-200 bg-white/70 px-3.5 py-3 text-xs text-slate-500">
                      {isZh
                        ? '请先在上方选择至少一个授权项目，再配置对应的报表与图表范围'
                        : 'Select at least one authorized project above to configure report scopes'}
                    </div>
                  </div>
                );
              }
              const scopeProjects = formProjectIds;
              const allGlobally = formReportScopes.length === 0;
              return (
                <div>
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                    <label className="cr-label !mb-0">
                      {isZh ? '授权报表与图表范围' : 'Report & Chart Scopes'}
                    </label>
                    {!allGlobally && (
                      <button
                        type="button"
                        onClick={() => setFormReportScopes([])}
                        className="cr-accent-text cursor-pointer text-[11px] font-medium hover:underline"
                      >
                        {isZh ? '重置为全部' : 'Reset to All'}
                      </button>
                    )}
                  </div>
                  <div className="divide-y divide-slate-100 rounded-lg border border-slate-200/80 bg-white">
                    {scopeProjects.map((pid) => {
                      const wildcard = `${pid}:*`;
                      const projAll = allGlobally || formReportScopes.includes(wildcard);
                      const specificCount = formReportScopes.filter(
                        (s) => s.startsWith(`${pid}:`) && s !== wildcard,
                      ).length;
                      const items: { key: string; label: string }[] = [
                        { key: DEFAULT_CHARTS_SCOPE, label: isZh ? '默认图表' : 'Default Charts' },
                        ...(projectReports[pid] || []).map((rep) => ({
                          key: rep.name,
                          label: rep.title || rep.name,
                        })),
                      ];
                      return (
                        <div
                          key={pid}
                          className="flex flex-col gap-2 px-3 py-2.5 sm:flex-row sm:items-start sm:gap-3"
                        >
                          <div className="flex shrink-0 items-center justify-between gap-2 pt-0.5 sm:w-36 sm:flex-col sm:items-start sm:gap-1">
                            <span className="font-mono text-[12px] font-semibold text-slate-800">
                              {pid}
                            </span>
                            <span
                              className={`rounded-full px-1.5 py-px text-[11px] font-medium ${
                                projAll
                                  ? 'bg-emerald-50 text-emerald-700'
                                  : specificCount > 0
                                    ? 'bg-indigo-50 text-indigo-700'
                                    : 'bg-slate-100 text-slate-500'
                              }`}
                            >
                              {projAll
                                ? isZh
                                  ? '全部报表'
                                  : 'All'
                                : specificCount > 0
                                  ? isZh
                                    ? `已选 ${specificCount} 项`
                                    : `${specificCount} selected`
                                  : isZh
                                    ? '未授权'
                                    : 'None'}
                            </span>
                          </div>
                          <div className="flex flex-1 flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => toggleProjectAllReports(pid, scopeProjects)}
                              className={`inline-flex cursor-pointer items-center rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors ${
                                projAll
                                  ? 'border-slate-900 bg-slate-900 text-white'
                                  : 'border-slate-200 bg-slate-50/70 text-slate-600 hover:border-slate-300 hover:bg-white'
                              }`}
                            >
                              {isZh ? '全部' : 'All'}
                            </button>
                            {items.map((item) => {
                              const scopeKey = `${pid}:${item.key}`;
                              const checked = !projAll && formReportScopes.includes(scopeKey);
                              return (
                                <label
                                  key={scopeKey}
                                  className={`inline-flex cursor-pointer items-center rounded-md border px-2 py-0.5 text-[11px] transition-colors ${
                                    checked
                                      ? 'cr-accent-pill-active'
                                      : 'border-slate-200 bg-slate-50/70 text-slate-700 hover:border-slate-300 hover:bg-white'
                                  }`}
                                >
                                  <input
                                    type="checkbox"
                                    checked={checked}
                                    onChange={() => toggleReportScope(pid, item.key)}
                                    className="sr-only"
                                  />
                                  <span>{item.label}</span>
                                </label>
                              );
                            })}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })()}

            {userError && (
              <p className="cr-field-error">
                <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                {userError}
              </p>
            )}
          </fieldset>

          <div className="mt-4 border-t border-slate-200/70 pt-3.5">
            {rbacUnlocked ? (
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <button type="submit" disabled={savingUser} className="cr-btn-primary">
                    {editingUserId ? (
                      <Check className="h-3.5 w-3.5" />
                    ) : (
                      <Plus className="h-3.5 w-3.5" />
                    )}
                    {savingUser
                      ? isZh ? '保存中...' : 'Saving...'
                      : editingUserId
                        ? isZh ? '保存修改' : 'Save Changes'
                        : isZh ? '创建成员账号' : 'Create User'}
                  </button>
                  {editingUserId && (
                    <button
                      type="button"
                      disabled={savingUser}
                      onClick={resetUserForm}
                      className="cr-btn-secondary"
                    >
                      {isZh ? '取消编辑' : 'Cancel'}
                    </button>
                  )}
                </div>
                {editingUserId && (
                  <span className="text-[11px] text-slate-500">
                    {isZh
                      ? `正在编辑成员 ${formUsername} 的权限配置`
                      : `Editing permissions for ${formUsername}`}
                  </span>
                )}
              </div>
            ) : (
              renderLockedFooter()
            )}
          </div>
        </form>
      </section>
      )}

      {subTab === 'notify' && (
        <div className="space-y-6">
          {/* Draft Approval Webhook */}
      <section className="cr-card p-6">
        <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
          <div>
            <div className="flex items-center gap-2">
              <Bell className="h-4 w-4 text-slate-500" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isZh ? '草稿审批通知（Webhook）' : 'Draft Approval Notification'}
              </h2>
              <span
                className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                  draftUnlocked
                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/70'
                }`}
              >
                {draftUnlocked ? (isZh ? 'Pro 已解锁' : 'Pro Unlocked') : 'Pro'}
              </span>
            </div>

          </div>
          {hasSavedDraft && (
            <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
              {isZh ? '已配置通知' : 'Configured'}
            </span>
          )}
        </div>

        <form onSubmit={handleSaveDraftNotify} noValidate className="space-y-4">
          <fieldset disabled={!draftUnlocked} className="space-y-4 rounded-xl border border-slate-100 bg-slate-50/40 p-4 disabled:opacity-60">
          <div className="grid gap-4 sm:grid-cols-3">
            <div>
              <label className="cr-label">{isZh ? '通道类型' : 'Channel'}</label>
              <select
                value={draftKind}
                onChange={(e) => setDraftKind(e.target.value)}
                className="cr-input"
              >
                <option value="webhook">{isZh ? '通用 Webhook (JSON)' : 'Generic Webhook'}</option>
                <option value="feishu">{isZh ? '飞书机器人' : 'Feishu'}</option>
                <option value="dingtalk">{isZh ? '钉钉机器人' : 'DingTalk'}</option>
                <option value="wecom">{isZh ? '企业微信机器人' : 'WeCom'}</option>
                <option value="slack">Slack</option>
              </select>
            </div>
            <div className="sm:col-span-2">
              <label className="cr-label">Webhook URL</label>
              <input
                value={draftUrl}
                onChange={(e) => {
                  setDraftUrl(e.target.value);
                  if (draftError) setDraftError('');
                }}
                placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..."
                className="cr-input font-mono"
              />
            </div>
          </div>
          {draftError && (
            <p className="cr-field-error">
              <AlertCircle className="h-3.5 w-3.5 shrink-0" />
              {draftError}
            </p>
          )}
          {draftTestResult && (
            <div
              className={`flex items-start gap-2 rounded-lg border px-3 py-2 text-xs ${
                draftTestResult.ok
                  ? 'border-emerald-200 bg-emerald-50/70 text-emerald-800'
                  : 'border-rose-200 bg-rose-50/70 text-rose-700'
              }`}
            >
              {draftTestResult.ok ? (
                <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
              ) : (
                <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-500" />
              )}
              <span>
                {draftTestResult.ok
                  ? isZh
                    ? '测试审批通知已发送，请在目标群聊/接收端确认。'
                    : 'Test approval notification delivered.'
                  : draftTestResult.error || (isZh ? '发送测试通知失败' : 'Test notification failed')}
              </span>
            </div>
          )}
          </fieldset>
          {draftUnlocked ? (
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <button type="submit" disabled={savingDraft} className="cr-btn-primary">
                {savingDraft ? (isZh ? '保存中...' : 'Saving...') : isZh ? '保存通知配置' : 'Save Notification'}
              </button>
              {hasSavedDraft && (
                <button
                  type="button"
                  disabled={savingDraft || testingDraft}
                  onClick={handleTestDraftNotify}
                  className="cr-btn-secondary"
                >
                  {testingDraft ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Send className="h-3.5 w-3.5 text-slate-500" />
                  )}
                  {testingDraft
                    ? isZh
                      ? '发送中...'
                      : 'Sending...'
                    : isZh
                      ? '发送测试通知'
                      : 'Send Test'}
                </button>
              )}
              {hasSavedDraft && (
                <button
                  type="button"
                  disabled={savingDraft}
                  onClick={handleClearDraftNotify}
                  className="cr-btn-secondary !text-rose-600"
                >
                  {isZh ? '清空通知配置' : 'Clear Notification'}
                </button>
              )}
            </div>
          ) : (
            renderLockedFooter()
          )}
        </form>
      </section>

          {/* Rich Media Push Credentials (SMTP / Feishu App / Slack Bot) */}
      <section className="cr-card p-6">
        <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <Mail className="h-4 w-4 text-indigo-500" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isZh ? '富媒体推送通道凭据' : 'Rich Media Push Credentials'}
              </h2>
              <span
                className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                  mediaUnlocked
                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/70'
                }`}
              >
                {mediaUnlocked ? (isZh ? 'Pro 已解锁' : 'Pro Unlocked') : 'Pro'}
              </span>
            </div>
          </div>
          <span
            className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
              mediaCfg?.chromium_available
                ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                : 'bg-slate-100 text-slate-500 ring-1 ring-slate-200/80'
            }`}
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                mediaCfg?.chromium_available ? 'bg-emerald-500' : 'bg-slate-400'
              }`}
            />
            {mediaCfg?.chromium_available
              ? isZh
                ? 'Headless Chromium 已就绪'
                : 'Headless Chromium Ready'
              : isZh
                ? '未检测到 Chromium'
                : 'Chromium Not Detected'}
          </span>
        </div>

        <form onSubmit={handleSaveMediaPush} noValidate className="space-y-4">
          <fieldset disabled={!mediaUnlocked} className="space-y-5 disabled:opacity-60">
          {/* SMTP */}
          <div className="space-y-3 rounded-xl border border-slate-100 bg-slate-50/40 p-4">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-800">
                {isZh ? '邮件通道 (SMTP)' : 'Email (SMTP)'}
              </span>
              {mediaCfg?.has_smtp_pass && (
                <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700">
                  {isZh ? '密码已加密保存' : 'Password saved'}
                </span>
              )}
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="sm:col-span-2">
                <label className="cr-label">SMTP Host</label>
                <input
                  value={smtpHost}
                  onChange={(e) => setSmtpHost(e.target.value)}
                  placeholder="smtp.exmail.qq.com"
                  className="cr-input font-mono !text-xs"
                />
              </div>
              <div>
                <label className="cr-label">{isZh ? '端口' : 'Port'}</label>
                <input
                  value={smtpPort}
                  onChange={(e) => setSmtpPort(e.target.value)}
                  placeholder="587"
                  className="cr-input font-mono !text-xs"
                />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              <div>
                <label className="cr-label">{isZh ? 'SMTP 账号' : 'SMTP User'}</label>
                <input
                  value={smtpUser}
                  onChange={(e) => setSmtpUser(e.target.value)}
                  placeholder="reports@company.com"
                  className="cr-input font-mono !text-xs"
                />
              </div>
              <div>
                <label className="cr-label">{isZh ? '发件人地址 (From)' : 'From Address'}</label>
                <input
                  value={smtpFrom}
                  onChange={(e) => setSmtpFrom(e.target.value)}
                  placeholder="Chartrun <reports@company.com>"
                  className="cr-input font-mono !text-xs"
                />
              </div>
              <div>
                <label className="cr-label">{isZh ? 'SMTP 密码 / 授权码' : 'SMTP Password'}</label>
                <input
                  type="password"
                  value={smtpPass}
                  onChange={(e) => setSmtpPass(e.target.value)}
                  placeholder={
                    mediaCfg?.has_smtp_pass
                      ? isZh
                        ? '留空保留原密码'
                        : 'Leave blank to keep'
                      : '••••••••'
                  }
                  className="cr-input font-mono !text-xs"
                />
              </div>
            </div>
          </div>

          {/* Feishu & Slack */}
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-3 rounded-xl border border-slate-100 bg-slate-50/40 p-4">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-slate-800">
                  {isZh ? '飞书应用' : 'Feishu App'}
                </span>
                {mediaCfg?.has_feishu_app_secret && (
                  <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700">
                    {isZh ? 'Secret 已保存' : 'Secret saved'}
                  </span>
                )}
              </div>
              <div>
                <label className="cr-label">App ID</label>
                <input
                  value={feishuAppId}
                  onChange={(e) => setFeishuAppId(e.target.value)}
                  placeholder="cli_xxxxxxxx"
                  className="cr-input font-mono !text-xs"
                />
              </div>
              <div>
                <label className="cr-label">App Secret</label>
                <input
                  type="password"
                  value={feishuAppSecret}
                  onChange={(e) => setFeishuAppSecret(e.target.value)}
                  placeholder={
                    mediaCfg?.has_feishu_app_secret
                      ? isZh
                        ? '留空保留原 Secret'
                        : 'Leave blank to keep'
                      : '••••••••'
                  }
                  className="cr-input font-mono !text-xs"
                />
              </div>
            </div>

            <div className="space-y-3 rounded-xl border border-slate-100 bg-slate-50/40 p-4">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-slate-800">
                  Slack Bot
                </span>
                {mediaCfg?.has_slack_bot_token && (
                  <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700">
                    {isZh ? 'Token 已保存' : 'Token saved'}
                  </span>
                )}
              </div>
              <div>
                <label className="cr-label">Bot User OAuth Token</label>
                <input
                  type="password"
                  value={slackBotToken}
                  onChange={(e) => setSlackBotToken(e.target.value)}
                  placeholder={
                    mediaCfg?.has_slack_bot_token
                      ? isZh
                        ? '留空保留原 Token'
                        : 'Leave blank to keep'
                      : 'xoxb-...'
                  }
                  className="cr-input font-mono !text-xs"
                />
                <p className="mt-1.5 text-[12px] text-slate-500">
                  {isZh
                    ? '需授予 chat:write 与 files:write 权限以发送图表附件。'
                    : 'Requires chat:write and files:write scopes for chart attachments.'}
                </p>
              </div>
            </div>
          </div>

          {mediaError && (
            <p className="cr-field-error">
              <AlertCircle className="h-3.5 w-3.5 shrink-0" />
              {mediaError}
            </p>
          )}

          </fieldset>
          {mediaUnlocked ? (
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <button type="submit" disabled={savingMedia} className="cr-btn-primary">
                {savingMedia
                  ? isZh
                    ? '保存中...'
                    : 'Saving...'
                  : isZh
                    ? '保存推送凭据'
                    : 'Save Push Credentials'}
              </button>
              {hasSavedMedia && (
                <button
                  type="button"
                  disabled={savingMedia}
                  onClick={handleClearMediaPush}
                  className="cr-btn-secondary !text-rose-600"
                >
                  {isZh ? '清空凭据' : 'Clear Credentials'}
                </button>
              )}
            </div>
          ) : (
            renderLockedFooter()
          )}
        </form>
      </section>
        </div>
      )}

      {subTab === 'byok' && (
        <div className="space-y-6">
          {/* 1. AI Anomaly Attribution (BYOK API or Local CLI via agentshim) */}
          <section className="cr-card p-6">
            <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <Sparkles className="h-4 w-4 text-amber-500" />
                  <h2 className="text-[14px] font-semibold text-slate-900">
                    {isZh ? 'AI 异常归因（BYOK / 本地 CLI）' : 'AI Anomaly Attribution (BYOK / Local CLI)'}
                  </h2>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      byokUnlocked
                        ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                        : 'bg-amber-50 text-amber-700 ring-1 ring-amber-200/70'
                    }`}
                  >
                    {byokUnlocked ? (isZh ? 'Pro 已解锁' : 'Pro Unlocked') : 'Pro'}
                  </span>
                </div>
              </div>
              {byokCfg?.enabled && (
                <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                  {byokCfg.mode === 'cli'
                    ? isZh
                      ? `本地 CLI · ${byokCfg.cli_engine}`
                      : `Local CLI · ${byokCfg.cli_engine}`
                    : isZh
                      ? 'API Key 已加密保存'
                      : 'API Key saved'}
                </span>
              )}
            </div>

            <form onSubmit={handleSaveBYOK} noValidate className="space-y-4">
              <fieldset disabled={!byokUnlocked} className="space-y-4 rounded-xl border border-slate-100 bg-slate-50/40 p-4 disabled:opacity-60">
                {/* Mode Switcher */}
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="inline-flex rounded-lg border border-slate-200/90 bg-white p-0.5">
                    <button
                      type="button"
                      onClick={() => {
                        setByokMode('api');
                        setByokError('');
                        setByokTestResult(null);
                      }}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                        byokMode === 'api'
                          ? 'bg-slate-900 text-white shadow-xs'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      {isZh ? 'BYOK API（OpenAI 兼容）' : 'BYOK API (OpenAI-compatible)'}
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setByokMode('cli');
                        setByokError('');
                        setByokTestResult(null);
                        if (!byokCliEngine) {
                          const firstAvail = cliEngines.find((eng) => eng.available) || cliEngines[0];
                          if (firstAvail) setByokCliEngine(firstAvail.engine);
                        }
                      }}
                      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                        byokMode === 'cli'
                          ? 'bg-slate-900 text-white shadow-xs'
                          : 'text-slate-600 hover:text-slate-900'
                      }`}
                    >
                      <Terminal className="h-3.5 w-3.5" />
                      {isZh ? '本地 CLI（agentshim）' : 'Local CLI (agentshim)'}
                    </button>
                  </div>
                </div>

                {byokMode === 'api' ? (
                  <div className="grid gap-4 md:grid-cols-3">
                    <div>
                      <label className="cr-label">API Base URL</label>
                      <input
                        value={byokBaseUrl}
                        onChange={(e) => {
                          setByokBaseUrl(e.target.value);
                          if (byokError) setByokError('');
                        }}
                        placeholder="https://api.openai.com/v1"
                        className="cr-input font-mono !text-xs"
                      />
                    </div>
                    <div>
                      <label className="cr-label">{isZh ? '模型名称' : 'Model'}</label>
                      <input
                        value={byokModel}
                        onChange={(e) => {
                          setByokModel(e.target.value);
                          if (byokError) setByokError('');
                        }}
                        placeholder="gpt-4o-mini / deepseek-chat"
                        className="cr-input font-mono !text-xs"
                      />
                    </div>
                    <div>
                      <label className="cr-label">{isZh ? 'API Key（本地加密存储）' : 'API Key (encrypted at rest)'}</label>
                      <input
                        type="password"
                        value={byokApiKey}
                        onChange={(e) => {
                          setByokApiKey(e.target.value);
                          if (byokError) setByokError('');
                        }}
                        placeholder={
                          byokCfg?.has_api_key
                            ? isZh
                              ? '已配置密钥，留空保留原值'
                              : 'Configured; leave blank to keep'
                            : 'sk-...'
                        }
                        className="cr-input font-mono !text-xs"
                      />
                    </div>
                  </div>
                ) : (
                  <div className="space-y-3">
                    {!localAgentEnabled && (
                      <div className="flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50/70 px-3 py-2 text-xs text-amber-800">
                        <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600" />
                        <span>
                          {isZh
                            ? '当前服务未启用本地 CLI（可能设置了 CHARTRUN_DISABLE_LOCAL_AGENT=1 或未在宿主机安装 CLI）。'
                            : 'Local CLI execution is currently disabled on this server.'}
                        </span>
                      </div>
                    )}
                    <div className="grid gap-4 md:grid-cols-2">
                      <div>
                        <label className="cr-label">{isZh ? '本地 CLI 引擎' : 'Local CLI Engine'}</label>
                        <select
                          value={byokCliEngine}
                          onChange={(e) => {
                            setByokCliEngine(e.target.value);
                            setByokCliModel('');
                            if (byokError) setByokError('');
                          }}
                          className="cr-input !text-xs"
                        >
                          <option value="">{isZh ? '请选择 CLI 引擎...' : 'Select CLI engine...'}</option>
                          {cliEngines.map((eng) => (
                            <option key={eng.engine} value={eng.engine}>
                              {eng.name} ({eng.engine}) — {eng.available ? (isZh ? '已就绪' : 'Available') : isZh ? '未检测到' : 'Not installed'}
                            </option>
                          ))}
                          {byokCliEngine && !cliEngines.some((e) => e.engine === byokCliEngine) && (
                            <option value={byokCliEngine}>{byokCliEngine}</option>
                          )}
                        </select>
                      </div>
                      <div>
                        <label className="cr-label">
                          {isZh ? '指定模型（可选）' : 'Model Override (Optional)'}
                        </label>
                        <input
                          value={byokCliModel}
                          onChange={(e) => {
                            setByokCliModel(e.target.value);
                            if (byokError) setByokError('');
                          }}
                          list="byok-cli-models"
                          placeholder={
                            selectedCliEngineInfo?.default_model
                              ? isZh
                                ? `留空使用默认（${selectedCliEngineInfo.default_model}）`
                                : `Default (${selectedCliEngineInfo.default_model})`
                              : isZh
                                ? '留空使用 CLI 默认模型'
                                : 'Leave blank for CLI default'
                          }
                          className="cr-input font-mono !text-xs"
                        />
                        {selectedCliEngineInfo?.models && selectedCliEngineInfo.models.length > 0 && (
                          <datalist id="byok-cli-models">
                            {selectedCliEngineInfo.models
                              .filter((m) => m.value && m.value !== '__default__')
                              .map((m) => (
                                <option key={m.value} value={m.value}>
                                  {m.label}
                                </option>
                              ))}
                          </datalist>
                        )}
                      </div>
                    </div>
                  </div>
                )}

                {byokError && (
                  <p className="cr-field-error">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                    {byokError}
                  </p>
                )}
                {byokTestResult && (
                  <div
                    className={`flex items-start gap-2 rounded-lg border px-3 py-2 text-xs ${
                      byokTestResult.ok
                        ? 'border-emerald-200 bg-emerald-50/70 text-emerald-800'
                        : 'border-rose-200 bg-rose-50/70 text-rose-700'
                    }`}
                  >
                    {byokTestResult.ok ? (
                      <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
                    ) : (
                      <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-500" />
                    )}
                    <div className="min-w-0">
                      {byokTestResult.ok ? (
                        <>
                          <span className="font-medium">
                            {isZh
                              ? `模型响应正常（${byokTestResult.latency_ms ?? 0} ms）`
                              : `Model reachable (${byokTestResult.latency_ms ?? 0} ms)`}
                          </span>
                          {byokTestResult.reply && (
                            <p className="mt-0.5 text-[12px] text-emerald-700/90">{byokTestResult.reply}</p>
                          )}
                        </>
                      ) : (
                        <span>{byokTestResult.error || (isZh ? '连通测试失败' : 'Test failed')}</span>
                      )}
                    </div>
                  </div>
                )}
              </fieldset>
              {byokUnlocked ? (
                <div className="flex flex-wrap items-center gap-2 pt-1">
                  <button type="submit" disabled={savingByok} className="cr-btn-primary">
                    {savingByok
                      ? isZh
                        ? '保存中...'
                        : 'Saving...'
                      : byokMode === 'cli'
                        ? isZh
                          ? '保存本地 CLI 配置'
                          : 'Save Local CLI Settings'
                        : isZh
                          ? '保存 BYOK 配置'
                          : 'Save BYOK Settings'}
                  </button>
                  {hasSavedByok && (
                    <button
                      type="button"
                      disabled={savingByok || testingByok}
                      onClick={handleTestBYOK}
                      className="cr-btn-secondary"
                    >
                      {testingByok ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <Zap className="h-3.5 w-3.5 text-amber-500" />
                      )}
                      {testingByok ? (isZh ? '测试中...' : 'Testing...') : isZh ? '测试连通性' : 'Test Model'}
                    </button>
                  )}
                  {hasSavedByok && (
                    <button
                      type="button"
                      disabled={savingByok}
                      onClick={handleClearBYOK}
                      className="cr-btn-secondary !text-rose-600"
                    >
                      {isZh ? '清空配置' : 'Clear Settings'}
                    </button>
                  )}
                </div>
              ) : (
                renderLockedFooter()
              )}
            </form>
          </section>

          {/* 2. Shared CLI Builder Policy (Quota & Model Whitelist) */}
          <section className="cr-card p-6">
            <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <Terminal className="h-4 w-4 text-slate-600" />
                  <h2 className="text-[14px] font-semibold text-slate-900">
                    {isZh ? '共享 CLI 编排策略（agentshim）' : 'Shared CLI Builder Policy (agentshim)'}
                  </h2>
                  <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
                    {isZh ? '全局生效' : 'Global'}
                  </span>
                </div>
              </div>
              <span
                className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                  localAgentEnabled && availableCliCount > 0
                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    : 'bg-slate-100 text-slate-500 ring-1 ring-slate-200/80'
                }`}
              >
                <span
                  className={`h-1.5 w-1.5 rounded-full ${
                    localAgentEnabled && availableCliCount > 0 ? 'bg-emerald-500' : 'bg-slate-400'
                  }`}
                />
                {localAgentEnabled
                  ? isZh
                    ? `检测到 ${availableCliCount} 个可用 CLI`
                    : `${availableCliCount} CLI(s) ready`
                  : isZh
                    ? '本地 CLI 未启用'
                    : 'Local CLI disabled'}
              </span>
            </div>

            <form onSubmit={handleSavePolicy} noValidate className="space-y-4">
              <div className="space-y-4">
                {/* Quota Row */}
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200/70 bg-slate-50/40 px-4 py-3">
                  <div className="flex flex-wrap items-baseline gap-2">
                    <label className="text-xs font-semibold text-slate-800">
                      {isZh ? '非管理员每日配额（次/天）' : 'Non-Admin Daily Quota'}
                    </label>
                    <span className="text-[11px] text-slate-500">
                      {isZh ? '0 为不限制，管理员不受限' : '0 = unlimited, admins exempt'}
                    </span>
                  </div>
                  <input
                    type="number"
                    min={0}
                    step={1}
                    value={policyQuota}
                    onChange={(e) => {
                      setPolicyQuota(e.target.value);
                      if (policyError) setPolicyError('');
                    }}
                    placeholder="0"
                    className="cr-input !h-8 !w-28 text-right font-mono !text-xs"
                  />
                </div>

                {/* Agent + Model Whitelist Picker */}
                <div className="space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-semibold text-slate-800">
                        {isZh ? '允许使用的 Agent 与模型' : 'Allowed Agents & Models'}
                      </span>
                      <span
                        className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                          policyModels.length > 0
                            ? 'bg-indigo-50 text-indigo-700 ring-1 ring-indigo-200/70'
                            : 'bg-slate-100 text-slate-500'
                        }`}
                      >
                        {policyModels.length > 0
                          ? isZh
                            ? `已选 ${policyModels.length} 项`
                            : `${policyModels.length} selected`
                          : isZh
                            ? '未限制'
                            : 'Unlimited'}
                      </span>
                    </div>
                    {policyModels.length > 0 && (
                      <button
                        type="button"
                        onClick={() => setPolicyModels([])}
                        className="cursor-pointer text-[11px] font-medium text-slate-500 transition-colors hover:text-rose-600"
                      >
                        {isZh ? '清空已选' : 'Clear all'}
                      </button>
                    )}
                  </div>

                  {policyAgentGroups.length > 0 ? (
                    <div className="overflow-hidden rounded-xl border border-slate-200/80 bg-white">
                      <div className="grid divide-y divide-slate-100 md:grid-cols-[200px_1fr] md:divide-x md:divide-y-0">
                        {/* Left: Agent List */}
                        <div className="space-y-1 bg-slate-50/50 p-2">
                          {policyAgentGroups.map((group) => {
                            const isActive = activePolicyGroup?.engine === group.engine;
                            const selectedCount = group.models.filter((m) =>
                              isEngineModelSelected(group.engine, m.value, policyModels),
                            ).length;
                            const extraCustomCount = policyModels.filter((entry) => {
                              const lower = entry.toLowerCase();
                              const prefix = `${group.engine.toLowerCase()}:`;
                              if (!lower.startsWith(prefix)) return false;
                              const mod = lower.slice(prefix.length);
                              return !group.models.some((m) => m.value.toLowerCase() === mod);
                            }).length;
                            const totalCount = selectedCount + extraCustomCount;
                            return (
                              <button
                                key={group.engine}
                                type="button"
                                onClick={() => setActivePolicyAgent(group.engine)}
                                className={`flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                                  isActive
                                    ? 'bg-white font-semibold text-slate-900 shadow-xs ring-1 ring-slate-200/80'
                                    : 'text-slate-600 hover:bg-white/70 hover:text-slate-900'
                                }`}
                              >
                                <span className="flex min-w-0 items-center gap-2">
                                  <span
                                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                                      group.available ? 'bg-emerald-500' : 'bg-slate-300'
                                    }`}
                                  />
                                  <span className="truncate">{group.name}</span>
                                </span>
                                {totalCount > 0 && (
                                  <span className="cr-accent-bg shrink-0 rounded-full px-1.5 py-px font-mono text-[11px] font-medium">
                                    {totalCount}
                                  </span>
                                )}
                              </button>
                            );
                          })}
                        </div>

                        {/* Right: Models for Active Agent */}
                        {activePolicyGroup && (() => {
                          const modelValues = activePolicyGroup.models.map((m) => m.value);
                          const allSelected =
                            modelValues.length > 0 &&
                            modelValues.every((mv) =>
                              isEngineModelSelected(activePolicyGroup.engine, mv, policyModels),
                            );
                          return (
                            <div className="flex flex-col">
                              <div className="flex items-center justify-between gap-2 border-b border-slate-100 px-3.5 py-2.5">
                                <div className="flex items-center gap-2">
                                  <span className="text-xs font-semibold text-slate-800">
                                    {activePolicyGroup.name}
                                  </span>
                                  <span className="font-mono text-[11px] text-slate-500">
                                    {isZh
                                      ? `${activePolicyGroup.models.length} 个模型`
                                      : `${activePolicyGroup.models.length} models`}
                                  </span>
                                </div>
                                {modelValues.length > 0 && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      toggleAllModelsForEngine(activePolicyGroup.engine, modelValues)
                                    }
                                    className="cr-accent-text cursor-pointer text-[11px] font-medium hover:underline"
                                  >
                                    {allSelected
                                      ? isZh
                                        ? '取消全选'
                                        : 'Deselect all'
                                      : isZh
                                        ? '全选'
                                        : 'Select all'}
                                  </button>
                                )}
                              </div>

                              <div className="flex-1 p-3.5">
                                {activePolicyGroup.models.length > 0 ? (
                                  <div className="grid max-h-56 gap-2 overflow-y-auto pr-0.5 sm:grid-cols-2 lg:grid-cols-3">
                                    {activePolicyGroup.models.map((m) => {
                                      const checked = isEngineModelSelected(
                                        activePolicyGroup.engine,
                                        m.value,
                                        policyModels,
                                      );
                                      return (
                                        <button
                                          key={m.value}
                                          type="button"
                                          onClick={() =>
                                            togglePolicyEngineModel(activePolicyGroup.engine, m.value)
                                          }
                                          title={m.value}
                                          className={`flex cursor-pointer items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left transition-colors ${
                                            checked
                                              ? 'border-indigo-500/80 bg-indigo-50/70 text-indigo-950'
                                              : 'border-slate-200/90 bg-white text-slate-700 hover:border-slate-300 hover:bg-slate-50/60'
                                          }`}
                                        >
                                          <span
                                            className={`flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border ${
                                              checked
                                                ? 'cr-accent-pill-active'
                                                : 'border-slate-300 bg-white'
                                            }`}
                                          >
                                            {checked && <Check className="h-2.5 w-2.5 stroke-[3]" />}
                                          </span>
                                          <span className="truncate font-mono text-[12px]">
                                            {m.value}
                                          </span>
                                        </button>
                                      );
                                    })}
                                  </div>
                                ) : (
                                  <p className="py-4 text-center text-xs text-slate-500">
                                    {isZh
                                      ? '未探测到模型列表，可在下方手动添加'
                                      : 'No models detected; add manually below'}
                                  </p>
                                )}
                              </div>

                              <div className="flex items-center gap-2 border-t border-slate-100 bg-slate-50/40 px-3 py-2">
                                <input
                                  value={customPolicyModel}
                                  onChange={(e) => setCustomPolicyModel(e.target.value)}
                                  onKeyDown={(e) => {
                                    if (e.key === 'Enter') {
                                      e.preventDefault();
                                      handleAddCustomPolicyModel();
                                    }
                                  }}
                                  placeholder={
                                    isZh
                                      ? `手动添加 ${activePolicyGroup.name} 模型 ID...`
                                      : `Add custom ${activePolicyGroup.name} model ID...`
                                  }
                                  className="h-7 flex-1 rounded-md border border-slate-200 bg-white px-2.5 font-mono text-[12px] text-slate-800 outline-none placeholder:text-slate-500 focus:border-indigo-400"
                                />
                                <button
                                  type="button"
                                  disabled={!customPolicyModel.trim()}
                                  onClick={handleAddCustomPolicyModel}
                                  className="cr-btn-sm !h-7 !px-2.5 !text-[11px] disabled:opacity-40"
                                >
                                  <Plus className="h-3 w-3" />
                                  {isZh ? '添加' : 'Add'}
                                </button>
                              </div>
                            </div>
                          );
                        })()}
                      </div>
                    </div>
                  ) : (
                    <div className="flex items-center gap-2 rounded-xl border border-slate-200/80 bg-slate-50/40 p-3">
                      <input
                        value={customPolicyModel}
                        onChange={(e) => setCustomPolicyModel(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            handleAddCustomPolicyModel();
                          }
                        }}
                        placeholder={isZh ? '输入模型 ID（如 claude-sonnet-4-6）' : 'Enter model ID...'}
                        className="cr-input !h-8 flex-1 font-mono !text-xs"
                      />
                      <button
                        type="button"
                        disabled={!customPolicyModel.trim()}
                        onClick={handleAddCustomPolicyModel}
                        className="cr-btn-sm !h-8"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        {isZh ? '添加' : 'Add'}
                      </button>
                    </div>
                  )}

                  {/* Selected Whitelist Tags */}
                  {policyModels.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                      {policyModels.map((entry) => {
                        const colonIdx = entry.indexOf(':');
                        const engId = colonIdx >= 0 ? entry.slice(0, colonIdx) : '';
                        const modelId = colonIdx >= 0 ? entry.slice(colonIdx + 1) : entry;
                        const agentLabel = engId
                          ? engineNameMap.get(engId.toLowerCase()) || engId
                          : '';
                        return (
                          <span
                            key={entry}
                            className="inline-flex items-center gap-1 rounded-md border border-indigo-200/80 bg-indigo-50/60 px-2 py-0.5 text-[11px] text-indigo-950"
                          >
                            {agentLabel && (
                              <>
                                <span className="font-medium text-indigo-600">{agentLabel}</span>
                                <span className="text-indigo-300">/</span>
                              </>
                            )}
                            <span className="font-mono">{modelId}</span>
                            <button
                              type="button"
                              onClick={() => removePolicyEntry(entry)}
                              className="ml-0.5 cursor-pointer rounded p-0.5 text-indigo-400 transition-colors hover:bg-indigo-100 hover:text-indigo-700"
                              aria-label={`Remove ${entry}`}
                            >
                              <X className="h-2.5 w-2.5" />
                            </button>
                          </span>
                        );
                      })}
                    </div>
                  )}
                </div>

                {policyError && (
                  <p className="cr-field-error">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                    {policyError}
                  </p>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2 pt-1">
                <button type="submit" disabled={savingPolicy} className="cr-btn-primary">
                  {savingPolicy
                    ? isZh
                      ? '保存中...'
                      : 'Saving...'
                    : isZh
                      ? '保存 CLI 策略'
                      : 'Save CLI Policy'}
                </button>
                {hasSavedPolicy && (
                  <button
                    type="button"
                    disabled={savingPolicy}
                    onClick={handleResetPolicy}
                    className="cr-btn-secondary !text-rose-600"
                  >
                    {isZh ? '恢复不限制' : 'Reset to Unlimited'}
                  </button>
                )}
              </div>
            </form>
          </section>
        </div>
      )}

      {subTab === 'audit' && (
        <AuditLogsPage
          embedded
          activeProject={activeProject}
          projects={projects}
          licenseStatus={licenseStatus}
          onGoToLicense={onGoToLicense}
          onNotify={onNotify}
        />
      )}
    </div>
  );
}
