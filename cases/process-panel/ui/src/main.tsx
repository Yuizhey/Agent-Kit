import { QueryClient, QueryClientProvider, queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity, Boxes, Cable, Clock3, Folder, LayoutDashboard, List,
  Moon, RefreshCw, Settings2, Sun, Terminal,
} from 'lucide-react'
import { lazy, Suspense, useEffect, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import { readProcesses, readTheme, saveTheme, themeKey } from './api'
import { Button } from './components/button'
import { ProcessTable } from './components/process-table'
import './styles.css'

const ProcessChart = lazy(() => import('./components/process-chart'))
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
  const id = window.location.hash.slice(1)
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
      {processes.data && (
        <div className={overview && processes.data.length > 0 ? 'overview-grid' : undefined}>
          <ProcessTable key={overview ? 'preview' : 'all'} processes={processes.data} preview={overview} />
          {overview && <Suspense fallback={null}><ProcessChart processes={processes.data} /></Suspense>}
        </div>
      )}
    </>
  )
}

function App() {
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
