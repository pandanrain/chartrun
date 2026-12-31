export type ProjectThemeKey =
  | 'slate'
  | 'indigo'
  | 'emerald'
  | 'amber'
  | 'sky'
  | 'rose'
  | 'violet';

export interface ProjectTheme {
  key: ProjectThemeKey;
  labelZh: string;
  labelEn: string;
  accent: string;
  hover: string;
  soft: string;
  softHover: string;
  ring: string;
  border: string;
  text: string;
}

// Order intentionally matches legacy ProjectSwitcher hash order so existing
// projects without an explicit `color` keep their familiar identity color.
export const PROJECT_THEMES: ProjectTheme[] = [
  {
    key: 'slate',
    labelZh: '曜石黑',
    labelEn: 'Slate',
    accent: '#0f172a',
    hover: '#1e293b',
    soft: 'rgba(15, 23, 42, 0.08)',
    softHover: 'rgba(15, 23, 42, 0.04)',
    ring: 'rgba(15, 23, 42, 0.14)',
    border: 'rgba(15, 23, 42, 0.28)',
    text: '#0f172a',
  },
  {
    key: 'indigo',
    labelZh: '靛蓝',
    labelEn: 'Indigo',
    accent: '#4f46e5',
    hover: '#4338ca',
    soft: 'rgba(79, 70, 229, 0.09)',
    softHover: 'rgba(79, 70, 229, 0.045)',
    ring: 'rgba(79, 70, 229, 0.18)',
    border: 'rgba(79, 70, 229, 0.36)',
    text: '#4338ca',
  },
  {
    key: 'emerald',
    labelZh: '翡翠绿',
    labelEn: 'Emerald',
    accent: '#059669',
    hover: '#047857',
    soft: 'rgba(5, 150, 105, 0.09)',
    softHover: 'rgba(5, 150, 105, 0.045)',
    ring: 'rgba(5, 150, 105, 0.18)',
    border: 'rgba(5, 150, 105, 0.36)',
    text: '#047857',
  },
  {
    key: 'amber',
    labelZh: '琥珀橙',
    labelEn: 'Amber',
    accent: '#d97706',
    hover: '#b45309',
    soft: 'rgba(217, 119, 6, 0.10)',
    softHover: 'rgba(217, 119, 6, 0.05)',
    ring: 'rgba(217, 119, 6, 0.20)',
    border: 'rgba(217, 119, 6, 0.38)',
    text: '#b45309',
  },
  {
    key: 'sky',
    labelZh: '晴空蓝',
    labelEn: 'Sky',
    accent: '#0284c7',
    hover: '#0369a1',
    soft: 'rgba(2, 132, 199, 0.09)',
    softHover: 'rgba(2, 132, 199, 0.045)',
    ring: 'rgba(2, 132, 199, 0.18)',
    border: 'rgba(2, 132, 199, 0.36)',
    text: '#0369a1',
  },
  {
    key: 'rose',
    labelZh: '玫瑰红',
    labelEn: 'Rose',
    accent: '#e11d48',
    hover: '#be123c',
    soft: 'rgba(225, 29, 72, 0.09)',
    softHover: 'rgba(225, 29, 72, 0.045)',
    ring: 'rgba(225, 29, 72, 0.18)',
    border: 'rgba(225, 29, 72, 0.36)',
    text: '#be123c',
  },
  {
    key: 'violet',
    labelZh: '紫罗兰',
    labelEn: 'Violet',
    accent: '#7c3aed',
    hover: '#6d28d9',
    soft: 'rgba(124, 58, 237, 0.09)',
    softHover: 'rgba(124, 58, 237, 0.045)',
    ring: 'rgba(124, 58, 237, 0.18)',
    border: 'rgba(124, 58, 237, 0.36)',
    text: '#6d28d9',
  },
];

const THEME_MAP = new Map<string, ProjectTheme>(PROJECT_THEMES.map((t) => [t.key, t]));

export function hashProjectTheme(projectId: string): ProjectTheme {
  const id = (projectId || 'default').trim();
  let hash = 0;
  for (let i = 0; i < id.length; i++) {
    hash = (hash * 31 + id.charCodeAt(i)) | 0;
  }
  return PROJECT_THEMES[Math.abs(hash) % PROJECT_THEMES.length];
}

export function resolveProjectTheme(projectId: string, colorKey?: string | null): ProjectTheme {
  const clean = (colorKey || '').trim().toLowerCase();
  if (clean && THEME_MAP.has(clean)) {
    return THEME_MAP.get(clean)!;
  }
  return hashProjectTheme(projectId);
}

export function applyProjectTheme(projectId: string, colorKey?: string | null): ProjectTheme {
  const theme = resolveProjectTheme(projectId, colorKey);
  if (typeof document !== 'undefined') {
    const root = document.documentElement.style;
    root.setProperty('--cr-accent', theme.accent);
    root.setProperty('--cr-accent-hover', theme.hover);
    root.setProperty('--cr-accent-soft', theme.soft);
    root.setProperty('--cr-accent-soft-hover', theme.softHover);
    root.setProperty('--cr-accent-ring', theme.ring);
    root.setProperty('--cr-accent-border', theme.border);
    root.setProperty('--cr-accent-text', theme.text);
  }
  return theme;
}
