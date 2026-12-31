import { useState } from 'react';
import { AlertCircle, Check, FolderKanban, Plus, Trash2, X } from 'lucide-react';
import { api, MCPConfigInfo, ProjectItem } from '../api';
import { PageHeader } from '../components/PageHeader';
import { useI18n } from '../i18n';
import { applyProjectTheme, PROJECT_THEMES, ProjectThemeKey, resolveProjectTheme } from '../theme';

interface ProjectsPageProps {
  projects: ProjectItem[];
  activeProject: string;
  mcpConfigInfo: MCPConfigInfo | null;
  onSwitchProject: (id: string) => Promise<void>;
  onRefreshAll: () => Promise<void>;
  onNotify: (msg: string) => void;
}

// Role scope: System Admin (`projects:manage`) — global business project isolation management.
export function ProjectsPage({
  projects,
  activeProject,
  mcpConfigInfo,
  onSwitchProject,
  onRefreshAll,
  onNotify,
}: ProjectsPageProps) {
  const { locale, t } = useI18n();
  const isZh = locale === 'zh-CN';
  const [showForm, setShowForm] = useState(false);
  const [projID, setProjID] = useState('');
  const [projName, setProjName] = useState('');
  const [projDesc, setProjDesc] = useState('');
  const [projColor, setProjColor] = useState<ProjectThemeKey>('indigo');
  const [repoPath, setRepoPath] = useState('');
  const [creatingProj, setCreatingProj] = useState(false);
  const [savingColorId, setSavingColorId] = useState('');
  const [nameError, setNameError] = useState('');
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [purgeFilesOnDelete, setPurgeFilesOnDelete] = useState(false);
  const [deletingProjectId, setDeletingProjectId] = useState('');

  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!projName.trim() && !projID.trim()) {
      setNameError(t('validation.projectNameRequired'));
      return;
    }
    setNameError('');
    setCreatingProj(true);
    try {
      const created = await api<ProjectItem & { chartrun_yaml_path?: string }>('/api/v1/projects', {
        method: 'POST',
        body: JSON.stringify({
          id: projID.trim(),
          name: projName.trim() || projID.trim(),
          description: projDesc.trim(),
          color: projColor,
          repo_path: repoPath.trim() || undefined,
        }),
      });
      setProjID('');
      setProjName('');
      setProjDesc('');
      setRepoPath('');
      setShowForm(false);
      await onSwitchProject(created.id);
      onNotify(
        created.chartrun_yaml_path
          ? t('projects.notifyCreatedWithYaml', { name: created.name, id: created.id })
          : t('projects.notifyCreated', { name: created.name, id: created.id }),
      );
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setCreatingProj(false);
    }
  };

  const handleUpdateColor = async (p: ProjectItem, nextColor: ProjectThemeKey) => {
    const currentResolved = resolveProjectTheme(p.id, p.color).key;
    if (p.color === nextColor || (!p.color && currentResolved === nextColor)) {
      return;
    }
    setSavingColorId(p.id);
    // Apply immediately when updating the currently active project for instant visual feedback.
    if (p.id === activeProject) {
      applyProjectTheme(p.id, nextColor);
    }
    try {
      await api<ProjectItem>(`/api/v1/projects/${encodeURIComponent(p.id)}`, {
        method: 'PATCH',
        body: JSON.stringify({ color: nextColor }),
      });
      await onRefreshAll();
      const themeObj = PROJECT_THEMES.find((item) => item.key === nextColor);
      const colorName = themeObj ? (isZh ? themeObj.labelZh : themeObj.labelEn) : nextColor;
      onNotify(
        isZh
          ? `项目「${p.name}」主题色已更新为${colorName}`
          : `Updated theme color for "${p.name}" to ${colorName}`,
      );
    } catch (err) {
      if (p.id === activeProject) {
        applyProjectTheme(p.id, p.color);
      }
      onNotify((err as Error).message);
    } finally {
      setSavingColorId('');
    }
  };

  const handleDeleteProject = async (id: string) => {
    setDeletingProjectId(id);
    try {
      const qs = purgeFilesOnDelete ? '?purge_files=true' : '';
      await api(`/api/v1/projects/${encodeURIComponent(id)}${qs}`, { method: 'DELETE' });
      setConfirmDeleteId(null);
      setPurgeFilesOnDelete(false);
      if (activeProject === id) {
        await onSwitchProject('default');
      } else {
        await onRefreshAll();
      }
      onNotify(
        purgeFilesOnDelete
          ? isZh
            ? `已删除项目「${id}」并清理磁盘工作区文件与快照`
            : `Deleted project "${id}" and purged workspace files`
          : t('projects.notifyDeleted', { id }),
      );
    } catch (err) {
      onNotify((err as Error).message);
    } finally {
      setDeletingProjectId('');
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('projects.title')}
        scope={{ kind: 'global' }}
        actions={
          <button
            type="button"
            onClick={() => setShowForm((v) => !v)}
            className={showForm ? 'cr-btn-secondary' : 'cr-btn-primary'}
          >
            {showForm ? <X className="h-3.5 w-3.5" /> : <Plus className="h-3.5 w-3.5" />}
            {showForm ? t('common.close') : t('projects.newBtn')}
          </button>
        }
      />

      {showForm && (
        <section className="cr-card p-6">
          <div className="mb-5 flex items-center gap-2 border-b border-slate-100 pb-4">
            <FolderKanban className="h-4 w-4 text-slate-600" />
            <h2 className="text-[14px] font-semibold text-slate-900">{t('projects.createTitle')}</h2>
          </div>
          <form onSubmit={handleCreateProject} noValidate className="max-w-2xl space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <label className="cr-label">{t('projects.displayName')}</label>
                <input
                  value={projName}
                  onChange={(e) => {
                    setProjName(e.target.value);
                    if (nameError) setNameError('');
                  }}
                  placeholder={t('projects.displayNamePlaceholder')}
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
                <label className="cr-label">{t('projects.slugId')}</label>
                <input
                  value={projID}
                  onChange={(e) => setProjID(e.target.value)}
                  placeholder={t('projects.slugIdPlaceholder')}
                  className="cr-input font-mono"
                />
              </div>
            </div>
            <div>
              <label className="cr-label">{t('projects.description')}</label>
              <input
                value={projDesc}
                onChange={(e) => setProjDesc(e.target.value)}
                placeholder={t('projects.descriptionPlaceholder')}
                className="cr-input"
              />
            </div>
            <div>
              <label className="cr-label">{isZh ? '主题配色' : 'Theme Color'}</label>
              <div className="flex flex-wrap items-center gap-2">
                {PROJECT_THEMES.map((theme) => {
                  const selected = projColor === theme.key;
                  const label = isZh ? theme.labelZh : theme.labelEn;
                  return (
                    <button
                      key={theme.key}
                      type="button"
                      onClick={() => setProjColor(theme.key)}
                      title={label}
                      className={`inline-flex cursor-pointer items-center gap-2 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-all ${
                        selected
                          ? 'border-slate-900 bg-slate-50 text-slate-900 shadow-2xs'
                          : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:text-slate-900'
                      }`}
                    >
                      <span
                        style={{ backgroundColor: theme.accent }}
                        className="flex h-4 w-4 items-center justify-center rounded-full text-white"
                      >
                        {selected && <Check className="h-2.5 w-2.5 stroke-[3]" />}
                      </span>
                      {label}
                    </button>
                  );
                })}
              </div>
            </div>
            <div>
              <label className="cr-label">{t('projects.repoPath')}</label>
              <input
                value={repoPath}
                onChange={(e) => setRepoPath(e.target.value)}
                placeholder={t('projects.repoPathPlaceholder')}
                className="cr-input font-mono"
              />
              <p className="mt-1 text-[12px] text-slate-500">{t('projects.repoPathHint')}</p>
            </div>
            <div className="pt-1">
              <button type="submit" disabled={creatingProj} className="cr-btn-primary">
                {creatingProj ? t('projects.creating') : t('projects.createBtn')}
              </button>
            </div>
          </form>
        </section>
      )}

      <section className="cr-card p-6">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-[14px] font-semibold text-slate-900">
            {t('projects.allTitle', { count: projects.length })}
          </h2>
        </div>
        <div className="divide-y divide-slate-100 rounded-xl border border-slate-100">
          {projects.map((p) => {
            const isCurrent = p.id === activeProject;
            const showSlug = p.name.trim().toLowerCase() !== p.id.trim().toLowerCase();
            const resolvedTheme = resolveProjectTheme(p.id, p.color);
            const initial = (p.name || p.id || '?').trim().charAt(0).toUpperCase();
            const isSavingColor = savingColorId === p.id;
            return (
              <div
                key={p.id}
                className={`flex flex-wrap items-center justify-between gap-4 px-4 py-3.5 transition-colors ${
                  isCurrent ? 'bg-slate-50/90' : 'bg-white hover:bg-slate-50/50'
                }`}
              >
                <div className="flex min-w-0 items-center gap-3">
                  <span
                    style={{ backgroundColor: resolvedTheme.accent }}
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-xs font-bold text-white shadow-xs transition-colors"
                  >
                    {initial}
                  </span>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-[13px] font-semibold text-slate-900">{p.name}</span>
                      {showSlug && (
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                          {p.id}
                        </span>
                      )}
                      {isCurrent && (
                        <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 ring-1 ring-emerald-200/70">
                          {t('common.active')}
                        </span>
                      )}
                    </div>
                    {p.description && <p className="mt-0.5 text-xs text-slate-500">{p.description}</p>}
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-3">
                  {/* Inline Theme Swatch Picker */}
                  <div
                    className="flex items-center gap-1.5 rounded-lg border border-slate-200/80 bg-white px-2 py-1"
                    role="radiogroup"
                    aria-label={isZh ? `${p.name} 主题色` : `${p.name} theme color`}
                  >
                    {PROJECT_THEMES.map((theme) => {
                      const active = resolvedTheme.key === theme.key;
                      const label = isZh ? theme.labelZh : theme.labelEn;
                      return (
                        <button
                          key={theme.key}
                          type="button"
                          role="radio"
                          aria-checked={active}
                          disabled={isSavingColor}
                          onClick={() => handleUpdateColor(p, theme.key)}
                          title={label}
                          style={{ backgroundColor: theme.accent }}
                          className={`flex h-4 w-4 cursor-pointer items-center justify-center rounded-full text-white transition-transform hover:scale-110 disabled:cursor-wait ${
                            active ? 'ring-2 ring-slate-900/25 ring-offset-1' : 'opacity-75 hover:opacity-100'
                          }`}
                        >
                          {active && <Check className="h-2.5 w-2.5 stroke-[3]" />}
                        </button>
                      );
                    })}
                  </div>

                  {!isCurrent && (
                    <button
                      type="button"
                      onClick={() => onSwitchProject(p.id)}
                      className="cr-btn-sm"
                    >
                      {t('projects.switch')}
                    </button>
                  )}
                  {p.id !== 'default' && (
                    <button
                      type="button"
                      onClick={() => {
                        setConfirmDeleteId((cur) => (cur === p.id ? null : p.id));
                        setPurgeFilesOnDelete(false);
                      }}
                      className={`cursor-pointer rounded-md p-1.5 transition-colors ${
                        confirmDeleteId === p.id
                          ? 'bg-rose-50 text-rose-600'
                          : 'text-slate-400 hover:bg-rose-50 hover:text-rose-600'
                      }`}
                      title={t('projects.deleteTooltip')}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
                {confirmDeleteId === p.id && (
                  <div className="mt-2.5 flex w-full flex-wrap items-center justify-between gap-3 rounded-lg border border-rose-200 bg-rose-50/70 px-3.5 py-2.5 text-xs">
                    <div className="flex flex-wrap items-center gap-3 text-rose-900">
                      <span className="font-medium">
                        {isZh ? `确认删除项目「${p.name}」？` : `Delete project "${p.name}"?`}
                      </span>
                      <label className="inline-flex cursor-pointer items-center gap-1.5 text-[12px] text-rose-800">
                        <input
                          type="checkbox"
                          checked={purgeFilesOnDelete}
                          onChange={(e) => setPurgeFilesOnDelete(e.target.checked)}
                          className="h-3.5 w-3.5 rounded border-rose-300 text-rose-600"
                        />
                        {isZh
                          ? '同时清理磁盘工作区文件与历史快照（不可恢复）'
                          : 'Also purge workspace files & snapshots on disk'}
                      </label>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        disabled={deletingProjectId === p.id}
                        onClick={() => {
                          setConfirmDeleteId(null);
                          setPurgeFilesOnDelete(false);
                        }}
                        className="cr-btn-sm !h-7"
                      >
                        {isZh ? '取消' : 'Cancel'}
                      </button>
                      <button
                        type="button"
                        disabled={deletingProjectId === p.id}
                        onClick={() => handleDeleteProject(p.id)}
                        className="inline-flex h-7 cursor-pointer items-center rounded-lg bg-rose-600 px-3 text-xs font-medium text-white transition-colors hover:bg-rose-700 disabled:opacity-60"
                      >
                        {deletingProjectId === p.id
                          ? isZh
                            ? '删除中...'
                            : 'Deleting...'
                          : isZh
                            ? '确认删除'
                            : 'Confirm Delete'}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>

        {mcpConfigInfo?.project_workspace_dir && (
          <div className="mt-4 rounded-xl bg-slate-50 px-3.5 py-2.5 text-xs text-slate-500">
            {t('projects.activeWorkspace')}
            <code className="break-all font-mono text-slate-700">{mcpConfigInfo.project_workspace_dir}</code>
          </div>
        )}
      </section>
    </div>
  );
}
