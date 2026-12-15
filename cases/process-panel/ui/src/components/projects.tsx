import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import {
  changeProjects, readDocker, readProcesses, readProjects, readStopPreview,
  type ComponentSettings, type Process, type Projects, type StopTarget, type WorkingCopy,
} from '../api'
import { Button } from './button'
import { GroupStop } from './group-stop'

const projectsKey = ['projects'] as const
const identity = (process: Process) => ({ pid: process.pid, startedAt: process.startedAt })
const processKey = (process: Process) => `${process.pid}:${process.startedAt}`

type Change = (path: string, payload: object, method?: string) => Promise<boolean>

export function ProjectsView() {
  const client = useQueryClient()
  const registry = useQuery({ queryKey: projectsKey, queryFn: readProjects })
  const processes = useQuery({ queryKey: ['processes'], queryFn: ({ signal }) => readProcesses(signal) })
  const [directory, setDirectory] = useState('')
  const [processSelection, setProcessSelection] = useState('')
  const [selectedCopy, setSelectedCopy] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const events = new EventSource('/api/projects/events')
    events.addEventListener('projects', event => {
      client.setQueryData<Projects>(projectsKey, JSON.parse(event.data))
    })
    return () => events.close()
  }, [client])

  const change: Change = async (path, payload, method) => {
    setBusy(true)
    setNotice('')
    try {
      client.setQueryData(projectsKey, await changeProjects(path, payload, method))
      void client.invalidateQueries({ queryKey: ['processes'] })
      return true
    } catch (error) {
      setNotice((error as Error).message)
      return false
    } finally { setBusy(false) }
  }
  const projects = registry.data?.projects ?? []
  const copies = projects.flatMap(project => project.copies)
  const requestedProjectID = new URLSearchParams(window.location.hash.split('?')[1] ?? '').get('project')
  const requestedProject = projects.find(item => item.id === requestedProjectID)
  const copy = copies.find(item => item.directory === selectedCopy) ?? requestedProject?.copies[0] ?? copies[0]
  const project = projects.find(item => item.copies.includes(copy))
  const availableProcesses = (processes.data ?? []).filter(process => process.startedAt)
  const selectedProcess = availableProcesses.find(process => processKey(process) === processSelection)

  return <div className="project-layout">
    <section className="surface project-section" aria-label="Add projects">
      <h2>Add projects</h2>
      <form className="project-row" onSubmit={async event => {
        event.preventDefault()
        if (await change('', { directory })) setDirectory('')
      }}>
        <label>Folder path <input required value={directory} onChange={event => setDirectory(event.target.value)} /></label>
        <Button type="submit" disabled={busy}>Add folder</Button>
        <Button type="button" disabled={busy || !directory} onClick={async () => {
          if (await change('/watch', { directory })) setDirectory('')
        }}>Watch parent folder</Button>
      </form>
      {(registry.data?.watches ?? []).map(path => <p key={path}>Watching <code>{path}</code></p>)}
      <div className="project-row">
        <label>Running process <select value={processSelection} onChange={event => setProcessSelection(event.target.value)}>
          <option value="">Select a process</option>
          {availableProcesses.map(process => <option key={processKey(process)} value={processKey(process)}>
            {process.name} · PID {process.pid}
          </option>)}
        </select></label>
        <Button disabled={!selectedProcess?.workingDirectory || busy} onClick={() => {
          if (selectedProcess) void change('', { identity: identity(selectedProcess) })
        }}>Add from process</Button>
      </div>
      {selectedProcess && <div className="project-row">
        <span>{selectedProcess.memberships?.map(item => `${item.project} (${item.confirmed ? 'confirmed' : 'suggested'})`).join(', ') || 'Unassigned'}</span>
        <Button disabled={!copy || busy} onClick={() => void change('/association', { identity: identity(selectedProcess), directory: copy.directory }, 'PUT')}>
          Assign to selected working copy
        </Button>
        <Button disabled={!copy || busy} onClick={() => {
          if (!copy) return
          const existing = (selectedProcess.memberships ?? []).filter(item => item.confirmed).map(item => item.directory)
          void change('/association', { identity: identity(selectedProcess), directories: [...new Set([...existing, copy.directory])] }, 'PUT')
        }}>Also assign to selected working copy</Button>
        <Button disabled={busy} onClick={() => void change('/association', { identity: identity(selectedProcess), directory: '' }, 'PUT')}>Unassign process</Button>
      </div>}
    </section>
    {(notice || registry.error) && <p className="notice" role="alert">{notice || registry.error?.message}</p>}
    {copy && <section className="surface project-section" aria-label="Working copy controls">
      <label>Working copy <select value={copy.directory} onChange={event => setSelectedCopy(event.target.value)}>
        {projects.map(project => <optgroup key={project.id} label={project.name}>
          {project.copies.map(item => <option key={item.directory} value={item.directory}>{item.directory}</option>)}
        </optgroup>)}
      </select></label>
      {project && <GroupStop scope={{ kind: 'project', value: project.id }} label={`Stop project ${project.name}…`} />}
      <GroupStop scope={{ kind: 'copy', value: copy.directory }} label="Stop working copy…" />
      <CopyControls key={copy.directory} copy={copy} change={change} busy={busy} onError={setNotice} />
    </section>}
    <ContainerProjects copies={copies} registry={registry.data} change={change} busy={busy} />
    {!copy && registry.isSuccess && <p className="notice">Add a folder or running process to save a project.</p>}
  </div>
}

