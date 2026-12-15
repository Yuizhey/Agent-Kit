import { useLayoutEffect, useRef, useState } from 'react'

export type LogLine = { text: string, stderr?: boolean, id?: number }

export function LogOutput({ lines }: { lines: LogLine[] }) {
  const [search, setSearch] = useState('')
  const [errorsOnly, setErrorsOnly] = useState(false)
  const [paused, setPaused] = useState(false)
  const [clipboardMessage, setClipboardMessage] = useState('')
  const output = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    if (!paused && output.current) output.current.scrollTop = output.current.scrollHeight
  }, [paused, lines, search, errorsOnly])

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setClipboardMessage('Line copied.')
    } catch {
      setClipboardMessage('Could not copy the line.')
    }
  }

  const query = search.toLowerCase()
  const matching = lines.filter(line =>
    line.text.toLowerCase().includes(query) &&
    (!errorsOnly || line.stderr || /error|fatal|exception/i.test(line.text)))

  return <>
    <div className="log-options">
      <label>Search output <input type="search" value={search} onChange={event => setSearch(event.target.value)} /></label>
      <label><input type="checkbox" checked={errorsOnly} onChange={event => setErrorsOnly(event.target.checked)} /> Errors only</label>
      <label><input type="checkbox" checked={paused} onChange={event => setPaused(event.target.checked)} /> Pause scrolling</label>
    </div>
    <div className="log-output" ref={output} role="region" aria-label="Log output" tabIndex={0}>
      {matching.map((line, index) => <div className="log-line" key={line.id ?? index}>
        <code>{line.text}</code>
        <button type="button" onClick={() => void copy(line.text)}>Copy line</button>
      </div>)}
      {!matching.length && <p>{lines.length ? 'No matching lines.' : 'No output yet.'}</p>}
    </div>
    {clipboardMessage && <p role="status">{clipboardMessage}</p>}
  </>
}
