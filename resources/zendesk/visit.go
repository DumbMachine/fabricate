// Code generated from generated.StrictServerInterface; DO NOT EDIT.

package zendesk

import "net/http"

func (r raw) VisitListGroupsResponse(w http.ResponseWriter) error             { return r.write(w) }
func (r raw) VisitListArticlesNoLocaleResponse(w http.ResponseWriter) error   { return r.write(w) }
func (r raw) VisitArticleSearchResponse(w http.ResponseWriter) error          { return r.write(w) }
func (r raw) VisitShowArticleNoLocaleResponse(w http.ResponseWriter) error    { return r.write(w) }
func (r raw) VisitListCategoriesNoLocaleResponse(w http.ResponseWriter) error { return r.write(w) }
func (r raw) VisitListArticlesByCategoryNoLocaleResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r raw) VisitListSectionsNoLocaleResponse(w http.ResponseWriter) error { return r.write(w) }
func (r raw) VisitListArticlesBySectionNoLocaleResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r raw) VisitListMacrosResponse(w http.ResponseWriter) error               { return r.write(w) }
func (r raw) VisitListActiveMacrosResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r raw) VisitShowMacroResponse(w http.ResponseWriter) error                { return r.write(w) }
func (r raw) VisitListOrganizationsResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r raw) VisitShowOrganizationResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r raw) VisitListSearchResultsResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r raw) VisitCountSearchResultsResponse(w http.ResponseWriter) error       { return r.write(w) }
func (r raw) VisitListTicketFieldsResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r raw) VisitListTicketsResponse(w http.ResponseWriter) error              { return r.write(w) }
func (r raw) VisitCreateTicketResponse(w http.ResponseWriter) error             { return r.write(w) }
func (r raw) VisitCountTicketsResponse(w http.ResponseWriter) error             { return r.write(w) }
func (r raw) VisitShowTicketResponse(w http.ResponseWriter) error               { return r.write(w) }
func (r raw) VisitUpdateTicketResponse(w http.ResponseWriter) error             { return r.write(w) }
func (r raw) VisitListTicketCommentsResponse(w http.ResponseWriter) error       { return r.write(w) }
func (r raw) VisitListResourceTagsResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r raw) VisitSetTagsTicketResponse(w http.ResponseWriter) error            { return r.write(w) }
func (r raw) VisitPutTagsTicketResponse(w http.ResponseWriter) error            { return r.write(w) }
func (r raw) VisitListUsersResponse(w http.ResponseWriter) error                { return r.write(w) }
func (r raw) VisitShowCurrentUserResponse(w http.ResponseWriter) error          { return r.write(w) }
func (r raw) VisitSearchUsersResponse(w http.ResponseWriter) error              { return r.write(w) }
func (r raw) VisitShowUserResponse(w http.ResponseWriter) error                 { return r.write(w) }
func (r raw) VisitListUserRequestedTicketsResponse(w http.ResponseWriter) error { return r.write(w) }
