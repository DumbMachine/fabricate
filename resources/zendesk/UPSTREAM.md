# Zendesk contract provenance

`openapi.json` is the official Zendesk Support OpenAPI document published at
https://developer.zendesk.com/zendesk/oas.yaml, byte-for-byte the copy that
Krucible pins for its `zendesk` connection (`core/httpresource/specs/zendesk.json.gz`),
so the sandbox and the client agree on every operation.

- Declared version: `2.0.0`
- SHA-256: `99ad43b97f8b8c78059a5f5594583597950a312c49a6c81d2c38d55c706c5154`

oapi-codegen compiles the implemented operation IDs after a gitignored prepare
step that keeps only those operations, drops the dual offset/cursor `page`
parameter (oapi-codegen cannot bind a oneOf query parameter; the server reads
`page`, `page[size]`, `page[after]` and `page[before]` from the raw query),
and renames `role[]` so it does not collide with `role`.

Help Center (articles, sections) is a separate Zendesk API and is not part of
this document.
