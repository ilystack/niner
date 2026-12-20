import { expect, test } from 'bun:test'
import { startDashboard } from './harness'

test('combo draft groups added models by declared context without changing membership', async () => {
  const app = await startDashboard(20581, { AUTO_UPDATE: 'false' })
  const { page, baseURL } = app
  page.setDefaultTimeout(7000)
  try {
    const connection = await page.request.post(baseURL + '/api/connections', {
      data: { provider: 'ki', authType: 'apikey', name: 'Context test', data: { apiKey: 'test' } },
    })
    expect(connection.ok()).toBe(true)
    for (const [id, contextWindow] of [['ctx-long-a', 1000000], ['ctx-long-b', 1000000], ['ctx-unknown', 0]] as const) {
      const response = await page.request.post(baseURL + '/api/models/custom', {
        data: {
          key: `ki|${id}|llm`,
          value: { providerAlias: 'ki', id, type: 'llm', name: id, contextWindow, maxOutput: contextWindow ? 32000 : 0 },
        },
      })
      expect(response.ok()).toBe(true)
    }

    await page.goto(baseURL + '/dashboard/combos')
    await page.getByRole('button', { name: /Create Combo/ }).first().click()
    const order = page.getByRole('combobox', { name: 'Model order' })
    const filters = page.getByRole('group', { name: 'Filter by context window' })
    expect(await order.count()).toBe(0)
    expect(await filters.count()).toBe(0)

    await page.getByRole('button', { name: 'Add Models Manually' }).click()
    const picker = page.getByRole('dialog').filter({ hasText: 'Add Model to Combo' })
    for (const id of ['ctx-long-a', 'ctx-long-b', 'ctx-unknown']) {
      await picker.locator(`button[value="ki/${id}"]`).click()
    }
    await picker.getByRole('button', { name: 'Close', exact: true }).click()
    await order.waitFor()
    await filters.getByRole('button', { name: '1M 2', exact: true }).click()
    await page.getByText('ki/ctx-long-a', { exact: true }).waitFor()
    await page.getByText('ki/ctx-long-b', { exact: true }).waitFor()
    expect(await page.getByText('ki/ctx-unknown', { exact: true }).count()).toBe(0)
    expect(await page.getByText(/32\.0K out/).count()).toBe(2)
    await filters.getByRole('button', { name: 'Unknown 1', exact: true }).click()
    await page.getByText('ki/ctx-unknown', { exact: true }).waitFor()
    expect(await page.getByText('ki/ctx-long-a', { exact: true }).count()).toBe(0)
    await filters.getByRole('button', { name: 'All 3', exact: true }).click()
    expect(await page.getByText(/^ki\/ctx-/).count()).toBe(3)
    if (process.env.E2E_SHOTS) {
      await page.setViewportSize({ width: 390, height: 844 })
      await filters.screenshot({ path: process.env.E2E_SHOTS + '/niner-combo-context-mobile.png' })
    }
  } finally {
    await app.stop()
  }
}, 40_000)
