package zendesk

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/zendesk/generated"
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
		return nil, fmt.Errorf("zendesk: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("zendesk: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("zendesk: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("zendesk: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock}
	strict := generated.NewStrictHandlerWithOptions(impl, nil, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "InvalidValue", "description": err.Error()})
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "InternalError", "description": err.Error()})
		},
	})
	generatedHandler := generated.Handler(strict)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody: true,
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if !authorized(input.RequestValidationInput.Request.Header.Get("Authorization"), token) {
					return input.NewError(errors.New("Couldn't authenticate you"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == 0 {
				status = http.StatusBadRequest
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Couldn't authenticate you"})
				return
			}
			writeJSON(w, status, map[string]any{"error": "InvalidValue", "description": err.Error()})
		},
	})
	impl.handler = withLocalePaths(withRequest(validator(generatedHandler)))
	return impl, nil
}

// authorized accepts the sandbox token as a bearer token (what the Fabricate
// proxy injects) or as the password of Zendesk's `{email}/token:{token}`
// basic credentials.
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
	_, password, ok := strings.Cut(string(decoded), ":")
	return ok && password == token
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// ---------------------------------------------------------------- request

type requestKey struct{}

type requestInfo struct {
	query url.Values
	base  string
	body  []byte
}

func withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := requestInfo{query: r.URL.Query(), base: baseURL(r)}
		if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
			raw, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "InvalidValue", "description": err.Error()})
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

func baseURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil {
		host := r.Host
		if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") || strings.HasPrefix(host, "[::1]") {
			scheme = "http"
		}
	}
	return scheme + "://" + r.Host
}

func info(ctx context.Context) requestInfo {
	value, _ := ctx.Value(requestKey{}).(requestInfo)
	if value.query == nil {
		value.query = url.Values{}
	}
	return value
}

func bodyObject(ctx context.Context, key string) map[string]any {
	raw := info(ctx).body
	if len(raw) == 0 {
		return map[string]any{}
	}
	var envelope map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&envelope); err != nil {
		return map[string]any{}
	}
	if key == "" {
		return envelope
	}
	inner, _ := envelope[key].(map[string]any)
	if inner == nil {
		return map[string]any{}
	}
	return inner
}

// ---------------------------------------------------------------- users, orgs, groups

func (s *server) currentUserID(ctx context.Context) (int64, error) {
	var value string
	if err := s.db.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key='current_user_id'").Scan(&value); err != nil {
		return 0, err
	}
	return strconv.ParseInt(value, 10, 64)
}

func (s *server) ShowCurrentUser(ctx context.Context, _ generated.ShowCurrentUserRequestObject) (generated.ShowCurrentUserResponseObject, error) {
	id, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	users, err := loadUsers(ctx, s.db, "WHERE id=?", id)
	if err != nil || len(users) == 0 {
		return nil, fmt.Errorf("zendesk: current user %d: %v", id, err)
	}
	return ok(map[string]any{"user": userJSON(info(ctx).base, users[0])}), nil
}

func (s *server) ListUsers(ctx context.Context, _ generated.ListUsersRequestObject) (generated.ListUsersResponseObject, error) {
	q := info(ctx).query
	where, args := []string{}, []any{}
	roles := append(q["role[]"], q["role"]...)
	if len(roles) > 0 {
		where = append(where, "role IN ("+placeholders(len(roles))+")")
		for _, role := range roles {
			args = append(args, role)
		}
	}
	if external := q.Get("external_id"); external != "" {
		where = append(where, "external_id=?")
		args = append(args, external)
	}
	users, err := loadUsers(ctx, s.db, whereClause(where)+" ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	return ok(s.page(ctx, "users", "/api/v2/users", users, func(u fixtureUser) any { return userJSON(info(ctx).base, u) })), nil
}

func (s *server) ShowUser(ctx context.Context, request generated.ShowUserRequestObject) (generated.ShowUserResponseObject, error) {
	users, err := loadUsers(ctx, s.db, "WHERE id=?", int64(request.UserId))
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return notFound(), nil
	}
	return ok(map[string]any{"user": userJSON(info(ctx).base, users[0])}), nil
}

func (s *server) SearchUsers(ctx context.Context, _ generated.SearchUsersRequestObject) (generated.SearchUsersResponseObject, error) {
	q := info(ctx).query
	var users []fixtureUser
	var err error
	switch {
	case q.Get("external_id") != "":
		users, err = loadUsers(ctx, s.db, "WHERE external_id=? ORDER BY id", q.Get("external_id"))
	case strings.TrimSpace(q.Get("query")) != "":
		var idx *searchIndex
		idx, err = s.index(ctx)
		if err == nil {
			var parsed parsedQuery
			parsed, err = parseQuery("type:user " + q.Get("query"))
			if err != nil {
				return unprocessable("query", err.Error()), nil
			}
			for _, hit := range idx.run(parsed, s.clock.Now()) {
				users = append(users, *hit.user)
			}
		}
	default:
		return badRequest("query or external_id is required"), nil
	}
	if err != nil {
		return nil, err
	}
	return ok(s.page(ctx, "users", "/api/v2/users/search", users, func(u fixtureUser) any { return userJSON(info(ctx).base, u) })), nil
}

