import { QueryClient, QueryClientProvider, queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity, Boxes, Cable, Clock3, Folder, LayoutDashboard, List,
  Moon, RefreshCw, Settings2, Sun, Terminal,
} from 'lucide-react'
import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import { control, openDirectory, readEligibility, readLogs, readManaged, readProcesses, readTheme, saveTheme, themeKey, type Process, type Parameters } from './api'
import { Button } from './components/button'
import { ProcessTable } from './components/process-table'
import { ProjectsView } from './components/projects'
import './styles.css'

const ProcessChart = lazy(() => import('./components/process-chart'))
const managedQuery = queryOptions({
  queryKey: ['managed'],
  queryFn: readManaged,
  refetchInterval: 3000,
})
const themeQuery = queryOptions({
  queryKey: themeKey,
  queryFn: ({ signal }) => readTheme(signal),
  staleTime: Infinity,
})

const themes = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
] as const

const destinations = [
  { id: 'overview', label: 'Overview', icon: LayoutDashboard },
  { id: 'projects', label: 'Projects', icon: Folder },
  { id: 'processes', label: 'Processes', icon: List },
  { id: 'docker', label: 'Docker', icon: Boxes },
  { id: 'ports', label: 'Ports', icon: Cable },
  { id: 'agents', label: 'Agents', icon: Terminal },
  { id: 'history', label: 'History', icon: Clock3 },
  { id: 'settings', label: 'Settings', icon: Settings2 },
]

function subscribeToNavigation(onChange: () => void) {
  window.addEventListener('hashchange', onChange)
  return () => window.removeEventListener('hashchange', onChange)
}

function currentPage() {
  const id = window.location.hash.slice(1).split('?')[0]
  return destinations.find(destination => destination.id === id) ?? destinations[0]
}

function ThemeSettings() {
  const queryClient = useQueryClient()
  const theme = useQuery(themeQuery)
  const change = useMutation({
    mutationFn: saveTheme,
    onSuccess: setting => queryClient.setQueryData(themeKey, setting),
  })

  return (
    <section className="card settings-card" aria-labelledby="appearance">
      <div className="card-header"><h2 id="appearance">Appearance</h2></div>
      <div className="settings-body">
        {theme.isPending && <p role="status">Loading theme…</p>}
        {theme.isError && <p role="alert">Could not load the saved theme.</p>}
        {theme.data && (
          <div className="flex flex-wrap gap-2" role="group" aria-label="Theme">
            {themes.map(({ value, label, icon: Icon }) => {
              const selected = theme.data?.theme === value
              return (
                <Button key={value} variant={selected ? 'selected' : 'outline'}
                  aria-pressed={selected} disabled={change.isPending}
                  onClick={() => change.mutate(value)}>
                  <Icon size={16} aria-hidden="true" /> {label}
                </Button>
              )
            })}
          </div>
        )}
        {change.isError && <p role="alert">Could not save the theme. Try again.</p>}
      </div>
    </section>
  )
}

function Processes({ overview }: { overview: boolean }) {
  const processes = useQuery({
    queryKey: ['processes'],
    queryFn: ({ signal }) => readProcesses(signal),
  })



  return (
    <>
      <div className="process-toolbar">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <span className="process-status" role="status">
            <span className="status-dot" data-state={processes.status} aria-hidden="true" />
            {processes.isError ? 'Refresh failed' : processes.isPending ? 'Loading processes…' : 'Snapshot available'}
          </span>
          {processes.data && <span className="record-count">{processes.data.length} processes</span>}
        </div>
        <Button onClick={() => void processes.refetch()} disabled={processes.isFetching}>
          <RefreshCw size={14} aria-hidden="true" /> Refresh
        </Button>
      </div>
      {processes.isError && (
        <p className="notice" role="alert">
          {processes.data ? 'Showing the last process snapshot. Select Refresh to try again.'
            : 'Could not load local processes. Select Refresh to try again.'}
        </p>
      )}
      {!overview && <ProcessControls processes={processes.data ?? []} />}
      {processes.data && (
        <div className={overview && processes.data.length > 0 ? 'overview-grid' : undefined}>
          <ProcessTable key={overview ? 'preview' : 'all'} processes={processes.data} preview={overview} />
          {overview && <Suspense fallback={null}><ProcessChart processes={processes.data} /></Suspense>}
        </div>
      )}
    </>
  )
}

