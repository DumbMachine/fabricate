package helpscout

import (
	"bytes"
	"context"
	"database/sql"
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
	"github.com/dumbmachine/fabricate/resources/helpscout/generated"
	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"
)

type server struct {
	db      *sql.DB
	clock   httpresource.Clock
	token   string
	handler http.Handler
}

var _ generated.StrictServerInterface = (*server)(nil)

func newServer(ctx context.Context, dependencies httpresource.ServerDependencies) (*server, error) {
	if dependencies.DB == nil || dependencies.Clock == nil || dependencies.IDs == nil || dependencies.Secrets == nil {
		return nil, fmt.Errorf("helpscout: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil || token == "" {
		return nil, fmt.Errorf("helpscout: synthetic token: %v", err)
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("helpscout: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock, token: token}
	strict := generated.NewStrictHandlerWithOptions(impl, nil, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusBadRequest, badRequestBody("", err.Error()))
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"logRef": "fabricate", "message": err.Error()})
		},
	})
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody: true,
			AuthenticationFunc: func(_ context.Context, input *openapi3filter.AuthenticationInput) error {
				if input.RequestValidationInput.Request.Header.Get("Authorization") != "Bearer "+token {
					return input.NewError(fmt.Errorf("invalid token"))
				}
				return nil
			},
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			if opts.StatusCode == http.StatusUnauthorized || opts.StatusCode == http.StatusForbidden {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_token", "error_description": "The access token is invalid or has expired"})
				return
			}
			writeJSON(w, http.StatusBadRequest, badRequestBody("", err.Error()))
		},
	})
	impl.handler = impl.withTokenEndpoint(withRequest(validator(generated.Handler(strict))))
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// withTokenEndpoint answers Help Scout's OAuth token endpoint on the API host:
// the client credentials grant (an app's id and secret) and refresh tokens
// both return the sandbox token, valid for two days as Help Scout's are.
func (s *server) withTokenEndpoint(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/oauth2/token" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "invalid_request"})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		values, _ := url.ParseQuery(string(raw))
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var fields map[string]string
			_ = json.Unmarshal(raw, &fields)
			values = url.Values{}
			for k, v := range fields {
				values.Set(k, v)
			}
		}
		switch {
		case values.Get("grant_type") == "client_credentials" && values.Get("client_id") != "" && values.Get("client_secret") != "",
			values.Get("grant_type") == "refresh_token" && values.Get("refresh_token") != "":
			writeJSON(w, http.StatusOK, map[string]any{"token_type": "bearer", "access_token": s.token, "expires_in": 172800})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "error_description": "client_id, client_secret and grant_type=client_credentials are required"})
		}
	})
}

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
				writeJSON(w, http.StatusBadRequest, badRequestBody("", err.Error()))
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

func (s *server) currentUser(ctx context.Context) (user, error) {
	id, err := s.st().meta(ctx, "currentUserId")
	if err != nil {
		return user{}, err
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	u, _, err := one[user](ctx, s.st(), kindUser, n)
	return u, err
}

// ---------------------------------------------------------------- world

type world struct {
	users     map[int64]user
	customers map[int64]customer
	tags      map[int64]tagRow
	threads   map[int64][]thread
}

func (s *server) world(ctx context.Context) (*world, error) {
	st := s.st()
	w := &world{users: map[int64]user{}, customers: map[int64]customer{}, tags: map[int64]tagRow{}, threads: map[int64][]thread{}}
	users, err := all[user](ctx, st, kindUser, "id")
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		w.users[u.ID] = u
	}
	customers, err := all[customer](ctx, st, kindCustomer, "id")
	if err != nil {
		return nil, err
	}
	for _, c := range customers {
		w.customers[c.ID] = c
	}
	tags, err := all[tagRow](ctx, st, kindTag, "id")
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		w.tags[t.ID] = t
	}
	threads, err := all[thread](ctx, st, kindThread, "seq")
	if err != nil {
		return nil, err
	}
	for _, t := range threads {
		w.threads[t.ConversationID] = append(w.threads[t.ConversationID], t)
	}
	return w, nil
}

// ---------------------------------------------------------------- users, mailboxes, tags

func (s *server) GetCurrentUser(ctx context.Context, _ generated.GetCurrentUserRequestObject) (generated.GetCurrentUserResponseObject, error) {
	u, err := s.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	return ok(userJSON(u)), nil
}

