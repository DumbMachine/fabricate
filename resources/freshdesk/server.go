package freshdesk

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/freshdesk/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("freshdesk: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil || token == "" {
		return nil, fmt.Errorf("freshdesk: synthetic token: %v", err)
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("freshdesk: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock}
	strict := generated.NewStrictHandlerWithOptions(impl, nil, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusBadRequest, validation("", err.Error(), "invalid_value"))
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "internal_error", "message": err.Error()})
		},
	})
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody: true,
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if !authorized(input.RequestValidationInput.Request.Header.Get("Authorization"), token) {
					return input.NewError(fmt.Errorf("invalid credentials"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "invalid_credentials", "message": "You have to be logged in to perform this action."})
				return
			}
			writeJSON(w, http.StatusBadRequest, validation("", err.Error(), "invalid_value"))
		},
	})
	impl.handler = withRequest(validator(generated.Handler(strict)))
	return impl, nil
}

// authorized accepts Freshdesk's API key basic credentials (the key as the
// username, any password, conventionally X) or the Bearer the proxy injects.
func authorized(header, token string) bool {
	if header == "Bearer "+token {
		return true
	}
	encoded, ok := strings.CutPrefix(header, "Basic ")
	if !ok {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	user, _, _ := strings.Cut(string(decoded), ":")
	return user == token
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

type requestKey struct{}

type requestInfo struct {
	query url.Values
	body  []byte
}

func withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := requestInfo{query: r.URL.Query()}
		if r.Body != nil && r.Method != http.MethodGet {
			raw, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, validation("", err.Error(), "invalid_json"))
				return
			}
			info.body = raw
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
			r.ContentLength = int64(len(raw))
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, info)))
	})
}

func query(ctx context.Context) url.Values {
	info, _ := ctx.Value(requestKey{}).(requestInfo)
	if info.query == nil {
		return url.Values{}
	}
	return info.query
}

func body(ctx context.Context) map[string]any {
	info, _ := ctx.Value(requestKey{}).(requestInfo)
	out := map[string]any{}
	if len(info.body) > 0 {
		dec := json.NewDecoder(bytes.NewReader(info.body))
		dec.UseNumber()
		_ = dec.Decode(&out)
	}
	return out
}

func (s *server) st() store   { return store{s.db} }
func (s *server) now() string { return s.clock.Now().UTC().Format("2006-01-02T15:04:05Z") }

// ---------------------------------------------------------------- agents, groups, fields