func (s *server) ListOrganizations(ctx context.Context, _ generated.ListOrganizationsRequestObject) (generated.ListOrganizationsResponseObject, error) {
	orgs, err := loadOrganizations(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	return ok(s.page(ctx, "organizations", "/api/v2/organizations", orgs, func(o fixtureOrganization) any { return orgJSON(info(ctx).base, o) })), nil
}

func (s *server) ShowOrganization(ctx context.Context, request generated.ShowOrganizationRequestObject) (generated.ShowOrganizationResponseObject, error) {
	orgs, err := loadOrganizations(ctx, s.db, "WHERE id=?", int64(request.OrganizationId))
	if err != nil {
		return nil, err
	}
	if len(orgs) == 0 {
		return notFound(), nil
	}
	return ok(map[string]any{"organization": orgJSON(info(ctx).base, orgs[0])}), nil
}

func (s *server) ListGroups(ctx context.Context, _ generated.ListGroupsRequestObject) (generated.ListGroupsResponseObject, error) {
	groups, err := loadGroups(ctx, s.db, "ORDER BY id")
	if err != nil {
		return nil, err
	}
	return ok(s.page(ctx, "groups", "/api/v2/groups", groups, func(g fixtureGroup) any { return groupJSON(info(ctx).base, g) })), nil
}

// ---------------------------------------------------------------- macros, fields

func (s *server) ListMacros(ctx context.Context, _ generated.ListMacrosRequestObject) (generated.ListMacrosResponseObject, error) {
	where := ""
	switch info(ctx).query.Get("active") {
	case "true":
		where = "WHERE active=1"
	case "false":
		where = "WHERE active=0"
	}
	return s.macros(ctx, where, "/api/v2/macros")
}

func (s *server) ListActiveMacros(ctx context.Context, _ generated.ListActiveMacrosRequestObject) (generated.ListActiveMacrosResponseObject, error) {
	return s.macros(ctx, "WHERE active=1", "/api/v2/macros/active")
}

func (s *server) macros(ctx context.Context, where, path string) (raw, error) {
	order := "ORDER BY position, id"
	switch info(ctx).query.Get("sort_by") {
	case "alphabetical":
		order = "ORDER BY lower(title), id"
	case "created_at":
		order = "ORDER BY created_at, id"
	case "updated_at":
		order = "ORDER BY updated_at, id"
	}
	if info(ctx).query.Get("sort_order") == "desc" {
		order = strings.ReplaceAll(order, ", id", " DESC, id DESC")
	}
	macros, err := loadMacros(ctx, s.db, where+" "+order)
	if err != nil {
		return raw{}, err
	}
	return ok(s.page(ctx, "macros", path, macros, func(m fixtureMacro) any { return macroJSON(info(ctx).base, m) })), nil
}

func (s *server) ShowMacro(ctx context.Context, request generated.ShowMacroRequestObject) (generated.ShowMacroResponseObject, error) {
	macros, err := loadMacros(ctx, s.db, "WHERE id=?", int64(request.MacroId))
	if err != nil {
		return nil, err
	}
	if len(macros) == 0 {
		return notFound(), nil
	}
	return ok(map[string]any{"macro": macroJSON(info(ctx).base, macros[0])}), nil
}

func (s *server) ListTicketFields(ctx context.Context, _ generated.ListTicketFieldsRequestObject) (generated.ListTicketFieldsResponseObject, error) {
	fields, err := loadTicketFields(ctx, s.db, "ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	base := info(ctx).base
	out := []any{}
	for i, system := range systemFields {
		out = append(out, map[string]any{
			"url": fmt.Sprintf("%s/api/v2/ticket_fields/%d.json", base, system.id), "id": system.id, "type": system.typ,
			"title": system.title, "raw_title": system.title, "description": "", "raw_description": "", "position": i,
			"active": true, "required": false, "removable": false, "key": nil, "tag": nil, "custom_field_options": nil,
			"created_at": "2020-01-01T00:00:00Z", "updated_at": "2020-01-01T00:00:00Z",
		})
	}
	for _, field := range fields {
		out = append(out, fieldJSON(base, field))
	}
	return ok(map[string]any{"ticket_fields": out, "next_page": nil, "previous_page": nil, "count": len(out)}), nil
}

var systemFields = []struct {
	id         int64
	typ, title string
}{
	{1, "subject", "Subject"}, {2, "description", "Description"}, {3, "status", "Status"},
	{4, "tickettype", "Type"}, {5, "priority", "Priority"}, {6, "group", "Group"}, {7, "assignee", "Assignee"},
}

// ---------------------------------------------------------------- tickets

func (s *server) ListTickets(ctx context.Context, _ generated.ListTicketsRequestObject) (generated.ListTicketsResponseObject, error) {
	q := info(ctx).query
	where, args := []string{}, []any{}
	if external := q.Get("external_id"); external != "" {
		where = append(where, "external_id=?")
		args = append(args, external)
	}
	return s.ticketList(ctx, "/api/v2/tickets", whereClause(where), args...)
}

func (s *server) ListUserRequestedTickets(ctx context.Context, request generated.ListUserRequestedTicketsRequestObject) (generated.ListUserRequestedTicketsResponseObject, error) {
	if users, err := loadUsers(ctx, s.db, "WHERE id=?", int64(request.UserId)); err != nil {
		return nil, err
	} else if len(users) == 0 {
		return notFound(), nil
	}
	return s.ticketList(ctx, fmt.Sprintf("/api/v2/users/%d/tickets/requested", request.UserId), "WHERE requester_id=?", int64(request.UserId))
}

func (s *server) ticketList(ctx context.Context, path, where string, args ...any) (raw, error) {
	q := info(ctx).query
	column := map[string]string{"": "id", "id": "id", "created_at": "created_at", "updated_at": "updated_at", "status": "status", "priority": "priority", "subject": "subject"}[q.Get("sort_by")]
	if column == "" {
		column = "id"
	}
	direction := "ASC"
	if q.Get("sort_order") == "desc" {
		direction = "DESC"
	}
	tickets, err := loadTickets(ctx, s.db, where+" ORDER BY "+column+" "+direction+", id "+direction, args...)
	if err != nil {
		return raw{}, err
	}
	base := info(ctx).base
	body := s.page(ctx, "tickets", path, tickets, func(t fixtureTicket) any { return ticketJSON(base, t) })
	if err := s.sideload(ctx, body, ticketsOnPage(body, tickets)); err != nil {
		return raw{}, err
	}
	return ok(body), nil
}

func (s *server) CountTickets(ctx context.Context, _ generated.CountTicketsRequestObject) (generated.CountTicketsResponseObject, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM tickets").Scan(&count); err != nil {
		return nil, err
	}
	return ok(map[string]any{"count": map[string]any{"value": count, "refreshed_at": stamp(s.clock.Now())}}), nil
}

func (s *server) ShowTicket(ctx context.Context, request generated.ShowTicketRequestObject) (generated.ShowTicketResponseObject, error) {
	tickets, err := loadTickets(ctx, s.db, "WHERE id=?", int64(request.TicketId))
	if err != nil {
		return nil, err
	}
	if len(tickets) == 0 {
		return notFound(), nil
	}
	body := map[string]any{"ticket": ticketJSON(info(ctx).base, tickets[0])}
	if err := s.sideload(ctx, body, tickets); err != nil {
		return nil, err
	}
	return ok(body), nil
}

func (s *server) CreateTicket(ctx context.Context, _ generated.CreateTicketRequestObject) (generated.CreateTicketResponseObject, error) {
	fields := bodyObject(ctx, "ticket")
	if len(fields) == 0 {
		return unprocessable("ticket", "Ticket is required"), nil
	}
	comment, _ := fields["comment"].(map[string]any)
	body := commentBody(comment)
	if body == "" {
		return unprocessable("comment", "Description: cannot be blank"), nil
	}
	now := stamp(s.clock.Now())
	current, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	requesterID, err := s.resolveRequester(ctx, tx, fields, current, now)
	if err != nil {
		var invalid validationError
		if errors.As(err, &invalid) {
			return unprocessable(invalid.field, invalid.message), nil
		}
		return nil, err
	}
	submitterID := int64Field(fields, "submitter_id", current)
	ticket := fixtureTicket{
		Subject: stringField(fields, "subject", ""), Description: body, Status: stringField(fields, "status", "new"),
		Priority: stringField(fields, "priority", ""), Type: stringField(fields, "type", ""),
		RequesterID: requesterID, SubmitterID: submitterID, ExternalID: stringField(fields, "external_id", ""),
		Via: "api", Tags: mergeTags(nil, stringList(fields["tags"]), nil), CreatedAt: now, UpdatedAt: now,
	}
	if ticket.Subject == "" {
		ticket.Subject = firstLine(body, 60)
	}
	if v, ok := fields["assignee_id"]; ok && v != nil {
		id := int64Field(fields, "assignee_id", 0)
		ticket.AssigneeID = &id
	}
	if v, ok := fields["group_id"]; ok && v != nil {
		id := int64Field(fields, "group_id", 0)
		ticket.GroupID = &id
	}
	ticket.OrganizationID, err = s.requesterOrganization(ctx, tx, requesterID, fields)
	if err != nil {
		return nil, err
	}
	if ticket.CustomFields, err = s.customFields(ctx, tx, nil, fields); err != nil {
		var invalid validationError
		if errors.As(err, &invalid) {
			return unprocessable(invalid.field, invalid.message), nil
		}
		return nil, err
	}
	if problem := validateTicket(ticket); problem != nil {
		return unprocessable(problem.field, problem.message), nil
	}
	if ticket.AssigneeID != nil && ticket.Status == "new" {
		ticket.Status = "open"
	}
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) + 1 FROM tickets").Scan(&ticket.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tickets(`+ticketColumns+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ticket.ID, ticket.Subject, ticket.Description, ticket.Status, ticket.Priority, ticket.Type, ticket.RequesterID, ticket.SubmitterID,
		nullable(ticket.AssigneeID), nullable(ticket.GroupID), nullable(ticket.OrganizationID), ticket.ExternalID, ticket.Via,
		jsonText(ticket.Tags, "[]"), jsonText(ticket.CustomFields, "[]"), ticket.DueAt, ticket.CreatedAt, ticket.UpdatedAt); err != nil {
		return nil, err
	}
	author := int64Field(comment, "author_id", submitterID)
	public := boolField(comment, "public", true)
	commentID, err := insertComment(ctx, tx, ticket.ID, author, body, public, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	base := info(ctx).base
	events := []any{map[string]any{"id": commentID, "type": "Comment", "author_id": author, "body": body, "public": public}}
	return raw{status: http.StatusCreated, headers: map[string]string{"Location": fmt.Sprintf("%s/api/v2/tickets/%d.json", base, ticket.ID)},
		body: map[string]any{"ticket": ticketJSON(base, ticket), "audit": auditJSON(commentID, ticket.ID, current, now, events)}}, nil
}

