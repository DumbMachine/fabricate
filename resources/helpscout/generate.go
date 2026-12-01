package helpscout

// openapi.json is a curated contract written from the Help Scout Inbox API
// 2.0 reference (see UPSTREAM.md); Help Scout publishes no OpenAPI document.
//
//go:generate go run ../../internal/openapi/prepare -in openapi.json -opaque-responses -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
