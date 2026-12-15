import { Area, AreaChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { useState } from 'react'
import type { Overview } from '../api'
import { formatBytes as bytes } from '../format'

function MetricChart({ title, dataKey, samples, format }: { title: string, dataKey: 'cpuPercent' | 'memoryBytes', samples: Overview['samples'], format: (value: number) => string }) {
  const data = samples.map(sample => ({ ...sample, time: new Date(sample.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) }))
  return <section className="card chart-card" aria-label={`${title} over the last hour`}>
    <div className="card-header"><h2>{title}</h2><span>Last hour</span></div>
    {data.length < 2 ? <p className="muted chart-empty">Collecting resource history…</p> :
      <div className="resource-chart" role="img" aria-label={`${title} history chart`}>
        <ResponsiveContainer width="100%" height={176}>
          <AreaChart data={data} margin={{ top: 8, right: 12, bottom: 0, left: 0 }}>
            <defs><linearGradient id={`fill-${dataKey}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor="var(--bar)" stopOpacity={0.28} /><stop offset="95%" stopColor="var(--bar)" stopOpacity={0} /></linearGradient></defs>
            <XAxis dataKey="time" minTickGap={30} tickLine={false} axisLine={false} />
            <YAxis width={48} tickFormatter={value => format(Number(value))} tickLine={false} axisLine={false} />
            <Tooltip formatter={value => format(Number(value))} labelFormatter={label => String(label)} />
            <Area type="monotone" dataKey={dataKey} stroke="var(--bar)" strokeWidth={2} fill={`url(#fill-${dataKey})`} isAnimationActive={false} />
          </AreaChart>
        </ResponsiveContainer>
      </div>}
  </section>
}

export function OverviewView({ data }: { data?: Overview }) {
  const [sort, setSort] = useState<{ field: 'cpuPercent' | 'memoryBytes' | 'processes', desc: boolean }>({ field: 'memoryBytes', desc: true })
  const [showAllUnassigned, setShowAllUnassigned] = useState(false)
  if (!data) return <p className="notice" role="status">Loading Overview…</p>
  const projects = data.projects.filter(project => project.active || project.processes > 0)
  const sortedProjects = [...projects].sort((a, b) => (sort.desc ? -1 : 1) * (a[sort.field] - b[sort.field]))
  const toggleSort = (field: typeof sort.field) => setSort(current => ({ field, desc: current.field === field ? !current.desc : true }))
  return <>
    <section className="summary-grid" aria-label="Machine summary">
      {[
        ['Active projects', data.activeProjects], ['Processes', data.processes], ['Containers', data.containers],
        ['Occupied ports', data.occupiedPorts], ['CPU', `${data.cpuPercent.toFixed(1)}%`], ['Memory', bytes(data.memoryBytes)],
      ].map(([label, value]) => <article className="card summary-card" key={label}><span>{label}</span><strong>{value}</strong></article>)}
    </section>
    <section className="card overview-projects" aria-labelledby="active-projects">
      <div className="card-header"><h2 id="active-projects">Active projects</h2><a href="#projects">Manage projects</a></div>
      {projects.length === 0 ? <p className="muted">No saved projects have active processes or containers.</p> :
        <table><thead><tr><th>Project</th><th><button onClick={() => toggleSort('processes')}>Processes{sort.field === 'processes' ? sort.desc ? ' ↓' : ' ↑' : ''}</button></th><th><button onClick={() => toggleSort('cpuPercent')}>CPU{sort.field === 'cpuPercent' ? sort.desc ? ' ↓' : ' ↑' : ''}</button></th><th><button onClick={() => toggleSort('memoryBytes')}>Memory{sort.field === 'memoryBytes' ? sort.desc ? ' ↓' : ' ↑' : ''}</button></th></tr></thead><tbody>
          {sortedProjects.map(project => <tr key={project.id}><td><a href={`#projects?project=${encodeURIComponent(project.id)}`}>{project.name}</a></td><td>{project.processes}</td><td>{project.cpuPercent.toFixed(1)}%</td><td>{bytes(project.memoryBytes)}</td></tr>)}
        </tbody></table>}
    </section>
    <div className="overview-charts">
      <MetricChart title="CPU usage" dataKey="cpuPercent" samples={data.samples} format={value => `${value.toFixed(1)}%`} />
      <MetricChart title="Memory usage" dataKey="memoryBytes" samples={data.samples} format={bytes} />
    </div>
    <section className="card attention-card" aria-labelledby="needs-attention">
      <div className="card-header"><h2 id="needs-attention">Needs Attention</h2><span>{data.attention.length}</span></div>
      {data.attention.length === 0 ? <p className="muted">No processes or containers need attention.</p> : <ul className="attention-list">
        {data.attention.map((item, index) => <li key={`${item.kind}:${item.pid ?? item.containerId}:${index}`}>
          <div><strong>{item.title}</strong><p>{item.detail}</p><p className="muted">Suggested action: {item.suggestion}</p></div>
          {item.pid && <a href={`#processes?pid=${item.pid}&startedAt=${item.startedAt}`}>Inspect</a>}
          {item.containerId && <a href="#docker">Inspect container</a>}
        </li>)}
      </ul>}
    </section>
    <section className="card unassigned-card" aria-labelledby="unassigned-work">
      <div className="card-header"><h2 id="unassigned-work">Unassigned work</h2></div>
      <div className="unassigned-columns">
        <div><h3>Processes ({data.unassignedProcesses.length})</h3>
          {data.unassignedProcesses.length ? <><ul>{data.unassignedProcesses.slice(0, showAllUnassigned ? undefined : 8).map(process => <li key={`${process.pid}:${process.startedAt}`}><a href={`#processes?pid=${process.pid}&startedAt=${process.startedAt}`}>{process.name} · PID {process.pid}</a><span>{bytes(process.memoryBytes ?? 0)}</span></li>)}</ul>{data.unassignedProcesses.length > 8 && <button className="text-button" onClick={() => setShowAllUnassigned(value => !value)}>{showAllUnassigned ? 'Show fewer processes' : `Show all ${data.unassignedProcesses.length} processes`}</button>}</> : <p className="muted">None</p>}
        </div>
        <div><h3>Containers ({data.unassignedContainers.length})</h3>
          {data.unassignedContainers.length ? <ul>{data.unassignedContainers.map(container => <li key={container.id}><a href="#docker">{container.name}</a><span>{bytes(container.usage?.memoryBytes ?? 0)}</span></li>)}</ul> : <p className="muted">None</p>}
        </div>
      </div>
    </section>
  </>
}