func (s *server) UpdateTicket(ctx context.Context, request generated.UpdateTicketRequestObject) (generated.UpdateTicketResponseObject, error) {
	id := int64(request.TicketId)
	tickets, err := loadTickets(ctx, s.db, "WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if len(tickets) == 0 {
		return notFound(), nil
	}
	before := tickets[0]
	if before.Status == "closed" {
		return unprocessable("status", "Status: closed prevents ticket update"), nil
	}
	fields := bodyObject(ctx, "ticket")
	current, err := s.currentUserID(ctx)
	if err != nil {
		return nil, err
	}
	now := stamp(s.clock.Now())
	after := before
	var events []any
	change := func(field string, previous, value any) {
		events = append(events, map[string]any{"type": "Change", "field_name": field, "value": value, "previous_value": previous})
	}
	for _, key := range []string{"subject", "status", "priority", "type"} {
		if _, present := fields[key]; !present {
			continue
		}
		value := stringField(fields, key, "")
		target := map[string]*string{"subject": &after.Subject, "status": &after.Status, "priority": &after.Priority, "type": &after.Type}[key]
		if *target != value {
			change(key, *target, value)
			*target = value
		}
	}
	for _, key := range []string{"assignee_id", "group_id"} {
		value, present := fields[key]
		if !present {
			continue
		}
		target := map[string]**int64{"assignee_id": &after.AssigneeID, "group_id": &after.GroupID}[key]
		var next *int64
		if value != nil {
			v := int64Field(fields, key, 0)
			next = &v
		}
		change(key, nullable(*target), nullable(next))
		*target = next
	}
	if _, present := fields["tags"]; present {
		after.Tags = stringList(fields["tags"])
	}
	after.Tags = mergeTags(after.Tags, stringList(fields["additional_tags"]), stringList(fields["remove_tags"]))
	if after.CustomFields, err = s.customFields(ctx, s.db, after.CustomFields, fields); err != nil {
		var invalid validationError
		if errors.As(err, &invalid) {
			return unprocessable(invalid.field, invalid.message), nil
		}
		return nil, err
	}
	comment, _ := fields["comment"].(map[string]any)
	body := commentBody(comment)
	if comment != nil && body == "" {
		return unprocessable("comment", "Comment: cannot be blank"), nil
	}
	if body != "" && after.Status == "new" && fields["status"] == nil {
		after.Status = "open"
		change("status", "new", "open")
	}
	if after.AssigneeID != nil && after.Status == "new" {
		after.Status = "open"
	}
	if problem := validateTicket(after); problem != nil {
		return unprocessable(problem.field, problem.message), nil
	}
	after.UpdatedAt = now
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var commentID int64
	if body != "" {
		author := int64Field(comment, "author_id", current)
		public := boolField(comment, "public", true)
		commentID, err = insertComment(ctx, tx, id, author, body, public, now)
		if err != nil {
			return nil, err
		}
		events = append([]any{map[string]any{"id": commentID, "type": "Comment", "author_id": author, "body": body, "public": public}}, events...)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tickets SET subject=?, status=?, priority=?, type=?, assignee_id=?, group_id=?, tags=?, custom_fields=?, updated_at=? WHERE id=?`,
		after.Subject, after.Status, after.Priority, after.Type, nullable(after.AssigneeID), nullable(after.GroupID),
		jsonText(after.Tags, "[]"), jsonText(after.CustomFields, "[]"), after.UpdatedAt, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if events == nil {
		events = []any{}
	}
	return ok(map[string]any{"ticket": ticketJSON(info(ctx).base, after), "audit": auditJSON(commentID, id, current, now, events)}), nil
}

func (s *server) ListTicketComments(ctx context.Context, request generated.ListTicketCommentsRequestObject) (generated.ListTicketCommentsResponseObject, error) {
	id := int64(request.TicketId)
	if tickets, err := loadTickets(ctx, s.db, "WHERE id=?", id); err != nil {
		return nil, err
	} else if len(tickets) == 0 {
		return notFound(), nil
	}
	direction := "ASC"
	if info(ctx).query.Get("sort_order") == "desc" {
		direction = "DESC"
	}
	comments, err := loadComments(ctx, s.db, "WHERE ticket_id=? ORDER BY created_at "+direction+", id "+direction, id)
	if err != nil {
		return nil, err
	}
	base := info(ctx).base
	body := s.page(ctx, "comments", fmt.Sprintf("/api/v2/tickets/%d/comments", id), comments, func(c fixtureComment) any { return commentJSON(c) })
	if strings.Contains(info(ctx).query.Get("include"), "users") {
		ids := map[int64]bool{}
		for _, c := range comments {
			ids[c.AuthorID] = true
		}
		users, err := s.usersByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		list := []any{}
		for _, u := range users {
			list = append(list, userJSON(base, u))
		}
		body["users"] = list
	}
	return ok(body), nil
}

// ---------------------------------------------------------------- tags

func (s *server) ListResourceTags(ctx context.Context, request generated.ListResourceTagsRequestObject) (generated.ListResourceTagsResponseObject, error) {
	tickets, err := loadTickets(ctx, s.db, "WHERE id=?", int64(request.TicketId))
	if err != nil {
		return nil, err
	}
	if len(tickets) == 0 {
		return notFound(), nil
	}
	return ok(map[string]any{"tags": nonNil(tickets[0].Tags)}), nil
}

// SetTagsTicket (POST) replaces the ticket's tags.
func (s *server) SetTagsTicket(ctx context.Context, request generated.SetTagsTicketRequestObject) (generated.SetTagsTicketResponseObject, error) {
	result, err := s.writeTags(ctx, int64(request.TicketId), func([]string, []string) []string { return nil })
	if err != nil || result.status != http.StatusOK {
		return result, err
	}
	result.status = http.StatusCreated
	return result, nil
}

// PutTagsTicket (PUT) adds to the ticket's tags.
func (s *server) PutTagsTicket(ctx context.Context, request generated.PutTagsTicketRequestObject) (generated.PutTagsTicketResponseObject, error) {
	return s.writeTags(ctx, int64(request.TicketId), func(existing, _ []string) []string { return existing })
}

func (s *server) writeTags(ctx context.Context, id int64, keep func(existing, incoming []string) []string) (raw, error) {
	tickets, err := loadTickets(ctx, s.db, "WHERE id=?", id)
	if err != nil {
		return raw{}, err
	}
	if len(tickets) == 0 {
		return notFound(), nil
	}
	if tickets[0].Status == "closed" {
		return unprocessable("status", "Status: closed prevents ticket update"), nil
	}
	incoming := stringList(bodyObject(ctx, "")["tags"])
	tags := mergeTags(keep(tickets[0].Tags, incoming), incoming, nil)
	if _, err := s.db.ExecContext(ctx, "UPDATE tickets SET tags=?, updated_at=? WHERE id=?", jsonText(tags, "[]"), stamp(s.clock.Now()), id); err != nil {
		return raw{}, err
	}
	return ok(map[string]any{"tags": nonNil(tags)}), nil
}

// ---------------------------------------------------------------- search

func (s *server) ListSearchResults(ctx context.Context, request generated.ListSearchResultsRequestObject) (generated.ListSearchResultsResponseObject, error) {
	parsed, err := parseQuery(request.Params.Query)
	if err != nil {
		return unprocessable("query", err.Error()), nil
	}
	idx, err := s.index(ctx)
	if err != nil {
		return nil, err
	}
	hits := idx.run(parsed, s.clock.Now())
	sortHits(hits, info(ctx).query.Get("sort_by"), info(ctx).query.Get("sort_order"))
	base := info(ctx).base
	perPage, page := pageParams(info(ctx).query)
	if page*perPage > 1000 {
		return unprocessable("page", "Search results are limited to 1000; narrow the query"), nil
	}
	start := min((page-1)*perPage, len(hits))
	end := min(start+perPage, len(hits))
	results := []any{}
	var pageTickets []fixtureTicket
	for _, hit := range hits[start:end] {
		results = append(results, hit.json(base))
		if hit.ticket != nil {
			pageTickets = append(pageTickets, *hit.ticket)
		}
	}
	body := map[string]any{"results": results, "facets": nil, "count": len(hits)}
	link := func(p int) any {
		values := url.Values{}
		values.Set("query", request.Params.Query)
		values.Set("page", strconv.Itoa(p))
		values.Set("per_page", strconv.Itoa(perPage))
		return base + "/api/v2/search.json?" + values.Encode()
	}
	body["next_page"], body["previous_page"] = nil, nil
	if end < len(hits) && end < 1000 {
		body["next_page"] = link(page + 1)
	}
	if page > 1 {
		body["previous_page"] = link(page - 1)
	}
	if err := s.sideload(ctx, body, pageTickets); err != nil {
		return nil, err
	}
	return ok(body), nil
}

func (s *server) CountSearchResults(ctx context.Context, request generated.CountSearchResultsRequestObject) (generated.CountSearchResultsResponseObject, error) {
	parsed, err := parseQuery(request.Params.Query)
	if err != nil {
		return unprocessable("query", err.Error()), nil
	}
	idx, err := s.index(ctx)
	if err != nil {
		return nil, err
	}
	return ok(map[string]any{"count": len(idx.run(parsed, s.clock.Now()))}), nil
}

// ---------------------------------------------------------------- shared helpers

// page applies Zendesk's two pagination styles: offset (`page`, `per_page`,
// answered with next_page/previous_page/count) and cursor (`page[size]`,
// `page[after]`, answered with meta/links).
func page[T any](s *server, ctx context.Context, key, path string, items []T, render func(T) any) map[string]any {
	q := info(ctx).query
	base := info(ctx).base
	if size := q.Get("page[size]"); size != "" || q.Get("page[after]") != "" || q.Get("page[before]") != "" {
		n := clamp(atoi(size, 100), 1, 100)
		start := 0
		if after := q.Get("page[after]"); after != "" {
			start = clamp(decodeCursor(after), 0, len(items))
		}
		if before := q.Get("page[before]"); before != "" {
			start = clamp(decodeCursor(before)-n, 0, len(items))
		}
		end := min(start+n, len(items))
		list := make([]any, 0, end-start)
		for _, item := range items[start:end] {
			list = append(list, render(item))
		}
		hasMore := end < len(items)
		after, before := encodeCursor(end), encodeCursor(start)
		links := map[string]any{"next": nil, "prev": nil}
		if hasMore {
			links["next"] = fmt.Sprintf("%s%s.json?page%%5Bafter%%5D=%s&page%%5Bsize%%5D=%d", base, path, after, n)
		}
		if start > 0 {
			links["prev"] = fmt.Sprintf("%s%s.json?page%%5Bbefore%%5D=%s&page%%5Bsize%%5D=%d", base, path, before, n)
		}
		return map[string]any{key: list, "meta": map[string]any{"has_more": hasMore, "after_cursor": after, "before_cursor": before}, "links": links}
	}
	perPage, pageNumber := pageParams(q)
	start := min((pageNumber-1)*perPage, len(items))
	end := min(start+perPage, len(items))
	list := make([]any, 0, end-start)
	for _, item := range items[start:end] {
		list = append(list, render(item))
	}
	body := map[string]any{key: list, "count": len(items), "next_page": nil, "previous_page": nil}
	if end < len(items) {
		body["next_page"] = fmt.Sprintf("%s%s.json?page=%d&per_page=%d", base, path, pageNumber+1, perPage)
	}
	if pageNumber > 1 {
		body["previous_page"] = fmt.Sprintf("%s%s.json?page=%d&per_page=%d", base, path, pageNumber-1, perPage)
	}
	return body
}

// Go methods cannot be generic; this shim keeps call sites reading s.page(...).
func (s *server) page(ctx context.Context, key, path string, items any, render any) map[string]any {
	switch typed := items.(type) {
	case []fixtureUser:
		return page(s, ctx, key, path, typed, render.(func(fixtureUser) any))
	case []fixtureOrganization:
		return page(s, ctx, key, path, typed, render.(func(fixtureOrganization) any))
	case []fixtureGroup:
		return page(s, ctx, key, path, typed, render.(func(fixtureGroup) any))
	case []fixtureMacro:
		return page(s, ctx, key, path, typed, render.(func(fixtureMacro) any))
	case []fixtureTicket:
		return page(s, ctx, key, path, typed, render.(func(fixtureTicket) any))
	case []fixtureComment:
		return page(s, ctx, key, path, typed, render.(func(fixtureComment) any))
	}
	panic(fmt.Sprintf("zendesk: page: unsupported %T", items))
}

func ticketsOnPage(body map[string]any, all []fixtureTicket) []fixtureTicket {
	list, _ := body["tickets"].([]any)
	ids := map[int64]bool{}
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			if id, ok := m["id"].(int64); ok {
				ids[id] = true
			}
		}
	}
	var out []fixtureTicket
	for _, t := range all {
		if ids[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// sideload answers `include=users,organizations,groups` for ticket responses.
func (s *server) sideload(ctx context.Context, body map[string]any, tickets []fixtureTicket) error {
	include := info(ctx).query.Get("include")
	if include == "" {
		return nil
	}
	base := info(ctx).base
	wants := map[string]bool{}
	for _, part := range strings.Split(include, ",") {
		wants[strings.TrimSpace(part)] = true
	}
	if wants["users"] {
		ids := map[int64]bool{}
		for _, t := range tickets {
			ids[t.RequesterID], ids[t.SubmitterID] = true, true
			if t.AssigneeID != nil {
				ids[*t.AssigneeID] = true
			}
		}
		users, err := s.usersByID(ctx, ids)
		if err != nil {
			return err
		}
		list := []any{}
		for _, u := range users {
			list = append(list, userJSON(base, u))
		}
		body["users"] = list
	}
	if wants["organizations"] {
		list := []any{}
		seen := map[int64]bool{}
		for _, t := range tickets {
			if t.OrganizationID == nil || seen[*t.OrganizationID] {
				continue
			}
			seen[*t.OrganizationID] = true
			orgs, err := loadOrganizations(ctx, s.db, "WHERE id=?", *t.OrganizationID)
			if err != nil {
				return err
			}
			for _, o := range orgs {
				list = append(list, orgJSON(base, o))
			}
		}
		body["organizations"] = list
	}
	if wants["groups"] {
		groups, err := loadGroups(ctx, s.db, "ORDER BY id")
		if err != nil {
			return err
		}
		list := []any{}
		for _, g := range groups {
			list = append(list, groupJSON(base, g))
		}
		body["groups"] = list
	}
	return nil
}

func (s *server) usersByID(ctx context.Context, ids map[int64]bool) ([]fixtureUser, error) {
	if len(ids) == 0 {
		return []fixtureUser{}, nil
	}
	args := make([]any, 0, len(ids))
	for id := range ids {
		args = append(args, id)
	}
	return loadUsers(ctx, s.db, "WHERE id IN ("+placeholders(len(args))+") ORDER BY id", args...)
}

type execer interface {
	queryer
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type validationError struct{ field, message string }

func (e validationError) Error() string { return e.field + ": " + e.message }

// resolveRequester takes requester_id, or a `requester` object; an unknown
// requester email creates an end user, as Zendesk does.
func (s *server) resolveRequester(ctx context.Context, tx execer, fields map[string]any, current int64, now string) (int64, error) {
	if _, ok := fields["requester_id"]; ok {
		id := int64Field(fields, "requester_id", 0)
		users, err := loadUsers(ctx, tx, "WHERE id=?", id)
		if err != nil {
			return 0, err
		}
		if len(users) == 0 {
			return 0, validationError{"requester_id", fmt.Sprintf("Requester: %d is not a valid user", id)}
		}
		return id, nil
	}
	requester, _ := fields["requester"].(map[string]any)
	if requester == nil {
		return current, nil
	}
	email := strings.TrimSpace(stringField(requester, "email", ""))
	if email == "" {
		return 0, validationError{"requester", "Requester: email is required"}
	}
	users, err := loadUsers(ctx, tx, "WHERE lower(email)=?", lower(email))
	if err != nil {
		return 0, err
	}
	if len(users) > 0 {
		return users[0].ID, nil
	}
	name := stringField(requester, "name", "")
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	var id int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) + 1 FROM users").Scan(&id); err != nil {
		return 0, err
	}
	var org any
	if _, domain, ok := strings.Cut(lower(email), "@"); ok {
		orgs, err := loadOrganizations(ctx, tx, "WHERE domain_names LIKE ?", `%"`+domain+`"%`)
		if err != nil {
			return 0, err
		}
		if len(orgs) > 0 {
			org = orgs[0].ID
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO users(id, name, email, role, organization_id, created_at, updated_at) VALUES(?, ?, ?, 'end-user', ?, ?, ?)`,
		id, name, email, org, now, now); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *server) requesterOrganization(ctx context.Context, tx execer, requesterID int64, fields map[string]any) (*int64, error) {
	if v, ok := fields["organization_id"]; ok && v != nil {
		id := int64Field(fields, "organization_id", 0)
		return &id, nil
	}
	users, err := loadUsers(ctx, tx, "WHERE id=?", requesterID)
	if err != nil || len(users) == 0 {
		return nil, err
	}
	return users[0].OrganizationID, nil
}

