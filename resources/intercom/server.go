package intercom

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
	"github.com/dumbmachine/fabricate/resources/intercom/generated"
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
		return nil, fmt.Errorf("intercom: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("intercom: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("intercom: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("intercom: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock}
	strict := generated.NewStrictHandlerWithOptions(impl, nil, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusBadRequest, errorList("parameter_invalid", err.Error()))
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusInternalServerError, errorList("server_error", err.Error()))
		},
	})
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody: true,
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if input.RequestValidationInput.Request.Header.Get("Authorization") != "Bearer "+token {
					return input.NewError(fmt.Errorf("Access Token Invalid"))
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
				writeJSON(w, http.StatusUnauthorized, errorList("unauthorized", "Access Token Invalid"))
				return
			}
			writeJSON(w, status, errorList("parameter_invalid", err.Error()))
		},
	})
	impl.handler = withRequest(validator(generated.Handler(strict)))
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// ---------------------------------------------------------------- request context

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
				writeJSON(w, http.StatusBadRequest, errorList("parameter_invalid", err.Error()))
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

func (s *server) st() store  { return store{s.db} }
func (s *server) now() int64 { return s.clock.Now().UTC().Unix() }

// ---------------------------------------------------------------- world

type world struct {
	admins   map[string]admin
	teams    []team
	contacts map[string]contact
	tags     map[string]tag
	parts    map[string][]part
}

func (s *server) world(ctx context.Context) (*world, error) {
	st := s.st()
	w := &world{admins: map[string]admin{}, contacts: map[string]contact{}, tags: map[string]tag{}, parts: map[string][]part{}}
	admins, err := rows[admin](ctx, st, "admins", "")
	if err != nil {
		return nil, err
	}
	for _, a := range admins {
		w.admins[a.ID] = a
	}
	if w.teams, err = rows[team](ctx, st, "teams", "ORDER BY id"); err != nil {
		return nil, err
	}
	contacts, err := rows[contact](ctx, st, "contacts", "")
	if err != nil {
		return nil, err
	}
	for _, c := range contacts {
		w.contacts[c.ID] = c
	}
	tags, err := rows[tag](ctx, st, "tags", "")
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		w.tags[t.ID] = t
	}
	parts, err := rows[part](ctx, st, "conversation_parts", "ORDER BY created_at, seq")
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		w.parts[p.ConversationID] = append(w.parts[p.ConversationID], p)
	}
	return w, nil
}

// ---------------------------------------------------------------- admins, teams, tags

func (s *server) IdentifyAdmin(ctx context.Context, _ generated.IdentifyAdminRequestObject) (generated.IdentifyAdminResponseObject, error) {
	id, err := s.st().meta(ctx, "currentAdminId")
	if err != nil {
		return nil, err
	}
	a, _, err := one[admin](ctx, s.st(), "admins", id)
	if err != nil {
		return nil, err
	}
	out := adminJSON(a)
	out["app"] = map[string]any{"type": "app", "id_code": "fabricate", "name": "Fabricate", "region": "US", "timezone": "UTC", "identity_verification": false}
	return ok(out), nil
}

