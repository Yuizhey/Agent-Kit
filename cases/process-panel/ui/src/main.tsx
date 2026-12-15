import { BackgroundSettings } from './components/background-settings'
import { DockerView } from './components/docker'
import { OverviewView } from './components/overview'
import { LogOutput } from './components/log-output'
import { QueryClient, QueryClientProvider, queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity, Boxes, Cable, Clock3, Folder, LayoutDashboard, List,
  Moon, RefreshCw, Settings2, Sun, Terminal, Search, X,
} from 'lucide-react'
import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import { control, openDirectory, readEligibility, readLogs, readManaged, readProcesses, readTheme, readOverview, readHistory, readProjects, saveTheme, themeKey, type Process, type Parameters, type Overview } from './api'
import { Button } from './components/button'
import { ProcessTable } from './components/process-table'
import { AgentsView } from './components/agents'
import { GroupStop } from './components/group-stop'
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
      {entry && !entry.projectGroup && (!entry.parameters.executable || !entry.parameters.directory) && <p>Executable and working directory are required before restart.</p>}
      <p>Project: {process.project || 'Not associated'}</p>
      {entry && !entry.running ? <p>This process has exited.</p> : entry?.projectGroup ? <p>Review and control this component in <a href="#projects">Projects</a>.</p> : entry ? <><Button onClick={() => void act('save')}>Save launch parameters</Button>{entry.gracefulAvailable ? <><Button onClick={() => void act('stop')}>Stop</Button><Button onClick={() => void act('restart')}>Restart</Button></> : <p>Graceful stop is unavailable for this process on Windows.</p>}<Button onClick={() => void act('force')}>Force quit</Button><Button onClick={() => { if (window.confirm('Force quit this process and restart it?')) void act('force-restart', true) }}>Force quit and restart…</Button></> : eligibility.isLoading ? <p>Checking available actions…</p> : eligibility.data?.eligible ? <><Button onClick={() => void act('adopt')}>Manage process</Button><Button onClick={() => { if (window.confirm(`Stop PID ${process.pid}?`)) void act('stop', true) }}>Stop…</Button></> : <p>Read-only: process control is unavailable.</p>}
      <h4>Output</h4>
      {!entry?.outputAvailable ? <p>Output unavailable.</p> :
        <LogOutput lines={logs.data?.output.split('\n').map(text => ({ text })) ?? []} />}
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
    ? entry.projectGroup ? 'Review and control in Projects' : entry.gracefulAvailable ? 'Stop, force quit, restart' : 'Force quit, force quit and restart'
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

function HistoryView() {
  const history = useQuery({ queryKey: ['history'], queryFn: ({ signal }) => readHistory(signal) })
  const events = history.data ?? []
  return <section className="card history-card" aria-labelledby="process-history">
    <div className="card-header"><h2 id="process-history">Process history</h2><span>Last seven days</span></div>
    {history.isError && <p role="alert">Could not load process history.</p>}
    <table><thead><tr><th>Event</th><th>Process</th><th>PID</th><th>Project</th><th>Launch source</th><th>Time</th></tr></thead>
      <tbody>{events.map((event, index) => <tr key={`${event.pid}:${event.startedAt}:${event.kind}:${index}`}><td>{event.kind}</td><td>{event.name}</td><td>{event.pid}</td><td>{event.project || 'Unassigned'}</td><td>{event.launchSource}</td><td>{new Date(event.at).toLocaleString()}</td></tr>)}
        {events.length === 0 && <tr><td colSpan={6} className="table-empty">{history.isPending ? 'Loading history…' : 'No process starts or exits were observed in the last seven days.'}</td></tr>}
      </tbody>
    </table>
  </section>
}

