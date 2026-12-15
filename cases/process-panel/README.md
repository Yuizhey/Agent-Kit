# Process Panel

Process Panel is a planned local web app for developers who run several projects on one computer.
It will help you find, stop, and restart development processes and Docker containers, including those started by coding agents.

For example, an agent session ends but its server still occupies port 3000.
You’ll be able to look up the port, check which working copy the server belongs to, and stop it without interrupting a shared database.

## Project status

The first release targets one developer on macOS, Windows, or Linux.
This directory contains the design and requirements. There is no runnable build yet.

## Documentation

- [First-release specification (GitHub issue #1)](https://github.com/Yuizhey/Agent-Kit/issues/1) — user stories, scope, and test plan.
- [Glossary](GLOSSARY.md) — terms such as *discovered process*, *managed process*, and *working copy*.
- [Technology stack](docs/adr/0004-technology-stack.md) — why the local Go service embeds a React and TypeScript interface.
- [Architecture decisions](docs/adr/) — design choices, alternatives, and trade-offs.