func (s *server) ListAdmins(ctx context.Context, _ generated.ListAdminsRequestObject) (generated.ListAdminsResponseObject, error) {
	admins, err := rows[admin](ctx, s.st(), "admins", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	list := []any{}
	for _, a := range admins {
		list = append(list, adminJSON(a))
	}
	return ok(map[string]any{"type": "admin.list", "admins": list}), nil
}

func (s *server) ListTeams(ctx context.Context, _ generated.ListTeamsRequestObject) (generated.ListTeamsResponseObject, error) {
	teams, err := rows[team](ctx, s.st(), "teams", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	list := []any{}
	for _, t := range teams {
		list = append(list, map[string]any{"type": "team", "id": t.ID, "name": t.Name, "admin_ids": idsAsNumbers(t.AdminIDs), "admin_priority_level": nil})
	}
	return ok(map[string]any{"type": "team.list", "teams": list}), nil
}

func (s *server) ListTags(ctx context.Context, _ generated.ListTagsRequestObject) (generated.ListTagsResponseObject, error) {
	tags, err := rows[tag](ctx, s.st(), "tags", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	list := []any{}
	for _, t := range tags {
		list = append(list, map[string]any{"type": "tag", "id": t.ID, "name": t.Name})
	}
	return ok(map[string]any{"type": "list", "data": list}), nil
}

// ---------------------------------------------------------------- contacts

func (s *server) ListContacts(ctx context.Context, _ generated.ListContactsRequestObject) (generated.ListContactsResponseObject, error) {
	contacts, err := rows[contact](ctx, s.st(), "contacts", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(contacts))
	for _, c := range contacts {
		items = append(items, contactJSON(c))
	}
	q := query(ctx)
	return ok(cursorPage("list", "data", items, q.Get("per_page"), q.Get("starting_after"))), nil
}

func (s *server) ShowContact(ctx context.Context, request generated.ShowContactRequestObject) (generated.ShowContactResponseObject, error) {
	c, found, err := one[contact](ctx, s.st(), "contacts", request.ContactId)
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	return ok(contactJSON(c)), nil
}

func (s *server) CreateContact(ctx context.Context, _ generated.CreateContactRequestObject) (generated.CreateContactResponseObject, error) {
	fields := body(ctx)
	email, external := strings.TrimSpace(str(fields, "email")), strings.TrimSpace(str(fields, "external_id"))
	if email == "" && external == "" && str(fields, "role") != "lead" {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "email or external_id is required for a user")}, nil
	}
	if email != "" {
		existing, err := rows[contact](ctx, s.st(), "contacts", "WHERE email=?", lower(email))
		if err != nil {
			return nil, err
		}
		if len(existing) > 0 {
			return raw{status: http.StatusConflict, body: errorList("conflict", "A contact matching those details already exists with id="+existing[0].ID)}, nil
		}
	}
	now := s.now()
	c := contact{ID: contactID(email + external + strconv.FormatInt(now, 10)), Name: str(fields, "name"), Email: email,
		Role: orDefault(str(fields, "role"), "user"), Phone: str(fields, "phone"), ExternalID: external, CreatedAt: now, UpdatedAt: now}
	if attrs, ok := fields["custom_attributes"].(map[string]any); ok && len(attrs) > 0 {
		c.CustomAttributes = attrs
	}
	if c.Name == "" {
		c.Name = email
	}
	if err := s.st().putContact(ctx, c); err != nil {
		return nil, err
	}
	return ok(contactJSON(c)), nil
}

func (s *server) SearchContacts(ctx context.Context, _ generated.SearchContactsRequestObject) (generated.SearchContactsResponseObject, error) {
	fields := body(ctx)
	filter, okFilter := fields["query"].(map[string]any)
	if !okFilter {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_not_found", "query is required")}, nil
	}
	contacts, err := rows[contact](ctx, s.st(), "contacts", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	var items []any
	for _, c := range contacts {
		matched, err := matchFilter(filter, func(field string) []any { return contactField(c, field) })
		if err != nil {
			return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", err.Error())}, nil
		}
		if matched {
			items = append(items, contactJSON(c))
		}
	}
	per, after := paging(fields)
	return ok(cursorPage("list", "data", items, per, after)), nil
}

func contactField(c contact, field string) []any {
	switch field {
	case "id":
		return []any{c.ID}
	case "email":
		return []any{c.Email}
	case "name":
		return []any{c.Name}
	case "phone":
		return []any{c.Phone}
	case "external_id":
		return []any{c.ExternalID}
	case "role":
		return []any{orDefault(c.Role, "user")}
	case "created_at":
		return []any{c.CreatedAt}
	case "updated_at":
		return []any{c.UpdatedAt}
	}
	if attr, ok := strings.CutPrefix(field, "custom_attributes."); ok {
		if v, present := c.CustomAttributes[attr]; present {
			return []any{v}
		}
	}
	return nil
}

// ---------------------------------------------------------------- conversations

func (s *server) ListConversations(ctx context.Context, _ generated.ListConversationsRequestObject) (generated.ListConversationsResponseObject, error) {
	conversations, err := rows[conversation](ctx, s.st(), "conversations", "ORDER BY updated_at DESC, id")
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(conversations))
	for _, c := range conversations {
		items = append(items, w.conversationJSON(c, false))
	}
	q := query(ctx)
	return ok(cursorPage("conversation.list", "conversations", items, q.Get("per_page"), q.Get("starting_after"))), nil
}

func (s *server) RetrieveConversation(ctx context.Context, request generated.RetrieveConversationRequestObject) (generated.RetrieveConversationResponseObject, error) {
	return s.showConversation(ctx, request.ConversationId)
}

func (s *server) showConversation(ctx context.Context, id any) (raw, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", fmt.Sprint(id))
	if err != nil || !found {
		return notFound(), err
	}
	w, err := s.world(ctx)
	if err != nil {
		return raw{}, err
	}
	return ok(w.conversationJSON(c, true)), nil
}

func (s *server) SearchConversations(ctx context.Context, _ generated.SearchConversationsRequestObject) (generated.SearchConversationsResponseObject, error) {
	fields := body(ctx)
	filter, okFilter := fields["query"].(map[string]any)
	if !okFilter {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_not_found", "query is required")}, nil
	}
	conversations, err := rows[conversation](ctx, s.st(), "conversations", "ORDER BY updated_at DESC, id")
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx)
	if err != nil {
		return nil, err
	}
	if sortSpec, ok := fields["sort"].(map[string]any); ok {
		field, order := str(sortSpec, "field"), str(sortSpec, "order")
		sort.SliceStable(conversations, func(i, j int) bool {
			a, b := fmt.Sprint(w.conversationField(conversations[i], field)), fmt.Sprint(w.conversationField(conversations[j], field))
			if order == "ascending" {
				return a < b
			}
			return a > b
		})
	}
	var items []any
	for _, c := range conversations {
		matched, err := matchFilter(filter, func(field string) []any { return w.conversationField(c, field) })
		if err != nil {
			return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", err.Error())}, nil
		}
		if matched {
			items = append(items, w.conversationJSON(c, false))
		}
	}
	per, after := paging(fields)
	return ok(cursorPage("conversation.list", "conversations", items, per, after)), nil
}

