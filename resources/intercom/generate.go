package intercom

// openapi.yaml is the unmodified official Intercom OpenAPI document (see
// UPSTREAM.md). prepare keeps the implemented operations and makes response
// schemas free-form: handlers write Intercom's JSON directly.
//
//go:generate go run ../../internal/openapi/prepare -in openapi.yaml -strip-examples -opaque-responses -drop-union-query-params -keep-operation-ids identifyAdmin -keep-operation-ids listAdmins -keep-operation-ids listTeams -keep-operation-ids ListContacts -keep-operation-ids ShowContact -keep-operation-ids CreateContact -keep-operation-ids SearchContacts -keep-operation-ids listConversations -keep-operation-ids retrieveConversation -keep-operation-ids createConversation -keep-operation-ids updateConversation -keep-operation-ids replyConversation -keep-operation-ids manageConversation -keep-operation-ids searchConversations -keep-operation-ids attachTagToConversation -keep-operation-ids detachTagFromConversation -keep-operation-ids listTags -keep-operation-ids listArticles -keep-operation-ids retrieveArticle -keep-operation-ids searchArticles -keep-operation-ids listAllCollections -keep-operation-ids listInternalArticles -keep-operation-ids retrieveInternalArticle -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
