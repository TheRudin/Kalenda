import { defineConfig } from '@playwright/test';

export default defineConfig({
	testDir: './tests',
	timeout: 30_000,
	use: {
		baseURL: process.env.KALENDA_BASE_URL || 'http://127.0.0.1:8096',
		headless: true
	}
});
