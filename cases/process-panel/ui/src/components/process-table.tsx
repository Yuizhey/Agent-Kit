import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type SortingState,
} from '@tanstack/react-table'
import { ArrowDown, ArrowUp, ArrowUpDown, Search } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { Process } from '../api'

const column = createColumnHelper<Process>()
const columns = [
  column.accessor('name', { header: 'Process name' }),
  column.accessor('pid', { header: 'PID' }),
  column.accessor(row => row.cpuPercent ?? 0, { id: 'cpuPercent', header: 'CPU', cell: info => `${info.getValue().toFixed(1)}%` }),
  column.accessor(row => row.memoryBytes ?? 0, { id: 'memoryBytes', header: 'Memory', cell: info => formatBytes(info.getValue()) }),
  column.accessor('likelyDevelopment', { header: 'Type', cell: info => info.getValue() ? 'Likely development' : 'Other' }),
  column.accessor('launchSource', { header: 'Launch source' }),
  column.accessor('ports', { header: 'Listening ports', cell: info => info.getValue()?.join(', ') || 'None found', enableSorting: false }),
  column.display({ id: 'inspect', header: 'Details', cell: info => <a href={`#processes?pid=${info.row.original.pid}&startedAt=${info.row.original.startedAt}`}>Inspect</a> }),
]

function formatBytes(bytes: number) {
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

const sorts = {
  asc: { icon: ArrowUp, direction: 'ascending' },
  desc: { icon: ArrowDown, direction: 'descending' },
} as const

export function ProcessTable({ processes, preview }: { processes: Process[], preview: boolean }) {
  const [filter, setFilter] = useState('')
  const [sorting, setSorting] = useState<SortingState>([{ id: 'pid', desc: true }])
  const displayed = useMemo(() => {
    if (preview) return processes.filter(process => process.likelyDevelopment).slice(-12)
    const term = filter.trim().toLowerCase()
    return processes.filter(({ name, pid }) => name.toLowerCase().includes(term) || String(pid) === term)
  }, [filter, preview, processes])

  const table = useReactTable({
    columns,
    data: displayed,
    state: { sorting },
    onSortingChange: setSorting,
    getRowId: process => String(process.pid),
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <section className="card process-card" aria-labelledby="process-list">
      <div className="card-header">
        <h2 id="process-list">{preview ? 'Process preview' : 'All Processes'}</h2>
        {preview ? (
          <a className="view-processes" href="#processes">View all processes</a>
        ) : (
          <label className="search-field">
            <Search size={15} aria-hidden="true" />
            <span className="sr-only">Filter by name or PID</span>
            <input type="search" placeholder="Filter by name or PID" value={filter}
              onChange={event => setFilter(event.target.value)} />
          </label>
        )}
      </div>
      <table aria-labelledby="process-list">
        <thead>
          {table.getHeaderGroups().map(group => (
            <tr key={group.id}>
              {group.headers.map(header => {
                const sort = header.column.getIsSorted()
                const { icon: Icon = ArrowUpDown, direction } = sort ? sorts[sort] : {}
                return (
                  <th key={header.id} scope="col" className={header.column.id}
                    aria-sort={direction}>
                    <button type="button" onClick={header.column.getToggleSortingHandler()}>
                      {flexRender(header.column.columnDef.header, header.getContext())}
                      <Icon size={13} aria-hidden="true" />
                    </button>
                  </th>
                )
              })}
            </tr>
          ))}
        </thead>
        <tbody>
          {table.getRowModel().rows.map(row => (
            <tr key={row.id}>
              {row.getVisibleCells().map(cell => (
                <td key={cell.id} className={cell.column.id}>
                  {flexRender(cell.column.columnDef.cell, cell.getContext())}
                </td>
              ))}
            </tr>
          ))}
          {displayed.length === 0 && (
            <tr><td colSpan={columns.length} className="table-empty">
              {filter.trim() ? 'No processes match this filter.' : 'No processes are visible.'}
            </td></tr>
          )}
        </tbody>
      </table>
    </section>
  )
}