function ProcessControls({ processes }: { processes: Process[] }) {
  const [selected, setSelected] = useState<number | null>(null)
  const [selectedStart, setSelectedStart] = useState<number | null>(null)
  const [executable, setExecutable] = useState('')
  const [args, setArgs] = useState('')
  const [directory, setDirectory] = useState('')
  const [message, setMessage] = useState('')
  const [search, setSearch] = useState('')
  const [errorsOnly, setErrorsOnly] = useState(false)
  const [pauseScroll, setPauseScroll] = useState(false)
  const managed = useQuery(managedQuery)
  useEffect(() => {
    const update = () => {
      const params = new URLSearchParams(location.hash.split('?')[1] ?? '')
      setSelected(Number(params.get('pid')) || null)
      setSelectedStart(Number(params.get('startedAt')) || null)
    }
    update(); window.addEventListener('hashchange', update); return () => window.removeEventListener('hashchange', update)
  }, [])
  const live = processes.find(p => p.pid === selected && (!selectedStart || p.startedAt === selectedStart))
  const entry = managed.data?.find(item => item.identity.pid === selected && item.identity.startedAt === (selectedStart ?? live?.startedAt))
  const process: Process | undefined = live ?? (entry ? { pid: entry.identity.pid, startedAt: entry.identity.startedAt, name: 'Managed process', parentPid: 0, workingDirectory: entry.parameters.directory, command: [entry.parameters.executable, ...(entry.parameters.args ?? [])].join(' '), launchSource: entry.panelLaunched ? 'Panel' : 'Unknown', likelyDevelopment: true, ports: [] } : undefined)
  const identity = process && { pid: process.pid, startedAt: process.startedAt }
  useEffect(() => {
    if (!entry) return
    setExecutable(entry.parameters.executable ?? '')
    setDirectory(entry.parameters.directory ?? '')
    setArgs((entry.parameters.args ?? []).join('\n'))
  }, [entry?.identity.pid, entry?.identity.startedAt])
  const eligibility = useQuery({ queryKey: ['eligibility', identity?.pid, identity?.startedAt], queryFn: () => readEligibility(identity!), enabled: !!identity && !entry })
  const logs = useQuery({ queryKey: ['logs', identity?.pid, identity?.startedAt], queryFn: () => readLogs(identity!), enabled: !!entry?.outputAvailable })
  const queryClient = useQueryClient()
  useEffect(() => {
    if (!identity || !entry?.outputAvailable) return
    const stream = new EventSource(`/api/logs/events?pid=${identity.pid}&startedAt=${identity.startedAt}`)
    stream.onmessage = event => { try { queryClient.setQueryData(['logs', identity.pid, identity.startedAt], JSON.parse(event.data)) } catch { /* Ignore malformed events. */ } }
    return () => stream.close()
  }, [identity?.pid, identity?.startedAt, entry?.outputAvailable, queryClient])
  const parameters = (): Parameters => ({ executable, args: args ? args.split('\n') : [], directory })
  const act = async (action: string, confirmed = false) => {
    try {
      const result = await control(action, identity, parameters(), confirmed)
      setMessage(action === 'restart' || action === 'force-restart' || action === 'launch' ? `Started PID ${result.identity.pid}` : `${action} completed`)
      if (result.identity.pid) { setSelected(result.identity.pid); setSelectedStart(result.identity.startedAt) }
      await managed.refetch()
    } catch (error) { setMessage(error instanceof Error ? error.message : 'Action failed') }
  }
  const lines = (logs.data?.output ?? '').split('\n').filter(line => line.toLowerCase().includes(search.toLowerCase()) && (!errorsOnly || /error|fatal|exception/i.test(line)))
  return <section className="card settings-card"><div className="card-header"><h2>Process controls</h2></div><div className="settings-body">
    <label>Executable <input value={executable} onChange={event => setExecutable(event.target.value)} /></label>{' '}
    <label>Working directory <input value={directory} onChange={event => setDirectory(event.target.value)} /></label>{' '}
    <label>Arguments, one per line <textarea value={args} onChange={event => setArgs(event.target.value)} /></label>{' '}
    <Button onClick={() => void act('launch')}>Launch</Button>
    {managed.data?.length ? <div><h3>Managed processes</h3>{managed.data.map(item => <Button key={`${item.identity.pid}:${item.identity.startedAt}`} onClick={() => { setSelected(item.identity.pid); setSelectedStart(item.identity.startedAt) }}>PID {item.identity.pid}{item.running ? '' : ' (exited)'}</Button>)}</div> : null}
    {process && <div><h3>{process.name} (PID {process.pid})</h3>
      <p>Source: {process.launchSource}; working directory: {process.workingDirectory || 'Unavailable'}</p>
      <p>Command: {process.command || 'Unavailable'}</p>
      {identity && process.workingDirectory && <Button onClick={() => void openDirectory(identity).catch(() => setMessage('Could not open working directory'))}>Open working directory</Button>}
      {process.command && <Button onClick={() => void navigator.clipboard.writeText(process.command)}>Copy command</Button>}
      {entry && (!entry.parameters.executable || !entry.parameters.directory) && <p>Executable and working directory are required before restart.</p>}
      <p>Project: {process.project || 'Not associated'}</p>
      {entry && !entry.running ? <p>This process has exited.</p> : entry ? <><Button onClick={() => void act('save')}>Save launch parameters</Button>{entry.gracefulAvailable ? <><Button onClick={() => void act('stop')}>Stop</Button><Button onClick={() => void act('restart')}>Restart</Button></> : <p>Graceful stop is unavailable for this process on Windows.</p>}<Button onClick={() => void act('force')}>Force quit</Button><Button onClick={() => { if (window.confirm('Force quit this process and restart it?')) void act('force-restart', true) }}>Force quit and restart…</Button></> : eligibility.isLoading ? <p>Checking available actions…</p> : eligibility.data?.eligible ? <><Button onClick={() => void act('adopt')}>Manage process</Button><Button onClick={() => { if (window.confirm(`Stop PID ${process.pid}?`)) void act('stop', true) }}>Stop…</Button></> : <p>Read-only: process control is unavailable.</p>}
      <h4>Output</h4>
      {!entry?.outputAvailable ? <p>Output unavailable.</p> : <><label>Search output <input value={search} onChange={event => setSearch(event.target.value)} /></label><label><input type="checkbox" checked={errorsOnly} onChange={event => setErrorsOnly(event.target.checked)} /> Errors only</label><label><input type="checkbox" checked={pauseScroll} onChange={event => setPauseScroll(event.target.checked)} /> Pause scrolling</label><div style={{maxHeight: 240, overflow: 'auto'}} ref={node => { if (node && !pauseScroll) node.scrollTop = node.scrollHeight }}>{lines.map((line, index) => <div key={index}><code>{line}</code> <button type="button" onClick={() => void navigator.clipboard.writeText(line)}>Copy line</button></div>)}</div></>}
    </div>}
    {message && <p role="status">{message}</p>}
  </div></section>
}