function CommandPalette({ overview, onClose }: { overview?: Overview, onClose: () => void }) {
  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)
  const projects = useQuery({ queryKey: ['projects'], queryFn: readProjects })
  const term = query.trim().toLowerCase()
  const containerPortResults = (overview?.containerList ?? []).flatMap(container => {
    if (container.state !== 'running') return []
    return container.ports.flatMap(mapping => {
      const [binding, target] = mapping.split(' → ')
      if (!target || !binding) return []
      const separator = binding.lastIndexOf(':')
      if (separator < 0) return []
      const port = Number(binding.slice(separator + 1))
      if (!Number.isInteger(port) || port < 1 || port > 65535) return []
      const hostname = binding.slice(0, separator).replace(/^\[|\]$/g, '')
      const host = !hostname || hostname === '0.0.0.0' || hostname === '::' ? 'localhost' : hostname
      return [{ key: `container-port:${container.id}:${port}`, label: `Port ${port} · ${container.name}`, detail: 'Open port and inspect container', action: () => { const urlHost = host.includes(':') ? `[${host}]` : host; window.open(`http://${urlHost}:${port}`, '_blank', 'noopener,noreferrer'); location.hash = 'docker'; onClose() } }]
    })
  })
  const items = [
    ...destinations.map(item => ({ key: `page:${item.id}`, label: item.label, detail: 'Open section', action: () => { location.hash = item.id; onClose() } })),
    ...(projects.data?.projects ?? []).map(project => ({ key: `project:${project.id}`, label: project.name, detail: 'Open project', action: () => { location.hash = `projects?project=${encodeURIComponent(project.id)}`; onClose() } })),
    ...(overview?.processesList ?? []).flatMap(process => [
      { key: `process:${process.pid}:${process.startedAt}`, label: `${process.name} · PID ${process.pid}`, detail: `${process.project || 'Unassigned'} · Inspect process`, action: () => { location.hash = `processes?pid=${process.pid}&startedAt=${process.startedAt}`; onClose() } },
      ...(process.ports ?? []).map(port => ({ key: `port:${port}:${process.pid}`, label: `Port ${port} · ${process.name}`, detail: 'Open port and inspect listener', action: () => { window.open(`http://localhost:${port}`, '_blank', 'noopener,noreferrer'); location.hash = `processes?pid=${process.pid}&startedAt=${process.startedAt}`; onClose() } })),
    ]),
    ...containerPortResults,
  ].filter(item => !term || `${item.label} ${item.detail}`.toLowerCase().includes(term)).slice(0, 20)
  return <div className="palette-backdrop" onMouseDown={event => { if (event.target === event.currentTarget) onClose() }}>
    <section className="command-palette" role="dialog" aria-modal="true" aria-label="Command palette">
      <label className="palette-search"><Search size={18} aria-hidden="true" /><span className="sr-only">Find a port, project, or action</span><input autoFocus value={query} onChange={event => { setQuery(event.target.value); setActiveIndex(0) }} placeholder="Find a port, project, or action…" aria-activedescendant={items[activeIndex] ? `palette-${items[activeIndex].key}` : undefined} onKeyDown={event => {
        if (event.key === 'Escape') onClose()
        if (event.key === 'ArrowDown' && items.length) { event.preventDefault(); setActiveIndex(index => (index + 1) % items.length) }
        if (event.key === 'ArrowUp' && items.length) { event.preventDefault(); setActiveIndex(index => (index + items.length - 1) % items.length) }
        if (event.key === 'Enter' && items[activeIndex]) items[activeIndex].action()
      }} /><button aria-label="Close command palette" onClick={onClose}><X size={17} /></button></label>
      <ul className="palette-results">{items.map((item, index) => <li key={item.key}><button id={`palette-${item.key}`} aria-current={index === activeIndex ? 'true' : undefined} data-active={index === activeIndex} onMouseEnter={() => setActiveIndex(index)} onClick={item.action}><span><strong>{item.label}</strong><small>{item.detail}</small></span><span aria-hidden="true">↵</span></button></li>)}{items.length === 0 && <li className="palette-empty">No matching ports, projects, or actions.</li>}</ul>
      <footer>Navigate with ↑ ↓ · Select with Enter · Close with Esc</footer>
    </section>
  </div>
}

function App() {
  const queryClient = useQueryClient()
  useEffect(() => {
    const events = new EventSource('/api/processes/events')
    const update = (event: MessageEvent) => {
      try { queryClient.setQueryData(['processes'], JSON.parse(event.data)) } catch { /* Ignore malformed events. */ }
    }
    events.addEventListener('processes', update as EventListener)
    const overviewEvents = new EventSource('/api/overview/events')
    overviewEvents.addEventListener('overview', event => {
      try {
        const next = JSON.parse((event as MessageEvent).data) as Overview
        queryClient.setQueryData<Overview>(['overview'], previous => ({ ...next, samples: next.samples?.length ? next.samples : previous?.samples ?? [], history: next.history?.length ? next.history : previous?.history ?? [] }))
      } catch { /* Ignore malformed events. */ }
    })
    return () => { events.close(); overviewEvents.close() }
  }, [queryClient])
  const page = useSyncExternalStore(subscribeToNavigation, currentPage)
  const theme = useQuery(themeQuery)
  const overview = useQuery({ queryKey: ['overview'], queryFn: ({ signal }) => readOverview(signal), refetchInterval: 60_000 })
  const [paletteOpen, setPaletteOpen] = useState(false)

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const isMac = /Mac|iPhone|iPad/.test(navigator.platform)
      if ((isMac ? event.metaKey : event.ctrlKey) && event.key.toLowerCase() === 'k') { event.preventDefault(); setPaletteOpen(true) }
      if (event.key === 'Escape') setPaletteOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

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
          <button className="palette-trigger" onClick={() => setPaletteOpen(true)}><Search size={15} /> Find anything <kbd>{/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K'}</kbd></button>
          <GroupStop scope={{ kind: 'all', value: '' }} label="Stop All…" />
          <span className="local-label"><Terminal size={15} aria-hidden="true" /> Local machine</span>
        </header>
        {page.id === 'overview' ? <><OverviewView data={overview.data} /><Processes overview /></>
          : page.id === 'processes' ? <Processes overview={false} />
          : page.id === 'settings' ? <><ThemeSettings /><BackgroundSettings /></>
            : page.id === 'ports' ? <Ports />
            : page.id === 'projects' ? <ProjectsView />
            : page.id === 'docker' ? <DockerView />
            : page.id === 'agents' ? <AgentsView />
              : page.id === 'history' ? <HistoryView />
                : <p className="notice">This view is planned for a later release.</p>}
      </main>
      {paletteOpen && <CommandPalette overview={overview.data} onClose={() => setPaletteOpen(false)} />}
    </div>
  )
}

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
createRoot(document.getElementById('root')!).render(
  <QueryClientProvider client={queryClient}>
    <App />
  </QueryClientProvider>,
)
