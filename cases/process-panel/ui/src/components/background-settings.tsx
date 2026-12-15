import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { readNotifications, readStartup, saveNotifications, saveStartup, type NotificationPreferences } from '../api'

const startupKey = ['startup'] as const
const notificationKey = ['notifications'] as const

const notificationOptions: { key: keyof NotificationPreferences, label: string }[] = [
  { key: 'serverExit', label: 'Unexpected server exits' },
  { key: 'projectStartFailure', label: 'Failed project starts' },
  { key: 'highMemory', label: 'High memory use (1 GiB per development process or container)' },
  { key: 'sessionLeftover', label: 'Processes left by confirmed agent sessions' },
]

export function BackgroundSettings() {
  const client = useQueryClient()
  const startup = useQuery({ queryKey: startupKey, queryFn: ({ signal }) => readStartup(signal) })
  const notifications = useQuery({ queryKey: notificationKey, queryFn: ({ signal }) => readNotifications(signal) })
  const updateStartup = useMutation({
    mutationFn: saveStartup,
    onSuccess: value => client.setQueryData(startupKey, value),
  })
  const updateNotifications = useMutation({
    mutationFn: saveNotifications,
    onSuccess: value => client.setQueryData(notificationKey, value),
  })

  const preferences = notifications.data
  return <>
    <section className="card settings-card" aria-labelledby="startup-heading">
      <div className="card-header"><h2 id="startup-heading">Startup</h2></div>
      <div className="settings-body">
        {startup.isPending && <p role="status">Loading startup setting…</p>}
        {startup.isError && <p role="alert">Could not read the startup setting.</p>}
        {startup.data && <label className="flex items-center gap-2">
          <input type="checkbox" checked={startup.data.enabled} disabled={updateStartup.isPending}
            onChange={event => updateStartup.mutate(event.currentTarget.checked)} />
          Start Process Panel when I sign in
        </label>}
        {updateStartup.isError && <p role="alert">{updateStartup.error.message}</p>}
      </div>
    </section>
    <section className="card settings-card" aria-labelledby="notifications-heading">
      <div className="card-header"><h2 id="notifications-heading">System notifications</h2></div>
      <div className="settings-body">
        <p>Process Panel can send notifications while the browser is closed.</p>
        {notifications.isPending && <p role="status">Loading notification preferences…</p>}
        {notifications.isError && <p role="alert">Could not read notification preferences.</p>}
        {preferences && <fieldset className="grid gap-2" aria-label="Notification events"
          disabled={updateNotifications.isPending}>
          {notificationOptions.map(({ key, label }) => <label key={key} className="flex items-center gap-2">
            <input type="checkbox" checked={preferences[key]}
              onChange={event => updateNotifications.mutate({ ...preferences, [key]: event.currentTarget.checked })} />
            {label}
          </label>)}
        </fieldset>}
        {updateNotifications.isError && <p role="alert">{updateNotifications.error.message}</p>}
      </div>
    </section>
  </>
}
