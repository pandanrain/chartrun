import { useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Database,
  Eye,
  EyeOff,
  Loader2,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-react';
import { api, DataSourceItem, TestConnResult } from '../api';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';

interface DatasourcesPageProps {
  activeProject: string;
  datasources: DataSourceItem[];
  onRefreshAll: () => Promise<void>;
  onNotify: (msg: string) => void;
}

interface ParsedSQLConfig {
  mode: 'form' | 'dsn';
  host: string;
  port: string;
  database: string;
  user: string;
  dsn: string;
}

interface ProbeDatabasesResult {
  ok: boolean;
  databases?: string[];
  error?: string;
}

function defaultPortForType(tp: string): string {
  if (tp === 'mysql') return '3306';
  if (tp === 'clickhouse') return '9000';
  return '5432';
}

function parseServerSQLConfig(type: string, rawDsn: string): ParsedSQLConfig {
  const fallbackPort = defaultPortForType(type);
  const dsn = rawDsn.trim();
  if (!dsn || dsn === '{{secret.dsn}}') {
    return {
      mode: dsn === '{{secret.dsn}}' ? 'dsn' : 'form',
      host: '127.0.0.1',
      port: fallbackPort,
      database: '',
      user: '',
      dsn: '',
    };
  }

  if (type === 'mysql') {
    // e.g. user:{{secret.password}}@tcp(127.0.0.1:3306)/dbname?parseTime=true
    const m = dsn.match(/^(?:([^:@]+)(?::[^@]*)?@)?tcp\(([^:)]+)(?::(\d+))?\)\/([^?]*)/);
    if (m) {
      return {
        mode: 'form',
        user: m[1] || '',
        host: m[2] || '127.0.0.1',
        port: m[3] || fallbackPort,
        database: m[4] || '',
        dsn: '',
      };
    }
  } else {
    // e.g. postgres://user:{{secret.password}}@127.0.0.1:5432/dbname?sslmode=disable
    const m = dsn.match(/^[a-z0-9+.-]+:\/\/(?:([^:@/]+)(?::[^@/]*)?@)?([^:/?]+)(?::(\d+))?(?:\/([^?]*))?/i);
    if (m) {
      return {
        mode: 'form',
        user: m[1] || '',
        host: m[2] || '127.0.0.1',
        port: m[3] || fallbackPort,
        database: m[4] || '',
        dsn: '',
      };
    }
  }

  return {
    mode: 'dsn',
    host: '127.0.0.1',
    port: fallbackPort,
    database: '',
    user: '',
    dsn,
  };
}

function summarizeConnError(rawErr: string | undefined, isZh: boolean): string {
  const err = (rawErr || '').trim();
  if (!err) return isZh ? '请检查连接参数' : 'Check connection settings';
  const lower = err.toLowerCase();
  if (lower.includes('access denied') || lower.includes('password authentication failed') || lower.includes('authentication failed')) {
    return isZh ? '账号或密码错误' : 'Authentication failed';
  }
  if (lower.includes('connection refused')) {
    return isZh ? '无法连接到主机端口' : 'Connection refused';
  }
  if (lower.includes('i/o timeout') || lower.includes('deadline exceeded') || lower.includes('timed out')) {
    return isZh ? '连接超时，请检查网络或白名单' : 'Connection timed out';
  }
  if (lower.includes('no such host')) {
    return isZh ? '主机地址无法解析' : 'Host not found';
  }
  if (lower.includes('unknown database') || (lower.includes('database') && lower.includes('does not exist'))) {
    return isZh ? '目标数据库不存在' : 'Database does not exist';
  }
  return err.length > 48 ? `${err.slice(0, 48)}...` : err;
}

