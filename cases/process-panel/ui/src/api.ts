export type Membership = { projectId: string, project: string, directory: string, confirmed: boolean }

export type Process = {
  agent?: string
  session?: string
  memberships?: Membership[]
  pid: number
  name: string
  parentPid: number
  startedAt: number
  workingDirectory: string
  command: string
  launchSource: string
  likelyDevelopment: boolean
  project?: string
  workingCopy?: string
  projectAssociation?: string
  ports: number[]
  cpuPercent?: number
  memoryBytes?: number
}

export type HistoryEvent = { pid: number, startedAt: number, name: string, project?: string, launchSource: string, kind: 'started' | 'exited', at: string }
export type ResourceSample = { at: string, cpuPercent: number, memoryBytes: number }
export type ProjectResource = { id: string, name: string, active: boolean, processes: number, cpuPercent: number, memoryBytes: number }
export type Attention = { kind: string, title: string, detail: string, suggestion: string, pid?: number, startedAt?: number, containerId?: string }
export type Overview = {
  at: string, cpuPercent: number, memoryBytes: number, activeProjects: number, processes: number,
  containers: number, occupiedPorts: number, projects: ProjectResource[], unassignedProcesses: Process[],
  unassignedContainers: DockerContainer[], processesList: Process[], dockerError?: string,
  containerList: DockerContainer[], attention: Attention[], history: HistoryEvent[], samples: ResourceSample[],
}

export type Theme = 'light' | 'dark'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init)
  if (!response.ok) {
    throw new Error((await response.text()).trim() || `Request failed (${response.status})`)
  }
  return response.json()
}

export const themeKey = ['theme'] as const

export function readProcesses(signal: AbortSignal) {
  return request<Process[]>('/api/processes', { signal })
}
export function readOverview(signal?: AbortSignal) { return request<Overview>('/api/overview', { signal }) }
export function readHistory(signal?: AbortSignal) { return request<HistoryEvent[]>('/api/history', { signal }) }

export function readTheme(signal: AbortSignal) {
  return request<{ theme: Theme }>('/api/settings/theme', { signal })
}

export function saveTheme(theme: Theme) {
  return request<{ theme: Theme }>('/api/settings/theme', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ theme }),
  })
}

export type Identity = { pid: number, startedAt: number }
export type Parameters = { executable: string, args: string[], directory: string }
export type Managed = { identity: Identity, parameters: Parameters, panelLaunched: boolean, outputAvailable: boolean, running: boolean, gracefulAvailable: boolean, projectGroup: boolean }
export function readManaged() { return request<Managed[]>('/api/control') }
export function control(action: string, identity?: Identity, parameters?: Parameters, confirmed = false) {
  return request<{ identity: Identity }>(`/api/control/${action}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ identity, parameters, confirmed }) })
}
export function readLogs(identity: Identity) { return request<{ output: string, available: boolean }>(`/api/logs?pid=${identity.pid}&startedAt=${identity.startedAt}`) }

export function readEligibility(identity: Identity) { return request<{ eligible: boolean }>(`/api/control/eligibility?pid=${identity.pid}&startedAt=${identity.startedAt}`) }

export function openDirectory(identity: Identity) { return request('/api/open-directory', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ identity }) }) }

export type ComponentSettings = {
  name: string
  parameters: Parameters
  compose: boolean
  dependencies: string[] | null
  readyPort: number
  autoRecover: boolean
}
export type Component = ComponentSettings & {
  identity: Identity
  status?: string
  error?: string
  output?: string
  attempts: number
}
export type Suggestion = { command: string, parameters?: Parameters, compose?: boolean }
export type WorkingCopy = { directory: string, stopError?: string, components: Component[] | null, suggestions: Suggestion[] | null }
export type Projects = { containers?: Record<string, Record<string, { managed: boolean, directories: string[] | null }>>, projects: { id: string, name: string, copies: WorkingCopy[] }[] | null, watches: string[] | null }
export type StopTarget = { name: string, identity: Identity, containers?: string, members?: string, force?: boolean }

export function readProjects() { return request<Projects>('/api/projects') }
export function readStopPreview(directory: string) {
  return request<StopTarget[]>(`/api/projects/stop-preview?${new URLSearchParams({ directory })}`)
}
export function changeProjects(path: string, payload: object, method = 'POST') {
  return request<Projects>(`/api/projects${path}`, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
}

export type DockerAction = 'start' | 'stop' | 'restart'

export type DockerContainer = {
  id: string
  name: string
  image: string
  state: string
  status: string
  group?: string
  ports: string[]
  actions: DockerAction[]
  usage?: { cpuPercent?: number, memoryBytes: number }
}

export type ComposeGroup = {
  name: string
  directory: string
  files: string[]
  services: string[]
  revision: string
  error?: string
}

export type DockerSnapshot = {
  scope?: string
  containers: DockerContainer[]
  groups: ComposeGroup[]
  dockerError?: string
  composeError?: string
}

export type DockerActionTarget =
  | { kind: 'containers', id: string }
  | { kind: 'groups', name: string, revision: string }

export function dockerAction(target: DockerActionTarget, action: DockerAction) {
  const name = target.kind === 'groups' ? target.name : target.id
  const revision = target.kind === 'groups' ? target.revision : undefined
  return request<Record<string, never>>(`/api/docker/${target.kind}/${encodeURIComponent(name)}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ confirmed: true, revision }),
  })
}

export type StopScope = { kind: 'all' | 'copy' | 'project' | 'agent' | 'session', value: string, agent?: string }
export type GroupTarget = { key: string, name: string, compose?: string, shared: boolean, pinned: boolean, force?: boolean, unavailable?: string, members?: string, otherCopy?: boolean }
export type GroupPreview = { targets: GroupTarget[], dockerScope?: string, dockerError?: string }

export function readGroupPreview(scope: StopScope) {
  const params = new URLSearchParams({ kind: scope.kind, value: scope.value })
  if (scope.agent) params.set('agent', scope.agent)
  return request<GroupPreview>(`/api/group-stop?${params}`)
}

export function stopGroup(scope: StopScope, preview: GroupPreview, selected: string[]) {
  return request('/api/group-stop', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ scope, preview, selected, confirmed: true }),
  })
}

export function pinGroupTarget(key: string, pinned: boolean) {
  return request('/api/group-stop/pin', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ key, pinned }),
  })
}

export function readDocker() { return request<DockerSnapshot>('/api/docker') }

export type NotificationPreferences = {
  serverExit: boolean
  projectStartFailure: boolean
  highMemory: boolean
  sessionLeftover: boolean
}

export function readNotifications(signal: AbortSignal) {
  return request<NotificationPreferences>('/api/settings/notifications', { signal })
}

export function saveNotifications(preferences: NotificationPreferences) {
  return request<NotificationPreferences>('/api/settings/notifications', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(preferences),
  })
}

export function readStartup(signal: AbortSignal) {
  return request<{ enabled: boolean }>('/api/settings/startup', { signal })
}

export function saveStartup(enabled: boolean) {
  return request<{ enabled: boolean }>('/api/settings/startup', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
}