function ListenerActions({ process }: { process: Process }) {
  const identity = { pid: process.pid, startedAt: process.startedAt }
  const managed = useQuery(managedQuery)
  const entry = managed.data?.find(item => item.identity.pid === identity.pid && item.identity.startedAt === identity.startedAt && item.running)
  const eligibility = useQuery({
    queryKey: ['eligibility', identity.pid, identity.startedAt],
    queryFn: () => readEligibility(identity),
    enabled: !managed.isPending && !entry,
  })
  const availability = entry
    ? entry.gracefulAvailable ? 'Stop, force quit, restart' : 'Force quit, force quit and restart'
    : eligibility.isLoading || managed.isPending ? 'Checking…'
      : eligibility.data?.eligible ? 'Manage process, stop with confirmation' : 'Read-only'
  return <p>Available actions: {availability}. <a href={`#processes?pid=${process.pid}&startedAt=${process.startedAt}`}>Inspect process</a></p>
}

function Ports() {
  const [port, setPort] = useState('')
  const processes = useQuery({ queryKey: ['processes'], queryFn: ({ signal }) => readProcesses(signal) })
  const matches = processes.data?.filter(process => process.ports?.includes(Number(port))) ?? []
  return <section className="card settings-card">
    <div className="card-header"><h2>Find a listener</h2></div>
    <div className="settings-body">
      <label>Port <input type="number" min="1" max="65535" value={port} onChange={event => setPort(event.target.value)} /></label>
      {processes.isPending && <p>Loading processes…</p>}
      {processes.isError && <p role="alert">Could not read processes.</p>}
      {port && processes.data && matches.length === 0 && <p>No listener found. The operating system may restrict process information.</p>}
      {matches.map(process => <div key={process.pid}>
        <h3>{process.name} (PID {process.pid})</h3>
        <p>Project: {process.project || 'Not associated'}</p>
        <p>Launch source: {process.launchSource}</p>
        <p>Uptime: {process.startedAt ? `${Math.max(0, Math.floor((Date.now() - process.startedAt) / 60000))} minutes` : 'Unavailable'}</p>
        <p>Working directory: {process.workingDirectory || 'Unavailable'}</p>
        <p>Command: {process.command || 'Unavailable'}</p>
        <a href={`http://localhost:${port}`} target="_blank" rel="noreferrer">Open URL</a>{' '}
        <ListenerActions process={process} />
        {process.workingDirectory && <Button onClick={() => void openDirectory({ pid: process.pid, startedAt: process.startedAt })}>Open working directory</Button>}
        {process.command && <Button onClick={() => void navigator.clipboard.writeText(process.command)}>Copy command</Button>}
      </div>)}
    </div>
  </section>
}