// Role scope: Project Admin (`datasource:manage`) — project-isolated encrypted datasource registry.
export function DatasourcesPage({
  activeProject,
  datasources,
  onRefreshAll,
  onNotify,
}: DatasourcesPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const formRef = useRef<HTMLElement | null>(null);
  const editSessionRef = useRef(0);

  const [showForm, setShowForm] = useState(datasources.length === 0);
  const [editingDs, setEditingDs] = useState<DataSourceItem | null>(null);

  // Datasource form state
  const [dsName, setDsName] = useState('');
  const [dsType, setDsType] = useState('postgres');
  const [dsInputMode, setDsInputMode] = useState<'form' | 'dsn'>('form');
  const [dsHost, setDsHost] = useState('127.0.0.1');
  const [dsPort, setDsPort] = useState('5432');
  const [dsDatabase, setDsDatabase] = useState('');
  const [dsUser, setDsUser] = useState('');
  const [dsPassword, setDsPassword] = useState('');
  const [dsDSN, setDsDSN] = useState('');
  const [dsSecret, setDsSecret] = useState('');
  const [dsMaxConc, setDsMaxConc] = useState(4);
  const [dsQPS, setDsQPS] = useState(10);
  const [saving, setSaving] = useState(false);
  const [formTestResult, setFormTestResult] = useState<TestConnResult | null>(null);
  const [testingForm, setTestingForm] = useState(false);
  const [rowTestResults, setRowTestResults] = useState<Record<string, TestConnResult>>({});
  const [testingRows, setTestingRows] = useState<Record<string, boolean>>({});
  const [nameError, setNameError] = useState('');

  // Secret visibility & loading state
  const [showPassword, setShowPassword] = useState(false);
  const [showSecret, setShowSecret] = useState(false);
  const [showDsnSecret, setShowDsnSecret] = useState(false);
  const [loadingSecrets, setLoadingSecrets] = useState(false);

  // Database probe dropdown state
  const [probedDatabases, setProbedDatabases] = useState<string[]>([]);
  const [probingDbs, setProbingDbs] = useState(false);
  const [probeDbError, setProbeDbError] = useState('');
  const [dbManualMode, setDbManualMode] = useState(false);

  // Delete confirmation modal state
  const [deleteTarget, setDeleteTarget] = useState<{ id: string; name: string } | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [confirmDiscardForm, setConfirmDiscardForm] = useState(false);

  const isServerSQLType = (tp: string) => tp === 'postgres' || tp === 'mysql' || tp === 'clickhouse';

  const isFormDirty =
    showForm &&
    (editingDs
      ? dsName.trim() !== editingDs.name ||
        dsType !== editingDs.type ||
        dsMaxConc !== (editingDs.max_concurrency || 4) ||
        dsQPS !== (editingDs.qps_limit || 10)
      : dsName.trim() !== '' ||
        dsDatabase.trim() !== '' ||
        dsUser.trim() !== '' ||
        dsPassword !== '' ||
        dsDSN.trim() !== '' ||
        dsSecret !== '');

  useEffect(() => {
    if (!isFormDirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [isFormDirty]);

  const requestCloseForm = () => {
    if (isFormDirty && !saving) {
      setConfirmDiscardForm(true);
      return;
    }
    setConfirmDiscardForm(false);
    resetFormFields();
    setShowForm(false);
  };

  useEffect(() => {
    if (!deleteTarget) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !deleting) {
        setDeleteTarget(null);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [deleteTarget, deleting]);

  const resetFormFields = () => {
    editSessionRef.current += 1;
    setEditingDs(null);
    setDsName('');
    setDsType('postgres');
    setDsInputMode('form');
    setDsHost('127.0.0.1');
    setDsPort('5432');
    setDsDatabase('');
    setDsUser('');
    setDsPassword('');
    setDsDSN('');
    setDsSecret('');
    setDsMaxConc(4);
    setDsQPS(10);
    setFormTestResult(null);
    setNameError('');
    setShowPassword(false);
    setShowSecret(false);
    setShowDsnSecret(false);
    setLoadingSecrets(false);
    setProbedDatabases([]);
    setProbeDbError('');
    setDbManualMode(false);
  };

  const openCreateForm = () => {
    resetFormFields();
    setShowForm(true);
  };

  const openEditForm = (d: DataSourceItem) => {
    const session = editSessionRef.current + 1;
    editSessionRef.current = session;

    setEditingDs(d);
    setDsName(d.name);
    setDsType(d.type);
    setDsMaxConc(d.max_concurrency || 4);
    setDsQPS(d.qps_limit || 10);
    setDsPassword('');
    setDsSecret('');
    setFormTestResult(null);
    setNameError('');
    setShowPassword(false);
    setShowSecret(false);
    setShowDsnSecret(false);
    setProbedDatabases([]);
    setProbeDbError('');
    setDbManualMode(false);

    const cfg = d.config || {};
    let parsedMode: 'form' | 'dsn' = 'form';
    if (isServerSQLType(d.type)) {
      const parsed = parseServerSQLConfig(d.type, String(cfg.dsn || ''));
      parsedMode = parsed.mode;
      setDsInputMode(parsed.mode);
      setDsHost(parsed.host);
      setDsPort(parsed.port);
      setDsDatabase(parsed.database);
      setDsUser(parsed.user);
      setDsDSN(parsed.dsn);
    } else if (d.type === 'sqlite') {
      setDsDSN(String(cfg.path || ''));
    } else if (d.type === 'http') {
      setDsDSN(String(cfg.base_url || ''));
    } else if (d.type === 'script') {
      setDsDSN(String(cfg.dir || ''));
    } else {
      setDsDSN('');
    }

    setShowForm(true);
    requestAnimationFrame(() => {
      formRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    });

    // Fetch saved secrets so password / token / encrypted DSN is prefilled instead of blank.
    if (d.secret_keys && d.secret_keys.length > 0) {
      setLoadingSecrets(true);
      api<{ secrets: Record<string, string> }>(`/api/v1/datasources/${encodeURIComponent(d.id)}/secrets`)
        .then((res) => {
          if (editSessionRef.current !== session) return;
          const sec = res.secrets || {};
          if (isServerSQLType(d.type)) {
            if (parsedMode === 'dsn' && sec.dsn) {
              setDsDSN(sec.dsn);
            } else if (sec.password !== undefined) {
              setDsPassword(sec.password);
            }
          } else if (d.type === 'http' && sec.token !== undefined) {
            setDsSecret(sec.token);
          } else if (d.type === 'script' && sec.api_key !== undefined) {
            setDsSecret(sec.api_key);
          }
        })
        .catch(() => {
          // Keep editingHasSecret fallback if secret lookup fails.
        })
        .finally(() => {
          if (editSessionRef.current === session) {
            setLoadingSecrets(false);
          }
        });
    } else {
      setLoadingSecrets(false);
    }
  };

  const handleSelectDsType = (nextType: string) => {
    setDsType(nextType);
    setFormTestResult(null);
    setProbedDatabases([]);
    setProbeDbError('');
    setDbManualMode(false);
    if (nextType === 'postgres') setDsPort('5432');
    else if (nextType === 'mysql') setDsPort('3306');
    else if (nextType === 'clickhouse') setDsPort('9000');
  };

  const editingHasSecret = (key: string) =>
    Boolean(editingDs && editingDs.type === dsType && editingDs.secret_keys?.includes(key));

  const buildDataSourcePayload = () => {
    const config: Record<string, unknown> = {};
    const secrets: Record<string, string> = {};

    if (dsType === 'sqlite') {
      config.path = dsDSN.trim();
    } else if (dsType === 'http') {
      config.base_url = dsDSN.trim();
      if (dsSecret.trim()) secrets.token = dsSecret.trim();
    } else if (dsType === 'script') {
      if (dsDSN.trim()) config.dir = dsDSN.trim();
      if (dsSecret.trim()) secrets.api_key = dsSecret.trim();
    } else if (isServerSQLType(dsType)) {
      if (dsInputMode === 'dsn') {
        if (dsDSN.trim()) {
          config.dsn = '{{secret.dsn}}';
          secrets.dsn = dsDSN.trim();
        } else if (editingHasSecret('dsn')) {
          config.dsn = '{{secret.dsn}}';
        }
      } else {
        const host = dsHost.trim() || '127.0.0.1';
        const port = dsPort.trim() || defaultPortForType(dsType);
        const db = dsDatabase.trim();
        const user = dsUser.trim();
        const hasNewPwd = dsPassword.length > 0;
        const keepExistingPwd = !hasNewPwd && editingHasSecret('password');
        if (hasNewPwd) secrets.password = dsPassword;
        const hasPwdPlaceholder = hasNewPwd || keepExistingPwd;
        const auth = user ? (hasPwdPlaceholder ? `${user}:{{secret.password}}` : user) : '';
        if (dsType === 'mysql') {
          config.dsn = `${auth}@tcp(${host}:${port})/${db}?parseTime=true`;
        } else if (dsType === 'clickhouse') {
          config.dsn = `clickhouse://${auth ? `${auth}@` : ''}${host}:${port}/${db}`;
        } else {
          config.dsn = `postgres://${auth ? `${auth}@` : ''}${host}:${port}/${db}?sslmode=disable`;
        }
      }
    }
    return { config, secrets };
  };

  const handleProbeDatabases = async () => {
    setProbingDbs(true);
    setProbeDbError('');
    try {
      const { config, secrets } = buildDataSourcePayload();
      const res = await api<ProbeDatabasesResult>('/api/v1/datasources/databases', {
        method: 'POST',
        body: JSON.stringify({
          id: editingDs?.id || undefined,
          name: dsName.trim() || 'probe_databases',
          type: dsType,
          config,
          secrets,
        }),
      });
      if (!res.ok) {
        setProbeDbError(summarizeConnError(res.error, isZh));
        return;
      }
      const list = res.databases || [];
      setProbedDatabases(list);
      if (list.length > 0) {
        setDbManualMode(false);
      } else {
        setProbeDbError(isZh ? '已连接，但该账号暂无可见业务库' : 'Connected, no user databases visible');
      }
    } catch (e) {
      setProbeDbError(summarizeConnError((e as Error).message, isZh));
    } finally {
      setProbingDbs(false);
    }
  };

  const handleTestFormConnection = async () => {
    setTestingForm(true);
    setFormTestResult(null);
    try {
      const { config, secrets } = buildDataSourcePayload();
      const res = await api<TestConnResult>('/api/v1/datasources/test', {
        method: 'POST',
        body: JSON.stringify({
          id: editingDs?.id || undefined,
          name: dsName.trim() || 'preview_test',
          type: dsType,
          config,
          secrets,
        }),
      });
      setFormTestResult(res);
    } catch (e) {
      setFormTestResult({ ok: false, error: (e as Error).message });
    } finally {
      setTestingForm(false);
    }
  };

  const handleTestSavedDataSource = async (name: string) => {
    setTestingRows((prev) => ({ ...prev, [name]: true }));
    try {
      const res = await api<TestConnResult>('/api/v1/datasources/test', {
        method: 'POST',
        body: JSON.stringify({ name }),
      });
      setRowTestResults((prev) => ({ ...prev, [name]: res }));
    } catch (e) {
      setRowTestResults((prev) => ({ ...prev, [name]: { ok: false, error: (e as Error).message } }));
    } finally {
      setTestingRows((prev) => ({ ...prev, [name]: false }));
    }
  };

  const handleSubmitDataSource = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!dsName.trim()) {
      setNameError(t('validation.datasourceNameRequired'));
      return;
    }
    setNameError('');
    setSaving(true);
    const { config, secrets } = buildDataSourcePayload();
    try {
      if (editingDs) {
        await api(`/api/v1/datasources/${encodeURIComponent(editingDs.id)}`, {
          method: 'PUT',
          body: JSON.stringify({
            name: dsName.trim(),
            type: dsType,
            config,
            secrets,
            max_concurrency: dsMaxConc,
            qps_limit: dsQPS,
          }),
        });
        resetFormFields();
        setShowForm(false);
        await onRefreshAll();
        onNotify(isZh ? `数据源「${dsName.trim()}」配置已更新` : `Datasource "${dsName.trim()}" updated`);
      } else {
        await api('/api/v1/datasources', {
          method: 'POST',
          body: JSON.stringify({
            name: dsName.trim(),
            type: dsType,
            config,
            secrets,
            max_concurrency: dsMaxConc,
            qps_limit: dsQPS,
          }),
        });
        resetFormFields();
        setShowForm(false);
        await onRefreshAll();
        onNotify(t('datasources.notifySaved', { project: activeProject }));
      }
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await api(`/api/v1/datasources/${encodeURIComponent(deleteTarget.id)}`, { method: 'DELETE' });
      if (editingDs?.id === deleteTarget.id) {
        resetFormFields();
        setShowForm(false);
      }
      const deletedName = deleteTarget.name;
      setDeleteTarget(null);
      await onRefreshAll();
      onNotify(t('datasources.notifyDeleted', { name: deletedName }));
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setDeleting(false);
    }
  };

  const isEditing = Boolean(editingDs);
  const useDatabaseSelect = probedDatabases.length > 0 && !dbManualMode;
  const databaseOptions =
    dsDatabase && !probedDatabases.includes(dsDatabase)
      ? [dsDatabase, ...probedDatabases]
      : probedDatabases;

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('datasources.title')}
        scope={{ kind: 'project', name: activeProject }}
        actions={
          <button
            type="button"
            onClick={() => {
              if (showForm && !isEditing) {
                requestCloseForm();
              } else {
                setConfirmDiscardForm(false);
                openCreateForm();
              }
            }}
            className={showForm && !isEditing ? 'cr-btn-secondary' : 'cr-btn-primary'}
          >
            {showForm && !isEditing ? <X className="h-3.5 w-3.5" /> : <Plus className="h-3.5 w-3.5" />}
            {showForm && !isEditing ? t('common.close') : t('datasources.addBtn')}
          </button>
        }
      />

      {/* Collapsible Add / Edit Datasource Form */}
      {showForm && (
        <section ref={formRef} className="cr-card p-6">
          <div className="mb-5 flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div className="flex items-center gap-2">
              <ShieldCheck className="h-4 w-4 text-emerald-600" />
              <h2 className="text-[14px] font-semibold text-slate-900">
                {isEditing
                  ? isZh
                    ? `编辑数据源：${editingDs?.name}`
                    : `Edit Datasource: ${editingDs?.name}`
                  : t('datasources.newTitle')}
              </h2>
              <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700">
                AES-256-GCM
              </span>
            </div>
            <div className="flex items-center gap-2">
              {isServerSQLType(dsType) && (
                <div className="cr-segmented">
                  <button
                    type="button"
                    onClick={() => setDsInputMode('form')}
                    className={`cr-segmented-item ${dsInputMode === 'form' ? 'cr-segmented-item-active' : ''}`}
                  >
                    {t('datasources.modeFields')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setDsInputMode('dsn')}
                    className={`cr-segmented-item ${dsInputMode === 'dsn' ? 'cr-segmented-item-active' : ''}`}
                  >
                    {t('datasources.modeDsn')}
                  </button>
                </div>
              )}
              {isEditing && (
                <button
                  type="button"
                  onClick={requestCloseForm}
                  className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                  aria-label={t('common.close')}
                >
                  <X className="h-4 w-4" />
                </button>
              )}
            </div>
          </div>

          {confirmDiscardForm && (
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50/90 px-4 py-2.5 text-xs text-amber-900">
              <div className="flex items-center gap-2">
                <AlertCircle className="h-4 w-4 shrink-0 text-amber-600" />
                <span>
                  {isZh
                    ? '数据源表单有尚未保存的更改，确定放弃并关闭吗？'
                    : 'You have unsaved changes in this form. Discard and close?'}
                </span>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setConfirmDiscardForm(false)}
                  className="cr-btn-sm !h-7"
                >
                  {isZh ? '继续编辑' : 'Keep Editing'}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setConfirmDiscardForm(false);
                    resetFormFields();
                    setShowForm(false);
                  }}
                  className="inline-flex h-7 cursor-pointer items-center rounded-lg bg-amber-600 px-3 text-xs font-medium text-white transition-colors hover:bg-amber-700"
                >
                  {isZh ? '放弃更改' : 'Discard'}
                </button>
              </div>
            </div>
          )}

          <form onSubmit={handleSubmitDataSource} noValidate className="max-w-2xl space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <label className="cr-label">{t('datasources.sourceName')}</label>
                <input
                  value={dsName}
                  onChange={(e) => {
                    setDsName(e.target.value);
                    if (nameError) setNameError('');
                  }}
                  placeholder={t('datasources.sourceNamePlaceholder')}
                  className={`cr-input ${nameError ? 'cr-input-error' : ''}`}
                  aria-invalid={Boolean(nameError)}
                />
                {nameError && (
                  <p className="cr-field-error">
                    <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                    {nameError}
                  </p>
                )}
              </div>
              <div>
                <label className="cr-label">{t('datasources.connectorType')}</label>
                <select
                  value={dsType}
                  onChange={(e) => handleSelectDsType(e.target.value)}
                  className="cr-input"
                >
                  <option value="postgres">PostgreSQL</option>
                  <option value="mysql">MySQL</option>
                  <option value="clickhouse">ClickHouse</option>
                  <option value="sqlite">SQLite</option>
                  <option value="http">HTTP / REST API</option>
                  <option value="script">{t('datasources.typeScript')}</option>
                </select>
              </div>
            </div>

            {isServerSQLType(dsType) && dsInputMode === 'form' ? (
              <div className="space-y-4">
                <div className="grid gap-4 sm:grid-cols-4">
                  <div className="sm:col-span-3">
                    <label className="cr-label">{t('datasources.host')}</label>
                    <input
                      value={dsHost}
                      onChange={(e) => setDsHost(e.target.value)}
                      placeholder="127.0.0.1"
                      className="cr-input font-mono"
                    />
                  </div>
                  <div>
                    <label className="cr-label">{t('datasources.port')}</label>
                    <input
                      value={dsPort}
                      onChange={(e) => setDsPort(e.target.value)}
                      placeholder="5432"
                      className="cr-input font-mono"
                    />
                  </div>
                </div>
                <div className="grid gap-4 sm:grid-cols-3">
                  <div>
                    <div className="mb-1.5 flex items-center justify-between gap-1">
                      <label className="text-[12px] font-medium text-slate-700">
                        {dsType === 'postgres' ? t('datasources.database') : t('datasources.databaseOptional')}
                      </label>
                      <div className="inline-flex items-center gap-2">
                        {probedDatabases.length > 0 && (
                          <button
                            type="button"
                            onClick={() => setDbManualMode((v) => !v)}
                            className="cursor-pointer text-[11px] font-medium text-slate-500 transition-colors hover:text-slate-700"
                          >
                            {dbManualMode ? (isZh ? '下拉' : 'List') : isZh ? '手填' : 'Manual'}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={handleProbeDatabases}
                          disabled={probingDbs}
                          className="cr-accent-text inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium hover:underline disabled:opacity-50"
                        >
                          <RefreshCw className={`h-3 w-3 ${probingDbs ? 'animate-spin' : ''}`} />
                          {probingDbs ? (isZh ? '探测中' : 'Probing') : isZh ? '探测库' : 'Probe'}
                        </button>
                      </div>
                    </div>
                    {useDatabaseSelect ? (
                      <select
                        value={dsDatabase}
                        onChange={(e) => setDsDatabase(e.target.value)}
                        className="cr-input"
                      >
                        <option value="">
                          {dsType === 'postgres'
                            ? isZh
                              ? '请选择数据库...'
                              : 'Select a database...'
                            : isZh
                              ? '留空（跨库查询全部库）'
                              : 'Leave blank (all databases)'}
                        </option>
                        {databaseOptions.map((db) => (
                          <option key={db} value={db}>
                            {db}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <input
                        value={dsDatabase}
                        onChange={(e) => setDsDatabase(e.target.value)}
                        placeholder={
                          dsType === 'postgres'
                            ? t('datasources.databasePlaceholder')
                            : t('datasources.databaseOptionalPlaceholder')
                        }
                        className="cr-input"
                      />
                    )}
                    {probeDbError && (
                      <p className="mt-1 text-[12px] text-rose-600">{probeDbError}</p>
                    )}
                    {!probeDbError && probedDatabases.length > 0 && (
                      <p className="mt-1 text-[12px] text-emerald-600">
                        {isZh ? `已探测到 ${probedDatabases.length} 个数据库` : `${probedDatabases.length} database(s) found`}
                      </p>
                    )}
                  </div>
                  <div>
                    <label className="cr-label">{t('datasources.user')}</label>
                    <input
                      value={dsUser}
                      onChange={(e) => setDsUser(e.target.value)}
                      placeholder={t('datasources.userPlaceholder')}
                      className="cr-input"
                    />
                  </div>
                  <div>
                    <label className="cr-label">{t('datasources.password')}</label>
                    <div className="relative">
                      <input
                        type={showPassword ? 'text' : 'password'}
                        value={dsPassword}
                        onChange={(e) => setDsPassword(e.target.value)}
                        placeholder={
                          loadingSecrets
                            ? isZh
                              ? '正在读取...'
                              : 'Loading...'
                            : '••••••••'
                        }
                        className="cr-input pr-9"
                      />
                      <button
                        type="button"
                        onClick={() => setShowPassword((v) => !v)}
                        title={showPassword ? (isZh ? '隐藏密码' : 'Hide password') : isZh ? '查看明文密码' : 'Show password'}
                        aria-label={showPassword ? 'Hide password' : 'Show password'}
                        className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                      >
                        {showPassword ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                      </button>
                    </div>
                  </div>
                </div>
                {dsType !== 'postgres' && (
                  <p className="text-[12px] text-slate-500">
                    {t('datasources.multiDbHintPrefix')}
                    <strong className="font-medium text-slate-500">{t('datasources.database')}</strong>
                    {t('datasources.multiDbHintMid')}
                    <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-slate-600">db.table</code>.
                  </p>
                )}
              </div>
            ) : (
              <div className="space-y-4">
                <div>
                  <label className="cr-label">
                    {dsType === 'sqlite'
                      ? t('datasources.sqlitePath')
                      : dsType === 'http'
                        ? t('datasources.baseUrl')
                        : dsType === 'script'
                          ? t('datasources.scriptDir')
                          : t('datasources.fullDsn')}
                  </label>
                  <div className="relative">
                    <input
                      type={isServerSQLType(dsType) && dsInputMode === 'dsn' && !showDsnSecret ? 'password' : 'text'}
                      value={dsDSN}
                      onChange={(e) => setDsDSN(e.target.value)}
                      placeholder={
                        loadingSecrets
                          ? isZh
                            ? '正在读取...'
                            : 'Loading...'
                          : dsType === 'sqlite'
                            ? '/path/to/app.db'
                            : dsType === 'http'
                              ? 'https://api.example.com/v1'
                              : dsType === 'script'
                                ? 'extractors/tiktok_ads'
                                : 'postgres://user:pass@host:5432/db?sslmode=disable'
                      }
                      className={`cr-input font-mono ${isServerSQLType(dsType) && dsInputMode === 'dsn' ? 'pr-9' : ''}`}
                    />
                    {isServerSQLType(dsType) && dsInputMode === 'dsn' && (
                      <button
                        type="button"
                        onClick={() => setShowDsnSecret((v) => !v)}
                        title={showDsnSecret ? (isZh ? '隐藏连接串' : 'Hide DSN') : isZh ? '查看明文连接串' : 'Show DSN'}
                        aria-label={showDsnSecret ? 'Hide DSN' : 'Show DSN'}
                        className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                      >
                        {showDsnSecret ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                      </button>
                    )}
                  </div>
                </div>
                {(dsType === 'http' || dsType === 'script') && (
                  <div>
                    <label className="cr-label">
                      {dsType === 'http' ? t('datasources.bearerToken') : t('datasources.apiKey')}
                    </label>
                    <div className="relative">
                      <input
                        type={showSecret ? 'text' : 'password'}
                        value={dsSecret}
                        onChange={(e) => setDsSecret(e.target.value)}
                        placeholder={
                          loadingSecrets
                            ? isZh
                              ? '正在读取...'
                              : 'Loading...'
                            : t('datasources.secretPlaceholder')
                        }
                        className="cr-input pr-9"
                      />
                      <button
                        type="button"
                        onClick={() => setShowSecret((v) => !v)}
                        title={showSecret ? (isZh ? '隐藏密钥' : 'Hide secret') : isZh ? '查看明文密钥' : 'Show secret'}
                        aria-label={showSecret ? 'Hide secret' : 'Show secret'}
                        className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer rounded-md p-1 text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700"
                      >
                        {showSecret ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}

            <div className="grid max-w-sm gap-4 sm:grid-cols-2">
              <div>
                <label className="cr-label">{t('datasources.maxConcurrency')}</label>
                <input
                  type="number"
                  min={1}
                  value={dsMaxConc}
                  onChange={(e) => setDsMaxConc(Number(e.target.value))}
                  className="cr-input font-mono"
                />
              </div>
              <div>
                <label className="cr-label">{t('datasources.qpsLimit')}</label>
                <input
                  type="number"
                  min={1}
                  value={dsQPS}
                  onChange={(e) => setDsQPS(Number(e.target.value))}
                  className="cr-input font-mono"
                />
              </div>
            </div>

            {formTestResult && (
              <div
                className={`rounded-xl px-3.5 py-2.5 text-xs ${
                  formTestResult.ok
                    ? 'border border-emerald-200 bg-emerald-50/70 text-emerald-800'
                    : 'border border-rose-200 bg-rose-50/70 text-rose-700'
                }`}
              >
                {formTestResult.ok ? (
                  <span className="inline-flex items-center gap-1.5 font-medium">
                    <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                    {isZh
                      ? `连接正常 · 耗时 ${formTestResult.latency_ms ?? 0} ms`
                      : `Connected · ${formTestResult.latency_ms ?? 0} ms`}
                  </span>
                ) : (
                  <div className="space-y-0.5">
                    <div className="font-medium">
                      {isZh
                        ? `连接失败：${summarizeConnError(formTestResult.error, true)}`
                        : `Connection failed: ${summarizeConnError(formTestResult.error, false)}`}
                    </div>
                    {formTestResult.error &&
                      summarizeConnError(formTestResult.error, isZh) !== formTestResult.error && (
                        <div className="font-mono text-[11px] opacity-75">{formTestResult.error}</div>
                      )}
                  </div>
                )}
              </div>
            )}

            <div className="flex items-center gap-2.5 pt-2">
              <button
                type="button"
                onClick={handleTestFormConnection}
                disabled={testingForm}
                className="cr-btn-secondary"
              >
                <PlugZap className="h-3.5 w-3.5 text-slate-500" />
                {testingForm ? t('datasources.testing') : t('datasources.testConnection')}
              </button>
              <button type="submit" disabled={saving} className="cr-btn-primary">
                {saving
                  ? t('common.saving')
                  : isEditing
                    ? t('common.saveChanges')
                    : t('datasources.saveDatasource')}
              </button>
              {isEditing && (
                <button
                  type="button"
                  onClick={requestCloseForm}
                  className="cr-btn-secondary"
                >
                  {isZh ? '取消' : 'Cancel'}
                </button>
              )}
            </div>
          </form>
        </section>
      )}

      {/* Full-Width Configured Datasources Table */}
      <section className="cr-card p-6">
        <div className="mb-4 flex items-center gap-2">
          <Database className="h-4 w-4 text-slate-500" />
          <h2 className="text-[14px] font-semibold text-slate-900">
            {t('datasources.configuredTitle', { count: datasources.length })}
          </h2>
        </div>

        {datasources.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-200 bg-slate-50/40 py-10 text-center text-[13px] text-slate-500">
            {t('datasources.emptyPrefix')}
            <code className="font-mono text-slate-600">{activeProject}</code>
            {t('datasources.emptySuffix')}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-100 text-[11px] uppercase tracking-wider text-slate-500">
                <tr>
                  <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('datasources.colSourceRef')}</th>
                  <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('datasources.colType')}</th>
                  <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('datasources.colLimits')}</th>
                  <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('datasources.colSecrets')}</th>
                  <th className="whitespace-nowrap px-3 py-2.5 font-medium">{t('datasources.colStatus')}</th>
                  <th className="whitespace-nowrap px-3 py-2.5 text-right font-medium">{t('datasources.colActions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {datasources.map((d) => {
                  const tr = rowTestResults[d.name];
                  const isTesting = Boolean(testingRows[d.name]);
                  const isEditingThis = editingDs?.id === d.id && showForm;
                  return (
                    <tr
                      key={d.id}
                      className={isEditingThis ? 'bg-slate-50/90' : 'hover:bg-slate-50/60'}
                    >
                      <td className="whitespace-nowrap px-3 py-3 font-mono font-semibold text-slate-900">{d.name}</td>
                      <td className="whitespace-nowrap px-3 py-3">
                        <span className="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-700">
                          {d.type}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-3 py-3 font-mono text-slate-600">
                        conc={d.max_concurrency} · qps={d.qps_limit}
                      </td>
                      <td className="whitespace-nowrap px-3 py-3 font-mono text-slate-500">
                        {d.secret_keys && d.secret_keys.length > 0 ? d.secret_keys.join(', ') : '-'}
                      </td>
                      <td className="px-3 py-3">
                        {isTesting ? (
                          <span className="inline-flex items-center gap-1.5 rounded-full bg-slate-100 px-2.5 py-0.5 text-[11px] font-medium text-slate-600">
                            <Loader2 className="h-3 w-3 animate-spin text-slate-400" />
                            {isZh ? '连接测试中...' : 'Testing...'}
                          </span>
                        ) : tr ? (
                          tr.ok ? (
                            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                              <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                              {isZh ? '连接正常' : 'Connected'}
                              {tr.latency_ms !== undefined && (
                                <span className="font-mono text-[11px] opacity-80">· {tr.latency_ms} ms</span>
                              )}
                            </span>
                          ) : (
                            <div className="flex flex-wrap items-center gap-1.5" title={tr.error}>
                              <span className="inline-flex items-center gap-1.5 rounded-full bg-rose-50 px-2.5 py-0.5 text-[11px] font-medium text-rose-700 ring-1 ring-rose-200/70">
                                <span className="h-1.5 w-1.5 rounded-full bg-rose-500" />
                                {isZh ? '连接失败' : 'Failed'}
                              </span>
                              <span className="max-w-[220px] truncate text-[11px] text-rose-600">
                                {summarizeConnError(tr.error, isZh)}
                              </span>
                            </div>
                          )
                        ) : d.enabled ? (
                          <span className="inline-flex items-center gap-1.5 rounded-full bg-slate-100/90 px-2.5 py-0.5 text-[11px] font-medium text-slate-600">
                            <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                            {isZh ? '已启用' : 'Enabled'}
                          </span>
                        ) : (
                          <span className="inline-flex items-center gap-1.5 rounded-full bg-slate-100 px-2.5 py-0.5 text-[11px] font-medium text-slate-500">
                            <span className="h-1.5 w-1.5 rounded-full bg-slate-300" />
                            {isZh ? '已停用' : 'Disabled'}
                          </span>
                        )}
                      </td>
                      <td className="whitespace-nowrap px-3 py-3 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => openEditForm(d)}
                            className={`cr-btn-sm ${isEditingThis ? 'border-[var(--cr-accent)] text-[var(--cr-accent-text)]' : ''}`}
                          >
                            <Pencil className="h-3 w-3" />
                            {isZh ? '编辑' : 'Edit'}
                          </button>
                          <button
                            type="button"
                            disabled={isTesting}
                            onClick={() => handleTestSavedDataSource(d.name)}
                            className="cr-btn-sm"
                          >
                            <PlugZap className="h-3 w-3" />
                            {t('datasources.test')}
                          </button>
                          <button
                            type="button"
                            onClick={() => setDeleteTarget({ id: d.id, name: d.name })}
                            className="cursor-pointer rounded-md p-1.5 text-slate-400 transition-colors hover:bg-rose-50 hover:text-rose-600"
                            title={t('datasources.deleteTooltip')}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Custom Delete Confirmation Modal */}
      {deleteTarget && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="delete-ds-title"
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/35 p-4 backdrop-blur-[2px]"
          onClick={() => {
            if (!deleting) setDeleteTarget(null);
          }}
        >
          <div
            className="w-full max-w-md rounded-xl border border-slate-200/90 bg-white p-6 shadow-2xl shadow-slate-900/15"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start gap-3.5">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-rose-50 text-rose-600 ring-1 ring-rose-100">
                <AlertTriangle className="h-5 w-5" />
              </div>
              <div className="min-w-0 flex-1">
                <h3 id="delete-ds-title" className="text-[15px] font-semibold text-slate-900">
                  {isZh ? '删除数据源' : 'Delete Datasource'}
                </h3>
                <p className="mt-1.5 text-[13px] leading-relaxed text-slate-600">
                  {isZh ? (
                    <>
                      确定删除数据源{' '}
                      <code className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[12px] font-semibold text-slate-900">
                        {deleteTarget.name}
                      </code>{' '}
                      吗？引用该数据源的报表与定时任务将无法执行，此操作不可撤销。
                    </>
                  ) : (
                    <>
                      Are you sure you want to delete{' '}
                      <code className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[12px] font-semibold text-slate-900">
                        {deleteTarget.name}
                      </code>
                      ? Pipelines and schedules referencing it will stop working. This action cannot be undone.
                    </>
                  )}
                </p>
              </div>
            </div>

            <div className="mt-6 flex items-center justify-end gap-2.5">
              <button
                type="button"
                disabled={deleting}
                onClick={() => setDeleteTarget(null)}
                className="cr-btn-secondary"
              >
                {isZh ? '取消' : 'Cancel'}
              </button>
              <button
                type="button"
                disabled={deleting}
                onClick={handleConfirmDelete}
                className="inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-rose-600 px-4 text-[13px] font-medium text-white shadow-xs transition-colors hover:bg-rose-700 disabled:cursor-not-allowed disabled:opacity-60"
              >
                {deleting ? (
                  <>
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    {isZh ? '删除中...' : 'Deleting...'}
                  </>
                ) : isZh ? (
                  '确认删除'
                ) : (
                  'Delete'
                )}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
