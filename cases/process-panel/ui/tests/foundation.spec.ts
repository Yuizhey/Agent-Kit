import { expect, test, type Page } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { fileURLToPath } from 'node:url'

const binDir = fileURLToPath(new URL('../../bin/', import.meta.url))
const suffix = process.platform === 'win32' ? '.exe' : ''
const fixtureName = 'process-fixture' + suffix

type Identity = { pid: number, startedAt: number }

async function stopManagedFixtures(page: Page, serviceURL: string, fixtures?: Identity[]) {
  const response = await page.request.get(`${serviceURL}/api/control`, { timeout: 2_000 }).catch(() => undefined)
  if (!response?.ok()) return

  const entries: { identity: Identity, running: boolean }[] = await response.json()
  for (const { identity, running } of entries) {
    if (!running || (fixtures && !fixtures.some(fixture =>
      fixture.pid === identity.pid && fixture.startedAt === identity.startedAt))) continue
    await page.request.post(`${serviceURL}/api/control/force`, {
      data: { identity }, timeout: 2_000,
    }).catch(() => undefined)
  }
}


test('loads the panel and lists a newly started local process', async ({ page }) => {
  const dataDir = await mkdtemp(join(tmpdir(), 'process-panel-'))
  const panel = spawn(join(binDir, 'process-panel' + suffix), ['-port', '0', '-data-dir', dataDir])
  panel.stderr.pipe(process.stderr, { end: false })
  const panelClosed = new Promise(resolve => panel.once('close', resolve))
  const output = createInterface({ input: panel.stdout })
  let serviceURL: string | undefined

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

    serviceURL = url
    const now = Date.now()
    const processRecord = { pid: 4321, name: 'vite', parentPid: 1, startedAt: now - 60_000, workingDirectory: '/work/demo', command: 'vite --port 3000', launchSource: 'Terminal', likelyDevelopment: true, project: 'demo', projectAssociation: 'confirmed', workingCopy: '/work/demo', ports: [3000], cpuPercent: 12.5, memoryBytes: 256 * 1024 * 1024 }
    const unassigned = Array.from({ length: 9 }, (_, index) => ({ ...processRecord, pid: 5000 + index, name: `worker-${index}`, workingDirectory: '', project: '', ports: [] }))
    await page.route('**/api/overview', route => route.fulfill({ json: {
      at: new Date(now).toISOString(), cpuPercent: 35.2, memoryBytes: 8 * 1024 ** 3, activeProjects: 2, processes: 1, containers: 1, occupiedPorts: 2,
      projects: [
        { id: 'demo', name: 'demo', active: true, processes: 1, cpuPercent: 12.5, memoryBytes: 256 * 1024 * 1024 },
        { id: 'containers', name: 'container-only', active: true, processes: 0, cpuPercent: 2, memoryBytes: 2 * 1024 ** 3 },
      ],
      unassignedProcesses: unassigned, unassignedContainers: [], processesList: [processRecord], containerList: [{ id: 'redis-container', name: 'redis', image: 'redis', state: 'running', status: 'Up', ports: ['127.0.0.1:8081 → 80/tcp'], actions: ['stop'] }], dockerError: '',
      attention: [{ kind: 'long-runtime', title: 'Long-running process', detail: 'vite has run for at least 24 hours.', suggestion: 'Inspect the process.', pid: 4321, startedAt: processRecord.startedAt }],
      history: [], samples: [
        { at: new Date(now - 55 * 60_000).toISOString(), cpuPercent: 18, memoryBytes: 7 * 1024 ** 3, processes: [], containers: [] },
        { at: new Date(now - 60_000).toISOString(), cpuPercent: 35.2, memoryBytes: 8 * 1024 ** 3, processes: [], containers: [] },
      ],
    } }))
    await page.route('**/api/overview/events', route => route.abort())
    await page.route('**/api/projects', route => route.fulfill({ json: { projects: [{ id: 'demo', name: 'Demo project', copies: [{ directory: '/work/demo', components: [], suggestions: [] }] }], watches: [], associations: [] } }))
    await page.route('**/api/projects/events', route => route.abort())
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (value: string) => { (window as Window & { copiedLine?: string }).copiedLine = value } } })
      window.open = ((url?: string | URL) => { (window as Window & { openedURL?: string }).openedURL = String(url); return null }) as typeof window.open
    })
    await page.goto(url)
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    await expect(page.getByRole('region', { name: 'Machine summary' })).toContainText('35.2%')
    const attention = page.getByRole('region', { name: 'Needs Attention' })
    await expect(attention).toContainText('Long-running process')
    await expect(attention).toContainText('Inspect the process.')
    await expect(page.getByRole('img', { name: 'CPU usage history chart' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'demo' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'container-only' })).toBeVisible()
    await page.getByRole('button', { name: 'Show all 9 processes' }).click()
    await expect(page.getByRole('link', { name: /worker-8 · PID 5008/ })).toBeVisible()
    await attention.getByRole('link', { name: 'Inspect' }).click()
    await expect(page).toHaveURL(/#processes\?pid=4321/)
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    await page.keyboard.press(process.platform === 'darwin' ? 'Meta+k' : 'Control+k')
    const palette = page.getByRole('dialog', { name: 'Command palette' })
    await expect(palette).toBeVisible()
    await palette.getByLabel('Find a port, project, or action').fill('3000')
    await expect(palette.getByRole('button', { name: /Port 3000 · vite/ })).toBeVisible()
    await palette.getByRole('button', { name: /Port 3000 · vite/ }).click()
    await expect(page).toHaveURL(/#processes\?pid=4321/)
    expect(await page.evaluate(() => (window as Window & { openedURL?: string }).openedURL)).toBe('http://localhost:3000')
    await page.keyboard.press(process.platform === 'darwin' ? 'Meta+k' : 'Control+k')
    const containerPortPalette = page.getByRole('dialog', { name: 'Command palette' })
    await containerPortPalette.getByLabel('Find a port, project, or action').fill('8081')
    await expect(containerPortPalette.getByRole('button', { name: /Port 8081 · redis/ })).toBeVisible()
    await containerPortPalette.getByRole('button', { name: /Port 8081 · redis/ }).click()
    await expect(page).toHaveURL(/#docker/)
    expect(await page.evaluate(() => (window as Window & { openedURL?: string }).openedURL)).toBe('http://127.0.0.1:8081')
    await page.keyboard.press(process.platform === 'darwin' ? 'Meta+k' : 'Control+k')
    const projectPalette = page.getByRole('dialog', { name: 'Command palette' })
    await projectPalette.getByLabel('Find a port, project, or action').fill('Demo project')
    await projectPalette.getByRole('button', { name: /Demo project/ }).click()
    await expect(page).toHaveURL(/#projects\?project=demo/)
    await expect(page.getByRole('region', { name: 'Working copy controls' }).getByRole('combobox')).toHaveValue('/work/demo')
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    await expect(page.getByRole('table', { name: 'Process preview' })).toBeVisible()
    const navigation = page.getByRole('navigation', { name: 'Main navigation' })
    await expect(navigation.getByRole('link')).toHaveText([
      'Overview', 'Projects', 'Processes', 'Docker', 'Ports', 'Agents', 'History', 'Settings',
    ])

    await navigation.getByRole('link', { name: 'Settings' }).click()
    await page.getByRole('checkbox', { name: 'Unexpected server exits' }).click()
    await expect(page.getByRole('checkbox', { name: 'Unexpected server exits' })).toBeChecked()
    await page.reload()
    await expect(page.getByRole('checkbox', { name: 'Unexpected server exits' })).toBeChecked()
    await expect(page.getByRole('checkbox', { name: 'Failed project starts' })).not.toBeChecked()
    await navigation.getByRole('link', { name: 'Overview', exact: true }).click()

    await page.getByRole('link', { name: 'View all processes' }).click()
    await expect(page.getByRole('table', { name: 'All Processes' })).toBeVisible()
    const fixture = spawn(join(binDir, fixtureName), [], { stdio: ['pipe', 'ignore', 'inherit'] })
    const fixtureClosed = new Promise(resolve => fixture.once('close', resolve))
    try {
      await once(fixture, 'spawn')
      await page.getByRole('searchbox', { name: 'Filter by name or PID' }).fill(String(fixture.pid))
      const row = page.getByRole('row').filter({
        has: page.getByRole('cell', { name: String(fixture.pid), exact: true }),
      })
      await expect(row.getByRole('cell', { name: new RegExp(suffix ? '^process-fixture[.]exe$' : '^process-fixture$', 'i') })).toBeVisible({ timeout: 15_000 })
      await expect(row.getByRole('cell', { name: 'Likely development', exact: true })).toBeVisible()
      const eligibility = '**/api/control/eligibility?pid=' + fixture.pid + '&*'
      // The runner may classify this fixture as a service child. HTTP tests cover the actual stop.
      await page.route(eligibility, route => route.fulfill({ json: { eligible: true } }))
      try {
        await row.getByRole('link', { name: 'Inspect' }).click()
        const confirmation = page.waitForEvent('dialog')
        const click = page.getByRole('button', { name: 'Stop…', exact: true }).click()
        const dialog = await confirmation
        expect(dialog.message()).toContain(String(fixture.pid))
        await dialog.dismiss()
        await click
        expect(fixture.exitCode).toBeNull()
      } finally {
        await page.unroute(eligibility)
      }
    } finally {
      fixture.stdin.end()
      await fixtureClosed
    }

    await page.getByLabel('Executable', { exact: true }).fill(join(binDir, fixtureName))
    await page.getByLabel('Working directory', { exact: true }).fill(binDir)
    await page.getByLabel('Arguments, one per line').fill('worker')
    await page.getByRole('button', { name: 'Launch', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Started PID' })).toBeVisible()
    await expect(page.getByText('fixture started', { exact: true })).toBeVisible({ timeout: 15_000 })
    await page.getByLabel('Search output').fill('missing')
    await expect(page.getByText('fixture started', { exact: true })).toHaveCount(0)
    await page.getByLabel('Search output').fill('fixture')
    await page.getByLabel('Errors only').check()
    await expect(page.getByText('fixture started', { exact: true })).toHaveCount(0)
    await page.getByLabel('Errors only').uncheck()
    await page.getByLabel('Pause scrolling').check()
    await expect(page.getByRole('button', { name: 'Copy line' }).first()).toBeVisible()
    await page.getByRole('button', { name: 'Copy line' }).first().click()
    expect(await page.evaluate(() => (window as Window & { copiedLine?: string }).copiedLine)).toBe('fixture started')
    const forceRestart = page.getByRole('button', { name: 'Force quit and restart…' })
    const started = page.getByRole('status').filter({ hasText: 'Started PID' })
    const original = await started.textContent()
    page.once('dialog', dialog => dialog.dismiss())
    await forceRestart.click()
    await expect(started).toHaveText(original!)
    page.once('dialog', dialog => dialog.accept())
    await forceRestart.click()
    await expect(started).not.toHaveText(original!)
    await expect(started).toContainText('Started PID')
    await expect(page.getByText('fixture started', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Force quit', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'force completed' })).toBeVisible()
    await expect(page.getByRole('button', { name: /PID .*\(exited\)/ }).first()).toBeVisible({ timeout: 15_000 })
    await expect(page.getByText('fixture started', { exact: true })).toBeVisible()

    await navigation.getByRole('link', { name: 'History' }).click()
    await expect(page.getByRole('heading', { name: 'Process history' })).toBeVisible()
    await expect(page.getByText('Last seven days')).toBeVisible()
    await navigation.getByRole('link', { name: 'Settings' }).click()
    await page.getByRole('button', { name: 'Dark' }).click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await page.reload()
    await expect(page.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
    await page.getByRole('button', { name: 'Light' }).click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  } finally {
    if (serviceURL) await stopManagedFixtures(page, serviceURL)
    output.close()
    panel.kill()
    await panelClosed
    await rm(dataDir, { recursive: true, force: true })
  }
})

test('saves Git working copies under one project and switches launch settings', async ({ page }) => {
  const root = await mkdtemp(join(tmpdir(), 'process-projects-'))
  const primary = join(root, 'primary')
  const workingCopy = join(root, 'working-copy')
  const git = (...args: string[]) => execFileSync('git', args, { stdio: 'pipe' })
  const panel = spawn(join(binDir, 'process-panel' + suffix), ['-port', '0', '-data-dir', join(root, 'settings')])
  const closed = new Promise(resolve => panel.once('close', resolve))
  const output = createInterface({ input: panel.stdout })
  try {
    const [line] = await once(output, 'line', { signal: AbortSignal.timeout(10_000) })
    git('init', primary)
    git('-C', primary, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '--allow-empty', '-m', 'Fixture')
    git('-C', primary, 'worktree', 'add', '--detach', workingCopy)
    const url = String(line).split('listening at ')[1]
    await page.goto(url)
    await page.getByRole('link', { name: 'Projects', exact: true }).click()
    const folder = page.getByLabel('Folder path')
    await folder.fill(primary)
    await page.getByRole('button', { name: 'Add folder' }).click()
    const selector = page.getByRole('combobox', { name: 'Working copy', exact: true })
    await expect(selector.locator('option')).toHaveCount(1)
    await folder.fill(workingCopy)
    await page.getByRole('button', { name: 'Add folder' }).click()
    await expect(selector.locator('optgroup')).toHaveCount(1)
    await expect(selector.locator('option')).toHaveCount(2)
    await selector.selectOption({ index: 1 })
    await expect(selector).toHaveValue(new RegExp('working-copy$'))
    await page.getByRole('button', { name: 'Edit launch commands' }).click()
    await page.getByRole('button', { name: 'Add command' }).click()
    await page.getByLabel('Name', { exact: true }).fill('Worker')
    await page.getByLabel('Executable', { exact: true }).fill(join(binDir, fixtureName))
    await page.getByLabel('Arguments, one per line').fill('worker')
    await page.getByRole('button', { name: 'Save launch commands' }).click()
    await expect(page.getByRole('heading', { name: 'Worker' })).toBeVisible()
    await selector.selectOption({ index: 0 })
    await expect(page.getByRole('heading', { name: 'Worker' })).toHaveCount(0)
    await page.reload()
    await selector.selectOption({ index: 1 })
    await expect(page.getByRole('heading', { name: 'Worker' })).toBeVisible()
  } finally {
    output.close()
    panel.kill()
    await closed
    await rm(root, { recursive: true, force: true })
  }
})

test('shows Docker availability and controls containers, Compose groups, and logs', async ({ page }) => {
  const root = await mkdtemp(join(tmpdir(), 'process-docker-'))
  const missingSocket = process.platform === 'win32'
    ? 'npipe:////./pipe/process-panel-browser-test-missing'
    : `unix://${join(root, 'missing.sock')}`
  const panel = spawn(join(binDir, 'process-panel' + suffix), ['-port', '0', '-data-dir', root], {
    env: { ...process.env, DOCKER_CONTEXT: '', DOCKER_HOST: missingSocket },
  })
  const closed = new Promise(resolve => panel.once('close', resolve))
  const output = createInterface({ input: panel.stdout })
  try {
    const [line] = await once(output, 'line', { signal: AbortSignal.timeout(10_000) })
    const url = String(line).split('listening at ')[1]
    await page.goto(url + '/#docker')
    await expect(page.getByRole('status').filter({ hasText: 'Docker unavailable.' })).toBeVisible()
    await page.getByRole('link', { name: 'Processes', exact: true }).click()
    await expect(page.getByRole('table', { name: 'All Processes' })).toBeVisible()

    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText: async (value: string) => { document.body.dataset.copiedLine = value } },
      })
    })
    const id = 'a'.repeat(64)
    const container = {
      id, name: 'test-web', image: 'python:3.13-slim', state: 'exited', status: 'Exited (0)',
      group: 'test', ports: [], actions: ['start'],
    }
    const group = {
      name: 'test', directory: root, files: [join(root, 'compose.yaml')],
      services: ['web'], revision: 'test-revision',
    }
    await page.addInitScript(({ container, group }) => {
      const NativeEventSource = window.EventSource
      window.EventSource = class extends EventTarget {
        constructor(path: string) {
          super()
          const emit = (event: string, value: unknown) =>
            this.dispatchEvent(new MessageEvent(event, { data: JSON.stringify(value) }))
          if (path === '/api/docker/events') {
            queueMicrotask(() => emit('docker', { containers: [container], groups: [group], composeError: 'Docker Compose unavailable' }))
            window.addEventListener('compose-available', () => emit('docker', { containers: [container], groups: [group] }), { once: true })
          } else if (path === `/api/docker/containers/${container.id}/logs`) {
            queueMicrotask(() => {
              emit('ready', {})
              emit('line', { text: 'ready for requests', stderr: false })
              emit('line', { text: 'fixture diagnostic', stderr: true })
            })
            window.addEventListener('docker-log-lines', event => {
              for (const text of (event as CustomEvent<string[]>).detail) emit('line', { text, stderr: true })
            })
          } else {
            return new NativeEventSource(path)
          }
        }
        close() {}
      } as typeof EventSource
    }, { container, group })
    const requests: { path: string, data: unknown }[] = []
    await page.route('**/api/docker/**', async route => {
      if (route.request().method() !== 'POST') return route.fallback()
      requests.push({ path: new URL(route.request().url()).pathname, data: route.request().postDataJSON() })
      await route.fulfill({ json: {} })
    })

    await page.goto(url + '/#docker')
    await page.reload()
    const containers = page.getByRole('table', { name: 'Containers' })
    const groups = page.getByRole('table', { name: 'Docker Compose groups' })
    await expect(groups.getByRole('button', { name: 'Restart…' })).toBeDisabled()
    await page.evaluate(() => window.dispatchEvent(new Event('compose-available')))
    const start = containers.getByRole('button', { name: 'Start…' })
    await expect(start).toBeEnabled()
    page.once('dialog', dialog => dialog.dismiss())
    await start.click()
    expect(requests).toHaveLength(0)
    page.once('dialog', dialog => dialog.accept())
    await start.click()
    await expect(page.getByRole('status').filter({ hasText: 'Start completed for test-web.' })).toBeVisible()
    expect(requests[0]).toEqual({ path: `/api/docker/containers/${id}/start`, data: { confirmed: true } })
    const restart = groups.getByRole('button', { name: 'Restart…' })
    await expect(restart).toBeEnabled()
    const dialogPromise = page.waitForEvent('dialog')
    const click = restart.click()
    const dialog = await dialogPromise
    expect(dialog.message()).toContain(group.files[0])
    await dialog.accept()
    await click
    await expect.poll(() => requests[1]).toEqual({
      path: '/api/docker/groups/test/restart', data: { confirmed: true, revision: group.revision },
    })

    await containers.getByRole('button', { name: 'Logs' }).click()
    await expect(page.getByText('ready for requests', { exact: true })).toBeVisible()
    await page.getByLabel('Search output').fill('diagnostic')
    await expect(page.getByText('ready for requests', { exact: true })).toHaveCount(0)
    await expect(page.getByText('fixture diagnostic', { exact: true })).toBeVisible()
    await page.getByLabel('Search output').clear()
    await page.getByLabel('Errors only').check()
    await expect(page.getByText('ready for requests', { exact: true })).toHaveCount(0)
    await page.getByLabel('Pause scrolling').check()
    await page.getByRole('button', { name: 'Copy line' }).click()
    await expect(page.locator('body')).toHaveAttribute('data-copied-line', 'fixture diagnostic')
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('docker-log-lines', {
      detail: Array.from({ length: 30 }, (_, index) => `Diagnostic ${index}`),
    })))
    await expect(page.getByText('Diagnostic 29', { exact: true })).toBeVisible()
    const outputRegion = page.getByRole('region', { name: 'Log output' })
    expect(await outputRegion.evaluate(node => node.scrollTop)).toBe(0)
    await page.getByLabel('Pause scrolling').uncheck()
    await expect.poll(() => outputRegion.evaluate(node => node.scrollHeight - node.clientHeight - node.scrollTop)).toBeLessThan(2)
    await page.getByRole('button', { name: 'Close logs' }).click()
    await expect(page.getByRole('heading', { name: 'Logs for test-web' })).toHaveCount(0)
  } finally {
    output.close()
    panel.kill()
    await closed
    await rm(root, { recursive: true, force: true })
  }
})