func (w *world) source(c conversation) (part, []part) {
	parts := w.parts[c.ID]
	if len(parts) == 0 {
		return part{ID: c.ID, ConversationID: c.ID, AuthorType: "user", AuthorID: c.ContactID, Body: c.Title, CreatedAt: c.CreatedAt}, nil
	}
	return parts[0], parts[1:]
}

func (w *world) conversationField(c conversation, field string) []any {
	src, _ := w.source(c)
	switch field {
	case "id":
		return []any{c.ID}
	case "title":
		return []any{c.Title}
	case "state":
		return []any{c.State}
	case "open":
		return []any{c.State != "closed"}
	case "read":
		return []any{c.Read}
	case "priority":
		return []any{priority(c.Priority)}
	case "created_at":
		return []any{c.CreatedAt}
	case "updated_at":
		return []any{c.UpdatedAt}
	case "admin_assignee_id":
		return []any{orZero(c.AdminAssigneeID)}
	case "team_assignee_id":
		return []any{orZero(c.TeamAssigneeID)}
	case "contact_ids":
		return []any{c.ContactID}
	case "tag_ids":
		out := []any{}
		for _, t := range c.TagIDs {
			out = append(out, t)
		}
		return out
	case "source.body":
		return []any{src.Body}
	case "source.author.email":
		return []any{w.author(src)["email"]}
	case "source.author.name":
		return []any{w.author(src)["name"]}
	case "source.author.id":
		return []any{src.AuthorID}
	}
	return nil
}