func (s *server) GetCurrentAgent(ctx context.Context, _ generated.GetCurrentAgentRequestObject) (generated.GetCurrentAgentResponseObject, error) {
	id, err := s.st().meta(ctx, "current_agent_id")
	if err != nil {
		return nil, err
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	a, _, err := one[agent](ctx, s.st(), kindAgent, n)
	if err != nil {
		return nil, err
	}
	return ok(map[string]any{"id": a.ID, "available": true, "occasional": false, "signature": nil, "ticket_scope": 1,
		"group_ids": nonNilIDs(a.GroupIDs), "role_ids": []any{}, "type": "support_agent", "created_at": s.now(), "updated_at": s.now(),
		"contact": map[string]any{"active": true, "email": a.Email, "name": a.Name, "job_title": nil, "language": "en", "phone": nil, "time_zone": "Eastern Time (US & Canada)"}}), nil
}

func (s *server) ListGroups(ctx context.Context, _ generated.ListGroupsRequestObject) (generated.ListGroupsResponseObject, error) {
	groups, err := all[group](ctx, s.st(), kindGroup, "id")
	if err != nil {
		return nil, err
	}
	agents, err := all[agent](ctx, s.st(), kindAgent, "id")
	if err != nil {
		return nil, err
	}
	var items []any
	for _, g := range groups {
		members := []any{}
		for _, a := range agents {
			for _, id := range a.GroupIDs {
				if id == g.ID {
					members = append(members, a.ID)
				}
			}
		}
		items = append(items, map[string]any{"id": g.ID, "name": g.Name, "description": emptyNil(g.Description), "agent_ids": members,
			"auto_ticket_assign": 0, "unassigned_for": nil, "escalate_to": nil, "created_at": "2024-01-01T00:00:00Z", "updated_at": "2024-01-01T00:00:00Z"})
	}
	return s.arrayPage(ctx, items), nil
}

var statusChoices = map[string]any{"2": []any{"Open", "Being Processed"}, "3": []any{"Pending", "Awaiting your Reply"},
	"4": []any{"Resolved", "This ticket has been Resolved"}, "5": []any{"Closed", "This ticket has been Closed"}}

func (s *server) ListTicketFields(ctx context.Context, _ generated.ListTicketFieldsRequestObject) (generated.ListTicketFieldsResponseObject, error) {
	fields, err := all[customField](ctx, s.st(), kindField, "id")
	if err != nil {
		return nil, err
	}
	items := []any{
		map[string]any{"id": 1, "name": "requester", "label": "Search a requester", "type": "default_requester", "position": 1, "default": true},
		map[string]any{"id": 2, "name": "subject", "label": "Subject", "type": "default_subject", "position": 2, "default": true},
		map[string]any{"id": 3, "name": "status", "label": "Status", "type": "default_status", "position": 3, "default": true, "choices": statusChoices},
		map[string]any{"id": 4, "name": "priority", "label": "Priority", "type": "default_priority", "position": 4, "default": true,
			"choices": map[string]any{"Low": 1, "Medium": 2, "High": 3, "Urgent": 4}},
		map[string]any{"id": 5, "name": "group", "label": "Group", "type": "default_group", "position": 5, "default": true},
	}
	for i, f := range fields {
		item := map[string]any{"id": 100 + i, "name": f.Name, "label": f.Label, "type": f.Type, "position": 6 + i, "default": false}
		if len(f.Choices) > 0 {
			item["choices"] = f.Choices
		}
		items = append(items, item)
	}
	if want := query(ctx).Get("type"); want != "" {
		var kept []any
		for _, item := range items {
			if item.(map[string]any)["type"] == want {
				kept = append(kept, item)
			}
		}
		items = kept
	}
	return ok(orEmpty(items)), nil
}

// ---------------------------------------------------------------- tickets

func (s *server) ListTickets(ctx context.Context, _ generated.ListTicketsRequestObject) (generated.ListTicketsResponseObject, error) {
	q := query(ctx)
	tickets, err := all[ticket](ctx, s.st(), kindTicket, "id")
	if err != nil {
		return nil, err
	}
	contacts, err := s.contactsByID(ctx)
	if err != nil {
		return nil, err
	}
	current, _ := s.st().meta(ctx, "current_agent_id")
	updatedSince, createdSince := q.Get("updated_since"), ""
	if updatedSince == "" && q.Get("filter") == "" && q.Get("requester_id") == "" && q.Get("email") == "" && q.Get("company_id") == "" {
		// Without filters Freshdesk lists tickets created in the past 30 days.
		createdSince = s.clock.Now().UTC().AddDate(0, 0, -30).Format("2006-01-02T15:04:05Z")
	}
	var kept []ticket
	for _, t := range tickets {
		switch q.Get("filter") {
		case "new_and_my_open":
			if t.Status != 2 || (t.ResponderID != 0 && strconv.FormatInt(t.ResponderID, 10) != current) {
				continue
			}
		case "spam", "deleted", "watching":
			continue
		}
		if v := q.Get("requester_id"); v != "" && strconv.FormatInt(t.RequesterID, 10) != v {
			continue
		}
		if v := q.Get("email"); v != "" && !strings.EqualFold(contacts[t.RequesterID].Email, v) {
			continue
		}
		if v := q.Get("company_id"); v != "" && strconv.FormatInt(t.CompanyID, 10) != v {
			continue
		}
		if updatedSince != "" && t.UpdatedAt < updatedSince || createdSince != "" && t.CreatedAt < createdSince {
			continue
		}
		kept = append(kept, t)
	}
	field, desc := orDefault(q.Get("order_by"), "created_at"), q.Get("order_type") != "asc"
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := ticketSortKey(kept[i], field), ticketSortKey(kept[j], field)
		if desc {
			return a > b
		}
		return a < b
	})
	includes := strings.Split(q.Get("include"), ",")
	items := make([]any, 0, len(kept))
	for _, t := range kept {
		items = append(items, ticketJSON(t, contains(includes, "description"), contains(includes, "requester"), contacts))
	}
	return s.arrayPage(ctx, items), nil
}

func ticketSortKey(t ticket, field string) string {
	switch field {
	case "updated_at":
		return t.UpdatedAt
	case "status":
		return strconv.Itoa(t.Status)
	}
	return t.CreatedAt
}

