import { expect, test } from '@playwright/test';

test('login flow, library rendering, search, and admin session monitor', async ({ page }) => {
	await page.goto('/login');

	await expect(page.getByText('Kalenda.', { exact: true })).toBeVisible();
	await page.fill('#login-username', process.env.KALENDA_ADMIN_USER || 'admin');
	await page.fill('#login-password', process.env.KALENDA_ADMIN_PASS || 'kalenda123');
	await page.click('button[type="submit"]');

	await page.waitForURL('**/');
	await expect(page.getByPlaceholder('Filme oder Serien suchen…')).toBeVisible();

	await page.getByPlaceholder('Filme oder Serien suchen…').fill('Kalenda');
	await page.waitForTimeout(300);

	await page.goto('/admin');
	await expect(page.getByText('Admin & Live-Session-Monitor')).toBeVisible();
	await expect(page.getByText('Direct Play (Zero-Copy)')).toBeVisible();
});
