# Package a Go service with an embedded React and TypeScript UI

The developer wants a ready-to-run download for macOS, Windows, and Linux.
Ship a modular monolith with one Go service for process control, monitoring, notifications, and storage.
Build the React interface with TypeScript and Vite, then embed its static assets in the service for each platform.

## Alternatives and trade-offs

Using TypeScript throughout would simplify development by sharing one toolchain.
Go gives us a native executable with an embedded web server, process monitoring through gopsutil, and a Docker SDK.
We accept two build toolchains so the developer can run the panel without installing either one.
Rust also supports native distribution, but we have no measured performance constraint that justifies its additional development complexity for this team.

React supports the interactive tables, filters, and live charts in the panel. TypeScript lets the browser code check data shapes at build time.
The local service already serves the UI, so the first release has no need for a server-side rendering framework.

## Consequences

Keep OS calls, Docker commands, and SQL inside their respective modules.
Docker operations still require a compatible Docker environment, including Compose for group operations.

## Validation status

A temporary Go 1.26.3 probe on macOS ARM64 used gopsutil v4.26.11 to inspect a child Node.js server with a known PID.
It matched the process name, parent PID, working directory, and listening port, and returned a positive resident memory reading.
The server exited cleanly.

This probe did not test discovery from a port alone, attribution to an agent session, process tree shutdown, or background monitoring overhead.
Windows and Linux behavior, native notifications, and packaged builds still need verification.
