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

test.each([
  { id: 'devin-cli', name: 'Devin CLI' },
  { id: 'opencode', name: 'OpenCode Free' },
])('disabled $name hides setup and shows a disabled provider card', async ({ id, name }) => {
  const app = await startDashboard(20580, {
    AUTO_UPDATE: 'false',
    UPSTREAM_API_BASE: 'http://127.0.0.1:1',
  })
  const { page, baseURL } = app
  const disable = page.getByRole('button', { name: `Disable ${name}` })
  const enable = page.getByRole('button', { name: `Enable ${name}` })
  const models = page.getByText('Available Models', { exact: true })
  const setup = page.getByText('No authentication required', { exact: true })
  const notice = page.getByText(/cli\.devin\.ai\/install\.sh/)
  try {
    await page.goto(baseURL + '/dashboard/providers/' + id)
    await models.waitFor()
    await setup.waitFor()
    if (id === 'devin-cli') await notice.waitFor()
    await disable.click()
    await enable.waitFor()
    await models.waitFor({ state: 'hidden' })
    await setup.waitFor({ state: 'hidden' })
    await notice.waitFor({ state: 'hidden' })

    await page.getByRole('button', { name: 'Back to Providers' }).click()
    const card = page.getByRole('button').filter({
      has: page.getByRole('heading', { name, exact: true }),
    })
    await card.getByText('Disabled', { exact: true }).waitFor()
    expect(await card.getByText('Ready', { exact: true }).count()).toBe(0)

    await card.click()
    await enable.click()
    await models.waitFor()
    await setup.waitFor()
    if (id === 'devin-cli') await notice.waitFor()
    await page.getByRole('button', { name: 'Back to Providers' }).click()
    await card.getByText('Ready', { exact: true }).waitFor()
  } finally {
    await app.stop()
  }
}, 90_000)
