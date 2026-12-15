import { useEffect, useState } from 'react'
import { dockerAction, type DockerAction, type DockerActionTarget, type DockerContainer, type DockerSnapshot } from '../api'
import { Button } from './button'
import { LogOutput, type LogLine } from './log-output'

const actionLabels: Record<DockerAction, string> = { start: 'Start', stop: 'Stop', restart: 'Restart' }
const groupActions: DockerAction[] = ['start', 'stop', 'restart']

export function DockerView() {
  const [snapshot, setSnapshot] = useState<DockerSnapshot>()
  const [disconnected, setDisconnected] = useState(false)
  const [selected, setSelected] = useState('')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ text: string, error?: boolean }>()
  const container = snapshot?.containers.find(item => item.id === selected)

  useEffect(() => {
    const source = new EventSource('/api/docker/events')
    source.addEventListener('docker', event => {
      setSnapshot(JSON.parse(event.data) as DockerSnapshot)
      setDisconnected(false)
    })
    source.onerror = () => setDisconnected(true)
    return () => source.close()
  }, [])

  const act = async (target: DockerActionTarget, action: DockerAction, label: string, summary: string) => {
    if (!window.confirm(`${actionLabels[action]} ${label}?\n${summary}`)) return
    setBusy(true)
    setMessage(undefined)
    try {
      await dockerAction(target, action)
      setMessage({ text: `${actionLabels[action]} completed for ${label}.` })
    } catch (error) {
      setMessage({ text: error instanceof Error ? error.message : 'Docker action failed.', error: true })
    } finally {
      setBusy(false)
    }
  }

  return <div className="docker-view">
    {disconnected && <p className="notice" role="status">Reconnecting to Process Panel…</p>}
    {!snapshot && !disconnected && <p className="notice" role="status">Connecting to Docker…</p>}
    {snapshot?.dockerError && <p className="notice" role="status">Docker unavailable. {snapshot.dockerError}</p>}
    {busy && <p className="notice" role="status">Docker action in progress…</p>}
    {message && <p className="notice docker-message" role={message.error ? 'alert' : 'status'}>{message.text}</p>}
    {snapshot && !snapshot.dockerError && <>
      <section className="card">
        <div className="card-header"><h2>Containers</h2></div>
        {snapshot.containers.length ? <div className="table-scroll"><table aria-label="Containers">
          <thead><tr>{['Container', 'State', 'Ports', 'CPU', 'Memory', 'Actions'].map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
          <tbody>{snapshot.containers.map(item => <tr key={item.id}>
            <td><strong>{item.name}</strong><div className="docker-detail">{item.image}</div>{item.group && <div className="docker-detail">{item.group}</div>}</td>
            <td>{item.status || item.state}</td>
            <td>{item.ports.length ? item.ports.map(port => <div key={port}>{port}</div>) : 'None'}</td>
            <td>{item.usage?.cpuPercent === undefined ? '—' : `${item.usage.cpuPercent.toFixed(1)}%`}</td>
            <td>{item.usage ? `${(item.usage.memoryBytes / 1024 ** 2).toFixed(1)} MiB` : '—'}</td>
            <td><div className="docker-actions">
              <Button aria-pressed={selected === item.id} onClick={() => setSelected(item.id)}>Logs</Button>
              {item.actions.map(action => <Button key={action} disabled={busy || disconnected}
                onClick={() => void act({ kind: 'containers', id: item.id }, action, item.name, 'This action applies to one container.')}>
                {actionLabels[action]}…
              </Button>)}
            </div></td>
          </tr>)}</tbody>
        </table></div> : <p className="settings-body">No containers found.</p>}
      </section>
      {container && <ContainerLogs key={container.id} container={container} close={() => setSelected('')} />}
      <section className="card">
        <div className="card-header"><h2>Docker Compose groups</h2></div>
        {snapshot.composeError && <p className="settings-body" role="status">{snapshot.composeError}</p>}
        {snapshot.groups.length ? <div className="table-scroll"><table aria-label="Docker Compose groups">
          <thead><tr><th scope="col">Group</th><th scope="col">Services</th><th scope="col">Actions</th></tr></thead>
          <tbody>{snapshot.groups.map(group => <tr key={group.name}>
            <td><strong>{group.name}</strong><div className="docker-detail">{group.directory}</div></td>
            <td>{group.services.join(', ')}</td>
            <td>{group.error ? <span>{group.error}</span> : <div className="docker-actions">
              {groupActions.map(action => <Button key={action} disabled={busy || disconnected || !!snapshot.composeError}
                onClick={() => void act({ kind: 'groups', name: group.name, revision: group.revision }, action, group.name,
                  `Services: ${group.services.join(', ')}\nCompose files:\n${group.files.join('\n')}`)}>
                {actionLabels[action]}…
              </Button>)}
            </div>}</td>
          </tr>)}</tbody>
        </table></div> : <p className="settings-body">No Docker Compose groups found.</p>}
      </section>
    </>}
  </div>
}

function ContainerLogs({ container, close }: { container: DockerContainer, close: () => void }) {
  const [lines, setLines] = useState<LogLine[]>([])
  const [status, setStatus] = useState('')
  const [retry, setRetry] = useState(0)
  const [ended, setEnded] = useState(false)

  useEffect(() => {
    setLines([])
    setStatus('Connecting to container logs…')
    setEnded(false)
    const source = new EventSource(`/api/docker/containers/${container.id}/logs`)
    let id = 0
    source.addEventListener('ready', () => setStatus(''))
    source.addEventListener('line', event => {
      const line = { ...(JSON.parse(event.data) as LogLine), id: id++ }
      setLines(previous => {
        let start = previous.length
        let chars = line.text.length
        while (start > 0 && previous.length - start < 1999 && chars + previous[start - 1].text.length <= 2_000_000) {
          chars += previous[--start].text.length
        }
        return [...previous.slice(start), line]
      })
    })
    source.addEventListener('end', event => {
      source.close()
      setEnded(true)
      const result = JSON.parse(event.data) as { error?: string }
      setStatus(result.error ? `Logs unavailable. ${result.error}` : 'Log stream ended.')
    })
    source.onerror = () => {
      source.close()
      setEnded(true)
      setStatus('Log connection lost.')
    }
    return () => source.close()
  }, [container.id, container.state, retry])

  return <section className="card">
    <div className="card-header">
      <h2>Logs for {container.name}</h2>
      <Button onClick={close}>Close logs</Button>
    </div>
    <div className="settings-body">
      {status && <p role="status">{status}</p>}
      {ended && <Button onClick={() => setRetry(value => value + 1)}>Reconnect logs</Button>}
      <LogOutput lines={lines} />
    </div>
  </section>
}
