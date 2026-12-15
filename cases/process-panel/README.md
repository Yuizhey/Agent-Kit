# Process Panel

Process Panel lists processes visible on this computer and updates the list through SSE.
Open Processes to inspect a process, launch a command, manage a process, or read captured output.
Open Ports to find a listener and inspect its process.

The service identifies a process by PID and start time.
A discovered process needs confirmation before an individual stop.
The service allows control only for user-owned processes outside protected system and application locations.
The service protects its own process and ancestors.
A process becomes managed only after the panel launches it or the user selects Manage process.
Enter an executable, working directory, and optional arguments before restarting a process.
Enter one argument per line.
The service stores launch parameters locally and captures output from panel launches.
Output from processes started elsewhere is unavailable.
Windows graceful stops require a process group attached to the service console.
If a graceful stop is unavailable, the panel offers a confirmed force quit and restart.
Settings saves the light or dark theme in a local SQLite database.

## Overview and history

Overview shows active projects, visible processes, running containers, occupied ports, CPU use, and used memory.
It groups process resources by project and lists unassigned processes and containers.
CPU and memory charts show one hour of samples.
The service samples resources every minute and updates the Overview through SSE every three seconds.
The service records observed process starts and exits in SQLite for seven days.
History stays separate from captured process output and continues while the browser is closed.
Needs Attention suggests inspection when a development process runs for 24 hours, a confirmed agent process remains after its parent exits, duplicate servers listen, or a container uses at least 1 GiB.
The panel never stops a process or container from an alert.
Press Cmd+K on macOS or Ctrl+K on Windows and Linux to find ports, projects, and process actions.

## Install and run

Open a successful [Process Panel workflow run](https://github.com/Yuizhey/Agent-Kit/actions/workflows/process-panel.yml).
Under **Artifacts**, download the package for your operating system and CPU architecture.
Extract the download and then extract the archive inside it.
Keep the executable in a folder that you can use after restarting your computer.
Ready-to-run builds include the web interface and require no Go or Node.js installation.

On macOS and Linux, run `./process-panel` from the extracted folder.
On Windows, run `.\process-panel.exe` from PowerShell.
Open [Process Panel](http://127.0.0.1:8732).
The service binds only to IPv4 loopback and stores its database in the current user's configuration directory.
Close the browser tab whenever you want. The service keeps monitoring until it exits.

In Settings, select **Start Process Panel when I sign in** to start it after the next desktop sign-in.
The service uses a macOS LaunchAgent, a Windows Run entry, or a Linux desktop autostart entry.
Clear the option before moving or removing the executable.
The change applies to the next sign-in.
Use a fixed port if you enable startup.
To run two installations under one account, give each its own `-data-dir` and `-port`.

Under **System notifications**, enable each event you want to receive.
All four options start off.
Memory notifications use a 1 GiB threshold per development process or running container.
The service reports observed development server exits when it cannot identify a stop requested in the panel.
Needs Attention retains an observed agent leftover while the same process remains visible.
The system notification requires an observed coding agent process exit and a surviving process with a confirmed session ID.
Closing a Codex session can leave its app server running. In that case the panel has no confirmed session-end signal.
Allow notifications from the desktop notification provider in your system settings.
On Linux, install `notify-send` if it is missing and run the service in a desktop session with notifications.
On Windows, the service uses Windows PowerShell to send toasts.
For platform verification, see [Release verification](docs/release-verification.md).

Docker is optional.
To manage Docker containers, start Docker Desktop or a Docker Engine that your user can access.
Install Docker Compose v2 to run Compose groups.
If the service starts at sign-in, ensure the Docker CLI and the commands you save are available in that session.

## Build from source

Install Go 1.26 and Node.js 22.12 or later in the Node.js 22 series.
Run these commands from `cases/process-panel` on macOS, Windows, or Linux.

```sh
npm --prefix ui ci
npm --prefix ui run build
go run ./cmd/process-panel
```

Open [the panel](http://127.0.0.1:8732).
The Go service embeds the built UI and listens only on IPv4 loopback.
If port 8732 is busy, pass `-port 0` to select a free port.
Open the address that the service prints.
Press Ctrl+C to stop the service.

The service creates `Process Panel/settings.sqlite` in your operating system's user configuration directory.
To use another directory, pass `-data-dir <path>` to the service.

## Tests

Build the UI before you run the Go tests.
The Go tests use disposable processes to check discovery, port lookup, stop confirmation, restart, and captured output.
Playwright checks the live process list, confirmation, log filters, and line copying.
The CI matrix runs these checks on macOS, Windows, and Linux.

```sh
go test ./...
go build -o bin/ ./cmd/...
npm --prefix ui exec -- playwright install chromium --only-shell
npm --prefix ui test
```

On Linux, add `--with-deps` to the Playwright install command if browser system dependencies are missing.
GitHub Actions runs the Go tests and browser smoke test on macOS, Windows, and Ubuntu.

## Documentation

- [First-release specification](https://github.com/Yuizhey/Agent-Kit/issues/1)
- [Glossary](GLOSSARY.md)
- [Architecture decisions](docs/adr/)

## Projects

Open **Projects** to save a folder or add a project from a running process.
Use **Watch parent folder** to discover immediate subfolders with a Git or project manifest.
Git working copies share a project. Select a working copy before changing its launch commands or running an action.

Review the suggested command and save it before starting a working copy.
For separate commands, select dependencies by component name.
Set a **Ready TCP port** to wait for a loopback connection before starting dependent components.
Without a port, the panel treats a process as ready after it stays up for half a second.

Use a foreground `docker compose up` command for a Compose group.
The panel gives each working copy a distinct Compose project name.
Compose reads service dependencies and health checks from the Compose file.

Preview the managed processes before stopping or restarting a working copy.
If a component fails, open its output and retry it independently.
Enable **Recover after unexpected exit** for each component that should retry automatically.
