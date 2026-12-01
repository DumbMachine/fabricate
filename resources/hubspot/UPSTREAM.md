# HubSpot contract provenance

The four JSON files next to this resource are unmodified official HubSpot CRM
v3 OpenAPI documents from
[`HubSpot/HubSpot-public-api-spec-collection`](https://github.com/HubSpot/HubSpot-public-api-spec-collection)
`PublicApiSpecs/CRM/<Object>/Rollouts/424/v3/` on `main` at retrieval date
2026-08-26. HubSpot publishes one specification per CRM object, not a single
mega-file. Each file is stored in full.

| File | Object | SHA-256 |
| --- | --- | --- |
| `contacts.json` | Contacts | `40c68680daa2eba157cf4b1e0183f8c30db349f662efb138874d6505794d85a0` |
| `companies.json` | Companies | `2b5afcbb2def04de0ebd728c512b1c40db7f9a1afbac555b5e88bf196872663e` |
| `deals.json` | Deals | `33480fbc4010f376f9df7b21aabb78ba880b330faa6f6d03607c01c16c19bd7b` |
| `tickets.json` | Tickets | `5cf9ac37b1f285f41d6a6eabfdec521e0d1ed1e37537ae972f3f7165d3fa3c6d` |

The deals document uses HubSpot's object-type-id path `/crm/v3/objects/0-3`.
The running server also accepts the documented alias `/crm/v3/objects/deals`.
oapi-codegen compiles the implemented operation IDs from a merged, gitignored
prepare output. The stored JSON files stay unmodified.

## Owners and pipelines

`owners.json` and `pipelines.json` are unmodified HubSpot release specs from
HubSpot's public spec catalog (`https://api.hubspot.com/public/api/spec/v1/specs`),
retrieved 2026-12-01, the same releases Krucible's HubSpot preset pins. Notes,
tasks and associations are served by `ext.go`.

| File | API | Release | SHA-256 |
| --- | --- | --- | --- |
| `owners.json` | CRM Owners v3 | `release/22153/version/3` | `f4716c1bd64c31f9029970d726ad129df207127fb0120440efc049d9ca6fad87` |
| `pipelines.json` | CRM Pipelines v3 | `release/22177/version/3` | `902e423e76a0da5e257e6f3beb0b799f606006db375d31b74593de3ebc0136db` |

Owners filter by email; a pipeline carries its stages; pipelines accept an
object type by name or id (`deals`, `0-3`).
