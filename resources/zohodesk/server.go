package zohodesk

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/zohodesk/generated"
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
		return nil, fmt.Errorf("zohodesk: database, clock, ID generator, and secrets are required")
	}
	token, err := dependencies.Secrets.Get(ctx, "token")
	if err != nil {
		return nil, fmt.Errorf("zohodesk: load synthetic token: %w", err)
	}
	if token == "" {
		return nil, fmt.Errorf("zohodesk: synthetic token is empty")
	}
	spec, err := generated.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("zohodesk: load OpenAPI: %w", err)
	}
	impl := &server{db: dependencies.DB, clock: dependencies.Clock}
	strict := generated.NewStrictHandlerWithOptions(impl, nil, generated.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusUnprocessableEntity, apiError("UNPROCESSABLE_ENTITY", err.Error()))
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeJSON(w, http.StatusInternalServerError, apiError("INTERNAL_SERVER_ERROR", err.Error()))
		},
	})
	generatedHandler := generated.Handler(strict)
	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		DoNotValidateServers: true,
		Options: openapi3filter.Options{
			ExcludeRequestBody:    true,
			MultiError:            false,
			AuthenticationFunc:    func(context.Context, *openapi3filter.AuthenticationInput) error { return nil },
			IncludeResponseStatus: false,
		},
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, opts nethttpmiddleware.ErrorHandlerOpts) {
			if httpresource.HandleRouteMiss(err, w, r) {
				return
			}
			status := opts.StatusCode
			if status == 0 || status == http.StatusBadRequest {
				status = http.StatusUnprocessableEntity
			}
			writeJSON(w, status, apiError("UNPROCESSABLE_ENTITY", err.Error()))
		},
	})
	impl.handler = withRequest(impl.guard(token, validator(generatedHandler)))
	return impl, nil
}

func (s *server) Handler() http.Handler       { return s.handler }
func (s *server) Close(context.Context) error { return nil }

