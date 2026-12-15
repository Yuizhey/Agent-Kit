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
]

export function ProcessTable({ processes }: { processes: Process[] }) {
  const [filter, setFilter] = useState('')
  const [sorting, setSorting] = useState<SortingState>([{ id: 'pid', desc: true }])
  const filtered = useMemo(() => {
    const term = filter.trim().toLowerCase()
    return processes.filter(({ name, pid }) => name.toLowerCase().includes(term) || String(pid) === term)
  }, [filter, processes])

  const table = useReactTable({
    columns,
    data: filtered,
    state: { sorting },
    onSortingChange: setSorting,
    getRowId: process => String(process.pid),
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <section className="card process-card" aria-labelledby="process-list">
      <div className="card-header">
        <h2 id="process-list">All Processes</h2>
        <label className="search-field">
          <Search size={15} aria-hidden="true" />
          <span className="sr-only">Filter by name or PID</span>
          <input type="search" placeholder="Filter by name or PID" value={filter}
            onChange={event => setFilter(event.target.value)} />
        </label>
      </div>
      <table aria-labelledby="process-list">
        <thead>
          {table.getHeaderGroups().map(group => (
            <tr key={group.id}>
              {group.headers.map(header => {
                const sort = header.column.getIsSorted()
                const Icon = sort === 'asc' ? ArrowUp : sort === 'desc' ? ArrowDown : ArrowUpDown
                return (
                  <th key={header.id} scope="col" className={header.column.id}
                    aria-sort={sort === 'asc' ? 'ascending' : sort === 'desc' ? 'descending' : undefined}>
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
          {filtered.length === 0 && (
            <tr><td colSpan={columns.length} className="table-empty">
              {filter.trim() ? 'No processes match this filter.' : 'No processes are visible.'}
            </td></tr>
          )}
        </tbody>
      </table>
    </section>
  )
}
