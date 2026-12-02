package datadog

// openapi.json bundles Datadog's v1 and v2 documents (see UPSTREAM.md), the
// same document Krucible's Datadog preset pins. prepare drops the v1 downtime
// and logs-queries paths and the v2 events path, whose operation ids repeat
// the other version's, and keeps only the implemented operations; the bundle
// stays unmodified.
//
//go:generate go run ../../internal/openapi/prepare -strip-examples -drop-path /api/v1/downtime -drop-path /api/v2/events -drop-path /api/v1/logs-queries -keep-operation-ids ListMonitors -keep-operation-ids GetMonitor -keep-operation-ids ListEvents -keep-operation-ids ListLogs -keep-operation-ids ListLogsGet -keep-operation-ids ListIncidents -keep-operation-ids CreateIncident -keep-operation-ids GetIncident -keep-operation-ids UpdateIncident -keep-operation-ids CreateDowntime -in openapi.json -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
