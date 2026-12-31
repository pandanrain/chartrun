import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nProvider } from '../i18n';
import { GlobalSearchModal } from './GlobalSearchModal';

describe('GlobalSearchModal component', () => {
  it('filters reports, pipelines, and pages, supports keyboard Enter selection and Escape close', async () => {
    window.localStorage.setItem('chartrun_locale', 'zh-CN');
    const user = userEvent.setup();
    const onClose = vi.fn();
    const onSelectDashboardTarget = vi.fn();
    const onNavigate = vi.fn();
    const onCreateReport = vi.fn();

    render(
      <I18nProvider>
        <GlobalSearchModal
          open={true}
          activeProject="default"
          reports={[
            { name: 'weekly_exec', title: '每周经营简报', schedule: '0 9 * * 1', enabled: true, panels: [] },
          ]}
          pipelines={[
            { id: 'daily_channel_roi', name: 'daily_channel_roi', title_zh: '渠道 ROI 日报', description: '' },
          ]}
          hideGovernance={false}
          onClose={onClose}
          onSelectDashboardTarget={onSelectDashboardTarget}
          onNavigate={onNavigate}
          onCreateReport={onCreateReport}
        />
      </I18nProvider>,
    );

    const input = screen.getByRole('textbox');
    await user.type(input, '经营简报');

    expect(screen.getByText('每周经营简报')).toBeInTheDocument();
    await user.keyboard('{Enter}');

    expect(onSelectDashboardTarget).toHaveBeenCalledWith({ kind: 'report', name: 'weekly_exec' });
    expect(onClose).toHaveBeenCalledTimes(1);

    await user.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});
