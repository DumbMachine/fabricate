# Zendesk contract provenance

`openapi.json` bundles Zendesk's two official OpenAPI documents, Support
(https://developer.zendesk.com/zendesk/oas.yaml) and Help Center
(https://developer.zendesk.com/help_center/oas.yaml), retrieved 2026-12-01,
with `internal/openapi/bundle` (entries `Support.yaml HelpCenter.yaml`; Help
Center components whose names Support already uses differently are prefixed
`HelpCenter_`). Krucible's `zendesk` connection pins the same bundle, built by
its `scripts/openapi_bundle.py` with the same algorithm, so the sandbox and
the client agree on every operation.

oapi-codegen compiles the implemented operation IDs after a gitignored prepare
step that keeps only those operations, drops the dual offset/cursor `page`
parameter (oapi-codegen cannot bind a oneOf query parameter; the server reads
`page`, `page[size]`, `page[after]` and `page[before]` from the raw query),
and renames `role[]` so it does not collide with `role`.

Help Center paths with a locale (`/help_center/en-us/articles/{id}`) overlap
the no-locale ones in a way Go's ServeMux refuses, so the router serves the
no-locale operations and maps locale paths onto them (`withLocalePaths`).
