package sendgrid

// The mail document is the original contract; suppressions, templates and
// Marketing Campaigns contacts and lists are separate official documents
// merged by prepare. Stored YAML stays unmodified.
//
//go:generate go run ../../internal/openapi/prepare -strip-examples -openapi-version 3.0.3 -keep-operation-ids SendMail -keep-operation-ids CreateMailBatch -keep-operation-ids GetMailBatch -keep-operation-ids ListSuppressionBounces -keep-operation-ids GetSuppressionBounces -keep-operation-ids DeleteSuppressionBounce -keep-operation-ids ListSuppressionBlock -keep-operation-ids GetSuppressionBlock -keep-operation-ids ListSpamReport -keep-operation-ids GetSpamReport -keep-operation-ids GetGlobalSuppression -keep-operation-ids ListTemplate -keep-operation-ids GetTemplate -keep-operation-ids UpdateContact -keep-operation-ids ListContactByEmail -keep-operation-ids GetContact -keep-operation-ids ListMarketingList -keep-operation-ids GetMarketingList -in openapi.yaml -in tsg_suppressions_v3.yaml -in tsg_templates_v3.yaml -in tsg_mc_contacts_v3.yaml -in tsg_mc_lists_v3.yaml -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