function CopyControls({ copy, change, busy, onError }: { copy: WorkingCopy, change: Change, busy: boolean, onError: (message: string) => void }) {
  const [draft, setDraft] = useState<ComponentSettings[] | null>(null)
  const [confirmation, setConfirmation] = useState<{ action: 'restart' | 'retry', targets: StopTarget[], component?: string } | null>(null)
  const components = copy.components ?? []
  const action = (name: string, details = {}) => change(`/actions/${name}`, { directory: copy.directory, ...details })
  const preview = async (action: 'restart') => {
    try { setConfirmation({ action, targets: await readStopPreview(copy.directory) }) }
    catch (error) { onError((error as Error).message) }
  }
  const edit = (index: number, patch: Partial<ComponentSettings>) => {
    setDraft(current => current?.map((value, row) => row === index ? { ...value, ...patch } : value) ?? null)
  }

  return <>
    <div className="project-row" aria-label="Project actions">
      <Button disabled={busy || components.length === 0} onClick={() => void action('start')}>Start</Button>
      <Button disabled={busy || components.length === 0} onClick={() => void preview('restart')}>Restart…</Button>
      <Button disabled={busy || draft !== null} onClick={() => setDraft(components)}>Edit launch commands</Button>
    </div>
    {confirmation && <section className="project-confirm" aria-label="Stop preview">
      <h3>Stop preview</h3>
      {confirmation.targets.length
        ? <ul>{confirmation.targets.map(target => <li key={target.identity.pid}>{target.name} · PID {target.identity.pid}{target.force && ' · Force quit'}{target.containers && ` · Containers: ${target.containers}`}{target.members && ` · Also stops ${target.members}`}</li>)}</ul>
        : <p>No running managed processes in this working copy.</p>}
      <div className="project-row">
        <Button disabled={busy} onClick={async () => {
          const { action: command, targets, component } = confirmation
          setConfirmation(null)
          await action(command, { preview: targets, component })
        }}>{`Confirm ${confirmation.action}`}</Button>
        <Button onClick={() => setConfirmation(null)}>Cancel</Button>
      </div>
    </section>}
    {copy.stopError && <p role="alert">{copy.stopError}</p>}
    {components.map(item => <article key={item.name} className="project-component">
      <h3>{item.name}</h3>
      <p role="status">{item.status ?? 'Stopped'}{item.error ? ` · ${item.error}` : ''}</p>
      {(item.status === 'failed' || item.status === 'blocked') &&
        <Button disabled={busy} onClick={async () => {
          try {
            const targets = (await readStopPreview(copy.directory)).filter(target => target.identity.pid === item.identity.pid && target.identity.startedAt === item.identity.startedAt)
            if (targets.length) setConfirmation({ action: 'retry', targets, component: item.name })
            else await action('retry', { component: item.name })
          } catch (error) { onError((error as Error).message) }
        }}>Retry {item.name}</Button>}
      {item.output && <details><summary>Output from {item.name}</summary><pre>{item.output}</pre></details>}
    </article>)}
    {draft && <form className="project-editor" onSubmit={async event => {
      event.preventDefault()
      if (await change('/components', { directory: copy.directory, components: draft }, 'PUT')) setDraft(null)
    }}>
      {(copy.suggestions ?? []).map(suggestion => <div key={suggestion.command} className="project-row">
        <code>{suggestion.command}</code>
        {suggestion.parameters && <Button type="button" onClick={() => {
          const value = suggestion.parameters!
          setDraft([...draft, { ...emptyComponent(copy.directory), name: suggestion.compose ? 'Compose' : 'Component', parameters: value, compose: !!suggestion.compose }])
        }}>Use suggested command</Button>}
      </div>)}
      {draft.map((item, index) => <fieldset key={index}>
        <legend>Launch command {index + 1}</legend>
        <label>Name <input required value={item.name} onChange={event => edit(index, { name: event.target.value })} /></label>
        <label>Executable <input required value={item.parameters.executable} onChange={event => edit(index, { parameters: { ...item.parameters, executable: event.target.value } })} /></label>
        <label>Launch directory <input required value={item.parameters.directory} onChange={event => edit(index, { parameters: { ...item.parameters, directory: event.target.value } })} /></label>
        <label>Arguments, one per line <textarea value={(item.parameters.args ?? []).join('\n')} onChange={event => edit(index, { parameters: { ...item.parameters, args: event.target.value ? event.target.value.split('\n') : [] } })} /></label>
        <label><input type="checkbox" checked={item.compose} onChange={event => edit(index, {
          compose: event.target.checked, dependencies: [], readyPort: 0, autoRecover: false,
        })} /> Docker Compose</label>
        {!item.compose && <>
          <label>Dependencies <select multiple value={item.dependencies ?? []} onChange={event => edit(index, { dependencies: Array.from(event.target.selectedOptions, option => option.value) })}>
            {draft.filter((other, row) => row !== index && other.name && !other.compose).map((other, row) => <option key={row}>{other.name}</option>)}
          </select></label>
          <label>Ready TCP port <input type="number" min={1} max={65535} value={item.readyPort || ''} onChange={event => edit(index, { readyPort: Number(event.target.value) })} /></label>
          <label><input type="checkbox" checked={item.autoRecover} onChange={event => edit(index, { autoRecover: event.target.checked })} /> Recover after unexpected exit</label>
        </>}
        <Button type="button" onClick={() => setDraft(draft.filter((_, row) => row !== index))}>Remove command</Button>
      </fieldset>)}
      <div className="project-row">
        <Button type="button" onClick={() => setDraft([...draft, emptyComponent(copy.directory)])}>Add command</Button>
        <Button type="submit" disabled={busy}>Save launch commands</Button>
        <Button type="button" onClick={() => setDraft(null)}>Cancel</Button>
      </div>
    </form>}
  </>
}

