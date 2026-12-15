import { expect, test } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const binDir = fileURLToPath(new URL('../../bin/', import.meta.url))
const suffix = process.platform === 'win32' ? '.exe' : ''
const fixtureName = 'process-fixture' + suffix

test('loads the panel and lists a newly started local process', async ({ page }) => {
  const dataDir = await mkdtemp(join(tmpdir(), 'process-panel-'))
  const panel = spawn(join(binDir, 'process-panel' + suffix), ['-port', '0', '-data-dir', dataDir])
  panel.stderr.pipe(process.stderr, { end: false })
  const panelClosed = new Promise(resolve => panel.once('close', resolve))
  const output = createInterface({ input: panel.stdout })

  try {
    const url = await Promise.race([
      once(output, 'line', { signal: AbortSignal.timeout(10_000) }).then(([line]) => {
        const match = /^Process Panel is listening at (http:\/\/127\.0\.0\.1:\d+)$/.exec(line)
        if (!match) throw new Error(`Unexpected panel output: ${line}`)
        return match[1]
      }),
      panelClosed.then(code => { throw new Error(`Panel exited during startup (${code})`) }),
      once(panel, 'error').then(([error]) => { throw error }),
    ])

    await page.goto(url)
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    await expect(page.getByRole('table', { name: 'Process preview' })).toBeVisible()
    const navigation = page.getByRole('navigation', { name: 'Main navigation' })
    await expect(navigation.getByRole('link')).toHaveText([
      'Overview', 'Projects', 'Processes', 'Docker', 'Ports', 'Agents', 'History', 'Settings',
    ])

    const fixture = spawn(join(binDir, fixtureName), [], { stdio: ['pipe', 'ignore', 'inherit'] })
    const fixtureClosed = new Promise(resolve => fixture.once('close', resolve))
    try {
      await once(fixture, 'spawn')
      await page.getByRole('link', { name: 'View all processes' }).click()
      await expect(page.getByRole('heading', { name: 'Processes', exact: true })).toBeVisible()
      await page.getByRole('searchbox', { name: 'Filter by name or PID' }).fill(String(fixture.pid))
      await page.getByRole('button', { name: 'Refresh' }).click()
      const row = page.getByRole('row').filter({
        has: page.getByRole('cell', { name: String(fixture.pid), exact: true }),
      })
      const expectedName = new RegExp(`^${fixtureName.replace('.', '\\.')}$`, 'i')
      await expect(row.getByRole('cell', { name: expectedName })).toBeVisible()
    } finally {
      fixture.stdin.end()
      await fixtureClosed
    }

    await navigation.getByRole('link', { name: 'Settings' }).click()
    await page.getByRole('button', { name: 'Dark' }).click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await page.reload()
    await expect(page.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await page.getByRole('button', { name: 'Light' }).click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  } finally {
    output.close()
    panel.kill()
    await panelClosed
    await rm(dataDir, { recursive: true, force: true })
  }
})
