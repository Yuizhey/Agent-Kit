# Process Panel

This document describes the requirements for the first release of Process Panel.
The web panel helps a single developer find, stop, and restart processes and containers left running on their computer.

The first release targets macOS, Windows, and Linux. Each computer runs its own local panel.
A combined view of multiple computers is outside the scope of this release.

The developer downloads a ready-to-run build for their platform. Using the panel requires no local Go or Node.js toolchain.
The first release serves the browser interface on loopback only. A CLI, LAN access, and multi-user support are outside its scope.

## Technology stack

| Area | First-release choices | Decision |
| --- | --- | --- |
| Local service | Go, net/http, gopsutil v4 | [Service and UI](docs/adr/0004-technology-stack.md) |
| Browser | React, TypeScript, Vite | [Service and UI](docs/adr/0004-technology-stack.md) |
| Docker | Docker Go SDK, Docker Compose CLI | [Service startup](docs/adr/0003-compose-startup.md) |
| Storage | SQLite | [Local storage](docs/adr/0006-local-storage.md) |
| Browser communication | HTTP requests and server-sent events (SSE) | [Live updates](docs/adr/0007-realtime-communication.md) |

The UI uses Tailwind CSS, shadcn/ui, Lucide, TanStack Query, TanStack Table, and Recharts.
The planned test tools are Go's testing package, Vitest, and Playwright.

## Home screen and navigation

The panel opens on the Overview. The summary shows counts of active projects, processes, containers, and ports in use, along with CPU and memory usage.
Below it, the developer sees Needs Attention, active projects, and processes and containers with no associated project.
Each active project shows its process count and memory usage.

The persistent sidebar contains eight sections.

| Section | Contents |
| --- | --- |
| Overview | Summary and Needs Attention |
| Projects | Projects the developer added or the panel discovered |
| Processes | All Processes |
| Docker | Containers and Docker Compose groups |
| Ports | Ports in use and their associated processes |
| Agents | Processes grouped by agent and known session |
| History | Process starts and exits |
| Settings | Panel preferences |

The command palette opens with Cmd+K on macOS and Ctrl+K on Windows and Linux.
The developer can enter a port number to find a process or a project name to see available actions.

The interface combines the minimalist style of Linear and Vercel with compact tables inspired by macOS Activity Monitor.
It supports light and dark themes and uses color primarily to indicate status.

## Discovery without setup

The panel automatically discovers processes and running Docker containers.
The Overview includes development processes even when they have no open ports, such as a background script or queue worker started by an agent.
The developer can also open All Processes.

For example, an agent starts a server and the developer closes the agent session.
If the server keeps running, the developer can find it by port without adding the project first.

## Projects and launch sources

The panel suggests how to group processes into projects based on clues such as working directories.
The developer can confirm or correct the grouping.
They can add a project from a process or select a project folder manually.
If the developer selects a parent folder to monitor, the panel finds existing and new projects inside it.

The panel groups Git worktrees under one project.
The developer can manage each working copy independently, even when several agents work on the project at once.

The panel shows each process's launch source and lets the developer filter for processes started by agents.
It clearly indicates when it cannot verify the launch source.

The Agents section shows projects, working copies, ports, and process uptimes for each agent.
The developer can stop managed processes for a selected agent or an individual agent session.
The panel groups processes by session only when it can identify the session.
If only the agent is known, the process stays in that agent's list without a session assignment.

## Logs

The developer can stream available logs, search text, filter for errors, pause scrolling, and copy lines.
When the panel starts a process, it captures output from the moment the process starts.

## Process controls

The process category determines which actions are available throughout the panel.

| Category | Actions |
| --- | --- |
| System | View only |
| Discovered | View or stop individually with confirmation |
| Managed | All available actions, including group actions |

The panel automatically manages processes it starts.
The developer can explicitly ask the panel to manage a discovered process.
An association with a project or agent alone does not qualify a process for a group stop.

