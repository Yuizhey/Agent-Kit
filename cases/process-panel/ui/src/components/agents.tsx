import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { readProcesses } from '../api'
import { GroupStop } from './group-stop'

export function AgentsView() {
  const processes = useQuery({ queryKey: ['processes'], queryFn: ({ signal }) => readProcesses(signal) })
  const [agent, setAgent] = useState('')
  const [session, setSession] = useState('')
  const attributed = (processes.data ?? []).filter(process => process.agent)
  const agents = [...new Set(attributed.flatMap(process => process.agent ?? []))].sort()
  const rows = attributed.filter(process => !agent || process.agent === agent)
  const sessions = [...new Set(rows.flatMap(process => process.session ?? []))].sort()
  return <div className="project-layout">
    <section className="surface project-section" aria-label="Agent controls">
      <div className="project-row">
        <label>Agent <select value={agent} onChange={event => { setAgent(event.target.value); setSession('') }}>
          <option value="">All agents</option>
          {agents.map(name => <option key={name}>{name}</option>)}
        </select></label>
        {agent && <GroupStop scope={{ kind: 'agent', value: agent }} label={`Stop ${agent} work…`} />}
      </div>
      {agent && sessions.length > 0 && <div className="project-row">
        <label>Confirmed session <select value={session} onChange={event => setSession(event.target.value)}>
          <option value="">Select a session</option>
          {sessions.map(id => <option key={id}>{id}</option>)}
        </select></label>
        {sessions.includes(session) && <GroupStop scope={{ kind: 'session', agent, value: session }} label="Stop session work…" />}
      </div>}
      {processes.isError && <p role="alert">{processes.error.message}</p>}
    </section>
    <section className="surface table-scroll">
      <table aria-label="Agent processes">
        <thead><tr>{['Process', 'Agent', 'Session', 'Project', 'Working copy', 'Ports', 'Uptime'].map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
        <tbody>
          {rows.map(process => <tr key={process.pid}>
            <td><a href={`#processes?pid=${process.pid}&startedAt=${process.startedAt}`}>{process.name} · PID {process.pid}</a></td>
            <td>{process.agent}</td>
            <td>{process.session || 'Unknown session'}</td>
            <td>{[...new Set(process.memberships?.map(item => item.project))].join(', ') || 'Unassigned'}</td>
            <td>{process.memberships?.map(item => item.directory).join(', ') || 'Unassigned'}</td>
            <td>{process.ports.join(', ') || 'None found'}</td>
            <td>{process.startedAt ? `${Math.max(0, Math.floor((Date.now() - process.startedAt) / 60_000))} min` : 'Unavailable'}</td>
          </tr>)}
          {!rows.length && <tr><td colSpan={7}>{processes.isPending ? 'Loading processes…' : 'No agent processes found.'}</td></tr>}
        </tbody>
      </table>
    </section>
  </div>
}
