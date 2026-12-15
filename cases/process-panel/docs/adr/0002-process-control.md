# Keep process discovery separate from group stop permissions

The panel looks beyond known projects so the developer can find forgotten servers.
It can associate a process with the wrong project or agent, so that association alone cannot authorize a group stop.
Only processes that the panel started or the developer explicitly placed under its control qualify for a group stop.

## Consequences

Even when the panel knows the exact agent session, stopping a discovered process requires individual confirmation until the developer makes it a managed process.
