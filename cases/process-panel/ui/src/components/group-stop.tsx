import { useState } from 'react'
import { pinGroupTarget, readGroupPreview, stopGroup, type GroupPreview, type StopScope } from '../api'
import { Button } from './button'

export function GroupStop({ scope, label }: { scope: StopScope, label: string }) {
  // Reset the confirmation when the selected scope changes.
  return <StopReview key={JSON.stringify(scope)} scope={scope} label={label} />
}

function StopReview({ scope, label }: { scope: StopScope, label: string }) {
  const [preview, setPreview] = useState<GroupPreview>()
  const [selected, setSelected] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [failed, setFailed] = useState(false)
  const review = async () => {
    const next = await readGroupPreview(scope)
    setPreview(next)
    setSelected(next.targets.filter(item => !item.shared && !item.otherCopy && !item.pinned && !item.unavailable).map(item => item.key))
  }
  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setMessage('')
    setFailed(false)
    try { await action() }
    catch (error) {
      setMessage((error as Error).message)
      setFailed(true)
    } finally { setBusy(false) }
  }
  return <div>
    <Button disabled={busy} onClick={() => void run(review)}>{label}</Button>
    {preview && <section className="project-confirm" aria-label="Group stop preview">
      <h3>Group stop preview</h3>
      {preview.dockerError && <p>Docker unavailable. Containers are absent from this preview.</p>}
      {preview.targets.length === 0 && <p>No running managed items in this scope.</p>}
      {preview.targets.length > 0 && <ul>
        {preview.targets.map(item => <li key={item.key} className="project-row">
          <label>
            <input type="checkbox" disabled={busy || item.pinned || !!item.unavailable} checked={selected.includes(item.key)}
              onChange={event => {
                const checked = event.target.checked
                setSelected(items => checked ? [...items, item.key] : items.filter(key => key !== item.key))
              }} />
            {item.name}
            {item.compose && ` · Compose group ${item.compose}`}
            {item.shared && ' · Shared dependency'}
            {item.otherCopy && ' · Used by another working copy'}
            {item.unavailable && ` · ${item.unavailable}`}
            {item.members && ` · Also stops ${item.members}`}
            {item.pinned && ' · Pinned'}
            {item.force && ' · Force quit'}
          </label>
          {scope.kind === 'all' && <Button disabled={busy} aria-label={`${item.pinned ? 'Unpin' : 'Pin'} ${item.name}`}
            onClick={() => void run(async () => {
              await pinGroupTarget(item.key, !item.pinned)
              const updated = await readGroupPreview(scope)
              setPreview(updated)
              setSelected(items => items.filter(key => updated.targets.some(target => target.key === key && !target.pinned && !target.unavailable)))
            })}>{item.pinned ? 'Unpin' : 'Pin'}</Button>}
        </li>)}
      </ul>}
      <div className="project-row">
        <Button disabled={busy || !selected.length} onClick={() => void run(async () => {
          try {
            await stopGroup(scope, preview, selected)
            setMessage('Stop requested for the reviewed items.')
          } finally {
            setPreview(undefined)
          }
        })}>Confirm group stop</Button>
        <Button disabled={busy} onClick={() => setPreview(undefined)}>Cancel</Button>
      </div>
    </section>}
    {message && <p role={failed ? 'alert' : 'status'}>{message}</p>}
  </div>
}