func (s *server) ListMailboxes(ctx context.Context, _ generated.ListMailboxesRequestObject) (generated.ListMailboxesResponseObject, error) {
	boxes, err := all[mailbox](ctx, s.st(), kindMailbox, "id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, m := range boxes {
		items = append(items, map[string]any{"id": m.ID, "name": m.Name, "slug": slug(m.Name), "email": m.Email,
			"createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-01T00:00:00Z",
			"_links": map[string]any{"self": link(fmt.Sprintf("/v2/mailboxes/%d", m.ID))}})
	}
	return ok(halPage("mailboxes", items, query(ctx).Get("page"), 50, "/v2/mailboxes")), nil
}

func (s *server) ListTags(ctx context.Context, _ generated.ListTagsRequestObject) (generated.ListTagsResponseObject, error) {
	tags, err := all[tagRow](ctx, s.st(), kindTag, "id")
	if err != nil {
		return nil, err
	}
	conversations, err := all[conversation](ctx, s.st(), kindConversation, "id")
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, t := range tags {
		count := 0
		for _, c := range conversations {
			if containsID(c.TagIDs, t.ID) {
				count++
			}
		}
		items = append(items, map[string]any{"id": t.ID, "slug": slug(t.Name), "name": t.Name, "color": orDefault(t.Color, "#929499"),
			"createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-01T00:00:00Z", "ticketCount": count})
	}
	return ok(halPage("tags", items, query(ctx).Get("page"), 50, "/v2/tags")), nil
}

// ---------------------------------------------------------------- conversations

func (s *server) ListConversations(ctx context.Context, _ generated.ListConversationsRequestObject) (generated.ListConversationsResponseObject, error) {
	q := query(ctx)
	conversations, err := all[conversation](ctx, s.st(), kindConversation, "id")
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx)
	if err != nil {
		return nil, err
	}
	var search *node
	if text := strings.TrimSpace(q.Get("query")); text != "" {
		parsed, err := parseSearch(text)
		if err != nil {
			return raw{status: http.StatusBadRequest, body: badRequestBody("query", err.Error())}, nil
		}
		search = parsed
	}
	status := orDefault(q.Get("status"), "active")
	mailboxes := splitInts(q.Get("mailbox"))
	tagNames := splitList(q.Get("tag"))
	var kept []conversation
	for _, c := range conversations {
		if status != "all" && !containsString(splitList(status), c.Status) {
			continue
		}
		if len(mailboxes) > 0 && !containsID(mailboxes, c.MailboxID) {
			continue
		}
		if a := q.Get("assigned_to"); a != "" && strconv.FormatInt(c.AssigneeID, 10) != a {
			continue
		}
		if n := q.Get("number"); n != "" && strconv.FormatInt(c.Number, 10) != n {
			continue
		}
		if since := q.Get("modifiedSince"); since != "" && c.UpdatedAt < since {
			continue
		}
		if len(tagNames) > 0 {
			matched := false
			for _, id := range c.TagIDs {
				if containsFold(tagNames, w.tags[id].Name) {
					matched = true
				}
			}
			if !matched {
				continue
			}
		}
		if search != nil && !search.eval(w.searchFields(c)) {
			continue
		}
		kept = append(kept, c)
	}
	field, order := orDefault(q.Get("sortField"), "createdAt"), orDefault(q.Get("sortOrder"), "desc")
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := sortKey(kept[i], field), sortKey(kept[j], field)
		if order == "asc" {
			return a < b
		}
		return a > b
	})
	embed := q.Get("embed") == "threads"
	items := make([]any, 0, len(kept))
	for _, c := range kept {
		items = append(items, w.conversationJSON(c, embed))
	}
	return ok(halPage("conversations", items, q.Get("page"), 25, "/v2/conversations")), nil
}

func sortKey(c conversation, field string) string {
	switch field {
	case "modifiedAt":
		return c.UpdatedAt
	case "number":
		return fmt.Sprintf("%012d", c.Number)
	case "status":
		return c.Status
	case "subject":
		return strings.ToLower(c.Subject)
	}
	return c.CreatedAt
}

func (s *server) GetConversation(ctx context.Context, request generated.GetConversationRequestObject) (generated.GetConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	w, err := s.world(ctx)
	if err != nil {
		return nil, err
	}
	return ok(w.conversationJSON(c, query(ctx).Get("embed") == "threads")), nil
}

func (s *server) ListThreads(ctx context.Context, request generated.ListThreadsRequestObject) (generated.ListThreadsResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	w, err := s.world(ctx)
	if err != nil {
		return nil, err
	}
	threads := w.threads[c.ID]
	items := []any{}
	for i := len(threads) - 1; i >= 0; i-- {
		items = append(items, w.threadJSON(threads[i]))
	}
	return ok(halPage("threads", items, query(ctx).Get("page"), 50, fmt.Sprintf("/v2/conversations/%d/threads", c.ID))), nil
}

