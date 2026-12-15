# Process Panel

The panel helps a developer identify what is running on their computer and which projects use it.

## Terms

**Project**:
A group of related **components** that the developer tracks together. A project remains in the panel even when all its components have stopped.
_Avoid_: folder, repository

**Component**:
A part of a **project**, such as a web server or database. A single component can run as multiple processes or containers.
_Avoid_: process

**Working copy**:
A separate directory of **project** files where a developer or agent can run **components** independently of other copies.
_Avoid_: branch

**System process**:
An operating system process that the developer can only inspect in the panel.
_Avoid_: background process

**Discovered process**:
A non-system process that the panel has found but does not yet manage.
_Avoid_: someone else's process

**Managed process**:
A process that the panel started or that the developer explicitly asked the panel to manage.
_Avoid_: project process

**Pinned process**:
A **managed process** that the developer has excluded from future runs of Stop All.
_Avoid_: favorite process

**Group stop**:
A single command that stops processes or containers for a **project**, **working copy**, agent, or **agent session**. Stop All also counts as a group stop.
_Avoid_: project termination

**Shared dependency**:
A process or container that multiple **projects** use.
_Avoid_: shared project

**Docker Compose group**:
A set of services that the developer manages together through Docker Compose. A **project** can also include **components** that run outside the group.
_Avoid_: panel project

**Overview**:
The home screen that summarizes resource usage, active **projects**, and development processes. It can include processes and containers with no associated **project**.
_Avoid_: full list

**All Processes**:
The list of every process the panel can see on the computer, including those omitted from the **Overview**.
_Avoid_: Overview

**Launch source**:
The application or environment from which a developer or agent started a process. Examples include Codex, a terminal, and the panel itself.
_Avoid_: process owner

**Agent session**:
A single work session in which an agent can start multiple processes. An agent can have several sessions in the same **working copy**.
_Avoid_: agent process

**History**:
A record of process starts and exits that the panel observed on the computer.
_Avoid_: process logs