The developer can stop a managed process gracefully, force it to quit, or restart it with known launch parameters.
They can also open its URL in a browser, open its working directory, copy its launch command, and view available logs.
The panel shows which actions are available for each process.

Before stopping a process for a restart, the panel checks that it has the required launch parameters.
If any are missing, the process keeps running. The developer can supply missing parameters and save them for future restarts.

## Project controls

The developer can start, stop, or restart an entire project.
The primary workflow starts the project with a single Docker Compose command.
Compose handles startup order and readiness checks according to the project configuration.
The developer does not need to redefine those dependencies in the panel.

For components with separate launch commands, the developer can specify dependencies.
The panel starts independent components in parallel and waits for dependencies to become ready before starting dependent components.
It suggests launch commands it finds for project components.
The developer can confirm the suggestions or enter custom commands. The panel saves the commands for future launches.

## Group stops

When stopping processes for a project, working copy, agent, or agent session, the panel selects only managed processes.
For example, an agent starts two servers and the developer asks the panel to manage only one.
A group stop affects only that server.

The developer can associate a process or container with multiple projects.
Before a group stop, the panel lists the processes and containers it will stop.
It excludes shared dependencies by default.
For example, if two projects share a PostgreSQL container, stopping one project leaves the container running.

## Docker

The developer can inspect containers, logs, ports, and resource usage.
They can start, stop, and restart individual containers and Docker Compose groups.
The first release excludes container deletion and management of images, volumes, and networks.

## Failures and automatic restarts

If a component fails to start, the panel leaves the components that started successfully running.
It shows the cause when known, displays available logs, and offers to retry the failed component.

Automatic restart is off by default. The developer can enable it for individual components.
When enabled, the panel tries to restart a component after an unexpected exit.
After three failed attempts, it stops retrying and reports the error.

## Stop All

Stop All applies only to development processes and containers that the panel manages.
The developer reviews the list, optionally excludes individual items, and confirms the stop.
Excluding a process during review affects only the current command.
Pinning a process excludes it from future runs of Stop All as well.

## Resource usage

The panel shows current CPU and memory usage for individual processes and entire projects.
The developer can sort by either metric and view a chart covering the past hour.

## Port lookup

The developer can find a process by port number without adding a project.
For a port in use, the panel shows the process, its project, launch source, uptime, and whether it can be stopped.

## Background monitoring and history

When the developer closes the browser tab, the local background service continues to monitor processes and record history.
The developer can choose whether the service starts automatically when the computer boots.

While running, the service records the process starts and exits it observes.
The panel keeps this history on the developer's computer for seven days.

## System notifications

The panel sends system notifications even when the browser tab is closed.
The developer can turn off each notification category independently.

- A server exits unexpectedly.
- A project fails to start.
- A process exceeds the configured memory threshold.
- The panel detects that an agent session has ended while processes from that session are still running.

## Needs Attention

This section of the Overview highlights processes and containers worth checking.
For example, a server might run for several days or keep running after an agent session ends.
Other examples include multiple instances of the same server in one project and a container using a large amount of memory.
The panel explains why it flagged the item and suggests an action. The developer decides whether to stop it.

## Glossary and architecture decision records

- [Process Panel glossary](GLOSSARY.md)
- [0001. Run a local background service on each computer](docs/adr/0001-local-background-service.md)
- [0002. Keep process discovery separate from group stop permissions](docs/adr/0002-process-control.md)
- [0003. Let Docker Compose control service startup order](docs/adr/0003-compose-startup.md)
- [0004. Package a Go service with an embedded React and TypeScript UI](docs/adr/0004-technology-stack.md)
- [0005. Keep application operations independent of the web interface](docs/adr/0005-application-operations.md)
- [0006. Store local data in SQLite](docs/adr/0006-local-storage.md)
- [0007. Use HTTP requests for commands and SSE for live updates](docs/adr/0007-realtime-communication.md)
