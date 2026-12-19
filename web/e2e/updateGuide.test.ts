import { afterAll, beforeAll, expect, test } from 'bun:test'
import { startDashboard, type Dashboard } from './harness'

const SLOW = 30_000
const command = 'git pull --ff-only && docker compose up -d --build'
const feed = Bun.serve({
  hostname: '127.0.0.1',
  port: 0,
  fetch: () => Response.json({ latestVersion: '99.0.0', releaseNotes: 'A new release.' }),
})
let app: Dashboard

beforeAll(async () => {
  app = await startDashboard(20562, {
    NINER_INSTALL_METHOD: 'docker-compose-build',
    UPDATE_URL: feed.url.href,
    UPSTREAM_API_BASE: feed.url.origin,
    AUTO_UPDATE: 'true',
  })
}, 60_000)

afterAll(async () => {
  feed.stop(true)
  await app?.stop()
}, SLOW)

test('Compose users see the host command without any binary or shutdown action', async () => {
  const { page } = app
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  const sidebar = page.locator('aside').filter({ hasText: 'New version available' })
  await sidebar.getByText('Docker Compose · source').waitFor()
  expect(await sidebar.getByText('niner update').count()).toBe(0)
  await sidebar.getByRole('button', { name: 'Copy update command' }).click()
  await sidebar.getByRole('button', { name: 'Copied' }).waitFor()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)

  await sidebar.getByRole('button', { name: 'Update guide' }).click()
  const dialog = page.getByRole('dialog', { name: 'Update Niner to v99.0.0' })
  await dialog.getByText(command).waitFor()
  expect(await dialog.getByRole('button', { name: /Shutdown|Auto Update/ }).count()).toBe(0)
  await dialog.getByRole('button', { name: 'Copy', exact: true }).click()
  await dialog.getByText('Copied!').waitFor()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(command)
  await page.setViewportSize({ width: 375, height: 740 })
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.keyboard.press('Escape')
  await dialog.waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1440, height: 900 })
}, SLOW)

test('an unknown container never falls back to a native update command', async () => {
  const { page, baseURL } = app
  await page.route(/\/api\/version(?:\/check)?$/, route => route.fulfill({ json: {
    currentVersion: '1.0.0', latestVersion: '1.0.1', hasUpdate: true, releaseNotes: 'Test',
    installation: { method: 'container', label: 'Container', canSelfUpdate: false, instructions: 'Use your deployment tool.' },
  } }))
  await page.goto(baseURL + '/dashboard/endpoint')
  await page.getByRole('button', { name: 'Update guide' }).click()
  const dialog = page.getByRole('dialog', { name: 'Update Niner to v1.0.1' })
  await dialog.getByText('Use your deployment tool.').waitFor()
  expect(await dialog.getByRole('button', { name: /Copy|Auto Update/ }).count()).toBe(0)
  expect(await page.getByText('niner update').count()).toBe(0)
  await dialog.getByRole('button', { name: 'Done' }).click()
}, SLOW)

test('legacy responses do not assume the gateway is a native binary', async () => {
  const { page, baseURL } = app
  await page.route(/\/api\/version(?:\/check)?$/, route => route.fulfill({ json: {
    currentVersion: '1.0.0', latestVersion: '1.0.1', hasUpdate: true, releaseNotes: 'Test',
  } }))
  await page.goto(baseURL + '/dashboard/endpoint')
  await page.getByRole('button', { name: 'Update guide' }).click()
  const dialog = page.getByRole('dialog', { name: 'Update Niner to v1.0.1' })
  await dialog.getByText('Installation method unknown').waitFor()
  expect(await dialog.getByRole('button', { name: /Copy|Auto Update|Shutdown/ }).count()).toBe(0)
  expect(await page.getByText('niner update').count()).toBe(0)
  await dialog.getByRole('button', { name: 'Done' }).click()
}, SLOW)

test('native binaries keep the update command and both install options', async () => {
  const { page, baseURL } = app
  await page.route(/\/api\/version(?:\/check)?$/, route => route.fulfill({ json: {
    currentVersion: '1.0.0', latestVersion: '1.0.1', hasUpdate: true, releaseNotes: 'Test',
    installation: { method: 'binary', label: 'Native binary', canSelfUpdate: true, command: 'niner update' },
  } }))
  await page.goto(baseURL + '/dashboard/endpoint')
  await page.getByRole('button', { name: 'Update now' }).click()
  const dialog = page.getByRole('dialog', { name: 'Update Niner to v1.0.1' })
  await dialog.getByText('niner update').waitFor()
  expect(await dialog.getByRole('button', { name: 'Copy & Shutdown' }).count()).toBe(1)
  expect(await dialog.getByRole('button', { name: 'Auto Update' }).count()).toBe(1)
}, SLOW)
