# Keep application operations independent of the web interface

A future CLI should use the same operations and process control rules as the browser.
Keep those rules in the Go application, with HTTP handlers translating requests and results.
This lets a future client reuse the service without duplicating decisions about which processes it may stop.

## Consequences

For example, the service determines which processes qualify for a group stop even if a client supplies its own selection.
The first release has no CLI or remote endpoint. Network access would require a separate decision about authentication, authorization, and transport security.
