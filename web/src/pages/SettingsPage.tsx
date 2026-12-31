import { useEffect, useState } from 'react';
import {
  AlertCircle,
  Award,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  EyeOff,
  KeyRound,
  Laptop,
  Plus,
  RefreshCw,
  Shield,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import {
  api,
  LicenseStatus,
  MCPAgentsResponse,
  MCPAgentStatus,
  MCPConfigInfo,
  MCPTokenItem,
  PIIRuleConfig,
  UIPrefs,
} from '../api';
import { PageHeader } from '../components/PageHeader';
import { formatEdition, useI18n } from '../i18n';

export type SettingsTab = 'mcp' | 'pii' | 'license';

interface SettingsPageProps {
  activeProject: string;
  activeTab?: SettingsTab;
  onTabChange?: (tab: SettingsTab) => void;
  tokens: MCPTokenItem[];
  piiConfig: PIIRuleConfig;
  mcpConfigInfo: MCPConfigInfo | null;
  mcpAgents: MCPAgentStatus[];
  mcpAgentsAvailable: boolean;
  licenseStatus: LicenseStatus;
  uiPrefs: UIPrefs;
  onRefreshAll: () => Promise<void>;
  onRefreshMcpAgents: () => Promise<void>;
  onMcpAgentsUpdated: (items: MCPAgentStatus[]) => void;
  onPiiUpdated: (cfg: PIIRuleConfig) => void;
  onLicenseUpdated: (lic: LicenseStatus) => void;
  onUIPrefsUpdated: (prefs: UIPrefs) => void;
  onNotify: (msg: string) => void;
}

const PII_HINT_ZH_LABELS: Record<string, string> = {
  phone: '手机号',
  mobile: '手机',
  tel: '电话',
  email: '邮箱',
  mail: '邮件',
  id_card: '身份证',
  id_number: '证件号',
  ssn: '社保号',
  passport: '护照',
  address: '地址',
  password: '密码',
  passwd: '口令',
  secret: '密钥',
  token: '令牌',
  api_key: 'API 密钥',
  bank_card: '银行卡',
  credit_card: '信用卡',
  iban: '国际银行账号',
  real_name: '真实姓名',
  full_name: '全名',
  wechat: '微信',
  wechat_id: '微信号',
  wx: '微信',
  alipay: '支付宝',
  salary: '薪资',
  birthday: '生日',
  tax_no: '税号',
  open_id: 'OpenID',
  union_id: 'UnionID',
  cvv: '安全码',
};

// Role scope: System Admin (`settings:system`) — global MCP config & project-scoped remote tokens, PII rules, Pro license.
export function SettingsPage({
  activeProject,
  activeTab,
  onTabChange,
  tokens,
  piiConfig,
  mcpConfigInfo,
  mcpAgents,
  mcpAgentsAvailable,
  licenseStatus,
  uiPrefs,
  onRefreshAll,
  onRefreshMcpAgents,
  onMcpAgentsUpdated,
  onPiiUpdated,
  onLicenseUpdated,
  onUIPrefsUpdated,
  onNotify,
}: SettingsPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const [localTab, setLocalTab] = useState<SettingsTab>(activeTab || 'mcp');
  const [pendingTab, setPendingTab] = useState<SettingsTab | null>(null);
  const subTab = activeTab ?? localTab;
  const applySubTab = (next: SettingsTab) => {
    setPendingTab(null);
    setLocalTab(next);
    onTabChange?.(next);
  };

  // MCP & Tokens state
  const [newRawToken, setNewRawToken] = useState('');
  const [mcpClientTab, setMcpClientTab] = useState<'json' | 'codex'>('json');
  const [mcpMode, setMcpMode] = useState<'local' | 'remote'>('local');
  const [copiedKey, setCopiedKey] = useState('');
  const [scanningAgents, setScanningAgents] = useState(false);
  const [busyAgentId, setBusyAgentId] = useState('');
  const [showOtherAgents, setShowOtherAgents] = useState(false);

  // PII state
  const [newPiiHint, setNewPiiHint] = useState('');

  // License activation & UI prefs state
  const [licenseKeyInput, setLicenseKeyInput] = useState('');
  const [pubKeyInput, setPubKeyInput] = useState('');
  const [savingLicense, setSavingLicense] = useState(false);
  const [licenseError, setLicenseError] = useState('');
  const [savingUiPrefs, setSavingUiPrefs] = useState(false);

  const hasUnsavedChanges =
    (subTab === 'pii' && newPiiHint.trim() !== '') ||
    (subTab === 'license' && (licenseKeyInput.trim() !== '' || pubKeyInput.trim() !== ''));

  useEffect(() => {
    if (!hasUnsavedChanges) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [hasUnsavedChanges]);

  const setSubTab = (next: SettingsTab) => {
    if (next === subTab) return;
    if (hasUnsavedChanges) {
      setPendingTab(next);
      return;
    }
    applySubTab(next);
  };

  const handleToggleHideProUI = async () => {
    if (uiPrefs.locked_by_env || savingUiPrefs) return;
    setSavingUiPrefs(true);
    try {
      const nextVal = !uiPrefs.hide_pro_ui;
      const saved = await api<UIPrefs>('/api/v1/settings/ui', {
        method: 'PUT',
        body: JSON.stringify({ hide_pro_ui: nextVal }),
      });
      onUIPrefsUpdated(saved);
      onNotify(
        saved.hide_pro_ui
          ? isZh
            ? '已隐藏未解锁的 Pro 功能入口'
            : 'Unlicensed Pro UI entries hidden'
          : isZh
            ? '已恢复显示 Pro 功能入口'
            : 'Pro UI entries restored',
      );
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSavingUiPrefs(false);
    }
  };

  const handleScanAgents = async () => {
    setScanningAgents(true);
    try {
      await onRefreshMcpAgents();
    } finally {
      setScanningAgents(false);
    }
  };

  const handleInstallAgent = async (id: string, displayName?: string) => {
    setBusyAgentId(id);
    try {
      const res = await api<MCPAgentsResponse>('/api/v1/mcp/agents/install', {
        method: 'POST',
        body: JSON.stringify({ id }),
      });
      if (res.items) onMcpAgentsUpdated(res.items);
      if (id === 'all') {
        const cnt = res.updated?.length || 0;
        onNotify(
          cnt > 0
            ? isZh
              ? `已自动安装/更新 ${cnt} 个客户端的 Chartrun MCP 配置`
              : `Installed/updated Chartrun MCP for ${cnt} client(s)`
            : isZh
              ? '所有已检测客户端均为最新配置'
              : 'All detected clients are already up to date',
        );
      } else {
        onNotify(
          isZh
            ? `已更新 ${displayName || id} 的 Chartrun MCP 配置（重启客户端后生效）`
            : `Updated Chartrun MCP config for ${displayName || id}`,
        );
      }
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusyAgentId('');
    }
  };

  const handleUninstallAgent = async (id: string, displayName: string) => {
    setBusyAgentId(id);
    try {
      const res = await api<MCPAgentsResponse>('/api/v1/mcp/agents/uninstall', {
        method: 'POST',
        body: JSON.stringify({ id }),
      });
      if (res.items) onMcpAgentsUpdated(res.items);
      onNotify(
        isZh
          ? `已从 ${displayName} 移除 Chartrun MCP 配置`
          : `Removed Chartrun MCP from ${displayName}`,
      );
    } catch (e) {
      onNotify((e as Error).message);
    } finally {
      setBusyAgentId('');
    }
  };

  const handleIssueToken = async () => {
    try {
      const res = await api<{ raw_token: string }>('/api/v1/tokens', {
        method: 'POST',
        body: JSON.stringify({ name: `${activeProject}-agent-mcp`, ttl_hours: 168 }),
      });
      setNewRawToken(res.raw_token);
      await onRefreshAll();
    } catch (e) {
      onNotify((e as Error).message);
    }
  };

  const handleRevokeToken = async (id: string) => {
    try {
      await api(`/api/v1/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' });
      await onRefreshAll();
    } catch (e) {
      onNotify((e as Error).message);
    }
  };

  const handleSavePIIRules = async (updated: PIIRuleConfig) => {
    try {
      const saved = await api<PIIRuleConfig>('/api/v1/security/pii', {
        method: 'PUT',
        body: JSON.stringify(updated),
      });
      onPiiUpdated(saved);
      onNotify(t('settings.notifyPiiSaved'));
    } catch (e) {
      onNotify((e as Error).message);
    }
  };

  const handleSaveLicense = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!licenseKeyInput.trim()) {
      setLicenseError(t('validation.licenseKeyRequired'));
      return;
    }
    setLicenseError('');
    setSavingLicense(true);
    try {
      const status = await api<LicenseStatus>('/api/v1/license', {
        method: 'PUT',
        body: JSON.stringify({
          license_key: licenseKeyInput.trim(),
          public_key: licenseStatus.builtin_pubkey ? undefined : pubKeyInput.trim() || undefined,
        }),
      });
      onLicenseUpdated(status);
      setLicenseKeyInput('');
      onNotify(status.licensed ? t('settings.notifyLicenseActivated') : t('settings.notifyLicenseUpdated'));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSavingLicense(false);
    }
  };

  const copyText = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      setTimeout(() => setCopiedKey(''), 1800);
    } catch {
      onNotify(t('common.copyFailed'));
    }
  };

  const buildMCPSnippet = () => {
    const bin = mcpConfigInfo?.binary_path || 'chartrun';
    const ws = mcpConfigInfo?.workspace_dir || '~/.chartrun/workspace';
    const db = mcpConfigInfo?.db_path || '~/.chartrun/chartrun.db';
    const srvUrl = mcpConfigInfo?.public_url || window.location.origin;
    const tok = newRawToken || 'chrt_ro_REPLACE_WITH_TOKEN';
    const args =
      mcpMode === 'remote'
        ? ['mcp', '--workspace', ws, '--server', srvUrl, '--token', tok]
        : ['mcp', '--workspace', ws, '--db', db];

    if (mcpClientTab === 'codex') {
      const indented = args.map((a) => `  ${JSON.stringify(a)},`).join('\n');
      return `[mcp_servers.chartrun]\ncommand = ${JSON.stringify(bin)}\nargs = [\n${indented}\n]`;
    }
    return JSON.stringify({ mcpServers: { chartrun: { command: bin, args } } }, null, 2);
  };

  const tabClass = (active: boolean) =>
    `inline-flex cursor-pointer items-center gap-1.5 border-b-2 pb-2.5 text-[13px] font-medium transition-colors ${
      active
        ? 'border-[var(--cr-accent)] text-slate-900'
        : 'border-transparent text-slate-500 hover:text-slate-800'
    }`;

  const primaryAgents = mcpAgents.filter(
    (a) => a.detected || a.status === 'installed' || a.status === 'outdated',
  );
  const otherAgents = mcpAgents.filter(
    (a) => !a.detected && a.status === 'not_detected',
  );
  const installedCount = mcpAgents.filter((a) => a.status === 'installed').length;
  const outdatedCount = mcpAgents.filter((a) => a.status === 'outdated').length;
  const actionableCount = primaryAgents.filter(
    (a) => a.status === 'outdated' || a.status === 'not_installed',
  ).length;

  const renderAgentRow = (agent: MCPAgentStatus) => {
    const busy = busyAgentId === agent.id || busyAgentId === 'all';
    const outdatedTip =
      agent.reason === 'binary_mismatch'
        ? isZh
          ? `配置中的二进制路径 (${agent.current_command || '-'}) 与当前运行实例不一致`
          : `Configured binary (${agent.current_command || '-'}) differs from current instance`
        : isZh
          ? '配置中的工作区或数据库路径与当前运行实例不一致'
          : 'Configured workspace/DB arguments differ from current instance';

    return (
      <div
        key={agent.id}
        className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs hover:bg-slate-50/60"
      >
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold text-slate-900">{agent.display_name}</span>
            {agent.status === 'installed' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                {isZh ? '已接入' : 'Installed'}
              </span>
            )}
            {agent.status === 'outdated' && (
              <span
                title={outdatedTip}
                className="inline-flex items-center gap-1 rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-800 ring-1 ring-amber-200/80"
              >
                <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
                {isZh ? '配置已过期' : 'Outdated'}
              </span>
            )}
            {agent.status === 'not_installed' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
                <span className="h-1.5 w-1.5 rounded-full bg-slate-400" />
                {isZh ? '未接入' : 'Not configured'}
              </span>
            )}
            {agent.status === 'not_detected' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-slate-50 px-2 py-0.5 text-[11px] text-slate-500 ring-1 ring-slate-200/70">
                {isZh ? '未检测到客户端' : 'Not detected'}
              </span>
            )}
          </div>
          <div
            className="mt-0.5 truncate font-mono text-[11px] text-slate-500"
            title={agent.config_path}
          >
            {agent.config_path}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {agent.status === 'outdated' && (
            <button
              type="button"
              disabled={busy}
              onClick={() => handleInstallAgent(agent.id, agent.display_name)}
              className="cr-btn-primary !h-7 !px-2.5 !text-[12px]"
            >
              <RefreshCw className={`h-3 w-3 ${busy ? 'animate-spin' : ''}`} />
              {isZh ? '更新配置' : 'Update'}
            </button>
          )}
          {(agent.status === 'not_installed' || agent.status === 'not_detected') && (
            <button
              type="button"
              disabled={busy}
              onClick={() => handleInstallAgent(agent.id, agent.display_name)}
              className="cr-btn-sm"
            >
              <Download className="h-3 w-3" />
              {isZh ? '一键安装' : 'Install'}
            </button>
          )}
          {(agent.status === 'installed' || agent.status === 'outdated') && (
            <button
              type="button"
              disabled={busy}
              onClick={() => handleUninstallAgent(agent.id, agent.display_name)}
              title={isZh ? '移除 Chartrun MCP 配置' : 'Remove Chartrun MCP'}
              className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md px-2 text-[12px] text-slate-500 transition-colors hover:bg-rose-50 hover:text-rose-600 disabled:opacity-50"
            >
              <Trash2 className="h-3 w-3" />
              {isZh ? '移除' : 'Remove'}
            </button>
          )}
        </div>
      </div>
    );
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('settings.title')}
        scope={{ kind: 'global' }}
      />

      {/* Clean Underline Tabs */}
      <div className="flex flex-wrap gap-6 border-b border-slate-200/80">
        <button type="button" onClick={() => setSubTab('mcp')} className={tabClass(subTab === 'mcp')}>
          <Terminal className="h-3.5 w-3.5" />
          {t('settings.tabMcp')}
        </button>
        <button type="button" onClick={() => setSubTab('pii')} className={tabClass(subTab === 'pii')}>
          <Shield className="h-3.5 w-3.5" />
          {t('settings.tabPii')}
        </button>
        <button type="button" onClick={() => setSubTab('license')} className={tabClass(subTab === 'license')}>
          <Award className="h-3.5 w-3.5" />
          {t('settings.tabLicense', { edition: formatEdition(licenseStatus.edition, t) })}
        </button>
      </div>

      {pendingTab && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/90 px-4 py-2.5 text-xs text-amber-900">
          <div className="flex items-center gap-2">
            <AlertCircle className="h-4 w-4 shrink-0 text-amber-600" />
            <span>
              {isZh
                ? '当前标签页有尚未提交的输入内容，确定放弃并切换吗？'
                : 'You have unsaved input on this tab. Discard and switch?'}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <button type="button" onClick={() => setPendingTab(null)} className="cr-btn-sm !h-7">
              {isZh ? '继续编辑' : 'Keep Editing'}
            </button>
            <button
              type="button"
              onClick={() => {
                setNewPiiHint('');
                setLicenseKeyInput('');
                setPubKeyInput('');
                applySubTab(pendingTab);
              }}
              className="inline-flex h-7 cursor-pointer items-center rounded-lg bg-amber-600 px-3 text-xs font-medium text-white transition-colors hover:bg-amber-700"
            >
              {isZh ? '放弃并切换' : 'Discard & Switch'}
            </button>
          </div>
        </div>
      )}

      {subTab === 'mcp' && (
        <div className="space-y-6">
          {/* Local Coding Agent Auto-Detection & One-Click Install/Update */}
          <section className="cr-card p-6">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <Laptop className="h-4 w-4 text-slate-500" />
                  <h2 className="text-[14px] font-semibold text-slate-900">
                    {isZh ? '本机 Coding Agent 接入状态' : 'Local Coding Agent MCP Status'}
                  </h2>
                  {mcpAgentsAvailable && (
                    <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600">
                      {isZh
                        ? `已接入 ${installedCount}${outdatedCount > 0 ? ` · 待更新 ${outdatedCount}` : ''}`
                        : `${installedCount} installed${outdatedCount > 0 ? ` · ${outdatedCount} outdated` : ''}`}
                    </span>
                  )}
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={handleScanAgents}
                  disabled={scanningAgents}
                  className="cr-btn-secondary !h-8 !px-3 !text-xs"
                >
                  <RefreshCw className={`h-3.5 w-3.5 text-slate-500 ${scanningAgents ? 'animate-spin' : ''}`} />
                  {isZh ? '重新检测' : 'Rescan'}
                </button>
                {mcpAgentsAvailable && (
                  <button
                    type="button"
                    disabled={busyAgentId !== ''}
                    onClick={() => handleInstallAgent('all')}
                    className="cr-btn-primary !h-8 !px-3 !text-xs"
                  >
                    <Download className="h-3.5 w-3.5" />
                    {actionableCount > 0
                      ? isZh
                        ? `一键安装/更新 (${actionableCount})`
                        : `Install / Update (${actionableCount})`
                      : isZh
                        ? '一键安装/更新'
                        : 'Install / Update'}
                  </button>
                )}
              </div>
            </div>

            {!mcpAgentsAvailable ? (
              <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/50 px-4 py-5 text-xs text-slate-500">
                {isZh
                  ? '当前服务环境无法自动检测本机 Coding Agent（如容器或远端部署），请使用下方配置片段手动接入。'
                  : 'Local client auto-detection is unavailable in this environment. Copy the snippet below manually.'}
              </div>
            ) : primaryAgents.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/50 px-4 py-6 text-center text-xs text-slate-500">
                {isZh
                  ? '暂未在本机检测到常见 Coding Agent，可展开下方完整支持列表手动写入，或复制下方配置片段。'
                  : 'No supported coding agents detected locally. Expand the full list below or copy the snippet manually.'}
              </div>
            ) : (
              <div className="divide-y divide-slate-100 rounded-xl border border-slate-100">
                {primaryAgents.map(renderAgentRow)}
              </div>
            )}

            {mcpAgentsAvailable && otherAgents.length > 0 && (
              <div className="mt-3">
                <button
                  type="button"
                  onClick={() => setShowOtherAgents((v) => !v)}
                  className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-slate-500 transition-colors hover:text-slate-900"
                >
                  {showOtherAgents ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                  {isZh
                    ? `${showOtherAgents ? '收起' : '查看'}其余 ${otherAgents.length} 个支持的客户端`
                    : `${showOtherAgents ? 'Hide' : 'Show'} ${otherAgents.length} more supported clients`}
                </button>
                {showOtherAgents && (
                  <div className="mt-2.5 divide-y divide-slate-100 rounded-xl border border-slate-100 bg-slate-50/30">
                    {otherAgents.map(renderAgentRow)}
                  </div>
                )}
              </div>
            )}
          </section>

          <section className="cr-card p-6">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="flex items-center gap-2">
                  <Terminal className="h-4 w-4 text-slate-500" />
                  <h2 className="text-[14px] font-semibold text-slate-900">{t('settings.mcpTitle')}</h2>
                </div>
                <p className="mt-0.5 text-xs text-slate-500">
                  {t('settings.mcpDescPrefix')}
                  <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-slate-700">chartrun init</code>
                  {t('settings.mcpDescSuffix')}
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <div className="cr-segmented">
                  <button
                    type="button"
                    onClick={() => setMcpClientTab('json')}
                    className={`cr-segmented-item ${mcpClientTab === 'json' ? 'cr-segmented-item-active' : ''}`}
                  >
                    JSON
                  </button>
                  <button
                    type="button"
                    onClick={() => setMcpClientTab('codex')}
                    className={`cr-segmented-item ${mcpClientTab === 'codex' ? 'cr-segmented-item-active' : ''}`}
                  >
                    TOML
                  </button>
                </div>

                <div className="cr-segmented">
                  <button
                    type="button"
                    onClick={() => setMcpMode('local')}
                    className={`cr-segmented-item ${mcpMode === 'local' ? 'cr-segmented-item-active' : ''}`}
                  >
                    {t('settings.modeLocal')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setMcpMode('remote')}
                    className={`cr-segmented-item ${mcpMode === 'remote' ? 'cr-segmented-item-active' : ''}`}
                  >
                    {t('settings.modeRemote')}
                  </button>
                </div>
              </div>
            </div>

            {/* Code Block with Integrated Header & Copy Button */}
            <div className="min-w-0 max-w-full overflow-hidden rounded-xl border border-slate-800/90 bg-slate-950">
              <div className="flex items-center justify-between gap-2 border-b border-slate-800/80 bg-slate-900/70 px-4 py-2 text-[11px] text-slate-500">
                <span className="truncate font-mono">
                  {mcpClientTab === 'codex' ? 'config.toml (Codex / Grok)' : 'mcp.json (Cursor / Claude / Windsurf / etc.)'}
                </span>
                <button
                  type="button"
                  onClick={() => copyText('mcp', buildMCPSnippet())}
                  className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-[11px] font-medium text-slate-300 transition-colors hover:bg-slate-800 hover:text-white"
                >
                  {copiedKey === 'mcp' ? (
                    <>
                      <Check className="h-3.5 w-3.5 text-emerald-400" />
                      <span className="text-emerald-400">{t('common.copied')}</span>
                    </>
                  ) : (
                    <>
                      <Copy className="h-3.5 w-3.5" />
                      {t('common.copy')}
                    </>
                  )}
                </button>
              </div>
              <pre className="max-w-full overflow-x-auto p-4 font-mono text-[12px] leading-relaxed text-slate-200">
                {buildMCPSnippet()}
              </pre>
            </div>

            <p className="mt-3 text-xs text-slate-500">
              {t('settings.mcpFootnotePrefix')}
              <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[11px] text-slate-700">
                list_projects
              </code>
              {t('settings.mcpFootnoteMid')}
              <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[11px] text-slate-700">project</code>
              {t('settings.mcpFootnoteSuffix')}
            </p>
          </section>

          <section className="cr-card p-6">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="flex items-center gap-2">
                  <KeyRound className="h-4 w-4 text-slate-500" />
                  <h2 className="text-[14px] font-semibold text-slate-900">{t('settings.tokensTitle')}</h2>
                </div>
                <p className="mt-0.5 text-xs text-slate-500">
                  {t('settings.tokensDescPrefix')}
                  <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-slate-700">{activeProject}</code>
                </p>
              </div>
              <button type="button" onClick={handleIssueToken} className="cr-btn-primary">
                <Plus className="h-3.5 w-3.5" />
                {t('settings.issueToken')}
              </button>
            </div>

            {newRawToken && (
              <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/70 px-4 py-3 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="font-semibold text-amber-900">{t('settings.tokenCopyOnce')}</div>
                  <code className="mt-1 block break-all font-mono text-amber-800">{newRawToken}</code>
                </div>
                <button
                  type="button"
                  onClick={() => copyText('token', newRawToken)}
                  className="cr-btn-sm shrink-0"
                >
                  {copiedKey === 'token' ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
                  {copiedKey === 'token' ? t('common.copied') : t('common.copy')}
                </button>
              </div>
            )}

            {tokens.length === 0 ? (
              <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 py-8 text-center text-[13px] text-slate-500">
                {t('settings.tokensEmptyPrefix')}
                <code className="font-mono text-slate-600">{activeProject}</code>
                {t('settings.tokensEmptySuffix')}
              </div>
            ) : (
              <div className="divide-y divide-slate-100 rounded-xl border border-slate-100">
                {tokens.map((tok) => (
                  <div key={tok.id} className="flex items-center justify-between px-4 py-3 text-xs hover:bg-slate-50/50">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium text-slate-900">{tok.name}</span>
                      {tok.project_id && (
                        <span className="rounded-md bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                          {tok.project_id}
                        </span>
                      )}
                      <span className="text-slate-500">
                        {tok.revoked_at
                          ? t('settings.revoked')
                          : t('settings.expires', { date: tok.expires_at.slice(0, 10) })}
                      </span>
                    </div>
                    {!tok.revoked_at && (
                      <button
                        type="button"
                        onClick={() => handleRevokeToken(tok.id)}
                        className="cursor-pointer rounded-md px-2 py-1 text-xs font-medium text-rose-600 transition-colors hover:bg-rose-50"
                      >
                        {t('settings.revoke')}
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      )}

      {subTab === 'pii' && (
        <section className="cr-card p-6">
          <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div>
              <div className="flex items-center gap-2">
                <Shield className="h-4 w-4 text-slate-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">{t('settings.piiTitle')}</h2>
              </div>
              <p className="mt-0.5 text-xs text-slate-500">{t('settings.piiDesc')}</p>
            </div>
            <div className="cr-segmented">
              <button
                type="button"
                onClick={() => handleSavePIIRules({ ...piiConfig, mode: 'mask' })}
                className={`cr-segmented-item ${piiConfig.mode === 'mask' ? 'cr-segmented-item-active' : ''}`}
              >
                {t('settings.piiMask')}
              </button>
              <button
                type="button"
                onClick={() => handleSavePIIRules({ ...piiConfig, mode: 'hash' })}
                className={`cr-segmented-item ${piiConfig.mode === 'hash' ? 'cr-segmented-item-active' : ''}`}
              >
                {t('settings.piiHash')}
              </button>
            </div>
          </div>

          <div className="mb-4 flex max-w-lg gap-2">
            <input
              value={newPiiHint}
              onChange={(e) => setNewPiiHint(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  const kw = newPiiHint.trim().toLowerCase();
                  if (!kw) return;
                  setNewPiiHint('');
                  handleSavePIIRules({
                    ...piiConfig,
                    column_hints: Array.from(new Set([...piiConfig.column_hints, kw])),
                  });
                }
              }}
              placeholder={t('settings.piiPlaceholder')}
              className="cr-input"
            />
            <button
              type="button"
              onClick={() => {
                const kw = newPiiHint.trim().toLowerCase();
                if (!kw) return;
                setNewPiiHint('');
                handleSavePIIRules({
                  ...piiConfig,
                  column_hints: Array.from(new Set([...piiConfig.column_hints, kw])),
                });
              }}
              className="cr-btn-primary shrink-0"
            >
              {t('settings.piiAddRule')}
            </button>
          </div>

          <div className="flex flex-wrap gap-2">
            {piiConfig.column_hints.map((h) => {
              const zhLabel = locale === 'zh-CN' ? PII_HINT_ZH_LABELS[h.toLowerCase()] : undefined;
              return (
                <span
                  key={h}
                  title={zhLabel ? `${zhLabel} (${h})` : h}
                  className="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-slate-50 px-3 py-1 text-xs text-slate-700"
                >
                  {zhLabel ? (
                    <>
                      <span className="font-medium text-slate-800">{zhLabel}</span>
                      <span className="text-slate-300">·</span>
                      <span className="font-mono text-[11px] text-slate-500">{h}</span>
                    </>
                  ) : (
                    <span className="font-mono">{h}</span>
                  )}
                  <button
                    type="button"
                    onClick={() =>
                      handleSavePIIRules({
                        ...piiConfig,
                        column_hints: piiConfig.column_hints.filter((x) => x !== h),
                      })
                    }
                    className="cursor-pointer rounded-full p-0.5 text-slate-400 transition-colors hover:bg-slate-200/70 hover:text-rose-600"
                    aria-label={t('settings.piiRemoveAria', { hint: h })}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </span>
              );
            })}
          </div>
        </section>
      )}

      {subTab === 'license' && (
        <div className="space-y-6">
          <section className="cr-card p-6">
            <div className="mb-5 flex items-center justify-between border-b border-slate-100 pb-4">
              <div className="flex items-center gap-2">
                <Award className="h-4 w-4 text-slate-500" />
                <h2 className="text-[14px] font-semibold text-slate-900">{t('settings.licenseTitle')}</h2>
              </div>
              <span
                className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium uppercase ${
                  licenseStatus.licensed
                    ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/70'
                    : 'bg-slate-100 text-slate-600'
                }`}
              >
                {formatEdition(licenseStatus.edition, t)} {licenseStatus.licensed ? `· ${t('settings.licensed')}` : ''}
              </span>
            </div>

            {licenseStatus.licensed && (
              <div className="mb-5 space-y-1 rounded-xl border border-emerald-200/70 bg-emerald-50/60 p-4 text-xs text-emerald-900">
                <div>
                  <strong>{t('settings.customer')}</strong> {licenseStatus.customer || '-'}
                </div>
                <div>
                  <strong>{t('settings.tier')}</strong> {licenseStatus.tier || '-'}
                </div>
                <div>
                  <strong>{t('settings.features')}</strong> {(licenseStatus.features || []).join(', ') || '*'}
                </div>
                {licenseStatus.updates_end && !licenseStatus.updates_end.startsWith('0001-') && (
                  <div>
                    <strong>{isZh ? '免费更新截止：' : 'Updates until: '}</strong>
                    {licenseStatus.updates_end.slice(0, 10)}
                  </div>
                )}
              </div>
            )}

            <form onSubmit={handleSaveLicense} noValidate className="max-w-2xl space-y-4">
              <div>
                <label className="cr-label">{t('settings.offlineKey')}</label>
                <textarea
                  rows={3}
                  value={licenseKeyInput}
                  onChange={(e) => {
                    setLicenseKeyInput(e.target.value);
                    if (licenseError) setLicenseError('');
                  }}
                  placeholder={t('settings.offlineKeyPlaceholder')}
                  aria-invalid={Boolean(licenseError)}
                  className={`w-full rounded-lg border bg-white p-3 font-mono text-[13px] text-slate-900 shadow-[0_1px_2px_rgba(15,23,42,0.02)] transition-all placeholder:text-slate-500 focus:outline-none focus:ring-3 ${
                    licenseError
                      ? 'border-rose-300 bg-rose-50/25 hover:border-rose-400 focus:border-rose-400 focus:ring-rose-500/10'
                      : 'border-slate-200 hover:border-slate-300 focus:border-slate-400 focus:ring-slate-900/5'
                  }`}
                />
                {licenseError && (
                  <p className="cr-field-error">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                    {licenseError}
                  </p>
                )}
              </div>
              {!licenseStatus.builtin_pubkey && (
                <div>
                  <label className="cr-label">{t('settings.pubKey')}</label>
                  <input
                    value={pubKeyInput}
                    onChange={(e) => setPubKeyInput(e.target.value)}
                    placeholder={t('settings.pubKeyPlaceholder')}
                    className="cr-input font-mono"
                  />
                </div>
              )}
              <div className="pt-1">
                <button
                  type="submit"
                  disabled={savingLicense}
                  className="cr-btn-primary"
                >
                  {savingLicense ? t('settings.activating') : t('settings.activateBtn')}
                </button>
              </div>
            </form>
          </section>

          {/* Configurable Hide-Pro-UI Preference */}
          <section className="cr-card p-6">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <EyeOff className="h-4 w-4 text-slate-500" />
                  <h2 className="text-[14px] font-semibold text-slate-900">
                    {isZh ? '隐藏未解锁的 Pro 功能入口' : 'Hide Unlicensed Pro Entries'}
                  </h2>
                  {uiPrefs.locked_by_env && (
                    <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600">
                      CHARTRUN_HIDE_PRO_UI
                    </span>
                  )}
                </div>
                <p className="mt-1 text-xs text-slate-500">
                  {isZh
                    ? '免费版隐藏未解锁的 Pro 入口（许可证页保留）。'
                    : 'Hides locked Pro entries on Free plan (License tab stays visible).'}
                </p>
                {uiPrefs.locked_by_env && (
                  <p className="mt-2 text-[12px] text-slate-500">
                    {isZh
                      ? '当前由服务端环境变量 CHARTRUN_HIDE_PRO_UI=true 强制开启，无法在控制台关闭。'
                      : 'Enforced by server environment variable CHARTRUN_HIDE_PRO_UI=true.'}
                  </p>
                )}
              </div>

              <button
                type="button"
                role="switch"
                aria-checked={uiPrefs.hide_pro_ui}
                disabled={uiPrefs.locked_by_env || savingUiPrefs}
                onClick={handleToggleHideProUI}
                className={`relative mt-0.5 inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors focus:outline-none disabled:cursor-not-allowed disabled:opacity-60 ${
                  uiPrefs.hide_pro_ui ? 'bg-[var(--cr-accent)]' : 'bg-slate-200'
                }`}
              >
                <span
                  className={`inline-block h-4 w-4 transform rounded-full bg-white shadow-xs transition-transform ${
                    uiPrefs.hide_pro_ui ? 'translate-x-6' : 'translate-x-1'
                  }`}
                />
              </button>
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
