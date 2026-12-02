# Intercom contract provenance

`openapi.yaml` is the unmodified official Intercom OpenAPI 3 document from
[`intercom/Intercom-OpenAPI`](https://github.com/intercom/Intercom-OpenAPI)
`descriptions/2.18/api.intercom.io.yaml` at commit `a01375844b6965fb83b6fa4347d4109df9d08806` (retrieved
2026-12-01). Krucible's `intercom` connection pins the same document.

oapi-codegen compiles the implemented operations after a gitignored prepare
step that keeps those operations and makes response schemas free-form (the
handlers write Intercom's JSON directly).

- SHA-256: `0ee72922c1df0803fb1114ac4328a04eda2dd4da63727d8ce6850cc7252a827a`
