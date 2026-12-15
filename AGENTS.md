## Repository purpose

This repository holds reusable agent resources and project-specific cases.

Keep resources useful across projects in the shared repository. Keep case-specific work under `cases/<case-name>/`.

- Skills: use `.agents/skills/` for reusable agent workflows.
- Agent configuration: read `docs/agents/` for issue tracking, triage, and domain documentation.
- For work in `cases/process-panel/`, follow the [Process Panel instructions](cases/process-panel/AGENTS.md).

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the default triage labels. See `docs/agents/triage-labels.md`.

### Domain docs

Use the case glossaries listed in `GLOSSARY-MAP.md`. See `docs/agents/domain.md`.

### Implementation

For `implement` or `implement-spec`, follow [the implementation workflow](docs/agents/implementation.md).

## Pull request merging

The owner merges pull requests unless they explicitly delegate a specific merge to the agent.
Approval means the owner explicitly authorizes the agent to merge that pull request after reviewing its current changes.
A review approval or permission to create a pull request alone does not authorize the agent to merge it.
