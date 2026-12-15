# Process Panel

Process Panel shows the processes that are visible on this computer.
Overview previews the local process list.
Open Processes to see all visible process names and PIDs without adding a project.
Select Refresh to request a new snapshot.
Settings saves the light or dark theme in a local SQLite database.

## Build and run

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
The Go tests check the HTTP process list and verify that the theme persists across service restarts.
Playwright opens the built panel, starts a disposable process, and checks its name and PID in the browser.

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