function App() {
  const queryClient = useQueryClient()
  useEffect(() => {
    const events = new EventSource('/api/processes/events')
    const update = (event: MessageEvent) => {
      try { queryClient.setQueryData(['processes'], JSON.parse(event.data)) } catch { /* Ignore malformed events. */ }
    }
    events.addEventListener('processes', update as EventListener)
    return () => events.close()
  }, [queryClient])
  const page = useSyncExternalStore(subscribeToNavigation, currentPage)
  const theme = useQuery(themeQuery)

  useEffect(() => {
    document.documentElement.dataset.theme = theme.data?.theme ?? 'light'
  }, [theme.data])

  return (
    <div className="shell">
      <a href="#main-content" className="skip-link" onClick={event => {
        event.preventDefault()
        document.getElementById('main-content')?.focus()
      }}>Skip to content</a>
      <aside className="sidebar">
        <a className="wordmark" href="#overview">
          <span className="brand-icon"><Activity size={19} aria-hidden="true" /></span>
          Process Panel
        </a>
        <nav className="side-nav" aria-label="Main navigation">
          {destinations.map(({ id, label, icon: Icon }) => (
            <a key={id} href={`#${id}`} aria-current={page.id === id ? 'page' : undefined}>
              <Icon size={17} aria-hidden="true" />
              {label}
            </a>
          ))}
        </nav>
      </aside>
      <main id="main-content" tabIndex={-1}>
        <header className="page-header">
          <h1>{page.label}</h1>
          <span className="local-label"><Terminal size={15} aria-hidden="true" /> Local machine</span>
        </header>
        {page.id === 'overview' || page.id === 'processes'
          ? <Processes overview={page.id === 'overview'} />
          : page.id === 'settings' ? <ThemeSettings />
            : page.id === 'ports' ? <Ports />
            : page.id === 'projects' ? <ProjectsView />
            : <p className="notice">This view is planned for a later release.</p>}
      </main>
    </div>
  )
}

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
createRoot(document.getElementById('root')!).render(
  <QueryClientProvider client={queryClient}>
    <App />
  </QueryClientProvider>,
)