func (s *server) CreateConversation(ctx context.Context, _ generated.CreateConversationRequestObject) (generated.CreateConversationResponseObject, error) {
	fields := body(ctx)
	from, _ := fields["from"].(map[string]any)
	text := strings.TrimSpace(str(fields, "body"))
	if from == nil || text == "" {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_not_found", "from and body are required")}, nil
	}
	c, found, err := one[contact](ctx, s.st(), "contacts", str(from, "id"))
	if err != nil {
		return nil, err
	}
	if !found {
		return raw{status: http.StatusNotFound, body: errorList("not_found", "User Not Found")}, nil
	}
	id, err := s.st().nextNumericID(ctx, "conversations", 100000)
	if err != nil {
		return nil, err
	}
	now := s.now()
	conv := conversation{ID: id, Title: str(fields, "subject"), State: "open", ContactID: c.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.st().putConversation(ctx, conv); err != nil {
		return nil, err
	}
	p, err := s.addPart(ctx, part{ConversationID: id, AuthorType: "user", AuthorID: c.ID, Body: text, CreatedAt: now})
	if err != nil {
		return nil, err
	}
	return ok(map[string]any{"type": "user_message", "id": p.ID, "created_at": now, "body": text, "message_type": "inapp", "conversation_id": id}), nil
}

func (s *server) addPart(ctx context.Context, p part) (part, error) {
	id, err := s.st().nextNumericID(ctx, "conversation_parts", 1000000)
	if err != nil {
		return part{}, err
	}
	seq, err := s.st().nextPartSeq(ctx)
	if err != nil {
		return part{}, err
	}
	p.ID = id
	return p, s.st().putPart(ctx, p, seq)
}

func (s *server) UpdateConversation(ctx context.Context, request generated.UpdateConversationRequestObject) (generated.UpdateConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", fmt.Sprint(request.ConversationId))
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	if v, ok := fields["read"].(bool); ok {
		c.Read = v
	}
	if v, ok := fields["title"].(string); ok {
		c.Title = v
	}
	c.UpdatedAt = s.now()
	if err := s.st().putConversation(ctx, c); err != nil {
		return nil, err
	}
	return s.showConversation(ctx, c.ID)
}

// ReplyConversation adds a comment or note from an admin, or a comment
// from the conversation's contact.
func (s *server) ReplyConversation(ctx context.Context, request generated.ReplyConversationRequestObject) (generated.ReplyConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", request.ConversationId)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	text := strings.TrimSpace(str(fields, "body"))
	messageType := str(fields, "message_type")
	if text == "" {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_not_found", "body is required")}, nil
	}
	p := part{ConversationID: c.ID, Body: text, CreatedAt: s.now()}
	switch str(fields, "type") {
	case "admin":
		adminID := str(fields, "admin_id")
		if _, found, err := one[admin](ctx, s.st(), "admins", adminID); err != nil {
			return nil, err
		} else if !found {
			return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "admin_id must be a teammate of this workspace")}, nil
		}
		switch messageType {
		case "comment", "quick_reply":
			p.PartType = "comment"
		case "note":
			p.PartType = "note"
		default:
			return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "message_type must be comment or note")}, nil
		}
		p.AuthorType, p.AuthorID = "admin", adminID
		if p.PartType == "comment" && c.State == "closed" {
			c.State = "open"
		}
	case "user":
		p.AuthorType, p.AuthorID = "user", c.ContactID
		c.State = "open"
	default:
		return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "type must be admin or user")}, nil
	}
	if _, err := s.addPart(ctx, p); err != nil {
		return nil, err
	}
	c.UpdatedAt = p.CreatedAt
	if err := s.st().putConversation(ctx, c); err != nil {
		return nil, err
	}
	return s.showConversation(ctx, c.ID)
}

// ManageConversation closes, opens, snoozes or assigns a conversation; each
// change is a part, as in Intercom.
func (s *server) ManageConversation(ctx context.Context, request generated.ManageConversationRequestObject) (generated.ManageConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", request.ConversationId)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	adminID := str(fields, "admin_id")
	if _, found, err := one[admin](ctx, s.st(), "admins", adminID); err != nil {
		return nil, err
	} else if !found {
		return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "admin_id must be a teammate of this workspace")}, nil
	}
	now := s.now()
	p := part{ConversationID: c.ID, AuthorType: "admin", AuthorID: adminID, Body: str(fields, "body"), CreatedAt: now}
	switch str(fields, "message_type") {
	case "close":
		p.PartType, c.State, c.SnoozedUntil = "close", "closed", 0
	case "open":
		p.PartType, c.State, c.SnoozedUntil = "open", "open", 0
	case "snoozed":
		until := int64(num(fields, "snoozed_until"))
		if until <= now {
			return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "snoozed_until must be in the future")}, nil
		}
		p.PartType, c.State, c.SnoozedUntil = "snoozed", "snoozed", until
	case "assignment":
		assignee := str(fields, "assignee_id")
		p.PartType, p.AssignedToID = "assignment", assignee
		switch {
		case assignee == "0" || assignee == "":
			c.AdminAssigneeID = ""
		case str(fields, "type") == "team":
			if !containsTeam(ctx, s, assignee) {
				return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "assignee_id is not a team")}, nil
			}
			c.TeamAssigneeID = assignee
		default:
			if _, found, err := one[admin](ctx, s.st(), "admins", assignee); err != nil {
				return nil, err
			} else if !found {
				return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "assignee_id is not a teammate")}, nil
			}
			c.AdminAssigneeID = assignee
		}
	default:
		return raw{status: http.StatusBadRequest, body: errorList("parameter_invalid", "message_type must be close, open, snoozed or assignment")}, nil
	}
	if _, err := s.addPart(ctx, p); err != nil {
		return nil, err
	}
	c.UpdatedAt = now
	if err := s.st().putConversation(ctx, c); err != nil {
		return nil, err
	}
	return s.showConversation(ctx, c.ID)
}

