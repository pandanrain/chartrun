import { expect, test } from '@playwright/test';

const PASSWORD = process.env.CHARTRUN_E2E_PASSWORD || 'chartrun-e2e-pass';
const USERNAME = process.env.CHARTRUN_E2E_USERNAME || 'admin';

test.describe('Chartrun Console E2E Smoke', () => {
  test('health endpoint responds ok and console authenticates & navigates core pages', async ({
    page,
    request,
  }) => {
    const health = await request.get('/healthz');
    expect(health.ok()).toBeTruthy();

    await page.goto('/dashboard');

    // Handle either first-time setup or standard sign-in if unauthenticated
    const setupHeading = page.getByText(/First-Time Setup|首次使用/);
    const loginHeading = page.getByText(/Console Sign In|控制台登录/);
    const brandText = page.getByText('Chartrun').first();
    await expect(brandText).toBeVisible();

    if (await setupHeading.isVisible({ timeout: 1500 }).catch(() => false)) {
      await page.locator('input[autocomplete="new-password"]').nth(0).fill(PASSWORD);
      await page.locator('input[autocomplete="new-password"]').nth(1).fill(PASSWORD);
      await page.locator('button[type="submit"]').click();
    } else if (await loginHeading.isVisible({ timeout: 1500 }).catch(() => false)) {
      const userInput = page.locator('input[autocomplete="username"]');
      if (await userInput.isVisible()) {
        await userInput.fill(USERNAME);
      }
      await page.locator('input[autocomplete="current-password"]').fill(PASSWORD);
      await page.locator('button[type="submit"]').click();
    }

    // Authenticated shell should now be visible
    await expect(page.locator('aside')).toBeVisible();

    // Navigate through core routes
    for (const path of ['/schedules', '/datasources', '/releases', '/settings']) {
      await page.goto(path);
      await expect(page.locator('main')).toBeVisible();
    }

    // Trigger global search with Cmd/Ctrl+K
    await page.keyboard.press(process.platform === 'darwin' ? 'Meta+k' : 'Control+k');
    await expect(page.locator('input[type="text"], input[type="search"]').first()).toBeVisible();
    await page.keyboard.press('Escape');
  });
});
