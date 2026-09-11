# Monid contract provenance

Monid does not publish a first-party OpenAPI document for the surface
Fabricate implements. `openapi.yaml` is curated from:

- Authenticated API docs at `https://monid.ai/docs/api/` (overview, whoami,
  workspaces, discover, inspect, run, runs list/get/stop, wallet balance and
  activities), retrieved 2026-09-11.
- The live public catalog at `https://api.monid.ai/public/v1/categories` and
  `https://api.monid.ai/public/v1/endpoints`, which the documented registry
  browse uses.

The stored document keeps only operations with stateful Fabricate behavior.
Spend controls, API-key CRUD, wallet top-up, and provisioned provider
resources are omitted until they have scenario-backed implementations.
Schemas follow the documented JSON shapes (`{ code, message }` errors,
`{ value, currency }` money, cursor pagination, and inspect `input` as a
JSON Schema per parameter location).
