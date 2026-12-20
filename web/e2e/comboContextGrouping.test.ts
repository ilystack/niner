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
    for (const [id, contextWindow, maxOutput] of [
      ['ctx-long-a', 1_000_000, 65_536],
      ['ctx-long-b', 1_048_576, 943_718],
      ['ctx-long-c', 1_050_000, 32_000],
      ['ctx-128-a', 128_000, 16_000],
      ['ctx-128-b', 131_072, 16_000],
      ['ctx-300', 300_000, 32_000],
      ['ctx-unknown', 0, 0],
      ['ctx-picker-unknown', 0, 0],
    ] as const) {
      const response = await page.request.post(baseURL + '/api/models/custom', {
        data: {
          key: `ki|${id}|llm`,
          value: { providerAlias: 'ki', id, type: 'llm', name: id, contextWindow, maxOutput },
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
    for (const id of ['ctx-long-a', 'ctx-long-b', 'ctx-long-c', 'ctx-128-a', 'ctx-128-b', 'ctx-300', 'ctx-unknown']) {
      await picker.locator(`button[value="ki/${id}"]`).click()
    }
    await picker.getByRole('button', { name: 'Set context for ki/ctx-picker-unknown' }).click()
    await picker.getByLabel('Context window for ki/ctx-picker-unknown').fill('256K')
    await picker.getByRole('button', { name: 'Save context' }).click()
    await picker.getByText('256K', { exact: true }).waitFor()
    await picker.locator('button[value="ki/ctx-picker-unknown"]').click()
    await picker.getByRole('button', { name: 'Close', exact: true }).click()
    await order.waitFor()

    // 1,000,000 / 1,048,576 / 1,050,000 share ONE 1M group
    await filters.getByRole('button', { name: '1M 3', exact: true }).click()
    await page.getByText('ki/ctx-long-a', { exact: true }).waitFor()
    await page.getByText('ki/ctx-long-b', { exact: true }).waitFor()
    await page.getByText('ki/ctx-long-c', { exact: true }).waitFor()
    expect(await page.getByText('ki/ctx-unknown', { exact: true }).count()).toBe(0)
    // Exact numbers stay visible on each row
    await page.getByText('1,048,576 ctx', { exact: true }).waitFor()
    // Output 65,536 stays visible; fabricated 943,718 displays as unknown
    expect(await page.getByText('Max output 65,536 tokens').first().isVisible()).toBe(false)
    await page.getByLabel('Limits for ki/ctx-long-a').click()
    await page.getByText('Max output 65,536 tokens').first().waitFor()
    await page.getByLabel('Limits for ki/ctx-long-b').click()
    await page.getByText('Max output unknown').first().waitFor()
    expect(await page.getByText(/943,718/).count()).toBe(0)

    // 300,000 falls into 200–256K (alongside 256K), no 300K group created
    await filters.getByRole('button', { name: '200–256K 2', exact: true }).click()
    await page.getByText('ki/ctx-300', { exact: true }).waitFor()
    await page.getByText('ki/ctx-picker-unknown', { exact: true }).waitFor()
    expect(await filters.getByRole('button', { name: /300K/ }).count()).toBe(0)

    // 128,000 / 131,072 share ONE 128K group; warning keeps EXACT smallest number
    await filters.getByRole('button', { name: '128K 2', exact: true }).click()
    await page.getByText(/Effective known context 128,000, limited by/).waitFor()
    await page.getByRole('textbox', { name: 'Click to edit' }).getByText('ki/ctx-128-a', { exact: true }).waitFor()
    await page.getByRole('textbox', { name: 'Click to edit' }).getByText('ki/ctx-128-b', { exact: true }).waitFor()

    await filters.getByRole('button', { name: 'Unknown 1', exact: true }).click()
    await page.getByText('ki/ctx-unknown', { exact: true }).waitFor()
    expect(await page.getByText('ki/ctx-long-a', { exact: true }).count()).toBe(0)
    await filters.getByRole('button', { name: 'All 8', exact: true }).click()
    expect(await page.getByRole('textbox', { name: 'Click to edit' }).getByText(/^ki\/ctx-/).count()).toBe(8)
    await page.getByRole('button', { name: 'Ctx unknown', exact: true }).click()
    await page.getByLabel('Context window for ki/ctx-unknown').fill('64K')
    await page.getByRole('button', { name: 'Save context' }).click()
    await filters.getByRole('button', { name: '≤64K 1', exact: true }).waitFor()
    await page.getByText(/Effective known context 64,000, limited by/).waitFor()
    if (process.env.E2E_SHOTS) {
      await page.setViewportSize({ width: 390, height: 844 })
      await filters.screenshot({ path: process.env.E2E_SHOTS + '/niner-combo-context-mobile.png' })
    }
  } finally {
    await app.stop()
  }
}, 40_000)