function emptyComponent(directory: string): ComponentSettings {
  return { name: '', parameters: { executable: '', args: [], directory }, compose: false, dependencies: [], readyPort: 0, autoRecover: false }
}

function ContainerProjects({ copies, registry, change, busy }: { copies: WorkingCopy[], registry?: Projects, change: Change, busy: boolean }) {
  const [open, setOpen] = useState(false)
  const docker = useQuery({ queryKey: ['docker-inventory'], queryFn: readDocker, enabled: open })
  const [selected, setSelected] = useState('')
  const snapshot = docker.data
  const container = snapshot?.containers.find(item => item.id === selected)
  const scope = snapshot?.scope
  const config = scope ? registry?.containers?.[scope]?.[selected] : undefined
  return <section className="surface project-section" aria-label="Container associations">
    <h2>Container associations</h2>
    {!open ? <Button onClick={() => setOpen(true)}>Choose a container</Button> : <>
      {docker.isError && <p role="alert">{docker.error.message}</p>}
      {snapshot?.dockerError && <p role="status">{snapshot.dockerError}</p>}
      <label>Container <select value={selected} onChange={event => setSelected(event.target.value)}>
        <option value="">Select a container</option>
        {snapshot?.containers.map(item => <option key={item.id} value={item.id}>{item.name}{item.group && ` · ${item.group}`}</option>)}
      </select></label>
      {scope && container && <form key={`${scope}:${selected}:${JSON.stringify(config)}`} onSubmit={event => {
        event.preventDefault()
        const data = new FormData(event.currentTarget)
        void change('/container', { scope, id: container.id, managed: data.has('managed'), directories: data.getAll('directory') }, 'PUT')
      }}>
        <label><input type="checkbox" name="managed" defaultChecked={config?.managed} /> Manage this container</label>
        <fieldset>
          <legend>Associated working copies</legend>
          {copies.map(copy => <div key={copy.directory}><label>
            <input type="checkbox" name="directory" value={copy.directory} defaultChecked={config?.directories?.includes(copy.directory)} />
            {copy.directory}
          </label></div>)}
        </fieldset>
        <Button type="submit" disabled={busy}>Save container settings</Button>
      </form>}
    </>}
  </section>
}
