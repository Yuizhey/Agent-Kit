export type Process = {
  pid: number
  name: string
}

export type Theme = 'light' | 'dark'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init)
  if (!response.ok) {
    throw new Error(`Request failed (${response.status})`)
  }
  return response.json()
}

export const themeKey = ['theme'] as const

export function readProcesses(signal: AbortSignal) {
  return request<Process[]>('/api/processes', { signal })
}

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