func containsTeam(ctx context.Context, s *server, id string) bool {
	_, found, _ := one[team](ctx, s.st(), "teams", id)
	return found
}

func (s *server) AttachTagToConversation(ctx context.Context, request generated.AttachTagToConversationRequestObject) (generated.AttachTagToConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", request.ConversationId)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	t, found, err := one[tag](ctx, s.st(), "tags", str(fields, "id"))
	if err != nil {
		return nil, err
	}
	if !found {
		return raw{status: http.StatusNotFound, body: errorList("tag_not_found", "Tag not found")}, nil
	}
	if !contains(c.TagIDs, t.ID) {
		c.TagIDs = append(c.TagIDs, t.ID)
		c.UpdatedAt = s.now()
		if err := s.st().putConversation(ctx, c); err != nil {
			return nil, err
		}
	}
	return ok(map[string]any{"type": "tag", "id": t.ID, "name": t.Name}), nil
}

func (s *server) DetachTagFromConversation(ctx context.Context, request generated.DetachTagFromConversationRequestObject) (generated.DetachTagFromConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), "conversations", request.ConversationId)
	if err != nil || !found {
		return notFound(), err
	}
	t, found, err := one[tag](ctx, s.st(), "tags", request.TagId)
	if err != nil {
		return nil, err
	}
	if !found {
		return raw{status: http.StatusNotFound, body: errorList("tag_not_found", "Tag not found")}, nil
	}
	var kept []string
	for _, id := range c.TagIDs {
		if id != t.ID {
			kept = append(kept, id)
		}
	}
	c.TagIDs = kept
	c.UpdatedAt = s.now()
	if err := s.st().putConversation(ctx, c); err != nil {
		return nil, err
	}
	return ok(map[string]any{"type": "tag", "id": t.ID, "name": t.Name}), nil
}

// ---------------------------------------------------------------- help center