func (s *server) CreateConversation(ctx context.Context, _ generated.CreateConversationRequestObject) (generated.CreateConversationResponseObject, error) {
	fields := body(ctx)
	var missing []string
	for _, key := range []string{"subject", "customer", "mailboxId", "type", "status", "threads"} {
		if _, present := fields[key]; !present {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return raw{status: http.StatusBadRequest, body: badRequestBody(missing[0], "may not be null")}, nil
	}
	mailboxID := int64(num(fields, "mailboxId"))
	if _, found, err := one[mailbox](ctx, s.st(), kindMailbox, mailboxID); err != nil {
		return nil, err
	} else if !found {
		return raw{status: http.StatusBadRequest, body: badRequestBody("mailboxId", "Invalid mailbox")}, nil
	}
	status := str(fields, "status")
	if !validStatus(status) {
		return raw{status: http.StatusBadRequest, body: badRequestBody("status", "must be one of active, pending, closed, spam")}, nil
	}
	cust, problem, err := s.resolveCustomer(ctx, fields["customer"])
	if err != nil || problem != nil {
		return orRaw(problem), err
	}
	threadsIn, _ := fields["threads"].([]any)
	if len(threadsIn) == 0 {
		return raw{status: http.StatusBadRequest, body: badRequestBody("threads", "must contain at least one thread")}, nil
	}
	id, err := s.st().nextID(ctx, kindConversation, 2000000)
	if err != nil {
		return nil, err
	}
	var number sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max(json_extract(body, '$.number')) FROM records WHERE kind=?", kindConversation).Scan(&number); err != nil {
		return nil, err
	}
	now := s.now()
	c := conversation{ID: id, Number: max(number.Int64+1, 1), MailboxID: mailboxID, Subject: str(fields, "subject"), Status: status,
		Type: str(fields, "type"), CustomerID: cust.ID, TagIDs: nil, CreatedAt: now, UpdatedAt: now}
	if assignee := int64(num(fields, "assignTo")); assignee != 0 {
		c.AssigneeID = assignee
	}
	if tags := strList(fields["tags"]); len(tags) > 0 {
		if c.TagIDs, err = s.tagIDs(ctx, tags); err != nil {
			return nil, err
		}
	}
	if err := s.st().save(ctx, kindConversation, id, mailboxID, c); err != nil {
		return nil, err
	}
	me, err := s.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	for _, raw := range threadsIn {
		t, _ := raw.(map[string]any)
		th := thread{ConversationID: id, Type: orDefault(str(t, "type"), "customer"), Body: str(t, "text"), CreatedAt: now}
		if th.Type == "customer" {
			th.AuthorType, th.AuthorID = "customer", cust.ID
		} else {
			th.AuthorType, th.AuthorID = "user", me.ID
		}
		if _, err := s.addThread(ctx, th); err != nil {
			return nil, err
		}
	}
	return created(id, fmt.Sprintf("https://api.helpscout.net/v2/conversations/%d", id)), nil
}

func (s *server) resolveCustomer(ctx context.Context, value any) (customer, *raw, error) {
	fields, _ := value.(map[string]any)
	if id := int64(num(fields, "id")); id != 0 {
		c, found, err := one[customer](ctx, s.st(), kindCustomer, id)
		if err != nil {
			return customer{}, nil, err
		}
		if !found {
			r := raw{status: http.StatusBadRequest, body: badRequestBody("customer.id", "Invalid customer")}
			return customer{}, &r, nil
		}
		return c, nil, nil
	}
	email := strings.TrimSpace(str(fields, "email"))
	if email == "" {
		r := raw{status: http.StatusBadRequest, body: badRequestBody("customer", "id or email is required")}
		return customer{}, &r, nil
	}
	customers, err := all[customer](ctx, s.st(), kindCustomer, "id")
	if err != nil {
		return customer{}, nil, err
	}
	for _, c := range customers {
		if containsFold(c.Emails, email) {
			return c, nil, nil
		}
	}
	id, err := s.st().nextID(ctx, kindCustomer, 500000)
	if err != nil {
		return customer{}, nil, err
	}
	now := s.now()
	c := customer{ID: id, FirstName: str(fields, "firstName"), LastName: str(fields, "lastName"), Emails: []string{email}, CreatedAt: now, UpdatedAt: now}
	return c, nil, s.st().save(ctx, kindCustomer, id, 0, c)
}

