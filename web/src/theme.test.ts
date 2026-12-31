import { describe, expect, it } from 'vitest';
import { applyProjectTheme, hashProjectTheme, PROJECT_THEMES, resolveProjectTheme } from './theme';

describe('project theme utilities', () => {
  it('hashProjectTheme is deterministic and returns a valid theme', () => {
    const first = hashProjectTheme('gochat');
    const second = hashProjectTheme('gochat');
    expect(first).toEqual(second);
    expect(PROJECT_THEMES).toContain(first);
  });

  it('resolveProjectTheme honors explicit color key and falls back to hash', () => {
    expect(resolveProjectTheme('any_project', 'EMERALD').key).toBe('emerald');
    expect(resolveProjectTheme('any_project', 'rose').key).toBe('rose');
    expect(resolveProjectTheme('any_project', 'unknown_color')).toEqual(
      hashProjectTheme('any_project'),
    );
  });

  it('applyProjectTheme injects CSS custom properties onto documentElement', () => {
    const applied = applyProjectTheme('growth', 'indigo');
    expect(applied.key).toBe('indigo');
    const style = document.documentElement.style;
    expect(style.getPropertyValue('--cr-accent')).toBe('#4f46e5');
    expect(style.getPropertyValue('--cr-accent-hover')).toBe('#4338ca');
    expect(style.getPropertyValue('--cr-accent-text')).toBe('#4338ca');
  });
});