// guard checks the OAuth token and the orgId every Desk call must carry,
// before routing. Zoho Desk only accepts `Zoho-oauthtoken <token>`; a Bearer
// token is rejected the way Zoho rejects it (the proxy keeps the scheme).
func (s *server) guard(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if header != "Zoho-oauthtoken "+token {
			writeJSON(w, http.StatusUnauthorized, apiError("INVALID_OAUTH", "The OAuth Token you provided is invalid."))
			return
		}
		org := r.Header.Get("orgId")
		if org == "" {
			org = r.URL.Query().Get("orgId")
		}
		meta, err := store{s.db}.metadata(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError("INTERNAL_SERVER_ERROR", err.Error()))
			return
		}
		if org == "" {
			writeJSON(w, http.StatusBadRequest, apiError("INVALID_DATA", "orgId is required. Send it as the orgId header."))
			return
		}
		if org != meta["orgId"] {
			writeJSON(w, http.StatusForbidden, apiError("FORBIDDEN", "You do not have permission to access this organization."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- request context

type requestKey struct{}

type requestInfo struct {
	query url.Values
	body  []byte
}

func withRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := requestInfo{query: r.URL.Query()}
		if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut) {
			raw, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, apiError("INVALID_DATA", err.Error()))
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
	if len(info.body) == 0 {
		return out
	}
	dec := json.NewDecoder(bytes.NewReader(info.body))
	dec.UseNumber()
	_ = dec.Decode(&out)
	return out
}

func (s *server) st() store { return store{s.db} }

func (s *server) now() string { return stamp(s.clock.Now()) }

func (s *server) meta(ctx context.Context) (map[string]string, error) { return s.st().metadata(ctx) }

// ---------------------------------------------------------------- org, agents, departments

func (s *server) GetMyInfo(ctx context.Context, _ generated.GetMyInfoRequestObject) (generated.GetMyInfoResponseObject, error) {
	meta, err := s.meta(ctx)
	if err != nil {
		return nil, err
	}
	a, found, err := one[agent](ctx, s.st(), "agents", meta["currentAgentId"])
	if err != nil || !found {
		return nil, fmt.Errorf("zohodesk: current agent: %v", err)
	}
	return ok(agentJSON(a)), nil
}

func (s *server) GetAgents(ctx context.Context, _ generated.GetAgentsRequestObject) (generated.GetAgentsResponseObject, error) {
	agents, err := rows[agent](ctx, s.st(), "agents", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	search := strings.ToLower(q.Get("searchStr"))
	department := q.Get("departmentIds")
	var out []any
	for _, a := range agents {
		if search != "" && !strings.Contains(strings.ToLower(a.FirstName+" "+a.LastName+" "+a.EmailID), search) {
			continue
		}
		if department != "" && !contains(a.DepartmentIDs, department) {
			continue
		}
		out = append(out, agentJSON(a))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetAgent(ctx context.Context, request generated.GetAgentRequestObject) (generated.GetAgentResponseObject, error) {
	a, found, err := one[agent](ctx, s.st(), "agents", fmt.Sprint(request.AgentId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	return ok(agentJSON(a)), nil
}

func (s *server) GetDepartments(ctx context.Context, _ generated.GetDepartmentsRequestObject) (generated.GetDepartmentsResponseObject, error) {
	departments, err := rows[department](ctx, s.st(), "departments", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	var out []any
	for _, d := range departments {
		out = append(out, departmentJSON(d))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetDepartment(ctx context.Context, request generated.GetDepartmentRequestObject) (generated.GetDepartmentResponseObject, error) {
	d, found, err := one[department](ctx, s.st(), "departments", fmt.Sprint(request.DepartmentId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	return ok(departmentJSON(d)), nil
}

// ---------------------------------------------------------------- contacts, accounts

func (s *server) GetContacts(ctx context.Context, _ generated.GetContactsRequestObject) (generated.GetContactsResponseObject, error) {
	contacts, err := rows[contact](ctx, s.st(), "contacts", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	sortRecords(contacts, query(ctx).Get("sortBy"), func(c contact) map[string]string {
		return map[string]string{"createdTime": c.CreatedTime, "modifiedTime": c.ModifiedTime, "lastName": c.LastName, "firstName": c.FirstName}
	})
	out := make([]any, 0, len(contacts))
	for _, c := range contacts {
		out = append(out, contactJSON(c, nil))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetContact(ctx context.Context, request generated.GetContactRequestObject) (generated.GetContactResponseObject, error) {
	c, found, err := one[contact](ctx, s.st(), "contacts", fmt.Sprint(request.ContactId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	var acct *account
	if c.AccountID != "" {
		if a, ok, err := one[account](ctx, s.st(), "accounts", c.AccountID); err != nil {
			return nil, err
		} else if ok {
			acct = &a
		}
	}
	return ok(contactJSON(c, acct)), nil
}

func (s *server) CreateContact(ctx context.Context, _ generated.CreateContactRequestObject) (generated.CreateContactResponseObject, error) {
	fields := body(ctx)
	c, problem, err := s.newContact(ctx, s.st(), fields)
	if err != nil {
		return nil, err
	}
	if problem != nil {
		return *problem, nil
	}
	return ok(contactJSON(c, nil)), nil
}

func (s *server) newContact(ctx context.Context, st store, fields map[string]any) (contact, *raw, error) {
	lastName := strings.TrimSpace(str(fields, "lastName"))
	email := strings.TrimSpace(str(fields, "email"))
	if lastName == "" {
		problem := invalid("lastName", "missing")
		return contact{}, &problem, nil
	}
	if email != "" {
		existing, err := rows[contact](ctx, st, "contacts", "WHERE email=?", lower(email))
		if err != nil {
			return contact{}, nil, err
		}
		if len(existing) > 0 {
			problem := raw{status: http.StatusConflict, body: apiError("DUPLICATE_DATA", "A contact with this email already exists.")}
			return contact{}, &problem, nil
		}
	}
	id, err := st.nextID(ctx, "contacts")
	if err != nil {
		return contact{}, nil, err
	}
	now := s.now()
	c := contact{ID: id, FirstName: str(fields, "firstName"), LastName: lastName, Email: email, Phone: str(fields, "phone"),
		AccountID: str(fields, "accountId"), Description: str(fields, "description"), CreatedTime: now, ModifiedTime: now}
	if cf, ok := fields["cf"].(map[string]any); ok && len(cf) > 0 {
		c.CustomFields = cf
	}
	if c.AccountID != "" {
		if _, found, err := one[account](ctx, st, "accounts", c.AccountID); err != nil {
			return contact{}, nil, err
		} else if !found {
			problem := invalid("accountId", "invalid")
			return contact{}, &problem, nil
		}
	}
	if err := st.putContact(ctx, c); err != nil {
		return contact{}, nil, err
	}
	return c, nil, nil
}

func (s *server) GetAccounts(ctx context.Context, _ generated.GetAccountsRequestObject) (generated.GetAccountsResponseObject, error) {
	accounts, err := rows[account](ctx, s.st(), "accounts", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, accountJSON(a))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetAccount(ctx context.Context, request generated.GetAccountRequestObject) (generated.GetAccountResponseObject, error) {
	a, found, err := one[account](ctx, s.st(), "accounts", fmt.Sprint(request.AccountId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	return ok(accountJSON(a)), nil
}

// ---------------------------------------------------------------- tickets

type world struct {
	contacts    map[string]contact
	accounts    map[string]account
	agents      map[string]agent
	departments map[string]department
	threads     map[string][]thread
	comments    map[string][]comment
}

func (s *server) world(ctx context.Context, withConversation bool) (*world, error) {
	st := s.st()
	w := &world{contacts: map[string]contact{}, accounts: map[string]account{}, agents: map[string]agent{}, departments: map[string]department{},
		threads: map[string][]thread{}, comments: map[string][]comment{}}
	contacts, err := rows[contact](ctx, st, "contacts", "")
	if err != nil {
		return nil, err
	}
	for _, c := range contacts {
		w.contacts[c.ID] = c
	}
	accounts, err := rows[account](ctx, st, "accounts", "")
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		w.accounts[a.ID] = a
	}
	agents, err := rows[agent](ctx, st, "agents", "")
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		w.agents[a.ID] = a
	}
	departments, err := rows[department](ctx, st, "departments", "")
	if err != nil {
		return nil, err
	}
	for _, d := range departments {
		w.departments[d.ID] = d
	}
	threads, err := rows[thread](ctx, st, "threads", "ORDER BY created_time, CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	for _, th := range threads {
		w.threads[th.TicketID] = append(w.threads[th.TicketID], th)
	}
	if withConversation {
		comments, err := rows[comment](ctx, st, "comments", "ORDER BY created_time, CAST(id AS INTEGER)")
		if err != nil {
			return nil, err
		}
		for _, c := range comments {
			w.comments[c.TicketID] = append(w.comments[c.TicketID], c)
		}
	}
	return w, nil
}

func (s *server) ticketList(ctx context.Context, keep func(ticket) bool) (raw, error) {
	tickets, err := rows[ticket](ctx, s.st(), "tickets", "ORDER BY number")
	if err != nil {
		return raw{}, err
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return raw{}, err
	}
	var kept []ticket
	for _, t := range tickets {
		if keep(t) {
			kept = append(kept, t)
		}
	}
	sortTickets(kept, query(ctx).Get("sortBy"))
	includes := includeSet(query(ctx))
	out := make([]any, 0, len(kept))
	for _, t := range kept {
		out = append(out, w.ticketJSON(t, false, includes))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetTickets(ctx context.Context, _ generated.GetTicketsRequestObject) (generated.GetTicketsResponseObject, error) {
	q := query(ctx)
	statuses := splitList(q.Get("status"))
	priorities := splitList(q.Get("priority"))
	channels := splitList(q.Get("channel"))
	departments := append(splitList(q.Get("departmentId")), q["departmentIds"]...)
	assignee := q.Get("assignee")
	received := atoi(q.Get("receivedInDays"), 0)
	cutoff := s.clock.Now().AddDate(0, 0, -received)
	return s.ticketList(ctx, func(t ticket) bool {
		if len(statuses) > 0 && !statusMatches(statuses, t.Status) {
			return false
		}
		if len(priorities) > 0 && !containsFold(priorities, t.Priority) {
			return false
		}
		if len(channels) > 0 && !containsFold(channels, t.Channel) {
			return false
		}
		if len(departments) > 0 && !contains(departments, t.DepartmentID) {
			return false
		}
		switch {
		case assignee == "":
		case strings.EqualFold(assignee, "Unassigned"):
			if t.AssigneeID != "" {
				return false
			}
		case t.AssigneeID != assignee:
			return false
		}
		if received > 0 {
			created, _ := time.Parse(time.RFC3339, t.CreatedTime)
			if created.Before(cutoff) {
				return false
			}
		}
		return true
	})
}

func (s *server) GetTicketsByContact(ctx context.Context, request generated.GetTicketsByContactRequestObject) (generated.GetTicketsByContactResponseObject, error) {
	id := fmt.Sprint(request.ContactId)
	if _, found, err := one[contact](ctx, s.st(), "contacts", id); err != nil {
		return nil, err
	} else if !found {
		return notFound(), nil
	}
	return s.ticketList(ctx, func(t ticket) bool { return t.ContactID == id })
}

func (s *server) GetTicketsByAccount(ctx context.Context, request generated.GetTicketsByAccountRequestObject) (generated.GetTicketsByAccountResponseObject, error) {
	id := fmt.Sprint(request.AccountId)
	if _, found, err := one[account](ctx, s.st(), "accounts", id); err != nil {
		return nil, err
	} else if !found {
		return notFound(), nil
	}
	return s.ticketList(ctx, func(t ticket) bool { return t.AccountID == id })
}

func (s *server) GetTicket(ctx context.Context, request generated.GetTicketRequestObject) (generated.GetTicketResponseObject, error) {
	t, found, err := one[ticket](ctx, s.st(), "tickets", fmt.Sprint(request.TicketId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return nil, err
	}
	return ok(w.ticketJSON(t, true, includeSet(query(ctx)))), nil
}

func (s *server) CreateTicket(ctx context.Context, _ generated.CreateTicketRequestObject) (generated.CreateTicketResponseObject, error) {
	fields := body(ctx)
	subject := strings.TrimSpace(str(fields, "subject"))
	if subject == "" {
		return invalid("subject", "missing"), nil
	}
	departmentID := str(fields, "departmentId")
	if departmentID == "" {
		return invalid("departmentId", "missing"), nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st := store{tx}
	if _, found, err := one[department](ctx, st, "departments", departmentID); err != nil {
		return nil, err
	} else if !found {
		return invalid("departmentId", "invalid"), nil
	}
	contactID := str(fields, "contactId")
	var c contact
	switch {
	case contactID != "":
		found := false
		if c, found, err = one[contact](ctx, st, "contacts", contactID); err != nil {
			return nil, err
		} else if !found {
			return invalid("contactId", "invalid"), nil
		}
	default:
		details, _ := fields["contact"].(map[string]any)
		if details == nil {
			return invalid("contactId", "missing"), nil
		}
		email := lower(str(details, "email"))
		existing := []contact{}
		if email != "" {
			if existing, err = rows[contact](ctx, st, "contacts", "WHERE email=?", email); err != nil {
				return nil, err
			}
		}
		if len(existing) > 0 {
			c = existing[0]
		} else {
			created, problem, err := s.newContact(ctx, st, details)
			if err != nil {
				return nil, err
			}
			if problem != nil {
				return *problem, nil
			}
			c = created
		}
	}
	id, err := st.nextID(ctx, "tickets")
	if err != nil {
		return nil, err
	}
	number, err := st.nextTicketNumber(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	t := ticket{ID: id, TicketNumber: number, Subject: subject, Description: str(fields, "description"),
		Status: orDefault(str(fields, "status"), "Open"), Priority: str(fields, "priority"), Channel: orDefault(str(fields, "channel"), "Email"),
		Category: str(fields, "category"), SubCategory: str(fields, "subCategory"), Classification: str(fields, "classification"),
		DepartmentID: departmentID, ContactID: c.ID, AccountID: orDefault(str(fields, "accountId"), c.AccountID),
		AssigneeID: str(fields, "assigneeId"), Email: orDefault(str(fields, "email"), c.Email), Phone: orDefault(str(fields, "phone"), c.Phone),
		Language: str(fields, "language"), DueDate: str(fields, "dueDate"), CreatedTime: now, ModifiedTime: now}
	if cf, ok := fields["cf"].(map[string]any); ok && len(cf) > 0 {
		t.CustomFields = cf
	}
	if problem := s.validateTicket(ctx, st, t); problem != nil {
		return *problem, nil
	}
	if t.Status == "Closed" {
		t.ClosedTime = now
	}
	if err := st.putTicket(ctx, t); err != nil {
		return nil, err
	}
	if t.Description != "" {
		threadID, err := st.nextID(ctx, "threads")
		if err != nil {
			return nil, err
		}
		if err := st.putThread(ctx, thread{ID: threadID, TicketID: t.ID, Direction: "in", Channel: strings.ToUpper(t.Channel),
			AuthorType: "END_USER", AuthorID: c.ID, FromEmail: c.Email, Content: t.Description, ContentType: "plainText",
			Description: true, CreatedTime: now}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return nil, err
	}
	return ok(w.ticketJSON(t, true, nil)), nil
}

func (s *server) validateTicket(ctx context.Context, st store, t ticket) *raw {
	if t.Priority != "" && !ticketPriority[t.Priority] {
		problem := invalid("priority", "invalid")
		return &problem
	}
	if !ticketChannels[t.Channel] {
		problem := invalid("channel", "invalid")
		return &problem
	}
	if !validStatus(t.Status) {
		problem := invalid("status", "invalid")
		return &problem
	}
	if t.AssigneeID != "" {
		if _, found, err := one[agent](ctx, st, "agents", t.AssigneeID); err != nil || !found {
			problem := invalid("assigneeId", "invalid")
			return &problem
		}
	}
	if t.DueDate != "" {
		if _, err := time.Parse(time.RFC3339, t.DueDate); err != nil {
			problem := invalid("dueDate", "invalid")
			return &problem
		}
	}
	return nil
}

func (s *server) UpdateTicket(ctx context.Context, request generated.UpdateTicketRequestObject) (generated.UpdateTicketResponseObject, error) {
	t, found, err := one[ticket](ctx, s.st(), "tickets", fmt.Sprint(request.TicketId))
	if err != nil {
		return nil, err
	}
	if !found {
		return notFound(), nil
	}
	fields := body(ctx)
	if len(fields) == 0 {
		return invalid("", "The request body is empty."), nil
	}
	set := func(key string, target *string) {
		if value, present := fields[key]; present {
			if value == nil {
				*target = ""
				return
			}
			*target = str(fields, key)
		}
	}
	wasClosed := t.Status == "Closed"
	set("subject", &t.Subject)
	set("description", &t.Description)
	set("status", &t.Status)
	set("priority", &t.Priority)
	set("channel", &t.Channel)
	set("category", &t.Category)
	set("subCategory", &t.SubCategory)
	set("classification", &t.Classification)
	set("departmentId", &t.DepartmentID)
	set("assigneeId", &t.AssigneeID)
	set("email", &t.Email)
	set("phone", &t.Phone)
	set("dueDate", &t.DueDate)
	set("language", &t.Language)
	if cf, ok := fields["cf"].(map[string]any); ok {
		if t.CustomFields == nil {
			t.CustomFields = map[string]any{}
		}
		for key, value := range cf {
			t.CustomFields[key] = value
		}
	}
	if strings.TrimSpace(t.Subject) == "" {
		return invalid("subject", "missing"), nil
	}
	if _, found, err := one[department](ctx, s.st(), "departments", t.DepartmentID); err != nil {
		return nil, err
	} else if !found {
		return invalid("departmentId", "invalid"), nil
	}
	if problem := s.validateTicket(ctx, s.st(), t); problem != nil {
		return *problem, nil
	}
	now := s.now()
	switch {
	case t.Status == "Closed" && !wasClosed:
		t.ClosedTime = now
	case t.Status != "Closed":
		t.ClosedTime = ""
	}
	t.ModifiedTime = now
	if err := s.st().putTicket(ctx, t); err != nil {
		return nil, err
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return nil, err
	}
	return ok(w.ticketJSON(t, true, nil)), nil
}

// ---------------------------------------------------------------- threads and comments

func (s *server) ticketOr404(ctx context.Context, id string) (ticket, *raw, error) {
	t, found, err := one[ticket](ctx, s.st(), "tickets", id)
	if err != nil {
		return ticket{}, nil, err
	}
	if !found {
		missing := notFound()
		return ticket{}, &missing, nil
	}
	return t, nil, nil
}

func (s *server) GetThreads(ctx context.Context, request generated.GetThreadsRequestObject) (generated.GetThreadsResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	threads := append([]thread(nil), w.threads[t.ID]...)
	if query(ctx).Get("sortBy") != "createdTime" {
		reverse(threads)
	}
	out := make([]any, 0, len(threads))
	for _, th := range threads {
		out = append(out, w.threadJSON(th, false))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetThread(ctx context.Context, request generated.GetThreadRequestObject) (generated.GetThreadResponseObject, error) {
	th, found, err := one[thread](ctx, s.st(), "threads", fmt.Sprint(request.ThreadId))
	if err != nil {
		return nil, err
	}
	if !found || th.TicketID != fmt.Sprint(request.TicketId) {
		return notFound(), nil
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	return ok(w.threadJSON(th, true)), nil
}

func (s *server) GetLastThreadMessage(ctx context.Context, request generated.GetLastThreadMessageRequestObject) (generated.GetLastThreadMessageResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	threads := w.threads[t.ID]
	for i := len(threads) - 1; i >= 0; i-- {
		th := threads[i]
		if q.Get("needPublic") == "true" && th.Private {
			continue
		}
		if q.Get("needIncomingThread") == "true" && th.Direction != "in" {
			continue
		}
		return ok(w.threadJSON(th, true)), nil
	}
	return raw{status: http.StatusNoContent}, nil
}

func (s *server) GetTicketConversations(ctx context.Context, request generated.GetTicketConversationsRequestObject) (generated.GetTicketConversationsResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return nil, err
	}
	type entry struct {
		at   string
		seq  int
		json map[string]any
	}
	var entries []entry
	for _, th := range w.threads[t.ID] {
		item := w.threadJSON(th, false)
		item["type"] = "thread"
		entries = append(entries, entry{th.CreatedTime, len(entries), item})
	}
	for _, c := range w.comments[t.ID] {
		item := w.commentJSON(c)
		item["type"] = "comment"
		entries = append(entries, entry{c.CommentedTime, len(entries), item})
	}
	// Newest first; at the same instant, the one written last comes first.
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].at != entries[j].at {
			return entries[i].at > entries[j].at
		}
		return entries[i].seq > entries[j].seq
	})
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.json)
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) SendReply(ctx context.Context, request generated.SendReplyRequestObject) (generated.SendReplyResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	fields := body(ctx)
	content := strings.TrimSpace(str(fields, "content"))
	channel := strings.ToUpper(str(fields, "channel"))
	if channel == "" {
		return invalid("channel", "missing"), nil
	}
	if content == "" {
		return invalid("content", "missing"), nil
	}
	// Email replies go out from one of the department's reply addresses;
	// Zoho requires it (emailThreadSendReply.required).
	if channel == "EMAIL" && strings.TrimSpace(str(fields, "fromEmailAddress")) == "" {
		return invalid("fromEmailAddress", "missing"), nil
	}
	meta, err := s.meta(ctx)
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	me := w.agents[meta["currentAgentId"]]
	to := str(fields, "to")
	if to == "" {
		to = w.contacts[t.ContactID].Email
	}
	id, err := s.st().nextID(ctx, "threads")
	if err != nil {
		return nil, err
	}
	contentType := orDefault(str(fields, "contentType"), "html")
	th := thread{ID: id, TicketID: t.ID, Direction: "out", Channel: channel, AuthorType: "AGENT", AuthorID: me.ID,
		FromEmail: str(fields, "fromEmailAddress"), To: to,
		Content: content, ContentType: contentType, Private: query(ctx).Get("isPrivate") == "true", CreatedTime: s.now()}
	if err := s.st().putThread(ctx, th); err != nil {
		return nil, err
	}
	t.ModifiedTime = th.CreatedTime
	if err := s.st().putTicket(ctx, t); err != nil {
		return nil, err
	}
	w.threads[t.ID] = append(w.threads[t.ID], th)
	return ok(w.threadJSON(th, true)), nil
}

func (s *server) GetTicketComments(ctx context.Context, request generated.GetTicketCommentsRequestObject) (generated.GetTicketCommentsResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	w, err := s.world(ctx, true)
	if err != nil {
		return nil, err
	}
	comments := append([]comment(nil), w.comments[t.ID]...)
	if query(ctx).Get("sortBy") != "commentedTime" {
		reverse(comments)
	}
	out := make([]any, 0, len(comments))
	for _, c := range comments {
		out = append(out, w.commentJSON(c))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetTicketComment(ctx context.Context, request generated.GetTicketCommentRequestObject) (generated.GetTicketCommentResponseObject, error) {
	c, found, err := one[comment](ctx, s.st(), "comments", fmt.Sprint(request.CommentId))
	if err != nil {
		return nil, err
	}
	if !found || c.TicketID != fmt.Sprint(request.TicketId) {
		return notFound(), nil
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	return ok(w.commentJSON(c)), nil
}

func (s *server) CreateTicketComment(ctx context.Context, request generated.CreateTicketCommentRequestObject) (generated.CreateTicketCommentResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	fields := body(ctx)
	content := strings.TrimSpace(str(fields, "content"))
	if content == "" {
		return invalid("content", "missing"), nil
	}
	meta, err := s.meta(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.st().nextID(ctx, "comments")
	if err != nil {
		return nil, err
	}
	public, _ := fields["isPublic"].(bool)
	c := comment{ID: id, TicketID: t.ID, CommenterID: meta["currentAgentId"], Content: content,
		ContentType: orDefault(str(fields, "contentType"), "plainText"), Public: public, CommentedTime: s.now()}
	if err := s.st().putComment(ctx, c); err != nil {
		return nil, err
	}
	t.ModifiedTime = c.CommentedTime
	if err := s.st().putTicket(ctx, t); err != nil {
		return nil, err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	return ok(w.commentJSON(c)), nil
}

// ---------------------------------------------------------------- tags

func (s *server) GetTagsByTicket(ctx context.Context, request generated.GetTagsByTicketRequestObject) (generated.GetTagsByTicketResponseObject, error) {
	t, missing, err := s.ticketOr404(ctx, fmt.Sprint(request.TicketId))
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	return ok(map[string]any{"data": tagsJSON(t.Tags)}), nil
}

func (s *server) AssociateTagsToTicket(ctx context.Context, request generated.AssociateTagsToTicketRequestObject) (generated.AssociateTagsToTicketResponseObject, error) {
	return s.writeTags(ctx, fmt.Sprint(request.TicketId), func(existing, incoming []string) []string {
		out := append([]string(nil), existing...)
		for _, tag := range incoming {
			if !containsFold(out, tag) {
				out = append(out, tag)
			}
		}
		return out
	})
}

func (s *server) DissociateTagsFromTicket(ctx context.Context, request generated.DissociateTagsFromTicketRequestObject) (generated.DissociateTagsFromTicketResponseObject, error) {
	return s.writeTags(ctx, fmt.Sprint(request.TicketId), func(existing, incoming []string) []string {
		var out []string
		for _, tag := range existing {
			if !containsFold(incoming, tag) {
				out = append(out, tag)
			}
		}
		return out
	})
}

func (s *server) writeTags(ctx context.Context, id string, apply func(existing, incoming []string) []string) (raw, error) {
	t, missing, err := s.ticketOr404(ctx, id)
	if err != nil || missing != nil {
		return orMissing(missing), err
	}
	var incoming []string
	if list, ok := body(ctx)["tags"].([]any); ok {
		for _, item := range list {
			if tag, ok := item.(string); ok && strings.TrimSpace(tag) != "" {
				incoming = append(incoming, strings.TrimSpace(tag))
			}
		}
	}
	if len(incoming) == 0 {
		return invalid("tags", "missing"), nil
	}
	t.Tags = apply(t.Tags, incoming)
	t.ModifiedTime = s.now()
	if err := s.st().putTicket(ctx, t); err != nil {
		return raw{}, err
	}
	return ok(map[string]any{"data": tagsJSON(t.Tags)}), nil
}

// ---------------------------------------------------------------- articles

func (s *server) GetArticles(ctx context.Context, _ generated.GetArticlesRequestObject) (generated.GetArticlesResponseObject, error) {
	articles, categories, err := s.articles(ctx)
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	out := []any{}
	for _, a := range articles {
		if c := q.Get("categoryId"); c != "" && a.CategoryID != c {
			continue
		}
		if st := q.Get("status"); st != "" && !strings.EqualFold(st, a.Status) {
			continue
		}
		out = append(out, articleJSON(a, categories, false))
	}
	return ok(listPage(ctx, out, nil)), nil
}

func (s *server) GetArticle(ctx context.Context, request generated.GetArticleRequestObject) (generated.GetArticleResponseObject, error) {
	articles, categories, err := s.articles(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range articles {
		if a.ID == fmt.Sprint(request.Id) || a.Permalink == fmt.Sprint(request.Id) {
			return ok(articleJSON(a, categories, true)), nil
		}
	}
	return notFound(), nil
}

func (s *server) articles(ctx context.Context) ([]article, map[string]articleCategory, error) {
	articles, err := rows[article](ctx, s.st(), "articles", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, nil, err
	}
	list, err := rows[articleCategory](ctx, s.st(), "article_categories", "")
	if err != nil {
		return nil, nil, err
	}
	categories := map[string]articleCategory{}
	for _, c := range list {
		categories[c.ID] = c
	}
	return articles, categories, nil
}

// ---------------------------------------------------------------- search

func (s *server) SearchTickets(ctx context.Context, _ generated.SearchTicketsRequestObject) (generated.SearchTicketsResponseObject, error) {
	tickets, err := rows[ticket](ctx, s.st(), "tickets", "ORDER BY number")
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	if problem := requireSearchTerm(q); problem != nil {
		return *problem, nil
	}
	var hits []scored[ticket]
	for _, t := range tickets {
		c := w.contacts[t.ContactID]
		var conversation []string
		for _, th := range w.threads[t.ID] {
			conversation = append(conversation, th.Content)
		}
		score, matched := matchFields(q, map[string]fieldMatch{
			"id":           exact(t.ID),
			"ticketNumber": exact(t.TicketNumber),
			"subject":      text(t.Subject),
			"email":        exact(t.Email, c.Email),
			"phone":        exact(t.Phone, c.Phone),
			"status":       exact(t.Status),
			"priority":     exact(t.Priority),
			"departmentId": exact(t.DepartmentID),
			"contactId":    exact(t.ContactID),
			"accountId":    exact(t.AccountID),
			"assigneeId":   exact(t.AssigneeID),
			"accountName":  text(w.accounts[t.AccountID].AccountName),
			"_all": text(t.Subject, t.Subject, t.Description, strings.Join(conversation, "\n"), t.TicketNumber, c.FirstName+" "+c.LastName,
				c.Email, t.Category, t.SubCategory, strings.Join(t.Tags, " "), flatten(t.CustomFields)),
		}, t.CustomFields, map[string]string{"createdTimeRange": t.CreatedTime, "modifiedTimeRange": t.ModifiedTime, "dueDateRange": t.DueDate})
		if matched {
			hits = append(hits, scored[ticket]{t, score, t.ModifiedTime, t.CreatedTime})
		}
	}
	sortScored(hits, q.Get("sortBy"))
	includes := includeSet(q)
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, w.ticketJSON(h.row, false, includes))
	}
	return ok(listPage(ctx, out, map[string]any{"count": len(out)})), nil
}

func (s *server) SearchContacts(ctx context.Context, _ generated.SearchContactsRequestObject) (generated.SearchContactsResponseObject, error) {
	contacts, err := rows[contact](ctx, s.st(), "contacts", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	w, err := s.world(ctx, false)
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	if problem := requireSearchTerm(q); problem != nil {
		return *problem, nil
	}
	var hits []scored[contact]
	for _, c := range contacts {
		full := strings.TrimSpace(c.FirstName + " " + c.LastName)
		score, matched := matchFields(q, map[string]fieldMatch{
			"id": exact(c.ID), "email": exact(c.Email), "phone": exact(c.Phone), "mobile": exact(""),
			"firstName": text(c.FirstName), "lastName": text(c.LastName), "fullName": text(full),
			"accountName": text(w.accounts[c.AccountID].AccountName),
			"_all":        text(full, c.Email, c.Phone, c.Description, w.accounts[c.AccountID].AccountName, flatten(c.CustomFields)),
		}, c.CustomFields, map[string]string{"createdTimeRange": c.CreatedTime, "modifiedTimeRange": c.ModifiedTime})
		if matched {
			hits = append(hits, scored[contact]{c, score, c.ModifiedTime, c.CreatedTime})
		}
	}
	sortScored(hits, q.Get("sortBy"))
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, contactJSON(h.row, nil))
	}
	return ok(listPage(ctx, out, map[string]any{"count": len(out)})), nil
}

func (s *server) SearchAccounts(ctx context.Context, _ generated.SearchAccountsRequestObject) (generated.SearchAccountsResponseObject, error) {
	accounts, err := rows[account](ctx, s.st(), "accounts", "ORDER BY CAST(id AS INTEGER)")
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	if problem := requireSearchTerm(q); problem != nil {
		return *problem, nil
	}
	var hits []scored[account]
	for _, a := range accounts {
		score, matched := matchFields(q, map[string]fieldMatch{
			"id": exact(a.ID), "accountName": text(a.AccountName),
			"_all": text(a.AccountName, a.Website, a.Industry, a.Description, flatten(a.CustomFields)),
		}, a.CustomFields, map[string]string{"createdTimeRange": a.CreatedTime, "modifiedTimeRange": a.ModifiedTime})
		if matched {
			hits = append(hits, scored[account]{a, score, a.ModifiedTime, a.CreatedTime})
		}
	}
	sortScored(hits, q.Get("sortBy"))
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, accountJSON(h.row))
	}
	return ok(listPage(ctx, out, map[string]any{"count": len(out)})), nil
}

func (s *server) SearchSolutions(ctx context.Context, _ generated.SearchSolutionsRequestObject) (generated.SearchSolutionsResponseObject, error) {
	articles, categories, err := s.articles(ctx)
	if err != nil {
		return nil, err
	}
	q := query(ctx)
	if problem := requireSearchTerm(q); problem != nil {
		return *problem, nil
	}
	var hits []scored[article]
	for _, a := range articles {
		if a.Status != "Published" {
			continue
		}
		score, matched := matchFields(q, map[string]fieldMatch{
			"id": exact(a.ID), "title": text(a.Title), "categoryId": exact(a.CategoryID), "departmentId": exact(a.DepartmentID),
			"categoryName": text(categories[a.CategoryID].Name), "tag": exact(a.Tags...),
			"_all": text(a.Title, a.Title, a.Summary, stripHTML(a.Answer), strings.Join(a.Tags, " ")),
		}, nil, map[string]string{"createdTimeRange": a.CreatedTime, "modifiedTimeRange": a.ModifiedTime})
		if matched {
			hits = append(hits, scored[article]{a, score, a.ModifiedTime, a.CreatedTime})
		}
	}
	sortScored(hits, q.Get("sortBy"))
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, articleJSON(h.row, categories, false))
	}
	return ok(listPage(ctx, out, map[string]any{"count": len(out)})), nil
}

// fieldMatch is how one search parameter compares: exact (case-insensitive
// equality, `*` wildcards) or text (word match, `*` wildcards, phrases).
type fieldMatch struct {
	values []string
	text   bool
}

func exact(values ...string) fieldMatch { return fieldMatch{values: values} }
func text(values ...string) fieldMatch  { return fieldMatch{values: values, text: true} }

var searchControls = map[string]bool{"from": true, "limit": true, "sortBy": true, "orgId": true, "include": true, "fields": true, "startsWith": true}

func requireSearchTerm(q url.Values) *raw {
	for key, values := range q {
		if !searchControls[key] && len(values) > 0 && values[0] != "" {
			return nil
		}
	}
	problem := invalid("", "At least one search parameter is required.")
	return &problem
}

// matchFields applies every search parameter present in q. customFieldN
// takes `cf_name:value`; *Range takes `start,end` in RFC 3339.
func matchFields(q url.Values, fields map[string]fieldMatch, custom map[string]any, ranges map[string]string) (int, bool) {
	score := 0
	for key, values := range q {
		if searchControls[key] || len(values) == 0 || values[0] == "" {
			continue
		}
		value := values[0]
		switch {
		case strings.HasPrefix(key, "customField"):
			name, want, ok := strings.Cut(value, ":")
			if !ok {
				return 0, false
			}
			have, present := custom[name]
			if !present || !globMatch(want, fmt.Sprint(have)) {
				return 0, false
			}
			score++
		case strings.HasSuffix(key, "Range"):
			at, present := ranges[key]
			if !present || at == "" || !inRange(value, at) {
				return 0, false
			}
			score++
		default:
			field, known := fields[key]
			if !known {
				continue
			}
			hits := 0
			for _, have := range field.values {
				if field.text {
					hits += wordHits(value, have)
				} else if have != "" && globMatch(value, have) {
					hits++
				}
			}
			if hits == 0 {
				return 0, false
			}
			score += hits
		}
	}
	return score, true
}

func globMatch(pattern, value string) bool {
	pattern, value = strings.ToLower(strings.TrimSpace(pattern)), strings.ToLower(strings.TrimSpace(value))
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(value, parts[0]) {
		return false
	}
	value = value[len(parts[0]):]
	for i, part := range parts[1:] {
		last := i == len(parts)-2
		if last {
			return strings.HasSuffix(value, part)
		}
		idx := strings.Index(value, part)
		if idx < 0 {
			return false
		}
		value = value[idx+len(part):]
	}
	return true
}

// wordHits counts how often the query's words occur in text: every word
// must occur (whole word, or prefix with `*`); a quoted query is a phrase.
func wordHits(query, text string) int {
	query = strings.ToLower(strings.TrimSpace(query))
	lowerText := strings.ToLower(text)
	if strings.HasPrefix(query, `"`) && strings.HasSuffix(query, `"`) && len(query) > 1 {
		return strings.Count(lowerText, strings.Trim(query, `"`))
	}
	textWords := splitWords(lowerText)
	total := 0
	for _, want := range strings.Fields(query) {
		prefix := strings.HasSuffix(want, "*")
		want = strings.Trim(strings.TrimSuffix(want, "*"), ".,;:!?")
		count := 0
		for _, w := range textWords {
			if sameWord(w, want) || (prefix && strings.HasPrefix(w, want)) {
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
	var out []string
	for _, w := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '@' && r != '.'
	}) {
		w = strings.Trim(w, ".-_@")
		if w == "" {
			continue
		}
		out = append(out, w)
		if strings.ContainsAny(w, "-_.@") {
			out = append(out, strings.FieldsFunc(w, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == '@' })...)
		}
	}
	return out
}

func inRange(spec, at string) bool {
	startText, endText, _ := strings.Cut(spec, ",")
	value, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return false
	}
	if startText != "" {
		start, err := time.Parse(time.RFC3339, strings.TrimSpace(startText))
		if err != nil || value.Before(start) {
			return false
		}
	}
	if endText != "" {
		end, err := time.Parse(time.RFC3339, strings.TrimSpace(endText))
		if err != nil || value.After(end) {
			return false
		}
	}
	return true
}

type scored[T any] struct {
	row               T
	score             int
	modified, created string
}

// sortScored orders by relevance (score, then most recently modified)
// unless sortBy names createdTime or modifiedTime, `-` meaning descending.
func sortScored[T any](hits []scored[T], by string) {
	desc := strings.HasPrefix(by, "-")
	by = strings.TrimPrefix(by, "-")
	sort.SliceStable(hits, func(i, j int) bool {
		switch by {
		case "createdTime", "modifiedTime":
			a, b := hits[i].created, hits[j].created
			if by == "modifiedTime" {
				a, b = hits[i].modified, hits[j].modified
			}
			if desc {
				return a > b
			}
			return a < b
		}
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].modified > hits[j].modified
	})
}

func sortTickets(tickets []ticket, by string) {
	desc := strings.HasPrefix(by, "-")
	by = strings.TrimPrefix(by, "-")
	key := func(t ticket) string {
		switch by {
		case "createdTime":
			return t.CreatedTime
		case "modifiedTime", "recentThread":
			return t.ModifiedTime
		case "dueDate":
			return t.DueDate
		case "ticketNumber":
			return fmt.Sprintf("%012s", t.TicketNumber)
		}
		return ""
	}
	if by == "" {
		return
	}
	sort.SliceStable(tickets, func(i, j int) bool {
		if desc {
			return key(tickets[i]) > key(tickets[j])
		}
		return key(tickets[i]) < key(tickets[j])
	})
}

func sortRecords[T any](items []T, by string, keys func(T) map[string]string) {
	desc := strings.HasPrefix(by, "-")
	by = strings.TrimPrefix(by, "-")
	if by == "" {
		return
	}
	sort.SliceStable(items, func(i, j int) bool {
		if desc {
			return keys(items[i])[by] > keys(items[j])[by]
		}
		return keys(items[i])[by] < keys(items[j])[by]
	})
}

// ---------------------------------------------------------------- wire shapes

func agentJSON(a agent) map[string]any {
	return map[string]any{
		"id": a.ID, "firstName": a.FirstName, "lastName": a.LastName, "name": strings.TrimSpace(a.FirstName + " " + a.LastName),
		"emailId": a.EmailID, "status": "ACTIVE", "isConfirmed": true, "roleId": hashID("role:" + orDefault(a.RoleName, "Agent")),
		"profileId": hashID("profile:" + orDefault(a.RoleName, "Agent")), "departmentIds": nonNil(a.DepartmentIDs), "photoURL": nil,
		"zuid": hashID("zuid:" + a.ID), "langCode": "en_US", "timeZone": "UTC", "rolePermissionType": "Custom",
		"associatedDepartmentIds": nonNil(a.DepartmentIDs), "isLightAgent": false, "createdTime": a.CreatedTime,
	}
}

func departmentJSON(d department) map[string]any {
	return map[string]any{
		"id": d.ID, "name": d.Name, "nameInCustomerPortal": d.Name, "description": emptyNil(d.Description), "isEnabled": true,
		"isDefault": false, "isAssignToTeamEnabled": false, "isVisibleInCustomerPortal": true, "chatStatus": "AVAILABLE",
		"hasLogo": false, "creatorId": nil, "createdTime": d.CreatedTime,
	}
}

func accountJSON(a account) map[string]any {
	return map[string]any{
		"id": a.ID, "accountName": a.AccountName, "website": emptyNil(a.Website), "industry": emptyNil(a.Industry),
		"description": emptyNil(a.Description), "cf": nonNilMap(a.CustomFields), "customFields": nonNilMap(a.CustomFields),
		"createdTime": a.CreatedTime, "modifiedTime": a.ModifiedTime, "ownerId": nil, "webUrl": nil, "isFollowing": false,
	}
}

func contactJSON(c contact, acct *account) map[string]any {
	out := map[string]any{
		"id": c.ID, "firstName": emptyNil(c.FirstName), "lastName": c.LastName, "email": c.Email, "secondaryEmail": nil,
		"phone": emptyNil(c.Phone), "mobile": nil, "accountId": emptyNil(c.AccountID), "description": emptyNil(c.Description),
		"cf": nonNilMap(c.CustomFields), "customFields": nonNilMap(c.CustomFields), "isEndUser": true, "isSpam": false,
		"type": nil, "photoURL": nil, "ownerId": nil, "webUrl": nil, "createdTime": c.CreatedTime, "modifiedTime": c.ModifiedTime,
	}
	if acct != nil {
		out["account"] = map[string]any{"id": acct.ID, "accountName": acct.AccountName, "website": emptyNil(acct.Website)}
	}
	return out
}

func statusType(status string) string {
	switch status {
	case "Closed":
		return "Closed"
	case "On Hold":
		return "On Hold"
	}
	return "Open"
}

func validStatus(status string) bool {
	switch status {
	case "Open", "On Hold", "Escalated", "Closed":
		return true
	}
	return false
}

func statusMatches(wanted []string, status string) bool {
	for _, w := range wanted {
		normalized := strings.ReplaceAll(strings.ToLower(w), " ", "")
		if normalized == strings.ReplaceAll(strings.ToLower(status), " ", "") || normalized == strings.ReplaceAll(strings.ToLower(statusType(status)), " ", "") {
			return true
		}
	}
	return false
}

func (w *world) ticketJSON(t ticket, full bool, includes map[string]bool) map[string]any {
	threads := w.threads[t.ID]
	var customerResponse any
	for i := len(threads) - 1; i >= 0; i-- {
		if threads[i].Direction == "in" {
			customerResponse = threads[i].CreatedTime
			break
		}
	}
	out := map[string]any{
		"id": t.ID, "ticketNumber": t.TicketNumber, "subject": t.Subject, "status": t.Status, "statusType": statusType(t.Status),
		"priority": emptyNil(t.Priority), "channel": t.Channel, "category": emptyNil(t.Category), "departmentId": t.DepartmentID,
		"contactId": t.ContactID, "assigneeId": emptyNil(t.AssigneeID), "email": emptyNil(t.Email), "phone": emptyNil(t.Phone),
		"createdTime": t.CreatedTime, "modifiedTime": t.ModifiedTime, "dueDate": emptyNil(t.DueDate), "responseDueDate": nil,
		"closedTime": emptyNil(t.ClosedTime), "threadCount": strconv.Itoa(len(threads)), "commentCount": strconv.Itoa(len(w.comments[t.ID])),
		"customerResponseTime": customerResponse, "isSpam": false, "language": emptyNil(t.Language), "teamId": nil, "productId": nil,
		"webUrl": fmt.Sprintf("https://desk.zoho.com/support/ShowHomePage.do#Cases/dv/%s", t.ID), "isArchived": false,
	}
	if full {
		out["description"] = emptyNil(t.Description)
		out["subCategory"] = emptyNil(t.SubCategory)
		out["classification"] = emptyNil(t.Classification)
		out["accountId"] = emptyNil(t.AccountID)
		out["cf"] = nonNilMap(t.CustomFields)
		out["customFields"] = nonNilMap(t.CustomFields)
		out["resolution"] = nil
		out["isOverDue"] = false
		out["sharedDepartments"] = []any{}
	}
	if includes["contacts"] {
		c := w.contacts[t.ContactID]
		contactOut := map[string]any{"id": c.ID, "firstName": emptyNil(c.FirstName), "lastName": c.LastName, "email": c.Email, "phone": emptyNil(c.Phone), "type": nil}
		if a, ok := w.accounts[c.AccountID]; ok {
			contactOut["account"] = map[string]any{"id": a.ID, "accountName": a.AccountName, "website": emptyNil(a.Website)}
		}
		out["contact"] = contactOut
	}
	if includes["assignee"] {
		if a, ok := w.agents[t.AssigneeID]; ok {
			out["assignee"] = map[string]any{"id": a.ID, "firstName": a.FirstName, "lastName": a.LastName, "emailId": a.EmailID, "photoURL": nil}
		} else {
			out["assignee"] = nil
		}
	}
	if includes["departments"] {
		d := w.departments[t.DepartmentID]
		out["department"] = map[string]any{"id": d.ID, "name": d.Name}
	}
	return out
}

func (w *world) author(kind, id string) map[string]any {
	if kind == "AGENT" {
		a := w.agents[id]
		return map[string]any{"id": a.ID, "name": strings.TrimSpace(a.FirstName + " " + a.LastName), "firstName": a.FirstName, "lastName": a.LastName,
			"email": a.EmailID, "type": "AGENT", "photoURL": nil}
	}
	c := w.contacts[id]
	return map[string]any{"id": c.ID, "name": strings.TrimSpace(c.FirstName + " " + c.LastName), "firstName": emptyNil(c.FirstName), "lastName": c.LastName,
		"email": c.Email, "type": "END_USER", "photoURL": nil}
}

func (w *world) threadJSON(th thread, full bool) map[string]any {
	plain := stripHTML(th.Content)
	summary := plain
	if len([]rune(summary)) > 200 {
		summary = string([]rune(summary)[:200])
	}
	visibility := "public"
	if th.Private {
		visibility = "private"
	}
	out := map[string]any{
		"id": th.ID, "channel": th.Channel, "status": "SUCCESS", "direction": th.Direction, "isDescriptionThread": th.Description,
		"summary": summary, "hasAttach": false, "attachmentCount": "0", "contentType": orDefault(th.ContentType, "plainText"),
		"visibility": visibility, "author": w.author(th.AuthorType, th.AuthorID), "fromEmailAddress": emptyNil(th.FromEmail),
		"to": emptyNil(th.To), "cc": nil, "bcc": nil, "createdTime": th.CreatedTime, "canReply": true, "responderId": nil,
	}
	if th.AuthorType == "AGENT" {
		out["responderId"] = th.AuthorID
	}
	if full {
		out["content"] = th.Content
		out["plainText"] = plain
		out["attachments"] = []any{}
	}
	return out
}

func (w *world) commentJSON(c comment) map[string]any {
	a := w.agents[c.CommenterID]
	return map[string]any{
		"id": c.ID, "content": c.Content, "contentType": orDefault(c.ContentType, "plainText"), "isPublic": c.Public,
		"commentedTime": c.CommentedTime, "modifiedTime": c.CommentedTime, "commenterId": c.CommenterID,
		"commenter": map[string]any{"id": a.ID, "name": strings.TrimSpace(a.FirstName + " " + a.LastName), "firstName": a.FirstName,
			"lastName": a.LastName, "email": a.EmailID, "type": "AGENT", "roleName": orDefault(a.RoleName, "Agent"), "photoURL": nil},
		"attachments": []any{}, "mention": []any{},
	}
}

func articleJSON(a article, categories map[string]articleCategory, full bool) map[string]any {
	category := categories[a.CategoryID]
	out := map[string]any{
		"id": a.ID, "title": a.Title, "summary": emptyNil(a.Summary), "permalink": a.Permalink, "status": a.Status,
		"permission": orDefault(a.Permission, "ALL"), "categoryId": a.CategoryID, "category": map[string]any{"id": category.ID, "name": category.Name},
		"departmentId": emptyNil(a.DepartmentID), "tags": nonNil(a.Tags), "locale": "en", "latestVersion": "1.0",
		"author": map[string]any{"id": a.AuthorID}, "createdTime": a.CreatedTime, "modifiedTime": a.ModifiedTime,
		"likeCount": "0", "dislikeCount": "0", "viewCount": "0",
		"webUrl":    "https://desk.zoho.com/agent/kb/articles/" + a.Permalink,
		"portalUrl": "https://desk.zoho.com/portal/kb/articles/" + a.Permalink,
	}
	if full {
		out["answer"] = a.Answer
	}
	return out
}

func tagsJSON(tags []string) []any {
	out := []any{}
	for _, tag := range tags {
		out = append(out, map[string]any{"id": hashID("tag:" + strings.ToLower(tag)), "name": tag})
	}
	return out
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
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	writeJSON(w, status, r.body)
	return nil
}

func ok(body any) raw { return raw{status: http.StatusOK, body: body} }

func orMissing(missing *raw) raw {
	if missing == nil {
		return raw{}
	}
	return *missing
}

func notFound() raw {
	return raw{status: http.StatusNotFound, body: apiError("URL_NOT_FOUND", "The URL you requested could not be found in our server.")}
}

func invalid(field, kind string) raw {
	body := apiError("UNPROCESSABLE_ENTITY", "The data you entered is invalid.")
	if field != "" {
		body["errors"] = []any{map[string]any{"fieldName": "/" + field, "errorType": kind, "errorMessage": ""}}
	} else {
		body["message"] = kind
	}
	return raw{status: http.StatusUnprocessableEntity, body: body}
}

func apiError(code, message string) map[string]any {
	return map[string]any{"errorCode": code, "message": message}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// listPage applies Zoho's from (0-based) and limit (default 10, max 100).
func listPage(ctx context.Context, items []any, extra map[string]any) map[string]any {
	q := query(ctx)
	from := max(atoi(q.Get("from"), 0), 0)
	limit := min(max(atoi(q.Get("limit"), 10), 1), 100)
	start := min(from, len(items))
	end := min(start+limit, len(items))
	data := items[start:end]
	if data == nil {
		data = []any{}
	}
	out := map[string]any{"data": data}
	for key, value := range extra {
		out[key] = value
	}
	return out
}

func includeSet(q url.Values) map[string]bool {
	out := map[string]bool{}
	for _, value := range q["include"] {
		for _, part := range strings.Split(value, ",") {
			out[strings.TrimSpace(part)] = true
		}
	}
	return out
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

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func emptyNil(value string) any {
	if value == "" {
		return nil
	}
	return value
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

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func containsFold(list []string, value string) bool {
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

func splitList(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func atoi(value string, fallback int) int {
	if n, err := strconv.Atoi(value); err == nil {
		return n
	}
	return fallback
}

func reverse[T any](items []T) {
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
}

func flatten(m map[string]any) string {
	var parts []string
	for _, value := range m {
		if value != nil {
			parts = append(parts, fmt.Sprint(value))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

func hashID(seed string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	return strconv.FormatUint(100000000000000+h.Sum64()%899999999999999, 10)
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
	return strings.Join(strings.Fields(strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&nbsp;", " ", "&#39;", "'", "&quot;", `"`).Replace(out.String())), " ")
}

// sameWord matches whole words with light stemming, as Zendesk search does:
// singular and plural forms (refund, refunds; fee, fees; charge, charges)
// match each other.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	return stem(a) == stem(b) && len(stem(a)) > 2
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
