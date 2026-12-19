import { expect, test } from 'bun:test'
import { startDashboard } from './harness'

test('Devin CLI can be excluded from combos and restored without a connection', async () => {
  const app = await startDashboard(20580, {
    AUTO_UPDATE: 'false',
    UPDATE_URL: 'http://127.0.0.1:1',
    UPSTREAM_API_BASE: 'http://127.0.0.1:1',
  })
  const { page, baseURL } = app
  const provider = baseURL + '/dashboard/providers/devin-cli'
  async function openPicker() {
    await page.goto(baseURL + '/dashboard/combos')
    await page.getByRole('button', { name: 'Create Combo' }).first().click()
    const settings = page.waitForResponse(r => r.url() === baseURL + '/api/settings' && r.ok())
    await page.getByText('Add Models Manually').click()
    await settings
    await page.getByText('OpenCode Free', { exact: true }).waitFor()
    expect(await page.getByText(/MiMo Code Free|OpenCode CLI \(ACP\)/).count()).toBe(0)
  }
  try {
    await openPicker()
    await page.getByText('Devin CLI', { exact: true }).waitFor()
    await page.goto(provider)
    await page.getByRole('button', { name: 'Disable Devin CLI' }).click()
    const enable = page.getByRole('button', { name: 'Enable Devin CLI' })
    await enable.waitFor()
    await page.reload()
    await enable.waitFor()
    await openPicker()
    expect(await page.getByText('Devin CLI', { exact: true }).count()).toBe(0)
    await page.goto(provider)
    await enable.click()
    await page.getByRole('button', { name: 'Disable Devin CLI' }).waitFor()
    await openPicker()
    await page.getByText('Devin CLI', { exact: true }).waitFor()
  } finally {
    await app.stop()
  }
}, 90_000)
