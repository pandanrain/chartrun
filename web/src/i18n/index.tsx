import { createContext, ReactNode, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { en, TranslationKey } from './locales/en';
import { zhCN } from './locales/zh-CN';

export type Locale = 'zh-CN' | 'en';

const STORAGE_KEY = 'chartrun_locale';

const DICTIONARIES: Record<Locale, Record<TranslationKey, string>> = {
  'zh-CN': zhCN,
  en,
};

function normalizeLocaleParam(raw: string | null): Locale | null {
  const norm = (raw || '').trim().toLowerCase();
  if (!norm) return null;
  if (norm === 'zh' || norm.startsWith('zh-') || norm.startsWith('zh_')) {
    return 'zh-CN';
  }
  if (norm === 'en' || norm.startsWith('en-') || norm.startsWith('en_')) {
    return 'en';
  }
  return null;
}

function detectInitialLocale(): Locale {
  try {
    const qs = new URLSearchParams(window.location.search);
    const fromQuery = normalizeLocaleParam(qs.get('locale') || qs.get('lang'));
    if (fromQuery) {
      return fromQuery;
    }
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (saved === 'zh-CN' || saved === 'en') {
      return saved;
    }
    const nav = (navigator.language || '').toLowerCase();
    if (nav.startsWith('zh')) {
      return 'zh-CN';
    }
  } catch {
    // ignore storage/navigator errors
  }
  return 'en';
}

export type TranslateFn = (key: TranslationKey, params?: Record<string, string | number>) => string;

interface I18nContextValue {
  locale: Locale;
  setLocale: (next: Locale) => void;
  t: TranslateFn;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(detectInitialLocale);

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const t = useCallback<TranslateFn>(
    (key, params) => {
      const dict = DICTIONARIES[locale] || en;
      let text = dict[key] ?? en[key] ?? key;
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v));
        }
      }
      return text;
    },
    [locale],
  );

  const value = useMemo(() => ({ locale, setLocale, t }), [locale, setLocale, t]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error('useI18n must be used within I18nProvider');
  }
  return ctx;
}

export function formatEdition(edition: string | undefined, t: TranslateFn): string {
  const norm = (edition || 'free').trim().toLowerCase();
  if (norm === 'free' || norm === 'community') return t('edition.community');
  if (norm === 'pro') return t('edition.pro');
  if (norm === 'enterprise') return t('edition.enterprise');
  return edition || t('edition.community');
}