func (s *server) tagIDs(ctx context.Context, names []string) ([]int64, error) {
	tags, err := all[tagRow](ctx, s.st(), kindTag, "id")
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, name := range names {
		name = strings.TrimSpace(strings.ToLower(name))
		if name == "" {
			continue
		}
		var id int64
		for _, t := range tags {
			if strings.EqualFold(t.Name, name) {
				id = t.ID
			}
		}
		if id == 0 {
			if id, err = s.st().nextID(ctx, kindTag, 9000); err != nil {
				return nil, err
			}
			t := tagRow{ID: id, Name: name}
			if err := s.st().save(ctx, kindTag, id, 0, t); err != nil {
				return nil, err
			}
			tags = append(tags, t)
		}
		if !containsID(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *server) addThread(ctx context.Context, th thread) (int64, error) {
	id, err := s.st().nextID(ctx, kindThread, 3000000)
	if err != nil {
		return 0, err
	}
	th.ID = id
	return id, s.st().save(ctx, kindThread, id, th.ConversationID, th)
}

// ReplyConversation adds a reply to the customer. Help Scout requires the
// customer it goes to; status optionally changes the conversation's status.
func (s *server) ReplyConversation(ctx context.Context, request generated.ReplyConversationRequestObject) (generated.ReplyConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	if _, present := fields["customer"]; !present {
		return raw{status: http.StatusBadRequest, body: badRequestBody("customer", "may not be null")}, nil
	}
	if strings.TrimSpace(str(fields, "text")) == "" {
		return raw{status: http.StatusBadRequest, body: badRequestBody("text", "may not be empty")}, nil
	}
	cust, problem, err := s.resolveCustomer(ctx, fields["customer"])
	if err != nil || problem != nil {
		return orRaw(problem), err
	}
	_ = cust
	return s.writeThread(ctx, c, fields, "reply")
}

func (s *server) AddNote(ctx context.Context, request generated.AddNoteRequestObject) (generated.AddNoteResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	if strings.TrimSpace(str(fields, "text")) == "" {
		return raw{status: http.StatusBadRequest, body: badRequestBody("text", "may not be empty")}, nil
	}
	return s.writeThread(ctx, c, fields, "note")
}

func (s *server) writeThread(ctx context.Context, c conversation, fields map[string]any, kind string) (raw, error) {
	if status := str(fields, "status"); status != "" {
		if !validStatus(status) {
			return raw{status: http.StatusBadRequest, body: badRequestBody("status", "must be one of active, pending, closed, spam")}, nil
		}
		c.Status = status
	}
	authorID := int64(num(fields, "user"))
	if authorID == 0 {
		me, err := s.currentUser(ctx)
		if err != nil {
			return raw{}, err
		}
		authorID = me.ID
	} else if _, found, _ := one[user](ctx, s.st(), kindUser, authorID); !found {
		return raw{status: http.StatusBadRequest, body: badRequestBody("user", "Invalid user")}, nil
	}
	draft, _ := fields["draft"].(bool)
	now := s.now()
	id, err := s.addThread(ctx, thread{ConversationID: c.ID, Type: kind, Body: str(fields, "text"), AuthorType: "user", AuthorID: authorID, Draft: draft, CreatedAt: now})
	if err != nil {
		return raw{}, err
	}
	if c.Status == "closed" && c.ClosedAt == "" {
		c.ClosedAt = now
	}
	c.UpdatedAt = now
	if err := s.st().save(ctx, kindConversation, c.ID, c.MailboxID, c); err != nil {
		return raw{}, err
	}
	return created(id, ""), nil
}

// UpdateConversation applies one JSON patch operation.
func (s *server) UpdateConversation(ctx context.Context, request generated.UpdateConversationRequestObject) (generated.UpdateConversationResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	op, path := str(fields, "op"), str(fields, "path")
	switch {
	case op == "replace" && path == "/status":
		status := str(fields, "value")
		if !validStatus(status) {
			return raw{status: http.StatusBadRequest, body: badRequestBody("value", "must be one of active, pending, closed, spam")}, nil
		}
		c.Status = status
		if status == "closed" {
			c.ClosedAt = s.now()
		}
	case op == "replace" && path == "/assignTo":
		id := int64(num(fields, "value"))
		if _, found, _ := one[user](ctx, s.st(), kindUser, id); !found {
			return raw{status: http.StatusBadRequest, body: badRequestBody("value", "Invalid user")}, nil
		}
		c.AssigneeID = id
	case op == "remove" && path == "/assignTo":
		c.AssigneeID = 0
	case op == "replace" && path == "/subject":
		if strings.TrimSpace(str(fields, "value")) == "" {
			return raw{status: http.StatusBadRequest, body: badRequestBody("value", "may not be empty")}, nil
		}
		c.Subject = str(fields, "value")
	case op == "move" && path == "/mailboxId", op == "replace" && path == "/mailboxId":
		id := int64(num(fields, "value"))
		if _, found, _ := one[mailbox](ctx, s.st(), kindMailbox, id); !found {
			return raw{status: http.StatusBadRequest, body: badRequestBody("value", "Invalid mailbox")}, nil
		}
		c.MailboxID = id
	case op == "replace" && path == "/primaryCustomer.id":
		id := int64(num(fields, "value"))
		if _, found, _ := one[customer](ctx, s.st(), kindCustomer, id); !found {
			return raw{status: http.StatusBadRequest, body: badRequestBody("value", "Invalid customer")}, nil
		}
		c.CustomerID = id
	default:
		return raw{status: http.StatusBadRequest, body: badRequestBody("path", fmt.Sprintf("unsupported operation %s %s", op, path))}, nil
	}
	c.UpdatedAt = s.now()
	if err := s.st().save(ctx, kindConversation, c.ID, c.MailboxID, c); err != nil {
		return nil, err
	}
	return raw{status: http.StatusNoContent}, nil
}

func (s *server) SetConversationTags(ctx context.Context, request generated.SetConversationTagsRequestObject) (generated.SetConversationTagsResponseObject, error) {
	c, found, err := one[conversation](ctx, s.st(), kindConversation, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	fields := body(ctx)
	if _, present := fields["tags"]; !present {
		return raw{status: http.StatusBadRequest, body: badRequestBody("tags", "may not be null")}, nil
	}
	if c.TagIDs, err = s.tagIDs(ctx, strList(fields["tags"])); err != nil {
		return nil, err
	}
	c.UpdatedAt = s.now()
	if err := s.st().save(ctx, kindConversation, c.ID, c.MailboxID, c); err != nil {
		return nil, err
	}
	return raw{status: http.StatusNoContent}, nil
}

// ---------------------------------------------------------------- customers and saved replies

func (s *server) ListCustomers(ctx context.Context, _ generated.ListCustomersRequestObject) (generated.ListCustomersResponseObject, error) {
	q := query(ctx)
	customers, err := all[customer](ctx, s.st(), kindCustomer, "id")
	if err != nil {
		return nil, err
	}
	var search *node
	if text := strings.TrimSpace(q.Get("query")); text != "" {
		if search, err = parseSearch(text); err != nil {
			return raw{status: http.StatusBadRequest, body: badRequestBody("query", err.Error())}, nil
		}
	}
	items := []any{}
	for _, c := range customers {
		if search != nil && !search.eval(customerFields(c)) {
			continue
		}
		items = append(items, customerJSON(c))
	}
	return ok(halPage("customers", items, q.Get("page"), 50, "/v2/customers")), nil
}

func (s *server) GetCustomer(ctx context.Context, request generated.GetCustomerRequestObject) (generated.GetCustomerResponseObject, error) {
	c, found, err := one[customer](ctx, s.st(), kindCustomer, request.Id)
	if err != nil || !found {
		return notFound(), err
	}
	return ok(customerJSON(c)), nil
}

func (s *server) ListSavedReplies(ctx context.Context, request generated.ListSavedRepliesRequestObject) (generated.ListSavedRepliesResponseObject, error) {
	if _, found, err := one[mailbox](ctx, s.st(), kindMailbox, request.Id); err != nil || !found {
		return notFound(), err
	}
	replies, err := children[savedReply](ctx, s.st(), kindSavedReply, request.Id)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, r := range replies {
		preview := stripHTML(r.Text)
		if len([]rune(preview)) > 120 {
			preview = string([]rune(preview)[:120])
		}
		items = append(items, map[string]any{"id": r.ID, "name": r.Name, "preview": preview})
	}
	return ok(items), nil
}

func (s *server) GetSavedReply(ctx context.Context, request generated.GetSavedReplyRequestObject) (generated.GetSavedReplyResponseObject, error) {
	r, found, err := one[savedReply](ctx, s.st(), kindSavedReply, request.ReplyId)
	if err != nil || !found || r.MailboxID != request.Id {
		return notFound(), err
	}
	return ok(map[string]any{"id": r.ID, "name": r.Name, "text": r.Text, "chatText": nil}), nil
}

// ---------------------------------------------------------------- search language

// node is a parsed Help Scout search: field:"value" or field:value terms,
// bare words and "phrases" (matched against everything), AND, OR, NOT and
// parentheses. A * at either end of a value is a wildcard.
type node struct {
	op          string // and, or, not, term
	left, right *node
	field       string
	value       string
}

type searchable map[string][]string // field -> values; "" holds the free text

func parseSearch(text string) (*node, error) {
	tokens, err := lexSearch(text)
	if err != nil {
		return nil, err
	}
	p := &searchParser{tokens: tokens}
	n, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.tokens) {
		return nil, fmt.Errorf("unexpected %q", p.tokens[p.pos])
	}
	return n, nil
}

func lexSearch(text string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		switch {
		case r == '"':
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
	if inQuote {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	return out, nil
}

type searchParser struct {
	tokens []string
	pos    int
}

func (p *searchParser) peek(word string) bool {
	return p.pos < len(p.tokens) && p.tokens[p.pos] == word
}

func (p *searchParser) or() (*node, error) {
	left, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.peek("OR") {
		p.pos++
		right, err := p.and()
		if err != nil {
			return nil, err
		}
		left = &node{op: "or", left: left, right: right}
	}
	return left, nil
}

// Adjacent terms without an operator are ANDed, as in Help Scout search.
func (p *searchParser) and() (*node, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.tokens) && !p.peek("OR") && !p.peek(")") {
		if p.peek("AND") {
			p.pos++
		}
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		left = &node{op: "and", left: left, right: right}
	}
	return left, nil
}

func (p *searchParser) unary() (*node, error) {
	if p.peek("NOT") {
		p.pos++
		inner, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &node{op: "not", left: inner}, nil
	}
	if p.pos >= len(p.tokens) {
		return nil, fmt.Errorf("a search term is missing")
	}
	tok := p.tokens[p.pos]
	p.pos++
	if tok == "(" {
		n, err := p.or()
		if err != nil {
			return nil, err
		}
		if !p.peek(")") {
			return nil, fmt.Errorf("a closing parenthesis is missing")
		}
		p.pos++
		return n, nil
	}
	field, value, found := strings.Cut(tok, ":")
	if !found || strings.HasPrefix(tok, `"`) {
		return &node{op: "term", value: strings.Trim(tok, `"`)}, nil
	}
	if value == "" {
		return nil, fmt.Errorf("%s has no value", field)
	}
	return &node{op: "term", field: field, value: strings.Trim(value, `"`)}, nil
}

func (n *node) eval(fields searchable) bool {
	switch n.op {
	case "and":
		return n.left.eval(fields) && n.right.eval(fields)
	case "or":
		return n.left.eval(fields) || n.right.eval(fields)
	case "not":
		return !n.left.eval(fields)
	}
	want := strings.ToLower(n.value)
	prefix := strings.HasSuffix(want, "*")
	suffix := strings.HasPrefix(want, "*")
	want = strings.Trim(want, "*")
	haystack := fields[n.field]
	if n.field == "" {
		haystack = fields[""]
	}
	for _, have := range haystack {
		have = strings.ToLower(have)
		switch {
		case n.field == "" || n.field == "body" || n.field == "subject":
			if containsWords(have, want, prefix) {
				return true
			}
		case prefix && suffix && strings.Contains(have, want), prefix && !suffix && strings.HasPrefix(have, want),
			suffix && !prefix && strings.HasSuffix(have, want), have == want:
			return true
		}
	}
	return false
}

// containsWords matches a phrase as a substring and single words as whole
// words, with plurals folded.
func containsWords(text, want string, prefix bool) bool {
	if strings.Contains(want, " ") {
		return strings.Contains(text, want)
	}
	for _, w := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '@' && r != '.'
	}) {
		w = strings.Trim(w, ".")
		if w == want || prefix && strings.HasPrefix(w, want) || stem(w) == stem(want) && len(stem(want)) > 2 {
			return true
		}
	}
	return false
}

func (w *world) searchFields(c conversation) searchable {
	cust := w.customers[c.CustomerID]
	var bodies []string
	for _, t := range w.threads[c.ID] {
		if t.Type != "note" {
			bodies = append(bodies, stripHTML(t.Body))
		}
	}
	tags := []string{}
	for _, id := range c.TagIDs {
		tags = append(tags, w.tags[id].Name)
	}
	all := strings.Join(append(append([]string{c.Subject, cust.FirstName, cust.LastName}, cust.Emails...), bodies...), "\n")
	return searchable{
		"": {all}, "body": {strings.Join(bodies, "\n")}, "subject": {c.Subject}, "email": cust.Emails, "customerEmail": cust.Emails,
		"firstName": {cust.FirstName}, "lastName": {cust.LastName}, "tag": tags, "status": {c.Status},
		"number": {strconv.FormatInt(c.Number, 10)}, "mailboxId": {strconv.FormatInt(c.MailboxID, 10)},
	}
}

func customerFields(c customer) searchable {
	all := strings.Join(append([]string{c.FirstName, c.LastName, c.Organization}, c.Emails...), "\n")
	return searchable{"": {all}, "email": c.Emails, "firstName": {c.FirstName}, "lastName": {c.LastName},
		"organization": {c.Organization}, "phone": c.Phones}
}

// ---------------------------------------------------------------- wire shapes

func link(path string) map[string]any {
	return map[string]any{"href": "https://api.helpscout.net" + path}
}

func userJSON(u user) map[string]any {
	return map[string]any{"id": u.ID, "firstName": u.FirstName, "lastName": u.LastName, "email": u.Email, "role": orDefault(u.Role, "user"),
		"timezone": "America/New_York", "type": "user", "mention": strings.ToLower(u.FirstName), "initials": initials(u.FirstName, u.LastName),
		"jobTitle": nil, "phone": nil, "alternateEmails": []any{}, "photoUrl": nil, "createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-01T00:00:00Z",
		"_links": map[string]any{"self": link(fmt.Sprintf("/v2/users/%d", u.ID))}}
}

func (w *world) person(kind string, id int64) map[string]any {
	if kind == "user" {
		u := w.users[id]
		return map[string]any{"id": u.ID, "type": "user", "first": u.FirstName, "last": u.LastName, "email": u.Email}
	}
	c := w.customers[id]
	return map[string]any{"id": c.ID, "type": "customer", "first": c.FirstName, "last": c.LastName, "email": firstOf(c.Emails)}
}

func (w *world) conversationJSON(c conversation, embedThreads bool) map[string]any {
	threads := w.threads[c.ID]
	preview := ""
	var waiting any
	for i := len(threads) - 1; i >= 0; i-- {
		if threads[i].Type != "note" && preview == "" {
			preview = stripHTML(threads[i].Body)
		}
		if threads[i].Type == "customer" && waiting == nil {
			waiting = map[string]any{"time": threads[i].CreatedAt, "friendly": "waiting", "latestReplyFrom": "customer"}
		}
	}
	if len([]rune(preview)) > 255 {
		preview = string([]rune(preview)[:255])
	}
	tags := []any{}
	for _, id := range c.TagIDs {
		t := w.tags[id]
		tags = append(tags, map[string]any{"id": t.ID, "tag": t.Name, "color": orDefault(t.Color, "#929499")})
	}
	cust := w.person("customer", c.CustomerID)
	cust["waiting"] = c.Status == "active"
	out := map[string]any{
		"id": c.ID, "number": c.Number, "threads": len(threads), "type": orDefault(c.Type, "email"), "folderId": c.MailboxID*10 + 1,
		"status": c.Status, "state": "published", "subject": c.Subject, "preview": preview, "mailboxId": c.MailboxID,
		"createdBy": w.person("customer", c.CustomerID), "createdAt": c.CreatedAt, "userUpdatedAt": c.UpdatedAt,
		"closedBy": 0, "closedAt": nilIfEmpty(c.ClosedAt), "closedByUser": nil, "customerWaitingSince": waiting,
		"source": map[string]any{"type": "email", "via": "customer"}, "tags": tags, "cc": []any{}, "bcc": []any{},
		"primaryCustomer": cust, "customFields": []any{},
		"_links": map[string]any{"self": link(fmt.Sprintf("/v2/conversations/%d", c.ID)), "threads": link(fmt.Sprintf("/v2/conversations/%d/threads", c.ID))},
	}
	if c.AssigneeID != 0 {
		out["assignee"] = w.person("user", c.AssigneeID)
	}
	if embedThreads {
		list := []any{}
		for i := len(threads) - 1; i >= 0; i-- {
			list = append(list, w.threadJSON(threads[i]))
		}
		out["_embedded"] = map[string]any{"threads": list}
	}
	return out
}

func (w *world) threadJSON(t thread) map[string]any {
	via := "customer"
	if t.AuthorType == "user" {
		via = "user"
	}
	state := "published"
	if t.Draft {
		state = "draft"
	}
	return map[string]any{"id": t.ID, "type": t.Type, "status": "active", "state": state, "body": t.Body,
		"source": map[string]any{"type": "email", "via": via}, "createdBy": w.person(t.AuthorType, t.AuthorID),
		"customer": nil, "assignedTo": nil, "savedReplyId": 0, "to": []any{}, "cc": []any{}, "bcc": []any{},
		"attachments": []any{}, "createdAt": t.CreatedAt, "openedAt": nil,
		"_embedded": map[string]any{"attachments": []any{}}}
}

func customerJSON(c customer) map[string]any {
	emails := []any{}
	for i, e := range c.Emails {
		emails = append(emails, map[string]any{"id": c.ID*10 + int64(i), "value": e, "type": "work"})
	}
	phones := []any{}
	for i, p := range c.Phones {
		phones = append(phones, map[string]any{"id": c.ID*10 + int64(i), "value": p, "type": "work"})
	}
	properties := []any{}
	keys := make([]string, 0, len(c.Properties))
	for k := range c.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		properties = append(properties, map[string]any{"type": "text", "slug": k, "name": k, "value": c.Properties[k], "text": fmt.Sprint(c.Properties[k])})
	}
	return map[string]any{"id": c.ID, "firstName": c.FirstName, "lastName": c.LastName, "gender": "unknown", "jobTitle": nil,
		"location": nil, "organization": nilIfEmpty(c.Organization), "photoType": "default", "photoUrl": nil, "background": nil,
		"age": nil, "draft": false, "createdAt": c.CreatedAt, "updatedAt": c.UpdatedAt,
		"_embedded": map[string]any{"emails": emails, "phones": phones, "chats": []any{}, "social_profiles": []any{}, "websites": []any{},
			"address": nil, "properties": properties},
		"_links": map[string]any{"self": link(fmt.Sprintf("/v2/customers/%d", c.ID))}}
}

