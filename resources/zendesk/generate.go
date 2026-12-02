package zendesk

// Official vendor specs often contain allOf/readOnly combinations that
// oapi-codegen cannot merge. prepare strips only those codegen-incompatible
// keywords; the stored openapi.json stays the unmodified vendor document.
//
//go:generate go run ../../internal/openapi/prepare -in openapi.json -drop-union-query-params -keep-operation-ids ShowCurrentUser -keep-operation-ids ListTickets -keep-operation-ids CreateTicket -keep-operation-ids ShowTicket -keep-operation-ids UpdateTicket -keep-operation-ids CountTickets -keep-operation-ids ListTicketComments -keep-operation-ids ListSearchResults -keep-operation-ids CountSearchResults -keep-operation-ids ListUsers -keep-operation-ids ShowUser -keep-operation-ids SearchUsers -keep-operation-ids ListUserRequestedTickets -keep-operation-ids ListOrganizations -keep-operation-ids ShowOrganization -keep-operation-ids ListMacros -keep-operation-ids ListActiveMacros -keep-operation-ids ShowMacro -keep-operation-ids ListTicketFields -keep-operation-ids ListResourceTags -keep-operation-ids PutTagsTicket -keep-operation-ids SetTagsTicket -keep-operation-ids ListGroups -keep-operation-ids ListArticlesNoLocale -keep-operation-ids ShowArticleNoLocale -keep-operation-ids ArticleSearch -keep-operation-ids ListSectionsNoLocale -keep-operation-ids ListCategoriesNoLocale -keep-operation-ids ListArticlesBySectionNoLocale -keep-operation-ids ListArticlesByCategoryNoLocale -out generated/openapi.prepared.json
//go:generate go tool oapi-codegen -config oapi-codegen.yaml generated/openapi.prepared.json