// customFields merges `custom_fields` / `fields` ([{id, value}]) into the
// ticket's values; an unknown field id is a validation error.
func (s *server) customFields(ctx context.Context, db queryer, existing []customFieldValue, fields map[string]any) ([]customFieldValue, error) {
	var incoming []any
	for _, key := range []string{"custom_fields", "fields"} {
		if list, ok := fields[key].([]any); ok {
			incoming = append(incoming, list...)
		}
	}
	if len(incoming) == 0 {
		return existing, nil
	}
	known, err := loadTicketFields(ctx, db, "")
	if err != nil {
		return nil, err
	}
	valid := map[int64]bool{}
	for _, f := range known {
		valid[f.ID] = true
	}
	out := append([]customFieldValue(nil), existing...)
	for _, raw := range incoming {
		item, _ := raw.(map[string]any)
		id := int64Field(item, "id", 0)
		if !valid[id] {
			return nil, validationError{"custom_fields", fmt.Sprintf("Ticket field %d does not exist", id)}
		}
		value := item["value"]
		replaced := false
		for i := range out {
			if out[i].ID == id {
				out[i].Value, replaced = value, true
			}
		}
		if !replaced {
			out = append(out, customFieldValue{ID: id, Value: value})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func validateTicket(t fixtureTicket) *validationError {
	if _, ok := ticketStatuses[t.Status]; !ok {
		return &validationError{"status", fmt.Sprintf("Status: %q is not a valid status", t.Status)}
	}
	if _, ok := ticketPriorities[t.Priority]; t.Priority != "" && !ok {
		return &validationError{"priority", fmt.Sprintf("Priority: %q is not valid", t.Priority)}
	}
	if t.Type != "" && !ticketTypes[t.Type] {
		return &validationError{"type", fmt.Sprintf("Type: %q is not valid", t.Type)}
	}
	if t.Status == "solved" && t.AssigneeID == nil {
		return &validationError{"assignee_id", "Assignee: is required when the ticket is solved"}
	}
	return nil
}

func insertComment(ctx context.Context, tx execer, ticketID, author int64, body string, public bool, now string) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) + 1 FROM comments").Scan(&id); err != nil {
		return 0, err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO comments(id, ticket_id, author_id, body, public, via_channel, created_at) VALUES(?, ?, ?, ?, ?, 'api', ?)`,
		id, ticketID, author, body, boolInt(public), now)
	return id, err
}

func commentBody(comment map[string]any) string {
	if comment == nil {
		return ""
	}
	for _, key := range []string{"body", "html_body"} {
		if body := strings.TrimSpace(stringField(comment, key, "")); body != "" {
			if key == "html_body" {
				return stripHTML(body)
			}
			return body
		}
	}
	return ""
}

func mergeTags(base, add, remove []string) []string {
	drop := map[string]bool{}
	for _, tag := range remove {
		drop[normalizeTag(tag)] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, tag := range append(append([]string{}, base...), add...) {
		tag = normalizeTag(tag)
		if tag == "" || seen[tag] || drop[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

// Zendesk lowercases tags and joins words with underscores.
func normalizeTag(tag string) string {
	return strings.Join(strings.Fields(strings.ToLower(tag)), "_")
}

// ---------------------------------------------------------------- responses

type raw struct {
	status  int
	body    any
	headers map[string]string
}

func (r raw) write(w http.ResponseWriter) error {
	for key, value := range r.headers {
		w.Header().Set(key, value)
	}
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, r.body)
	return nil
}

func ok(body any) raw { return raw{status: http.StatusOK, body: body} }

func notFound() raw {
	return raw{status: http.StatusNotFound, body: map[string]any{"error": "RecordNotFound", "description": "Not found"}}
}

func badRequest(message string) raw {
	return raw{status: http.StatusBadRequest, body: map[string]any{"error": "InvalidValue", "description": message}}
}

func unprocessable(field, message string) raw {
	return raw{status: http.StatusUnprocessableEntity, body: map[string]any{
		"error": "RecordInvalid", "description": "Record validation errors",
		"details": map[string]any{field: []any{map[string]any{"description": message}}},
	}}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ---------------------------------------------------------------- wire shapes

func userJSON(base string, u fixtureUser) map[string]any {
	tz, locale := u.TimeZone, u.Locale
	if tz == "" {
		tz = "UTC"
	}
	if locale == "" {
		locale = "en-US"
	}
	return map[string]any{
		"id": u.ID, "url": fmt.Sprintf("%s/api/v2/users/%d.json", base, u.ID), "name": u.Name, "email": u.Email,
		"created_at": u.CreatedAt, "updated_at": u.UpdatedAt, "time_zone": tz, "iana_time_zone": tz,
		"phone": emptyNil(u.Phone), "shared_phone_number": nil, "photo": nil, "locale_id": 1, "locale": locale,
		"organization_id": nullable(u.OrganizationID), "role": u.Role, "verified": true, "external_id": emptyNil(u.ExternalID),
		"tags": nonNil(u.Tags), "alias": "", "active": true, "shared": false, "shared_agent": false, "last_login_at": nil,
		"two_factor_auth_enabled": false, "signature": nil, "details": u.Details, "notes": u.Notes, "role_type": nil,
		"custom_role_id": nil, "moderator": u.Role != "end-user", "ticket_restriction": ticketRestriction(u.Role),
		"only_private_comments": false, "restricted_agent": false, "suspended": u.Suspended,
		"default_group_id": nullable(u.DefaultGroupID), "report_csv": false, "user_fields": nonNilMap(u.UserFields),
	}
}

func ticketRestriction(role string) any {
	if role == "end-user" {
		return "requested"
	}
	return nil
}

func orgJSON(base string, o fixtureOrganization) map[string]any {
	return map[string]any{
		"url": fmt.Sprintf("%s/api/v2/organizations/%d.json", base, o.ID), "id": o.ID, "name": o.Name,
		"shared_tickets": false, "shared_comments": false, "external_id": emptyNil(o.ExternalID),
		"created_at": o.CreatedAt, "updated_at": o.UpdatedAt, "domain_names": nonNil(o.DomainNames),
		"details": o.Details, "notes": o.Notes, "group_id": nil, "tags": nonNil(o.Tags),
		"organization_fields": nonNilMap(o.OrganizationFields),
	}
}

func groupJSON(base string, g fixtureGroup) map[string]any {
	return map[string]any{
		"url": fmt.Sprintf("%s/api/v2/groups/%d.json", base, g.ID), "id": g.ID, "is_public": true, "name": g.Name,
		"description": g.Description, "default": false, "deleted": false, "created_at": g.CreatedAt, "updated_at": g.UpdatedAt,
	}
}

func macroJSON(base string, m fixtureMacro) map[string]any {
	return map[string]any{
		"url": fmt.Sprintf("%s/api/v2/macros/%d.json", base, m.ID), "id": m.ID, "title": m.Title, "raw_title": m.Title,
		"active": !m.Inactive, "default": false, "position": m.Position, "description": emptyNil(m.Description),
		"actions": m.Actions, "restriction": nil, "created_at": m.CreatedAt, "updated_at": m.UpdatedAt,
	}
}

func fieldJSON(base string, f fixtureTicketField) map[string]any {
	var options any
	if len(f.Options) > 0 {
		list := []any{}
		for i, o := range f.Options {
			list = append(list, map[string]any{"id": f.ID*100 + int64(i) + 1, "name": o.Name, "raw_name": o.Name, "value": o.Value, "default": false})
		}
		options = list
	}
	return map[string]any{
		"url": fmt.Sprintf("%s/api/v2/ticket_fields/%d.json", base, f.ID), "id": f.ID, "type": f.Type, "title": f.Title,
		"raw_title": f.Title, "description": f.Description, "raw_description": f.Description, "position": f.Position,
		"active": !f.Inactive, "required": false, "collapsed_for_agents": false, "regexp_for_validation": nil,
		"title_in_portal": f.Title, "raw_title_in_portal": f.Title, "visible_in_portal": false, "editable_in_portal": false,
		"required_in_portal": false, "tag": nil, "removable": true, "key": nil, "agent_description": nil,
		"custom_field_options": options, "created_at": f.CreatedAt, "updated_at": f.UpdatedAt,
	}
}

func ticketJSON(base string, t fixtureTicket) map[string]any {
	via := t.Via
	if via == "" {
		via = "email"
	}
	custom := []any{}
	for _, f := range t.CustomFields {
		custom = append(custom, map[string]any{"id": f.ID, "value": f.Value})
	}
	created, _ := time.Parse(time.RFC3339, t.UpdatedAt)
	return map[string]any{
		"url": fmt.Sprintf("%s/api/v2/tickets/%d.json", base, t.ID), "id": t.ID, "external_id": emptyNil(t.ExternalID),
		"via":        map[string]any{"channel": via, "source": map[string]any{"from": map[string]any{}, "to": map[string]any{}, "rel": nil}},
		"created_at": t.CreatedAt, "updated_at": t.UpdatedAt, "generated_timestamp": created.Unix(),
		"type": emptyNil(t.Type), "subject": t.Subject, "raw_subject": t.Subject, "description": t.Description,
		"priority": emptyNil(t.Priority), "status": t.Status, "recipient": nil, "requester_id": t.RequesterID,
		"submitter_id": t.SubmitterID, "assignee_id": nullable(t.AssigneeID), "organization_id": nullable(t.OrganizationID),
		"group_id": nullable(t.GroupID), "collaborator_ids": []any{}, "follower_ids": []any{}, "email_cc_ids": []any{},
		"forum_topic_id": nil, "problem_id": nil, "has_incidents": false, "is_public": true, "due_at": emptyNil(t.DueAt),
		"tags": nonNil(t.Tags), "custom_fields": custom, "fields": custom, "satisfaction_rating": nil,
		"sharing_agreement_ids": []any{}, "followup_ids": []any{}, "brand_id": nil, "allow_channelback": false,
		"allow_attachments": true, "from_messaging_channel": false,
	}
}

func commentJSON(c fixtureComment) map[string]any {
	via := c.Via
	if via == "" {
		via = "email"
	}
	return map[string]any{
		"id": c.ID, "type": "Comment", "author_id": c.AuthorID, "body": c.Body, "html_body": "<div class=\"zd-comment\"><p>" + htmlEscape(c.Body) + "</p></div>",
		"plain_body": c.Body, "public": !c.Private, "attachments": []any{}, "audit_id": c.ID,
		"via":        map[string]any{"channel": via, "source": map[string]any{"from": map[string]any{}, "to": map[string]any{}, "rel": nil}},
		"created_at": c.CreatedAt, "metadata": map[string]any{"system": map[string]any{}, "custom": map[string]any{}},
	}
}

func auditJSON(id, ticketID, author int64, now string, events []any) map[string]any {
	return map[string]any{"id": id, "ticket_id": ticketID, "created_at": now, "author_id": author,
		"metadata": map[string]any{"system": map[string]any{}, "custom": map[string]any{}},
		"via":      map[string]any{"channel": "api", "source": map[string]any{"from": map[string]any{}, "to": map[string]any{}, "rel": nil}},
		"events":   events}
}

// ---------------------------------------------------------------- small helpers

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func stringField(m map[string]any, key, fallback string) string {
	if m == nil {
		return fallback
	}
	switch v := m[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return fallback
}

func int64Field(m map[string]any, key string, fallback int64) int64 {
	if m == nil {
		return fallback
	}
	switch v := m[key].(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	case float64:
		return int64(v)
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return fallback
}

func boolField(m map[string]any, key string, fallback bool) bool {
	if m == nil {
		return fallback
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func stringList(value any) []string {
	switch v := value.(type) {
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return strings.Fields(strings.ReplaceAll(v, ",", " "))
	}
	return nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func nonNilMap(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	return values
}

func emptyNil(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

func whereClause(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(parts, " AND ")
}

func pageParams(q url.Values) (perPage, page int) {
	return clamp(atoi(q.Get("per_page"), 100), 1, 100), max(atoi(q.Get("page"), 1), 1)
}

func atoi(value string, fallback int) int {
	if n, err := strconv.Atoi(value); err == nil {
		return n
	}
	return fallback
}

func clamp(n, lo, hi int) int { return max(lo, min(n, hi)) }

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"o":%d}`, offset)))
}

func decodeCursor(cursor string) int {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0
	}
	var value struct {
		O int `json:"o"`
	}
	_ = json.Unmarshal(raw, &value)
	return value.O
}

func firstLine(body string, limit int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	if len(line) > limit {
		line = line[:limit]
	}
	return line
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", "<br>").Replace(s)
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
		case !inTag:
			out.WriteRune(r)
		}
	}
	return strings.TrimSpace(out.String())
}
