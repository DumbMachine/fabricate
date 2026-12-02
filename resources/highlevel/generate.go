package highlevel

// openapi.json bundles HighLevel's contacts, conversations, opportunities and
// calendars apps with their shared common-schemas.json (see UPSTREAM.md).
// prepare keeps only the implemented operations; the bundle stays unmodified.
//
//go:generate go run ../../internal/openapi/prepare -strip-examples -keep-operation-ids search-contacts-advanced -keep-operation-ids get-contact -keep-operation-ids create-contact -keep-operation-ids update-contact -keep-operation-ids search-conversation -keep-operation-ids get-conversation -keep-operation-ids get-messages -keep-operation-ids send-a-new-message -keep-operation-ids search-opportunity -keep-operation-ids get-opportunity -keep-operation-ids update-opportunity -keep-operation-ids get-pipelines -keep-operation-ids get-calendar-events -keep-operation-ids get-appointment -keep-operation-ids edit-appointment -in openapi.json -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
