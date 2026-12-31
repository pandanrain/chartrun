import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { formatEdition, I18nProvider, useI18n } from './index';
import { en } from './locales/en';
import { zhCN } from './locales/zh-CN';

function Probe() {
  const { locale, setLocale, t } = useI18n();
  return (
    <div>
      <span data-testid="locale">{locale}</span>
      <span data-testid="title">{t('nav.dashboard')}</span>
      <span data-testid="interp">{t('frame.meta', { count: 42 })}</span>
      <span data-testid="edition">{formatEdition('free', t)}</span>
      <button type="button" onClick={() => setLocale(locale === 'zh-CN' ? 'en' : 'zh-CN')}>
        toggle
      </button>
    </div>
  );
}

describe('i18n provider and locale dictionaries', () => {
  it('keeps en and zh-CN translation keys in full parity with non-empty values', () => {
    const enKeys = Object.keys(en).sort();
    const zhKeys = Object.keys(zhCN).sort();
    expect(zhKeys).toEqual(enKeys);

    for (const key of enKeys as (keyof typeof en)[]) {
      expect(en[key].trim().length, `empty en key: ${key}`).toBeGreaterThan(0);
      expect(zhCN[key].trim().length, `empty zh-CN key: ${key}`).toBeGreaterThan(0);
    }
  });

  it('switches locale, updates documentElement.lang, persists to localStorage, and interpolates params', async () => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    const user = userEvent.setup();
    render(
      <I18nProvider>
        <Probe />
      </I18nProvider>,
    );

    expect(screen.getByTestId('locale')).toHaveTextContent('zh-CN');
    expect(document.documentElement.lang).toBe('zh-CN');
    expect(screen.getByTestId('title')).toHaveTextContent(zhCN['nav.dashboard']);
    expect(screen.getByTestId('interp')).toHaveTextContent('42');
    expect(screen.getByTestId('edition')).toHaveTextContent(zhCN['edition.community']);

    await user.click(screen.getByRole('button', { name: 'toggle' }));

    expect(screen.getByTestId('locale')).toHaveTextContent('en');
    expect(document.documentElement.lang).toBe('en');
    expect(window.localStorage.getItem('chartrun_locale')).toBe('en');
    expect(screen.getByTestId('title')).toHaveTextContent(en['nav.dashboard']);
    expect(screen.getByTestId('edition')).toHaveTextContent(en['edition.community']);
  });

  it('prefers URL ?locale= query parameter over localStorage (for headless PNG/PDF rendering)', () => {
    window.localStorage.setItem('chartrun_locale', 'en');
    window.history.replaceState(null, '', '/_internal/render-frame?pipeline=foo&locale=zh-CN');
    try {
      render(
        <I18nProvider>
          <Probe />
        </I18nProvider>,
      );
      expect(screen.getByTestId('locale')).toHaveTextContent('zh-CN');
      expect(screen.getByTestId('title')).toHaveTextContent(zhCN['nav.dashboard']);
    } finally {
      window.history.replaceState(null, '', '/');
    }
  });
});