// halPage wraps a list the Help Scout way: _embedded.<key>, page metadata
// (size, totalElements, totalPages, number) and navigation links.
func halPage(key string, items []any, pageText string, size int, path string) map[string]any {
	page := max(atoi(pageText, 1), 1)
	start := min((page-1)*size, len(items))
	end := min(start+size, len(items))
	totalPages := (len(items) + size - 1) / size
	links := map[string]any{"self": link(fmt.Sprintf("%s?page=%d", path, page)), "first": link(path + "?page=1")}
	if end < len(items) {
		links["next"] = link(fmt.Sprintf("%s?page=%d", path, page+1))
	}
	return map[string]any{"_embedded": map[string]any{key: orEmpty(items[start:end])},
		"page": map[string]any{"size": size, "totalElements": len(items), "totalPages": totalPages, "number": page}, "_links": links}
}

// ---------------------------------------------------------------- responses and helpers

type raw struct {
	status  int
	body    any
	headers map[string]string
}

func (r raw) write(w http.ResponseWriter) error {
	for k, v := range r.headers {
		w.Header().Set(k, v)
	}
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	if r.body == nil {
		w.WriteHeader(status)
		return nil
	}
	writeJSON(w, status, r.body)
	return nil
}

func ok(body any) raw { return raw{status: http.StatusOK, body: body} }

