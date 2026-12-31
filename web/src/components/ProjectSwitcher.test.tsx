import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nProvider } from '../i18n';
import { ProjectSwitcher } from './ProjectSwitcher';

describe('ProjectSwitcher component', () => {
  it('switches projects via click, supports search when >5 projects, and opens project management', async () => {
    window.localStorage.setItem('chartrun_locale', 'en');
    const user = userEvent.setup();
    const onSelect = vi.fn();
    const onManageProjects = vi.fn();

    const projects = [
      { id: 'default', name: 'Default' },
      { id: 'gochat', name: 'GoChat Social' },
      { id: 'billing', name: 'Billing Ops' },
      { id: 'growth', name: 'Growth Lab' },
      { id: 'infra', name: 'Infra Metrics' },
      { id: 'finance', name: 'Finance Core' },
    ];

    render(
      <I18nProvider>
        <ProjectSwitcher
          projects={projects}
          activeProjectId="default"
          onSelect={onSelect}
          onManageProjects={onManageProjects}
        />
      </I18nProvider>,
    );

    const trigger = screen.getByRole('button', { expanded: false });
    await user.click(trigger);

    // Search input appears when > 5 projects
    const searchInput = screen.getByPlaceholderText(/Search/i);
    await user.type(searchInput, 'finance');

    const option = screen.getByRole('option', { name: /Finance Core/ });
    await user.click(option);
    expect(onSelect).toHaveBeenCalledWith('finance');

    // Re-open and click Manage Projects
    await user.click(screen.getByRole('button', { expanded: false }));
    await user.click(screen.getByRole('button', { name: /Manage Projects/i }));
    expect(onManageProjects).toHaveBeenCalledTimes(1);
  });
});
