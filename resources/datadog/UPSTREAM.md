# Datadog contract provenance

`openapi.json` bundles Datadog's official API v1 and v2 documents from
[`DataDog/datadog-api-client-python`](https://github.com/DataDog/datadog-api-client-python)
`.generator/schemas/v1/openapi.yaml` and `.generator/schemas/v2/openapi.yaml`
at commit `951ab364616825690a884502e229637641d42f94`. The two documents share
component names with different shapes, so they are joined with the bundle
algorithm (`internal/openapi/bundle`, Krucible's `scripts/openapi_bundle.py`),
which prefixes a colliding name with its module. The result is the same
document Krucible's Datadog preset pins (1,324 paths).

- SHA-256 of the bundle: `00782bf114e2439f889ad820ebd1e3439e2985d6f39433be51f70b0770295b6e`

prepare drops `/api/v1/downtime`, `/api/v1/logs-queries` and `/api/v2/events`
(their operation ids repeat the other version's) and keeps the 10 implemented
operations: v1 `ListMonitors`, `GetMonitor`, `ListEvents`; v2 `ListLogs`,
`ListLogsGet`, `ListIncidents`, `GetIncident`, `CreateIncident`,
`UpdateIncident`, `CreateDowntime`.

Behavior that follows Datadog:

- Every call needs `DD-API-KEY` and `DD-APPLICATION-KEY` (403 otherwise). The
  sandbox has one secret, so both keys are the environment token; the
  transparent proxy's injected bearer token is accepted too.
- Errors are `{"errors": ["..."]}`.
- Monitors filter by `name`, `monitor_tags` (all must match) and `tags`
  (scopes in the query); `with_downtimes=true` adds `matching_downtimes`.
- Events need `start` and `end` (unix seconds) and filter by `sources`,
  `tags` and `priority`, newest first.
- Log search takes Datadog query syntax: free text, `service:`, `status:`,
  `host:`, `source:`, `@attribute.path:` facets, tags, `*` wildcards, quoted
  phrases, `-` negation, and `OR`. Times are `now-15m` style, RFC 3339 or
  epoch milliseconds (default the last 15 minutes); results are newest first
  unless `sort` is `timestamp`, paged by an opaque cursor.
- Incidents are JSON:API: `data.type` must be `incidents`; creating needs
  `title` and `customer_impacted`; severity (`SEV-1`..`SEV-5`, `UNKNOWN`) and
  state (`active`, `stable`, `resolved`) live in `attributes.fields`;
  resolving stamps `resolved`.
- A downtime needs `scope` and a `monitor_identifier`; a monitor id must
  exist and `end` must follow `start`.

A scenario may set `liveAnchor`, the instant it describes. A running sandbox
then shows every time shifted so the anchor is when the sandbox started, and
reads query times back into scenario time, so relative searches ("the last 30
minutes") find the scenario on any day. Stored times never move.
