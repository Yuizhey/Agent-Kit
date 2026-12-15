import { Bar, BarChart, ResponsiveContainer, XAxis, YAxis } from 'recharts'
import type { Process } from '../api'

export default function ProcessChart({ processes }: { processes: Process[] }) {
  const counts = new Map<string, number>()
  for (const { name } of processes) {
    counts.set(name, (counts.get(name) ?? 0) + 1)
  }
  const names = [...counts].sort(([nameA, countA], [nameB, countB]) =>
    countB - countA || nameA.localeCompare(nameB),
  ).slice(0, 5).map(([name, count]) => ({ name, count }))

  if (!names.length) return null

  return (
    <aside className="card chart-card" aria-labelledby="most-instances">
      <div className="card-header">
        <h2 id="most-instances">Most instances</h2>
      </div>
      <div className="chart-rows">
        <ol className="chart-labels">
          {names.map(({ name, count }) => (
            <li key={name}>
              <span title={name}>{name}</span>
              <span className="chart-count">{count}</span>
            </li>
          ))}
        </ol>
        <div aria-hidden="true">
          <ResponsiveContainer width="100%" height={names.length * 28}>
            <BarChart data={names} layout="vertical" accessibilityLayer={false}>
              <XAxis type="number" hide />
              <YAxis type="category" dataKey="name" hide />
              <Bar dataKey="count" fill="var(--bar)" barSize={8} radius={2} isAnimationActive={false} />
            </BarChart>
          </ResponsiveContainer>
        </div>
      </div>
    </aside>
  )
}