test('Stop All keeps pins and resets one-time exclusions', async ({ page }) => {
  const root = await mkdtemp(join(tmpdir(), 'process-stop-all-'))
  const panel = spawn(join(binDir, 'process-panel' + suffix), ['-port', '0', '-data-dir', root], {
    env: { ...process.env, DOCKER_CONTEXT: '', DOCKER_HOST: 'tcp://127.0.0.1:1' },
  })
  const closed = new Promise(resolve => panel.once('close', resolve))
  const output = createInterface({ input: panel.stdout })
  const fixtures: Identity[] = []
  let serviceURL = ''
  try {
    const [line] = await once(output, 'line', { signal: AbortSignal.timeout(10_000) })
    serviceURL = String(line).split('listening at ')[1]
    for (let index = 0; index < 3; index++) {
      const response = await page.request.post(`${serviceURL}/api/control/launch`, {
        data: { parameters: { executable: join(binDir, fixtureName), directory: root, args: ['worker'] } },
      })
      expect(response.ok(), await response.text()).toBeTruthy()
      fixtures.push((await response.json()).identity)
    }
    const [pinned, excluded, stopped] = fixtures
    await page.goto(serviceURL)
    await page.getByRole('button', { name: 'Stop All…', exact: true }).click()
    const preview = page.getByRole('region', { name: 'Group stop preview' })
    const selection = (pid: number) => preview.getByRole('checkbox', { name: new RegExp(`PID ${pid}(?:$| ·)`) })
    await preview.getByRole('button', { name: new RegExp(`^Pin .*PID ${pinned.pid}$`) }).click()
    await expect(selection(pinned.pid)).toBeDisabled()
    await selection(excluded.pid).uncheck()
    await preview.getByRole('button', { name: 'Confirm group stop' }).click()
    await expect(page.getByRole('status', { name: '' }).filter({ hasText: 'Stop requested for the reviewed items.' })).toBeVisible()

    const running = async () => {
      const response = await page.request.get(`${serviceURL}/api/control`)
      const entries: { identity: { pid: number }, running: boolean }[] = await response.json()
      return entries.filter(item => item.running).map(item => item.identity.pid).sort()
    }
    await expect.poll(running).toEqual([pinned.pid, excluded.pid].sort())
    await page.reload()
    await page.getByRole('button', { name: 'Stop All…', exact: true }).click()
    await expect(selection(stopped.pid)).toHaveCount(0)
    await expect(selection(pinned.pid)).toBeDisabled()
    await expect(selection(excluded.pid)).toBeChecked()
    await preview.getByRole('button', { name: 'Confirm group stop' }).click()
    await expect.poll(running).toEqual([pinned.pid])
  } finally {
    if (serviceURL && fixtures.length) await stopManagedFixtures(page, serviceURL, fixtures)
    output.close()
    panel.kill()
    await closed
    await rm(root, { recursive: true, force: true })
  }
})