func (s *server) ListAllCollections(ctx context.Context, _ generated.ListAllCollectionsRequestObject) (generated.ListAllCollectionsResponseObject, error) {
	collections, err := rows[collection](ctx, s.st(), "collections", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for i, c := range collections {
		items = append(items, map[string]any{"id": c.ID, "workspace_id": "fabricate", "name": c.Name, "description": emptyNil(c.Description),
			"url": "https://help.example/en/collections/" + c.ID, "order": i + 1, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
			"icon": "book", "parent_id": nil, "help_center_id": 1, "default_locale": "en"})
	}
	return ok(numberPage("data", items, query(ctx))), nil
}

func (s *server) ListArticles(ctx context.Context, _ generated.ListArticlesRequestObject) (generated.ListArticlesResponseObject, error) {
	articles, err := rows[article](ctx, s.st(), "articles", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, a := range articles {
		items = append(items, articleJSON(a))
	}
	return ok(numberPage("data", items, query(ctx))), nil
}

func (s *server) RetrieveArticle(ctx context.Context, request generated.RetrieveArticleRequestObject) (generated.RetrieveArticleResponseObject, error) {
	a, found, err := one[article](ctx, s.st(), "articles", fmt.Sprint(request.ArticleId))
	if err != nil || !found {
		return notFound(), err
	}
	return ok(articleJSON(a)), nil
}

// SearchArticles matches every word of phrase (whole words, plurals
// folded) against title, description and body; state defaults to all.
func (s *server) SearchArticles(ctx context.Context, _ generated.SearchArticlesRequestObject) (generated.SearchArticlesResponseObject, error) {
	q := query(ctx)
	phrase := strings.TrimSpace(q.Get("phrase"))
	articles, err := rows[article](ctx, s.st(), "articles", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	type hit struct {
		a     article
		score int
	}
	var hits []hit
	for _, a := range articles {
		if state := q.Get("state"); state != "" && state != "all" && state != a.State {
			continue
		}
		score := 1
		if phrase != "" {
			score = phraseScore(phrase, a.Title+" "+a.Title+" "+a.Description+" "+stripHTML(a.Body))
		}
		if score > 0 {
			hits = append(hits, hit{a, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	list := []any{}
	for _, h := range hits {
		list = append(list, articleJSON(h.a))
	}
	page := numberPage("data", list, q)
	page["data"] = map[string]any{"articles": page["data"], "highlights": []any{}}
	return ok(page), nil
}

func (s *server) ListInternalArticles(ctx context.Context, _ generated.ListInternalArticlesRequestObject) (generated.ListInternalArticlesResponseObject, error) {
	articles, err := rows[internalArticle](ctx, s.st(), "internal_articles", "ORDER BY id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, a := range articles {
		items = append(items, internalArticleJSON(a))
	}
	return ok(numberPage("data", items, query(ctx))), nil
}

func (s *server) RetrieveInternalArticle(ctx context.Context, request generated.RetrieveInternalArticleRequestObject) (generated.RetrieveInternalArticleResponseObject, error) {
	a, found, err := one[internalArticle](ctx, s.st(), "internal_articles", fmt.Sprint(request.InternalArticleId))
	if err != nil || !found {
		return notFound(), err
	}
	return ok(internalArticleJSON(a)), nil
}

// ---------------------------------------------------------------- search filters

// matchFilter evaluates an Intercom search query: a single filter
// {field, operator, value} or a nested {operator: AND|OR, value: [...]}.
func matchFilter(filter map[string]any, field func(string) []any) (bool, error) {
	op := strings.ToUpper(str(filter, "operator"))
	if op == "AND" || op == "OR" {
		list, _ := filter["value"].([]any)
		if len(list) == 0 {
			return false, fmt.Errorf("%s needs a list of filters", op)
		}
		for _, item := range list {
			sub, _ := item.(map[string]any)
			matched, err := matchFilter(sub, field)
			if err != nil {
				return false, err
			}
			if op == "AND" && !matched {
				return false, nil
			}
			if op == "OR" && matched {
				return true, nil
			}
		}
		return op == "AND", nil
	}
	name := str(filter, "field")
	if name == "" {
		return false, fmt.Errorf("a filter needs field, operator and value")
	}
	have := field(name)
	want := filter["value"]
	anyHave := func(test func(any) bool) bool {
		for _, h := range have {
			if test(h) {
				return true
			}
		}
		return false
	}
	text := func(v any) string { return strings.ToLower(fmt.Sprint(v)) }
	switch op {
	case "=":
		return anyHave(func(h any) bool { return equal(h, want) }), nil
	case "!=":
		return !anyHave(func(h any) bool { return equal(h, want) }), nil
	case "IN", "NIN":
		list, _ := want.([]any)
		in := anyHave(func(h any) bool {
			for _, w := range list {
				if equal(h, w) {
					return true
				}
			}
			return false
		})
		return in == (op == "IN"), nil
	case ">", "<":
		return anyHave(func(h any) bool {
			a, errA := strconv.ParseFloat(fmt.Sprint(h), 64)
			b, errB := strconv.ParseFloat(fmt.Sprint(want), 64)
			if errA != nil || errB != nil {
				return false
			}
			return (op == ">" && a > b) || (op == "<" && a < b)
		}), nil
	case "~":
		return anyHave(func(h any) bool { return strings.Contains(text(h), text(want)) }), nil
	case "!~":
		return !anyHave(func(h any) bool { return strings.Contains(text(h), text(want)) }), nil
	case "^":
		return anyHave(func(h any) bool { return strings.HasPrefix(text(h), text(want)) }), nil
	case "$":
		return anyHave(func(h any) bool { return strings.HasSuffix(text(h), text(want)) }), nil
	}
	return false, fmt.Errorf("operator %q is not supported", op)
}

func equal(a, b any) bool {
	if fa, errA := strconv.ParseFloat(fmt.Sprint(a), 64); errA == nil {
		if fb, errB := strconv.ParseFloat(fmt.Sprint(b), 64); errB == nil {
			return fa == fb
		}
	}
	return strings.EqualFold(fmt.Sprint(a), fmt.Sprint(b))
}

func phraseScore(phrase, text string) int {
	words := splitWords(strings.ToLower(text))
	total := 0
	for _, want := range strings.Fields(strings.ToLower(phrase)) {
		want = strings.Trim(want, `".,;:!?`)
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

func splitWords(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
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

// ---------------------------------------------------------------- wire shapes

func adminJSON(a admin) map[string]any {
	return map[string]any{"type": "admin", "id": a.ID, "name": a.Name, "email": a.Email, "email_verified": true,
		"job_title": nil, "away_mode_enabled": false, "away_mode_reassign": false, "has_inbox_seat": true,
		"team_ids": idsAsNumbers(a.TeamIDs), "avatar": map[string]any{"type": "avatar", "image_url": nil}}
}

func contactJSON(c contact) map[string]any {
	list := func(kind string) map[string]any {
		return map[string]any{"type": "list", "data": []any{}, "url": "/contacts/" + c.ID + "/" + kind, "total_count": 0, "has_more": false}
	}
	return map[string]any{
		"type": "contact", "id": c.ID, "workspace_id": "fabricate", "external_id": emptyNil(c.ExternalID), "role": orDefault(c.Role, "user"),
		"email": c.Email, "email_domain": domainOf(c.Email), "phone": emptyNil(c.Phone), "name": emptyNil(c.Name), "owner_id": nil,
		"has_hard_bounced": false, "marked_email_as_spam": false, "unsubscribed_from_emails": false,
		"created_at": c.CreatedAt, "updated_at": c.UpdatedAt, "signed_up_at": c.CreatedAt, "last_seen_at": nil,
		"custom_attributes": nonNilMap(c.CustomAttributes), "avatar": nil,
		"tags": list("tags"), "notes": list("notes"), "companies": list("companies"),
		"location":        map[string]any{"type": "location", "country": nil, "region": nil, "city": nil},
		"social_profiles": map[string]any{"type": "list", "data": []any{}},
	}
}

func (w *world) author(p part) map[string]any {
	if p.AuthorType == "user" {
		c := w.contacts[p.AuthorID]
		return map[string]any{"type": "user", "id": c.ID, "name": emptyNil(c.Name), "email": c.Email}
	}
	a := w.admins[p.AuthorID]
	return map[string]any{"type": orDefault(p.AuthorType, "admin"), "id": a.ID, "name": a.Name, "email": a.Email}
}

func (w *world) conversationJSON(c conversation, withParts bool) map[string]any {
	src, rest := w.source(c)
	tags := []any{}
	for _, id := range c.TagIDs {
		t := w.tags[id]
		tags = append(tags, map[string]any{"type": "tag", "id": t.ID, "name": t.Name})
	}
	contact := w.contacts[c.ContactID]
	var snoozed any
	if c.SnoozedUntil > 0 {
		snoozed = c.SnoozedUntil
	}
	out := map[string]any{
		"type": "conversation", "id": c.ID, "title": emptyNil(c.Title), "created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
		"waiting_since": nil, "snoozed_until": snoozed, "open": c.State != "closed", "state": c.State, "read": c.Read,
		"priority": priority(c.Priority), "admin_assignee_id": numberOrNil(c.AdminAssigneeID), "team_assignee_id": emptyNil(c.TeamAssigneeID),
		"tags": map[string]any{"type": "tag.list", "tags": tags}, "conversation_rating": nil,
		"source": map[string]any{"type": "conversation", "id": src.ID, "delivered_as": "customer_initiated", "subject": c.Title,
			"body": src.Body, "author": w.author(src), "attachments": []any{}, "url": nil, "redacted": false},
		"contacts":          map[string]any{"type": "contact.list", "contacts": []any{map[string]any{"type": "contact", "id": contact.ID, "external_id": emptyNil(contact.ExternalID)}}},
		"teammates":         map[string]any{"type": "admin.list", "teammates": []any{}},
		"custom_attributes": map[string]any{}, "first_contact_reply": nil, "sla_applied": nil, "statistics": nil,
		"linked_objects": map[string]any{"type": "list", "data": []any{}, "total_count": 0, "has_more": false}, "ai_agent_participated": false,
	}
	if withParts {
		parts := []any{}
		for _, p := range rest {
			var assigned any
			if p.AssignedToID != "" {
				assigned = map[string]any{"type": "admin", "id": p.AssignedToID}
			}
			parts = append(parts, map[string]any{"type": "conversation_part", "id": p.ID, "part_type": orDefault(p.PartType, "comment"),
				"body": emptyNil(p.Body), "created_at": p.CreatedAt, "updated_at": p.CreatedAt, "notified_at": p.CreatedAt,
				"assigned_to": assigned, "author": w.author(p), "attachments": []any{}, "external_id": nil, "redacted": false})
		}
		out["conversation_parts"] = map[string]any{"type": "conversation_part.list", "conversation_parts": parts, "total_count": len(parts)}
	}
	return out
}

func articleJSON(a article) map[string]any {
	var parent, parents any = nil, []any{}
	if a.ParentID != "" {
		parent, parents = a.ParentID, []any{a.ParentID}
	}
	return map[string]any{"type": "article", "id": a.ID, "workspace_id": "fabricate", "title": a.Title, "description": emptyNil(a.Description),
		"body": a.Body, "author_id": numberOrNil(a.AuthorID), "state": a.State, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
		"url": "https://help.example/en/articles/" + a.ID, "parent_id": parent, "parent_ids": parents, "parent_type": "collection",
		"default_locale": "en", "translated_content": nil}
}

func internalArticleJSON(a internalArticle) map[string]any {
	return map[string]any{"type": "internal_article", "id": a.ID, "title": a.Title, "body": a.Body, "author_id": numberOrNil(a.AuthorID),
		"owner_id": numberOrNil(orDefault(a.OwnerID, a.AuthorID)), "created_at": a.CreatedAt, "updated_at": a.UpdatedAt, "locale": "en"}
}

// ---------------------------------------------------------------- paging and helpers

func paging(fields map[string]any) (perPage, after string) {
	p, _ := fields["pagination"].(map[string]any)
	return str(p, "per_page"), str(p, "starting_after")
}

// cursorPage answers Intercom's cursor paging: per_page (default 20, max
// 150) and an opaque starting_after.
func cursorPage(kind, key string, items []any, perPageText, after string) map[string]any {
	if items == nil {
		items = []any{}
	}
	perPage := min(max(atoi(perPageText, 20), 1), 150)
	start := 0
	if after != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(after); err == nil {
			start = min(max(atoi(string(raw), 0), 0), len(items))
		}
	}
	end := min(start+perPage, len(items))
	totalPages := (len(items) + perPage - 1) / perPage
	pages := map[string]any{"type": "pages", "page": start/perPage + 1, "per_page": perPage, "total_pages": totalPages}
	if end < len(items) {
		pages["next"] = map[string]any{"per_page": perPage, "starting_after": base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))}
	}
	return map[string]any{"type": kind, key: items[start:end], "total_count": len(items), "pages": pages}
}

// numberPage answers the page/per_page paging of the help center lists.
func numberPage(key string, items []any, q url.Values) map[string]any {
	perPage := min(max(atoi(q.Get("per_page"), 50), 1), 250)
	page := max(atoi(q.Get("page"), 1), 1)
	start := min((page-1)*perPage, len(items))
	end := min(start+perPage, len(items))
	pages := map[string]any{"type": "pages", "page": page, "per_page": perPage, "total_pages": (len(items) + perPage - 1) / perPage}
	if end < len(items) {
		pages["next"] = fmt.Sprintf("https://api.intercom.io/?page=%d&per_page=%d", page+1, perPage)
	}
	return map[string]any{"type": "list", key: items[start:end], "total_count": len(items), "pages": pages}
}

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
	return raw{status: http.StatusNotFound, body: errorList("not_found", "Resource Not Found")}
}
func errorList(code, message string) map[string]any {
	return map[string]any{"type": "error.list", "request_id": "fabricate", "errors": []any{map[string]any{"code": code, "message": message}}}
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
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func num(m map[string]any, key string) float64 {
	f, _ := strconv.ParseFloat(str(m, key), 64)
	return f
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

func orZero(value string) string { return orDefault(value, "0") }

func emptyNil(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func numberOrNil(value string) any {
	if value == "" {
		return nil
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return n
	}
	return value
}

func idsAsNumbers(ids []string) []any {
	out := []any{}
	for _, id := range ids {
		out = append(out, numberOrNil(id))
	}
	return out
}

func priority(p string) string {
	if p == "priority" {
		return "priority"
	}
	return "not_priority"
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func domainOf(email string) any {
	if _, domain, ok := strings.Cut(email, "@"); ok {
		return domain
	}
	return nil
}

// contactID derives Intercom's 24-hex-digit contact ids deterministically.
func contactID(seed string) string {
	sum := uint64(1469598103934665603)
	for _, b := range []byte(seed) {
		sum = (sum ^ uint64(b)) * 1099511628211
	}
	return fmt.Sprintf("%016x%08x", sum, uint32(sum>>13))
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
	return strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&#39;", "'", "&quot;", `"`).Replace(out.String())
}