func (s *server) GetTicket(ctx context.Context, request generated.GetTicketRequestObject) (generated.GetTicketResponseObject, error) {
	t, found, err := one[ticket](ctx, s.st(), kindTicket, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	contacts, err := s.contactsByID(ctx)
	if err != nil {
		return nil, err
	}
	includes := strings.Split(query(ctx).Get("include"), ",")
	out := ticketJSON(t, true, contains(includes, "requester"), contacts)
	if contains(includes, "conversations") {
		convs, err := children[conversationItem](ctx, s.st(), kindConversation, t.ID)
		if err != nil {
			return nil, err
		}
		list := []any{}
		for _, c := range convs {
			list = append(list, conversationJSON(c))
		}
		out["conversations"] = list
	}
	if contains(includes, "company") && t.CompanyID != 0 {
		if c, found, err := one[company](ctx, s.st(), kindCompany, t.CompanyID); err == nil && found {
			out["company"] = map[string]any{"id": c.ID, "name": c.Name}
		}
	}
	return ok(out), nil
}

func (s *server) CreateTicket(ctx context.Context, _ generated.CreateTicketRequestObject) (generated.CreateTicketResponseObject, error) {
	fields := body(ctx)
	var errs []any
	for _, key := range []string{"status", "priority"} {
		if _, present := fields[key]; !present {
			errs = append(errs, fieldError(key, "It should be a/an Positive Integer", "missing_field"))
		}
	}
	if strings.TrimSpace(str(fields, "subject")) == "" {
		errs = append(errs, fieldError("subject", "It should be a/an String", "missing_field"))
	}
	if strings.TrimSpace(str(fields, "description")) == "" {
		errs = append(errs, fieldError("description", "It should be a/an String", "missing_field"))
	}
	requesterID := int64(num(fields, "requester_id"))
	email := strings.TrimSpace(str(fields, "email"))
	if requesterID == 0 && email == "" {
		errs = append(errs, fieldError("requester_id", "Please fill at least 1 of requester_id, phone, email, twitter_id, facebook_id, unique_external_id fields", "missing_field"))
	}
	if len(errs) > 0 {
		return raw{status: http.StatusBadRequest, body: map[string]any{"description": "Validation failed", "errors": errs}}, nil
	}
	now := s.now()
	var requester contact
	if requesterID != 0 {
		c, found, err := one[contact](ctx, s.st(), kindContact, requesterID)
		if err != nil {
			return nil, err
		}
		if !found {
			return raw{status: http.StatusBadRequest, body: validation("requester_id", "There is no contact matching the given requester_id", "invalid_value")}, nil
		}
		requester = c
	} else {
		existing, err := where[contact](ctx, s.st(), kindContact, "AND lower(json_extract(body, '$.email'))=?", "id", strings.ToLower(email))
		if err != nil {
			return nil, err
		}
		if len(existing) > 0 {
			requester = existing[0]
		} else {
			id, err := s.st().nextID(ctx, kindContact, 1000)
			if err != nil {
				return nil, err
			}
			name, _, _ := strings.Cut(email, "@")
			requester = contact{ID: id, Name: name, Email: email, CreatedAt: now, UpdatedAt: now}
			if err := s.st().save(ctx, kindContact, id, 0, requester); err != nil {
				return nil, err
			}
		}
	}
	id, err := s.st().nextID(ctx, kindTicket, 1)
	if err != nil {
		return nil, err
	}
	t := ticket{ID: id, Subject: str(fields, "subject"), Description: str(fields, "description"), Status: int(num(fields, "status")),
		Priority: int(num(fields, "priority")), Source: int(orNum(fields, "source", 2)), Type: str(fields, "type"),
		RequesterID: requester.ID, ResponderID: int64(num(fields, "responder_id")), GroupID: int64(num(fields, "group_id")),
		CompanyID: requester.CompanyID, Tags: strList(fields["tags"]), CreatedAt: now, UpdatedAt: now}
	if cf, okCF := fields["custom_fields"].(map[string]any); okCF && len(cf) > 0 {
		t.CustomFields = cf
	}
	if problem := s.validateTicket(ctx, t); problem != nil {
		return *problem, nil
	}
	if err := s.st().save(ctx, kindTicket, id, 0, t); err != nil {
		return nil, err
	}
	contacts, err := s.contactsByID(ctx)
	if err != nil {
		return nil, err
	}
	return raw{status: http.StatusCreated, body: ticketJSON(t, true, false, contacts)}, nil
}

func (s *server) validateTicket(ctx context.Context, t ticket) *raw {
	bad := func(field, message string) *raw {
		r := raw{status: http.StatusBadRequest, body: validation(field, message, "invalid_value")}
		return &r
	}
	if t.Status < 2 || t.Status > 5 {
		return bad("status", "It should be one of these values: '2,3,4,5'")
	}
	if t.Priority < 1 || t.Priority > 4 {
		return bad("priority", "It should be one of these values: '1,2,3,4'")
	}
	if t.ResponderID != 0 {
		if _, found, _ := one[agent](ctx, s.st(), kindAgent, t.ResponderID); !found {
			return bad("responder_id", "There is no agent matching the given responder_id")
		}
	}
	if t.GroupID != 0 {
		if _, found, _ := one[group](ctx, s.st(), kindGroup, t.GroupID); !found {
			return bad("group_id", "There is no group matching the given group_id")
		}
	}
	return nil
}

func (s *server) UpdateTicket(ctx context.Context, request generated.UpdateTicketRequestObject) (generated.UpdateTicketResponseObject, error) {
	t, found, err := one[ticket](ctx, s.st(), kindTicket, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	if v, present := fields["subject"]; present {
		t.Subject = fmt.Sprint(v)
	}
	for key, target := range map[string]*int{"status": &t.Status, "priority": &t.Priority} {
		if _, present := fields[key]; present {
			*target = int(num(fields, key))
		}
	}
	for key, target := range map[string]*int64{"responder_id": &t.ResponderID, "group_id": &t.GroupID} {
		if v, present := fields[key]; present {
			if v == nil {
				*target = 0
			} else {
				*target = int64(num(fields, key))
			}
		}
	}
	if _, present := fields["type"]; present {
		t.Type = str(fields, "type")
	}
	if _, present := fields["tags"]; present {
		t.Tags = strList(fields["tags"])
	}
	if cf, okCF := fields["custom_fields"].(map[string]any); okCF {
		if t.CustomFields == nil {
			t.CustomFields = map[string]any{}
		}
		for k, v := range cf {
			t.CustomFields[k] = v
		}
	}
	if problem := s.validateTicket(ctx, t); problem != nil {
		return *problem, nil
	}
	t.UpdatedAt = s.now()
	if err := s.st().save(ctx, kindTicket, t.ID, 0, t); err != nil {
		return nil, err
	}
	contacts, err := s.contactsByID(ctx)
	if err != nil {
		return nil, err
	}
	return ok(ticketJSON(t, true, false, contacts)), nil
}

func (s *server) ListConversations(ctx context.Context, request generated.ListConversationsRequestObject) (generated.ListConversationsResponseObject, error) {
	if _, found, err := one[ticket](ctx, s.st(), kindTicket, request.Id); err != nil || !found {
		return notFound(), err
	}
	convs, err := children[conversationItem](ctx, s.st(), kindConversation, request.Id)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, c := range convs {
		items = append(items, conversationJSON(c))
	}
	return s.arrayPage(ctx, items), nil
}

func (s *server) ReplyTicket(ctx context.Context, request generated.ReplyTicketRequestObject) (generated.ReplyTicketResponseObject, error) {
	return s.addConversation(ctx, request.Id, false)
}

func (s *server) AddNote(ctx context.Context, request generated.AddNoteRequestObject) (generated.AddNoteResponseObject, error) {
	return s.addConversation(ctx, request.Id, true)
}

func (s *server) addConversation(ctx context.Context, ticketID int64, note bool) (raw, error) {
	t, found, err := one[ticket](ctx, s.st(), kindTicket, ticketID)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	text := strings.TrimSpace(str(fields, "body"))
	if text == "" {
		return raw{status: http.StatusBadRequest, body: validation("body", "It should be a/an String", "missing_field")}, nil
	}
	current, _ := s.st().meta(ctx, "current_agent_id")
	agentID, _ := strconv.ParseInt(current, 10, 64)
	id, err := s.st().nextID(ctx, kindConversation, 1000000)
	if err != nil {
		return raw{}, err
	}
	c := conversationItem{ID: id, TicketID: t.ID, Body: text, UserID: agentID, CreatedAt: s.now()}
	if note {
		private, present := fields["private"].(bool)
		c.Private = !present || private
	} else {
		domain, _ := s.st().meta(ctx, "domain")
		c.FromEmail = orDefault(str(fields, "from_email"), "support@"+domain+".freshdesk.com")
		if requester, found, _ := one[contact](ctx, s.st(), kindContact, t.RequesterID); found {
			c.ToEmails = []string{requester.Email}
		}
	}
	if err := s.st().save(ctx, kindConversation, id, t.ID, c); err != nil {
		return raw{}, err
	}
	t.UpdatedAt = c.CreatedAt
	if err := s.st().save(ctx, kindTicket, t.ID, 0, t); err != nil {
		return raw{}, err
	}
	return raw{status: http.StatusCreated, body: conversationJSON(c)}, nil
}

// ---------------------------------------------------------------- search

// SearchTickets filters with Freshdesk's query language: the query is
// wrapped in double quotes; terms are field:value, field:>value or
// field:<value; strings are single-quoted; terms join with AND, OR and
// parentheses. There is no free-text ticket search.
func (s *server) SearchTickets(ctx context.Context, _ generated.SearchTicketsRequestObject) (generated.SearchTicketsResponseObject, error) {
	expr, problem := parseQueryParam(query(ctx).Get("query"))
	if problem != nil {
		return *problem, nil
	}
	tickets, err := all[ticket](ctx, s.st(), kindTicket, "id")
	if err != nil {
		return nil, err
	}
	contacts, err := s.contactsByID(ctx)
	if err != nil {
		return nil, err
	}
	var hits []ticket
	for _, t := range tickets {
		matched, err := expr.eval(func(field string) []any { return ticketField(t, field) })
		if err != nil {
			return raw{status: http.StatusBadRequest, body: validation("query", err.Error(), "invalid_field")}, nil
		}
		if matched {
			hits = append(hits, t)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].CreatedAt > hits[j].CreatedAt })
	items := []any{}
	for _, t := range hits {
		items = append(items, ticketJSON(t, false, false, contacts))
	}
	return searchPage(items, query(ctx).Get("page"))
}

func ticketField(t ticket, field string) []any {
	switch field {
	case "status":
		return []any{t.Status}
	case "priority":
		return []any{t.Priority}
	case "type":
		return []any{nilIfEmpty(t.Type)}
	case "tag":
		out := []any{}
		for _, tag := range t.Tags {
			out = append(out, tag)
		}
		if len(out) == 0 {
			return []any{nil}
		}
		return out
	case "agent_id":
		return []any{nilIfZero(t.ResponderID)}
	case "group_id":
		return []any{nilIfZero(t.GroupID)}
	case "requester_id":
		return []any{t.RequesterID}
	case "company_id":
		return []any{nilIfZero(t.CompanyID)}
	case "created_at":
		return []any{t.CreatedAt[:10]}
	case "updated_at":
		return []any{t.UpdatedAt[:10]}
	}
	if v, ok := t.CustomFields[field]; ok {
		return []any{v}
	}
	if strings.HasPrefix(field, "cf_") {
		return []any{nil}
	}
	return nil
}

func (s *server) SearchContacts(ctx context.Context, _ generated.SearchContactsRequestObject) (generated.SearchContactsResponseObject, error) {
	expr, problem := parseQueryParam(query(ctx).Get("query"))
	if problem != nil {
		return *problem, nil
	}
	contacts, err := all[contact](ctx, s.st(), kindContact, "id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, c := range contacts {
		matched, err := expr.eval(func(field string) []any {
			switch field {
			case "email":
				return []any{strings.ToLower(c.Email)}
			case "phone":
				return []any{nilIfEmpty(c.Phone)}
			case "company_id":
				return []any{nilIfZero(c.CompanyID)}
			case "active":
				return []any{true}
			case "created_at":
				return []any{c.CreatedAt[:10]}
			case "updated_at":
				return []any{c.UpdatedAt[:10]}
			}
			if v, ok := c.CustomFields[field]; ok {
				return []any{v}
			}
			return nil
		})
		if err != nil {
			return raw{status: http.StatusBadRequest, body: validation("query", err.Error(), "invalid_field")}, nil
		}
		if matched {
			items = append(items, contactJSON(c))
		}
	}
	return searchPage(items, query(ctx).Get("page"))
}

func searchPage(items []any, pageText string) (raw, error) {
	page := atoi(pageText, 1)
	if page < 1 || page > 10 {
		return raw{status: http.StatusBadRequest, body: validation("page", "It should be a Positive Integer less than or equal to 10", "invalid_value")}, nil
	}
	start := min((page-1)*30, len(items))
	end := min(start+30, len(items))
	return ok(map[string]any{"results": items[start:end], "total": len(items)}), nil
}

// ---------------------------------------------------------------- query language

type expr struct {
	op          string // and, or, term
	left, right *expr
	field, cmp  string
	value       any
}

func parseQueryParam(text string) (*expr, *raw) {
	bad := func(message string) *raw {
		r := raw{status: http.StatusBadRequest, body: validation("query", message, "invalid_value")}
		return &r
	}
	text = strings.TrimSpace(text)
	if len(text) < 2 || !strings.HasPrefix(text, `"`) || !strings.HasSuffix(text, `"`) {
		return nil, bad("It should be enclosed within double quotes")
	}
	inner := text[1 : len(text)-1]
	if len(inner) > 512 {
		return nil, bad("It should not be more than 512 characters")
	}
	p := &parser{tokens: tokenize(inner)}
	e, err := p.parseOr()
	if err != nil || p.pos != len(p.tokens) {
		if err == nil {
			err = fmt.Errorf("unexpected %q", p.tokens[p.pos])
		}
		return nil, bad("Invalid query: " + err.Error())
	}
	return e, nil
}

func tokenize(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '\'':
			inQuote = !inQuote
			cur.WriteRune(r)
		case inQuote:
			cur.WriteRune(r)
		case r == '(' || r == ')':
			flush()
			out = append(out, string(r))
		case unicode.IsSpace(r):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

type parser struct {
	tokens []string
	pos    int
}

func (p *parser) parseOr() (*expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.tokens) && strings.EqualFold(p.tokens[p.pos], "OR") {
		p.pos++
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &expr{op: "or", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (*expr, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.tokens) && strings.EqualFold(p.tokens[p.pos], "AND") {
		p.pos++
		right, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		left = &expr{op: "and", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseTerm() (*expr, error) {
	if p.pos >= len(p.tokens) {
		return nil, fmt.Errorf("a term is missing")
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		e, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return nil, fmt.Errorf("a closing parenthesis is missing")
		}
		p.pos++
		return e, nil
	}
	field, rest, found := strings.Cut(tok, ":")
	if !found || field == "" || rest == "" {
		return nil, fmt.Errorf("%q is not field:value", tok)
	}
	cmp := "="
	if strings.HasPrefix(rest, ">") || strings.HasPrefix(rest, "<") {
		cmp, rest = rest[:1], rest[1:]
	}
	var value any
	switch {
	case strings.HasPrefix(rest, "'") && strings.HasSuffix(rest, "'") && len(rest) >= 2:
		value = rest[1 : len(rest)-1]
	case rest == "null":
		value = nil
	case rest == "true" || rest == "false":
		value = rest == "true"
	default:
		n, err := strconv.ParseFloat(rest, 64)
		if err != nil {
			return nil, fmt.Errorf("string values must be in single quotes: %s", tok)
		}
		value = n
	}
	return &expr{op: "term", field: strings.ToLower(field), cmp: cmp, value: value}, nil
}

func (e *expr) eval(field func(string) []any) (bool, error) {
	switch e.op {
	case "and", "or":
		l, err := e.left.eval(field)
		if err != nil {
			return false, err
		}
		r, err := e.right.eval(field)
		if err != nil {
			return false, err
		}
		if e.op == "and" {
			return l && r, nil
		}
		return l || r, nil
	}
	have := field(e.field)
	if have == nil {
		return false, fmt.Errorf("%s is not a searchable field", e.field)
	}
	for _, h := range have {
		if compare(h, e.cmp, e.value) {
			return true, nil
		}
	}
	return false, nil
}

func compare(have any, cmp string, want any) bool {
	if want == nil || have == nil {
		return cmp == "=" && want == nil && have == nil
	}
	hs, ws := strings.ToLower(fmt.Sprint(have)), strings.ToLower(fmt.Sprint(want))
	if hf, err := strconv.ParseFloat(hs, 64); err == nil {
		if wf, err := strconv.ParseFloat(ws, 64); err == nil {
			switch cmp {
			case ">":
				return hf >= wf
			case "<":
				return hf <= wf
			}
			return hf == wf
		}
	}
	switch cmp {
	case ">":
		return hs >= ws
	case "<":
		return hs <= ws
	}
	return hs == ws
}

// ---------------------------------------------------------------- contacts, companies

func (s *server) contactsByID(ctx context.Context) (map[int64]contact, error) {
	contacts, err := all[contact](ctx, s.st(), kindContact, "id")
	if err != nil {
		return nil, err
	}
	out := make(map[int64]contact, len(contacts))
	for _, c := range contacts {
		out[c.ID] = c
	}
	return out, nil
}

func (s *server) ListContacts(ctx context.Context, _ generated.ListContactsRequestObject) (generated.ListContactsResponseObject, error) {
	q := query(ctx)
	contacts, err := all[contact](ctx, s.st(), kindContact, "id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, c := range contacts {
		if v := q.Get("email"); v != "" && !strings.EqualFold(v, c.Email) {
			continue
		}
		if v := q.Get("phone"); v != "" && v != c.Phone {
			continue
		}
		if v := q.Get("company_id"); v != "" && v != strconv.FormatInt(c.CompanyID, 10) {
			continue
		}
		if v := q.Get("updated_since"); v != "" && c.UpdatedAt < v {
			continue
		}
		items = append(items, contactJSON(c))
	}
	return s.arrayPage(ctx, items), nil
}

func (s *server) GetContact(ctx context.Context, request generated.GetContactRequestObject) (generated.GetContactResponseObject, error) {
	c, found, err := one[contact](ctx, s.st(), kindContact, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	return ok(contactJSON(c)), nil
}

func (s *server) GetCompany(ctx context.Context, request generated.GetCompanyRequestObject) (generated.GetCompanyResponseObject, error) {
	c, found, err := one[company](ctx, s.st(), kindCompany, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	return ok(map[string]any{"id": c.ID, "name": c.Name, "description": emptyNil(c.Description), "domains": nonNilStrings(c.Domains),
		"note": nil, "custom_fields": nonNilMap(c.CustomFields), "health_score": nil, "account_tier": nil, "renewal_date": nil,
		"industry": nil, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt}), nil
}

// ---------------------------------------------------------------- solutions and canned responses

func (s *server) ListSolutionCategories(ctx context.Context, _ generated.ListSolutionCategoriesRequestObject) (generated.ListSolutionCategoriesResponseObject, error) {
	cats, err := all[category](ctx, s.st(), kindCategory, "seq")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, c := range cats {
		items = append(items, map[string]any{"id": c.ID, "name": c.Name, "description": emptyNil(c.Description),
			"visible_in_portals": []any{}, "created_at": "2025-01-01T00:00:00Z", "updated_at": "2025-01-01T00:00:00Z"})
	}
	return ok(items), nil
}

func (s *server) ListSolutionFolders(ctx context.Context, request generated.ListSolutionFoldersRequestObject) (generated.ListSolutionFoldersResponseObject, error) {
	if _, found, err := one[category](ctx, s.st(), kindCategory, request.Id); err != nil || !found {
		return notFound(), err
	}
	folders, err := children[folder](ctx, s.st(), kindFolder, request.Id)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, f := range folders {
		items = append(items, map[string]any{"id": f.ID, "name": f.Name, "description": emptyNil(f.Description),
			"visibility": orInt(f.Visibility, 1), "created_at": "2025-01-01T00:00:00Z", "updated_at": "2025-01-01T00:00:00Z"})
	}
	return ok(items), nil
}

func (s *server) ListSolutionArticles(ctx context.Context, request generated.ListSolutionArticlesRequestObject) (generated.ListSolutionArticlesResponseObject, error) {
	f, found, err := one[folder](ctx, s.st(), kindFolder, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	articles, err := children[solutionArticle](ctx, s.st(), kindArticle, request.Id)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, a := range articles {
		items = append(items, articleJSON(a, f.CategoryID))
	}
	return s.arrayPage(ctx, items), nil
}

func (s *server) GetSolutionArticle(ctx context.Context, request generated.GetSolutionArticleRequestObject) (generated.GetSolutionArticleResponseObject, error) {
	a, found, err := one[solutionArticle](ctx, s.st(), kindArticle, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	f, _, _ := one[folder](ctx, s.st(), kindFolder, a.FolderID)
	return ok(articleJSON(a, f.CategoryID)), nil
}

// SearchSolutions matches every word of term (whole words, plurals folded)
// in published articles' titles and bodies; agents also see agent-only
// folders. Results are articles, best match first.
func (s *server) SearchSolutions(ctx context.Context, _ generated.SearchSolutionsRequestObject) (generated.SearchSolutionsResponseObject, error) {
	term := strings.TrimSpace(query(ctx).Get("term"))
	if term == "" {
		return raw{status: http.StatusBadRequest, body: validation("term", "It should be a/an String", "missing_field")}, nil
	}
	articles, err := all[solutionArticle](ctx, s.st(), kindArticle, "id")
	if err != nil {
		return nil, err
	}
	folders, err := all[folder](ctx, s.st(), kindFolder, "id")
	if err != nil {
		return nil, err
	}
	categoryOf := map[int64]int64{}
	for _, f := range folders {
		categoryOf[f.ID] = f.CategoryID
	}
	type hit struct {
		a     solutionArticle
		score int
	}
	var hits []hit
	for _, a := range articles {
		if a.Status != 2 {
			continue
		}
		if score := wordScore(term, a.Title+" "+a.Title+" "+stripHTML(a.Description)+" "+strings.Join(a.Tags, " ")); score > 0 {
			hits = append(hits, hit{a, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	items := []any{}
	for _, h := range hits {
		items = append(items, articleJSON(h.a, categoryOf[h.a.FolderID]))
	}
	return ok(items), nil
}

func (s *server) ListCannedResponseFolders(ctx context.Context, _ generated.ListCannedResponseFoldersRequestObject) (generated.ListCannedResponseFoldersResponseObject, error) {
	folders, err := all[cannedFolder](ctx, s.st(), kindCannedFolder, "seq")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, f := range folders {
		responses, err := children[cannedResponse](ctx, s.st(), kindCanned, f.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": f.ID, "name": f.Name, "personal": false, "responses_count": len(responses),
			"created_at": "2025-01-01T00:00:00Z", "updated_at": "2025-01-01T00:00:00Z"})
	}
	return ok(items), nil
}

func (s *server) ListCannedResponses(ctx context.Context, request generated.ListCannedResponsesRequestObject) (generated.ListCannedResponsesResponseObject, error) {
	if _, found, err := one[cannedFolder](ctx, s.st(), kindCannedFolder, request.Id); err != nil || !found {
		return notFound(), err
	}
	responses, err := children[cannedResponse](ctx, s.st(), kindCanned, request.Id)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, r := range responses {
		items = append(items, map[string]any{"id": r.ID, "title": r.Title, "folder_id": r.FolderID, "content": stripHTML(r.ContentHTML),
			"content_html": r.ContentHTML, "attachments": []any{}, "created_at": r.CreatedAt, "updated_at": r.UpdatedAt})
	}
	return ok(items), nil
}

// ---------------------------------------------------------------- wire shapes

func ticketJSON(t ticket, withDescription, withRequester bool, contacts map[int64]contact) map[string]any {
	out := map[string]any{
		"id": t.ID, "subject": t.Subject, "status": t.Status, "priority": t.Priority, "source": t.Source, "type": nilIfEmpty(t.Type),
		"requester_id": t.RequesterID, "responder_id": nilIfZero(t.ResponderID), "group_id": nilIfZero(t.GroupID),
		"company_id": nilIfZero(t.CompanyID), "product_id": nil, "email_config_id": nil, "fr_escalated": false, "is_escalated": false,
		"spam": false, "tags": nonNilStrings(t.Tags), "cc_emails": []any{}, "fwd_emails": []any{}, "reply_cc_emails": []any{},
		"to_emails": nil, "custom_fields": nonNilMap(t.CustomFields), "due_by": nil, "fr_due_by": nil,
		"created_at": t.CreatedAt, "updated_at": t.UpdatedAt, "attachments": []any{},
	}
	if withDescription {
		out["description"] = t.Description
		out["description_text"] = stripHTML(t.Description)
	}
	if withRequester {
		c := contacts[t.RequesterID]
		out["requester"] = map[string]any{"id": c.ID, "name": c.Name, "email": c.Email, "mobile": nil, "phone": nilIfEmpty(c.Phone)}
	}
	return out
}

func conversationJSON(c conversationItem) map[string]any {
	source := 0
	if c.Private || c.FromEmail == "" && !c.Incoming {
		source = 2
	}
	return map[string]any{"id": c.ID, "body": c.Body, "body_text": stripHTML(c.Body), "incoming": c.Incoming, "private": c.Private,
		"user_id": c.UserID, "support_email": nilIfEmpty(c.FromEmail), "source": source, "category": 2, "ticket_id": c.TicketID,
		"to_emails": nonNilStrings(c.ToEmails), "from_email": nilIfEmpty(c.FromEmail), "cc_emails": []any{}, "bcc_emails": nil,
		"created_at": c.CreatedAt, "updated_at": c.CreatedAt, "attachments": []any{}, "last_edited_at": nil, "last_edited_user_id": nil}
}

func contactJSON(c contact) map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "email": c.Email, "phone": nilIfEmpty(c.Phone), "mobile": nil,
		"company_id": nilIfZero(c.CompanyID), "active": true, "address": nil, "description": nil, "job_title": nil, "language": "en",
		"time_zone": "Eastern Time (US & Canada)", "twitter_id": nil, "unique_external_id": nil, "tags": nonNilStrings(c.Tags),
		"custom_fields": nonNilMap(c.CustomFields), "other_emails": []any{}, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt}
}

func articleJSON(a solutionArticle, categoryID int64) map[string]any {
	return map[string]any{"id": a.ID, "type": 1, "category_id": categoryID, "folder_id": a.FolderID, "title": a.Title,
		"description": a.Description, "description_text": stripHTML(a.Description), "status": a.Status, "agent_id": a.AgentID,
		"tags": nonNilStrings(a.Tags), "seo_data": map[string]any{}, "hits": 0, "thumbs_up": 0, "thumbs_down": 0,
		"created_at": a.CreatedAt, "updated_at": a.UpdatedAt}
}

// ---------------------------------------------------------------- responses and helpers

type raw struct {
	status int
	body   any
}

func (r raw) write(w http.ResponseWriter) error {
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, r.body)
	return nil
}

func ok(body any) raw { return raw{status: http.StatusOK, body: body} }

func notFound() raw {
	return raw{status: http.StatusNotFound, body: map[string]any{"description": "Record not found", "errors": []any{}}}
}

func validation(field, message, code string) map[string]any {
	return map[string]any{"description": "Validation failed", "errors": []any{fieldError(field, message, code)}}
}

func fieldError(field, message, code string) map[string]any {
	return map[string]any{"field": field, "message": message, "code": code}
}

// arrayPage pages a list the Freshdesk way: a bare JSON array, page and
// per_page (default 30, max 100).
func (s *server) arrayPage(ctx context.Context, items []any) raw {
	q := query(ctx)
	perPage := min(max(atoi(q.Get("per_page"), 30), 1), 100)
	page := max(atoi(q.Get("page"), 1), 1)
	start := min((page-1)*perPage, len(items))
	end := min(start+perPage, len(items))
	return ok(orEmpty(items[start:end]))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func str(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}

func num(m map[string]any, key string) float64 {
	f, _ := strconv.ParseFloat(str(m, key), 64)
	return f
}

func orNum(m map[string]any, key string, fallback float64) float64 {
	if _, present := m[key]; !present {
		return fallback
	}
	return num(m, key)
}

func strList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func atoi(value string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
		return n
	}
	return fallback
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func orInt(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}

func emptyNil(value string) any { return nilIfEmpty(value) }

func nilIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nilIfZero(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nonNilIDs(v []int64) []int64 {
	if v == nil {
		return []int64{}
	}
	return v
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func orEmpty(items []any) []any {
	if items == nil {
		return []any{}
	}
	return items
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == v {
			return true
		}
	}
	return false
}

func wordScore(phrase, text string) int {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
	total := 0
	for _, want := range strings.Fields(strings.ToLower(phrase)) {
		want = strings.Trim(want, `".,;:!?'`)
		count := 0
		for _, w := range words {
			if w == want || stem(w) == stem(want) && len(stem(want)) > 2 {
				count++
			}
		}
		if count == 0 {
			return 0
		}
		total += count
	}
	return total
}

func stem(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "es") && len(w) > 4 && strings.ContainsAny(w[len(w)-3:len(w)-2], "sxz"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
		return w[:len(w)-1]
	}
	return w
}

func stripHTML(s string) string {
	var out strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
			out.WriteRune(' ')
		case !inTag:
			out.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&#39;", "'", "&quot;", `"`, "&nbsp;", " ").Replace(out.String())), " ")
}
