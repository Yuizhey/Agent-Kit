# Use HTTP requests for commands and SSE for live updates

The browser sends discrete commands and requests snapshots over HTTP.
The service streams status changes, metrics, and logs to the browser through server-sent events (SSE).
This keeps each command paired with its response while allowing the service to push updates without repeated polling.

## Alternative

WebSockets would support continuous traffic in both directions, but the current workflows only need a stream from the service to the browser.
Revisit WebSockets if the panel adds an interactive terminal or another feature that needs a bidirectional stream.