func orRaw(r *raw) raw {
	if r == nil {
		return raw{}
	}
	return *r
}

// created answers a write the Help Scout way: 201, no body, the new
// resource's id in Resource-ID.
func created(id int64, location string) raw {
	headers := map[string]string{"Resource-ID": strconv.FormatInt(id, 10)}
	if location != "" {
		headers["Location"] = location
	}
	return raw{status: http.StatusCreated, headers: headers}
}

func notFound() raw {
	return raw{status: http.StatusNotFound, body: map[string]any{"logRef": "fabricate", "message": "Resource not found"}}
}

func badRequestBody(path, message string) map[string]any {
	return map[string]any{"logRef": "fabricate", "message": "Bad request",
		"_embedded": map[string]any{"errors": []any{map[string]any{"path": path, "message": message, "source": "JSON"}}}}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/hal+json;charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func validStatus(s string) bool {
	return s == "active" || s == "pending" || s == "closed" || s == "spam"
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

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func splitInts(v string) []int64 {
	var out []int64
	for _, part := range splitList(v) {
		if n, err := strconv.ParseInt(part, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func atoi(v string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return n
	}
	return fallback
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func orEmpty(items []any) []any {
	if items == nil {
		return []any{}
	}
	return items
}

func containsID(list []int64, v int64) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func containsFold(list []string, v string) bool {
	for _, item := range list {
		if strings.EqualFold(item, v) {
			return true
		}
	}
	return false
}

func firstOf(list []string) any {
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func initials(first, last string) string {
	out := ""
	for _, s := range []string{first, last} {
		if s != "" {
			out += strings.ToUpper(s[:1])
		}
	}
	return out
}

func slug(s string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			out.WriteRune(r)
		case out.Len() > 0 && !strings.HasSuffix(out.String(), "-"):
			out.WriteRune('-')
		}
	}
	return strings.TrimSuffix(out.String(), "-")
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
